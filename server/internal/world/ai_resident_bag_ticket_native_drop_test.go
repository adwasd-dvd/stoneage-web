package world

import (
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Distinguish a native drop from a native use: a real ground object appears,
// with no warp or payment. The paid witness and spare ticket are synthetic.
func TestResidentBagTicketNativeDrop2703(t *testing.T) {
	const ticketID, materialID = 13062, 2703000
	const to, from, ticketSlot = data.EquipSlots, data.ItemSlots - 1, data.EquipSlots + 1
	const x, y = 65, 58
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("native ticket regression requires game data: %v", err)
	}
	g := *testWorldGame(t)
	g.Items = maps.Clone(g.Items)
	def := g.Items[ticketID]
	if def == nil || !def.CanPile || def.VanishDrop {
		t.Fatalf("need a stackable, ground-droppable ticket definition %d", ticketID)
	}
	g.Items[materialID] = &data.ItemDef{ID: materialID, Name: "fixture-2703-plain-stack", Type: data.ItemOther, CanPile: true}
	w, _, _ := setupWithGame(t, &g)
	var e *entity
	var run *residentScriptRun
	var gate *residentBagRecovery
	var a *Item
	var proof residentBagProof
	var id, gold, groundBefore, action int
	ready := false
	w.Do(func() {
		var clock *time.Time
		e, clock, _ = decisionResident(t, w, "")
		w.placeOnFloor(e, fishingVillage, x, y, e.dir)
		r := e.aiActor.resident
		deadline := clock.Add(2 * time.Minute)
		r.intent = residentIntent{Goal: "fixture-parent-goal", Until: deadline}
		root := checkpointScript(w)
		child := &activities.Script{ID: "fixture-2703-native-drop-frame", Title: "原空位检查", Code: [][]string{
			{"delay", "1"}, {"waititem", "空位", "1", "1"}, {"delay", "1000"},
		}}
		w.aiActors.scripts[child.ID] = child
		e.inv = &inventory{}
		for i := to; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 2418, QuestReward: true}
		}
		a = w.newItem(def)
		e.inv[ticketSlot] = a
		e.inv[to], e.inv[from] = &Item{ID: materialID, Pile: 2}, &Item{ID: materialID}
		e.char.Items = e.inv.String()
		w.startResidentScript(e, root)
		run = r.script
		run.pc = 2
		if !run.call(child, 1) {
			return
		}
		run.expires = deadline
		proof = residentBagProof{known: true, paid: true, until: deadline, revision: 1, ticket: a}
		gate = w.armResidentBagRecovery(e, &proof, from, to)
		if gate == nil || len(gate.parent.Resident.Frames) != 2 || w.freeBagSlots(e) != 0 || w.inventoryPileLimit(e) < 3 {
			return
		}
		for i := 0; i < 10*residentScriptRetries && r.script == run && !gate.parked; i++ {
			w.stepResidentScript(e)
			*clock = clock.Add(time.Second)
		}
		id, gold = e.id, e.char.Gold
		ready = r.script == run && run.pc == 1 && run.retries == residentScriptRetries && gate.parked && !gate.used
	})
	if !ready {
		t.Fatal("fixture did not reach the parked two-frame wait")
	}
	w.ItemMove(id, from, to)
	w.Do(func() {
		b := w.newItem(def)
		ready = e.inv[from] == nil && w.freeBagSlots(e) == 1 && e.inv[ticketSlot] == a && a.count() == 1 &&
			b != a && *b == *a && w.addItem(e.inv, b) == from
	})
	if !ready {
		t.Fatal("unrelated merge did not make exactly one slot for a distinct B")
	}
	w.ItemMove(id, from, ticketSlot)
	w.Do(func() {
		_, _, dropOK := w.dropTile(e, false, "item", "gold")
		ready = dropOK && e.inv[from] == nil && e.inv[ticketSlot] == a && a.count() == 2 &&
			e.floor == fishingVillage && e.x == x && e.y == y && e.char.Gold == gold && gate.parked && !gate.used && run.pc == 1
		groundBefore, action = w.groundSeq, e.act
	})
	if !ready {
		t.Fatal("native merge did not leave two tickets with a legal drop tile")
	}
	w.ItemDrop(id, ticketSlot)
	w.Do(func() {
		r := e.aiActor.resident
		o := w.floors[e.floor][groundIDBase+groundBefore+1]
		if w.groundSeq != groundBefore+1 || o == nil || o.ground == nil || o.ground.item == nil ||
			o.ground.owner != e.char.ID || o.ground.item == a || o.ground.item.ID != ticketID || o.ground.item.count() != 1 ||
			e.inv[ticketSlot] != a || !residentBagHasOriginalTicket(e.inv, a) || *a != gate.ticketAtArm ||
			w.freeBagSlots(e) != 1 || e.char.Items != e.inv.String() || e.char.Gold != gold ||
			e.floor != fishingVillage || e.x != x || e.y != y || e.act != action || r.script != run || run.pc != 1 || !gate.parked || gate.used {
			t.Error("native drop must leave one matching ticket in bag and one on ground, without changing the parked step")
			return
		}
		t.Logf("native drop: pos=%d/(%d,%d) bag=1 ground=1 act=%d pc=%d", e.floor, e.x, e.y, e.act, run.pc)
		bag, savedBag, payment, dropped := *e.inv, e.char.Items, proof, *o.ground.item
		stack, frame, deadline := slices.Clone(run.stack), run.residentScriptFrame, run.expires
		starts := len(historyKinds(e, "脚本开始"))
		conserved := func() bool {
			return *e.inv == bag && e.inv.String() == savedBag && e.char.Items == savedBag && e.char.Gold == gold && proof == payment &&
				*o.ground.item == dropped && w.groundSeq == groundBefore+1 && w.floors[e.floor][o.id] == o &&
				e.floor == fishingVillage && e.x == x && e.y == y && e.act == action && run.expires.Equal(deadline) &&
				slices.Equal(run.stack, stack) && len(historyKinds(e, "脚本开始")) == starts && r.scriptCheckpoint == nil && !gate.merged
		}
		ok := w.stepResidentScript(e)
		t.Logf("first handoff: ok=%v pc=%d result=%q", ok, run.pc, gate.result)
		if ok || run.residentScriptFrame != frame || gate.result != "unresolved_payment" || !gate.used || gate.parked || !conserved() {
			t.Errorf("first handoff after native drop must refuse without crossing PC 1: ok=%v pc=%d result=%q", ok, run.pc, gate.result)
		}
		owner, after, waitPC, waitUntil, retries := r.script, run.residentScriptFrame, run.waitPC, run.waitUntil, run.retries
		result, parked, used := gate.result, gate.parked, gate.used
		stops := len(historyKinds(e, "脚本暂停"))
		for i := 1; i <= 5; i++ {
			if w.stepResidentBagRecovery(e, run) || !conserved() || r.script != owner || run.residentScriptFrame != after ||
				run.waitPC != waitPC || !run.waitUntil.Equal(waitUntil) || run.retries != retries || gate.result != result || gate.parked != parked ||
				gate.used != used || len(historyKinds(e, "脚本暂停")) != stops {
				t.Errorf("handoff replay %d changed progress, history or assets", i)
			}
		}
		t.Log("handoff replay assertions reached (5 attempts)")
	})
	if w.Panics() != 0 {
		t.Fatal("World recovered a panic during the native drop fixture")
	}
}
