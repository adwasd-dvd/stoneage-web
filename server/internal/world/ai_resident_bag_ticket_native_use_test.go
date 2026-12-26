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

// The payment observation and the second ticket are synthetic. Commands and
// handoff are native; neither the clock nor the position is reset after use.
func TestResidentBagTicketNativeUse2703(t *testing.T) {
	const ticketID, materialID = 13062, 2703000
	const to, from, ticketSlot = data.EquipSlots, data.ItemSlots - 1, data.EquipSlots + 1
	const x, y = 65, 58 // 13062's real landing, also the original checkpoint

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
	if def == nil || !def.CanPile || def.UseFunc == "" && def.UseAction == nil {
		t.Fatalf("missing stackable native ticket definition %d", ticketID)
	}
	g.Items[materialID] = &data.ItemDef{ID: materialID, Name: "fixture-2703-plain-stack", Type: data.ItemOther, CanPile: true}

	for _, tc := range []struct {
		name             string
		stack, use, move bool
	}{
		{name: "same_landing_native_use_once", stack: true, use: true},
		{name: "two_tickets_without_use", stack: true},
		{name: "original_single_ticket_native_move", move: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setupWithGame(t, &g)
			var (
				e        *entity
				r        *aiResident
				run      *residentScriptRun
				gate     *residentBagRecovery
				a        *Item
				proof    residentBagProof
				id, gold int
				ready    bool
			)
			w.Do(func() {
				var clock *time.Time
				e, clock, _ = decisionResident(t, w, "")
				r = e.aiActor.resident
				// Initial placement only, before binding the checkpoint.
				w.placeOnFloor(e, fishingVillage, x, y, e.dir)
				deadline := clock.Add(2 * time.Minute)
				r.intent = residentIntent{Goal: "fixture-parent-goal", Until: deadline}
				root := checkpointScript(w)
				child := &activities.Script{ID: "fixture-2703-native-ticket-frame", Title: "原空位检查", Code: [][]string{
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
					t.Error("fixture did not enter the nested original waititem")
					return
				}
				run.expires = deadline
				proof = residentBagProof{known: true, paid: true, until: deadline, revision: 1, ticket: a}
				gate = w.armResidentBagRecovery(e, &proof, from, to)
				if gate == nil || len(gate.parent.Resident.Frames) != 2 || w.freeBagSlots(e) != 0 || w.inventoryPileLimit(e) < 3 || a.count() != 1 {
					t.Error("fixture requires a bound two-frame wait, full bag and original single ticket")
					return
				}
				for want := 1; want <= residentScriptRetries; want++ {
					for i := 0; i < 10 && r.script == run && run.retries < want; i++ {
						w.stepResidentScript(e)
						*clock = clock.Add(time.Second)
					}
					if run.retries != want || run.pc != 1 || run.retryReason != residentBagWaitTimeout || r.script != run ||
						gate.parked != (want == residentScriptRetries) || gate.used {
						t.Errorf("fixture failed before handoff: timeout=%d retries=%d pc=%d", want, run.retries, run.pc)
						return
					}
				}
				id, gold, ready = e.id, e.char.Gold, true
			})
			if !ready {
				t.Fatal("fixture did not reach the parked original step")
			}

			// Commands run outside World.Do; each command serializes itself.
			w.ItemMove(id, from, to)
			ready = false
			w.Do(func() {
				if e.inv[from] != nil || e.inv[to] == nil || e.inv[to].ID != materialID || e.inv[to].count() != 3 ||
					w.freeBagSlots(e) != 1 || e.inv[ticketSlot] != a || a.count() != 1 {
					t.Error("native material merge did not free exactly one slot without changing A")
					return
				}
				if tc.stack {
					b := w.newItem(def) // fixture seed, not a purchase or issuance record
					if b == a || *b != *a || w.addItem(e.inv, b) != from {
						t.Error("fixture did not seed a distinct, same-value single B in the free slot")
						return
					}
				}
				ready = true
			})
			if !ready {
				return
			}
			wantSlot, wantCount, wantAction := ticketSlot, 2, actSit+1
			if tc.stack {
				w.ItemMove(id, from, ticketSlot)
				w.Action(id, x, y, actSit)
				ready = false
				w.Do(func() {
					ready = e.inv[from] == nil && e.inv[ticketSlot] == a && a.count() == 2 && e.act == actSit+1 &&
						e.floor == fishingVillage && e.x == x && e.y == y
					if !ready {
						t.Error("pre-use control did not produce the original two-ticket stack at the same landing")
					}
				})
				if !ready {
					return
				}
				if tc.use {
					w.ItemUse(id, ticketSlot, 0)
					wantCount, wantAction = 1, 0
				}
			} else {
				w.ItemMove(id, ticketSlot, from)
				wantSlot, wantCount, wantAction = from, 1, 0
			}

			w.Do(func() {
				var total int
				var values [data.ItemSlots]Item
				for i, it := range e.inv {
					if it != nil {
						values[i] = *it
						if it.ID == ticketID {
							total += it.count()
						}
					}
				}
				if e.inv[wantSlot] != a || a.count() != wantCount || total != wantCount || w.freeBagSlots(e) != 1 ||
					e.floor != fishingVillage || e.x != x || e.y != y || e.act != wantAction || e.char.Gold != gold ||
					e.char.Items != e.inv.String() || !gate.parked || gate.used || r.script != run || run.pc != 1 {
					t.Errorf("command effect: slot wants %d; tickets=%d/%d action=%d/%d floor=%d pos=(%d,%d) pc=%d", wantSlot,
						total, wantCount, e.act, wantAction, e.floor, e.x, e.y, run.pc)
					return
				}

				t.Logf("native command: pos=%d/(%d,%d) tickets=%d slot=%d act=%d pc=%d", e.floor, e.x, e.y, total, wantSlot, e.act, run.pc)
				bag, savedBag, payment := *e.inv, e.char.Items, proof
				stack, child, deadline := slices.Clone(run.stack), run.script, run.expires
				starts := len(historyKinds(e, "脚本开始"))
				conserved := func() bool {
					if *e.inv != bag || e.char.Items != savedBag || e.char.Gold != gold || proof != payment ||
						gate.merged || run.script != child || !run.expires.Equal(deadline) || !slices.Equal(run.stack, stack) ||
						r.scriptCheckpoint != nil || len(historyKinds(e, "脚本开始")) != starts ||
						e.floor != fishingVillage || e.x != x || e.y != y || e.act != wantAction {
						return false
					}
					for i, it := range e.inv {
						if it != nil && *it != values[i] {
							return false
						}
					}
					return true
				}
				ok := w.stepResidentScript(e)
				t.Logf("first handoff: ok=%v pc=%d result=%q", ok, run.pc, gate.result)
				// Non-fatal so the consumed-ticket red still checks replay below.
				switch {
				case tc.use:
					if ok || run.pc != 1 || gate.result == "crossed_original_step" {
						t.Errorf("first handoff after native consumption must not cross PC 1: ok=%v pc=%d result=%q", ok, run.pc, gate.result)
					}
				case tc.stack:
					if ok || run.pc != 1 || gate.result != "unresolved_payment" {
						t.Errorf("first handoff with two unused tickets must refuse payment evidence: ok=%v pc=%d result=%q", ok, run.pc, gate.result)
					}
				default:
					if !ok || r.script != run || run.pc != 2 || run.waitPC != -1 || gate.result != "crossed_original_step" || !gate.used || gate.parked {
						t.Errorf("native move of A must cross only the original waititem: ok=%v pc=%d waitPC=%d result=%q", ok, run.pc, run.waitPC, gate.result)
					}
				}
				if !conserved() {
					t.Error("first handoff changed assets, payment observation, action or parent state")
				}
				owner, frame, waitPC, waitUntil, retries := r.script, run.residentScriptFrame, run.waitPC, run.waitUntil, run.retries
				result, used, parked := gate.result, gate.used, gate.parked
				stops := len(historyKinds(e, "脚本暂停"))
				for i := 1; i <= 5; i++ {
					if w.stepResidentBagRecovery(e, run) || !conserved() || r.script != owner || run.residentScriptFrame != frame ||
						run.waitPC != waitPC || !run.waitUntil.Equal(waitUntil) || run.retries != retries || gate.result != result || gate.used != used || gate.parked != parked ||
						len(historyKinds(e, "脚本暂停")) != stops {
						t.Errorf("handoff replay %d changed progress, history or assets", i)
					}
				}
				t.Log("handoff replay assertions reached (5 attempts)")
			})
			if w.Panics() != 0 {
				t.Fatal("World recovered a panic during the native ticket fixture")
			}
		})
	}
}
