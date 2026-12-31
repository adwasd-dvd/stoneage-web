package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// QA #2540 (RAK-25): eating, dropping and stock are judged separately.
// Synthetic items and characters only. Field* and Resident* state the
// approved behaviour, so the named baseline rows must fail on c8ad105d.
var qaCooked = []struct{ id, hp int }{
	{12888, 20}, {12889, 35}, {12890, 65}, {12891, 80}, {12892, 130},
	{12893, 180}, {12894, 230}, {12895, 280}, {12896, 330}, {12897, 400},
}

// Meat cooked with water, ginger or salt. The player may pick these by hand for
// 1375 like any other meat (PM 8253659512); nothing automatic is widened.
var qaMixed = []struct{ id, hp int }{
	{12531, 390}, {12532, 250}, {12533, 150}, {12575, 300}, {12741, 100},
}

// qaWire is the one bag sample for this test and for both web entries
// (food.mjs reads it from this file). Masks follow DEV-01 8253636134: 256 may
// be dropped, 512 ordinary automatic healing, 1024 meat a player may name for
// 1375. "open" lists bits whose meaning is not agreed; they are never judged.
// Guard and instance are per item, so only their relations are checked.
const qaWire = `[
{"id":12888,"merged":true,"type":20,"image":24005,"target":1,"battleRecovery":"hp","battleRecoveryAmount":20,"field":"hp","mask":1536},
{"id":12889,"merged":true,"type":20,"image":24008,"target":1,"battleRecovery":"hp","battleRecoveryAmount":35,"field":"hp","mask":1536},
{"id":12891,"merged":true,"type":20,"image":24490,"target":1,"battleRecovery":"hp","battleRecoveryAmount":80,"field":"hp","mask":1536},
{"id":12896,"merged":true,"type":20,"image":24044,"target":1,"battleRecovery":"hp","battleRecoveryAmount":330,"field":"hp","mask":1536},
{"id":12531,"merged":true,"type":20,"image":24514,"target":1,"battleRecovery":"hp","battleRecoveryAmount":390,"field":"hp","mask":1024},
{"id":12532,"merged":true,"type":20,"image":24513,"target":1,"battleRecovery":"hp","battleRecoveryAmount":250,"field":"hp","mask":1024},
{"id":12533,"merged":true,"type":20,"image":24511,"target":1,"battleRecovery":"hp","battleRecoveryAmount":150,"field":"hp","mask":1024},
{"id":12575,"merged":true,"type":20,"image":24452,"target":1,"battleRecovery":"hp","battleRecoveryAmount":300,"field":"hp","mask":1024},
{"id":12741,"merged":true,"type":20,"image":24496,"target":1,"battleRecovery":"hp","battleRecoveryAmount":100,"field":"hp","mask":1024},
{"id":12889,"merged":true,"quest":true,"type":20,"image":24008,"target":1,"battleRecovery":"hp","battleRecoveryAmount":35,"field":"hp","mask":0},
{"id":1234,"type":20,"image":24008,"target":1,"battleRecovery":"hp","battleRecoveryAmount":20,"field":"hp","mask":1792},
{"id":1501,"type":16,"image":23014,"target":1,"battleRecovery":"hp","battleRecoveryAmount":200,"field":"hp","mask":512},
{"id":1245,"type":20,"image":24037,"target":1,"battleRecovery":"mp","battleRecoveryAmount":65,"field":"mp","mask":256,"open":512}
]`

type qaWireRow struct {
	ID       int    `json:"id"`
	Merged   bool   `json:"merged"`
	Quest    bool   `json:"quest"`
	Type     int    `json:"type"`
	Image    int    `json:"image"`
	Target   int    `json:"target"`
	Recovery string `json:"battleRecovery"`
	Amount   int    `json:"battleRecoveryAmount"`
	Field    string `json:"field"`
	Mask     int    `json:"mask"`
	Open     int    `json:"open"`
}

func qaMeat(w *World, id int, merged bool) *Item {
	it := w.newItem(w.game.Items[id])
	it.Merged = merged
	return it
}

// qaStack is what one bag slot holds. The pointer tells two equal items apart.
type qaStack struct {
	it    *Item
	id, n int
}

func qaBagState(e *entity) (s [data.ItemSlots]qaStack) {
	for i, it := range e.inv {
		if it != nil {
			s[i] = qaStack{it, it.ID, it.count()}
		}
	}
	return
}

// qaSpent lists every slot that differs. A swap or a gain is never a dose.
func qaSpent(a, b [data.ItemSlots]qaStack) (slots []int, clean bool) {
	clean = true
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		slots = append(slots, i)
		if b[i].n != a[i].n-1 || b[i].n > 0 && (b[i].it != a[i].it || b[i].id != a[i].id) {
			clean = false
		}
	}
	return
}

// qaDose replays one round for one target. Restored HP is read from the item
// event itself, because blows of the same round hide it in the final HP.
// low is the least HP a dose must restore when nothing caps it.
func qaDose(events []proto.BattleEvent, actor, target, hp, maxHP, low, high int) (doses int, why string) {
	for _, x := range events {
		if x.Kind == string(battle.UseItem) && x.Actor == actor {
			doses++
			got := x.Damage + x.PetDamage
			if x.Target != target || x.Result != string(battle.MagicHeal) {
				return doses, fmt.Sprintf("item event hit %d with result %q, want %d", x.Target, x.Result, target)
			}
			if got < max(1, min(low, maxHP-hp)) || got > high || x.HP != hp+x.Damage {
				return doses, fmt.Sprintf("dose gave %d (HP %d -> %d of %d), want %d..%d", got, hp, x.HP, maxHP, low, high)
			}
		}
		if x.Target == target {
			hp = x.HP
		}
	}
	return doses, ""
}

// qaRound settles nothing itself: it judges one finished round against the
// state taken just before it. slot < 0 means no dose was ordered.
func qaRound(cl *fakeClient, before, after [data.ItemSlots]qaStack, actor, target, slot, hp, maxHP, low, high int) string {
	var turn *proto.BattleTurn
	for _, m := range cl.take() {
		if x, ok := m.(*proto.BattleTurn); ok {
			if turn != nil {
				return "two rounds in one step"
			}
			turn = x
		}
	}
	if turn == nil {
		return "no round was sent"
	}
	doses, why := qaDose(turn.Events, actor, target, hp, maxHP, low, high)
	if why != "" {
		return why
	}
	spent, clean := qaSpent(before, after)
	want := 0
	if slot >= 0 {
		want = 1
	}
	if doses != want || len(spent) != want || !clean || want == 1 && spent[0] != slot {
		return fmt.Sprintf("ordered slot %d, item events %d, changed slots %v", slot, doses, spent)
	}
	return ""
}

// qaBag asks for one fresh frame, so a stale one can never pass.
func qaBag(t *testing.T, w *World, cl *fakeClient, id, want int) []proto.InvItem {
	t.Helper()
	cl.take()
	w.Do(func() { w.sendInventory(w.players[id]) })
	inv, ok := find[*proto.Inventory](cl.take())
	if !ok {
		t.Fatal("no inventory frame")
	}
	if len(inv.Items) != want {
		t.Fatalf("inventory rows %d, want %d", len(inv.Items), want)
	}
	return inv.Items
}

func qaRow(t *testing.T, items []proto.InvItem, slot int) proto.InvItem {
	t.Helper()
	for _, i := range items {
		if i.Slot == slot {
			return i
		}
	}
	t.Fatal("no row for slot", slot)
	return proto.InvItem{}
}

func qaHealed(before, after, amount int) bool {
	return after > before && after-before >= amount*9/10-1 && after-before <= amount*11/10+2
}

func TestQAFoodField1375(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "qa-food", 50, 80)
	id := int(c.ID)
	type row struct {
		id, hp int
		merged bool
	}
	var rows []row
	for _, m := range qaCooked {
		rows = append(rows, row{m.id, m.hp, true})
	}
	rows = append(rows, row{1234, 20, false}, row{2344, 20, false}, row{21595, 400, false}, row{12889, 35, false})
	for _, m := range qaMixed {
		rows = append(rows, row{m.id, m.hp, true})
	}
	for _, m := range rows {
		for _, slot := range []int{9, 24, 53} {
			t.Run(fmt.Sprintf("%d/merged=%t/slot%d", m.id, m.merged, slot), func(t *testing.T) {
				w.Do(func() {
					e := w.players[id]
					e.char.Vital, e.char.HP = 400, 1
					e.inv = &inventory{}
					e.inv[slot], e.inv[30] = qaMeat(w, m.id, m.merged), w.newItem(w.game.Items[1501])
				})
				x := qaRow(t, qaBag(t, w, cl, id, 2), slot)
				if raw, err := json.Marshal(x); err == nil {
					t.Logf("QAFRAME %s", raw)
				}
				if discard := x.Flags&256 != 0; m.merged && discard {
					t.Error("cooked meat became discardable")
				}
				guard := x.Guard + ":meat:" + x.Instance + ":1"
				w.CheckedItemUse(id, slot, 0, guard)
				hp := 0
				w.Do(func() {
					e := w.players[id]
					hp = e.char.HP
					if !qaHealed(1, hp, m.hp) || e.inv[slot] != nil || e.inv[30] == nil || e.inv[30].ID != 1501 {
						t.Errorf("want one dose of %d: HP 1 -> %d, meat left=%t, neighbour=%v", m.hp, hp, e.inv[slot] != nil, e.inv[30] != nil)
					}
				})
				// The same request again must not reach any other stack.
				w.CheckedItemUse(id, slot, 0, guard)
				w.Do(func() {
					if e := w.players[id]; e.char.HP != hp || e.inv[30] == nil {
						t.Error("repeated request consumed another item")
					}
				})
			})
		}
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func TestQAFoodField1375Reject(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "qa-food-no", 50, 80)
	id := int(c.ID)
	const slot = 53
	try := func(name string, item func() *Item, change func(*entity), target int, mangle string) {
		t.Run(name, func(t *testing.T) {
			w.Do(func() {
				e := w.players[id]
				e.char.Vital, e.char.HP = 400, 1
				e.inv = &inventory{}
				e.inv[slot] = item()
			})
			x := qaRow(t, qaBag(t, w, cl, id, 1), slot)
			var hp int
			var bag [data.ItemSlots]qaStack
			var pets []int
			petHP := func(e *entity) (n []int) {
				for _, p := range e.pets.Pets {
					if p != nil {
						n = append(n, p.HP)
					}
				}
				return
			}
			w.Do(func() {
				e := w.players[id]
				if change != nil {
					change(e)
				}
				// Taken after the change: this exact state must survive.
				hp, bag, pets = e.char.HP, qaBagState(e), petHP(e)
			})
			w.CheckedItemUse(id, slot, target, x.Guard+":meat:"+x.Instance+mangle+fmt.Sprintf(":%d", x.Pile))
			w.Do(func() {
				e := w.players[id]
				if e.inv[slot] == nil || e.inv[slot].count() != x.Pile && change == nil || e.char.HP != hp {
					t.Errorf("must stay: item=%v HP %d -> %d", e.inv[slot] != nil, hp, e.char.HP)
				}
				if now := qaBagState(e); now != bag || fmt.Sprint(petHP(e)) != fmt.Sprint(pets) {
					t.Errorf("refused request changed something: slot %+v -> %+v, pets %v -> %v", bag[slot], now[slot], pets, petHP(e))
				}
			})
		})
	}
	cooked := func() *Item { return qaMeat(w, 12896, true) }
	// 1240-1245 restore energy only, 1811 feeds loyalty, the rest are not meat.
	for _, other := range []int{1240, 1241, 1242, 1243, 1244, 1245, 1811, 1230, 1480, 2166, 13030, 20205} {
		try(fmt.Sprint("other/", other), func() *Item { return qaMeat(w, other, false) }, nil, 0, "")
	}
	try("quest reward", func() *Item { it := cooked(); it.QuestReward = true; return it }, nil, 0, "")
	try("wrong instance", cooked, nil, 0, "0")
	try("aimed at a pet", cooked, nil, 1, "")
	try("full HP", cooked, func(e *entity) { e.char.HP, _ = w.maxHPMP(e) }, 0, "")
	try("knocked out", cooked, func(e *entity) { e.char.HP = 0 }, 0, "")
	try("same meat, new instance", cooked, func(e *entity) { e.inv[slot] = cooked() }, 0, "")
	try("pile changed", cooked, func(e *entity) { e.inv[slot].Pile = 2 }, 0, "")
	try("task running", cooked, func(e *entity) { e.assistTask = &playerAssistTask{state: "running"} }, 0, "")
	w.Do(func() { w.players[id].assistTask = nil })
	// Being named by the player lifts no other guard.
	mixed := func() *Item { return qaMeat(w, 12575, true) }
	try("mixed/quest reward", func() *Item { it := mixed(); it.QuestReward = true; return it }, nil, 0, "")
	try("mixed/wrong instance", mixed, nil, 0, "0")
	try("mixed/full HP", mixed, func(e *entity) { e.char.HP, _ = w.maxHPMP(e) }, 0, "")
	try("mixed/pile changed", mixed, func(e *entity) { e.inv[slot].Pile = 2 }, 0, "")
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// Fixing the eating path must not grant any new way to drop cooked meat.
func TestQAFoodNoDiscard(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "qa-food-drop", 50, 80)
	id := int(c.ID)
	drop := func(it func() *Item) (flag, kept bool) {
		w.Do(func() {
			e := w.players[id]
			e.inv = &inventory{}
			e.inv[53] = it()
		})
		x := qaRow(t, qaBag(t, w, cl, id, 1), 53)
		w.CheckedItemDrop(id, 53, x.Guard+":stw:"+x.Instance, x.Pile)
		w.Do(func() { kept = w.players[id].inv[53] != nil })
		return x.Flags&256 != 0, kept
	}
	for _, m := range append(qaCooked[:len(qaCooked):len(qaCooked)], qaMixed...) {
		t.Run(fmt.Sprint(m.id), func(t *testing.T) {
			if flag, kept := drop(func() *Item { return qaMeat(w, m.id, true) }); flag || !kept {
				t.Errorf("cooked meat: discard flag=%t kept=%t", flag, kept)
			}
		})
	}
	// Real serialized rows against the shared sample. "effect" already holds on
	// c8ad105d; "mask" is the new permission and is judged on its own.
	var wire []qaWireRow
	if err := json.Unmarshal([]byte(qaWire), &wire); err != nil || len(wire) != 13 {
		t.Fatalf("sample: %d rows, %v", len(wire), err)
	}
	for _, m := range wire {
		name := fmt.Sprintf("wire/%d/merged=%t/quest=%t/", m.ID, m.Merged, m.Quest)
		w.Do(func() {
			e := w.players[id]
			e.inv = &inventory{}
			for _, s := range []int{9, 53} {
				e.inv[s] = qaMeat(w, m.ID, m.Merged)
				e.inv[s].QuestReward = m.Quest
			}
		})
		first := qaBag(t, w, cl, id, 2)
		again := qaBag(t, w, cl, id, 2)
		t.Run(name+"effect", func(t *testing.T) {
			for _, slot := range []int{9, 53} {
				x, y := qaRow(t, first, slot), qaRow(t, again, slot)
				if x.ID != m.ID || x.Merged != m.Merged || x.Type != m.Type || x.Image != m.Image || x.Target != m.Target ||
					x.Field != 0 || x.Pile != 1 || !x.Usable || x.BattleRecovery != m.Recovery || x.BattleRecoveryAmount != m.Amount ||
					(x.FieldHPKey != "") != (m.Field == "hp") || (x.FieldMPKey != "") != (m.Field == "mp") {
					t.Errorf("sample %+v, server row %+v", m, x)
				}
				if x.Guard == "" || x.Instance == "" || x.Guard != y.Guard || x.Instance != y.Instance {
					t.Errorf("slot %d: tokens are missing or change without a change in the bag", slot)
				}
			}
			if a, b := qaRow(t, first, 9), qaRow(t, first, 53); a.Instance == b.Instance {
				t.Error("two items share one instance")
			}
		})
		t.Run(name+"mask", func(t *testing.T) {
			for _, slot := range []int{9, 53} {
				if x := qaRow(t, first, slot); x.Flags&(256|512|1024)&^m.Open != m.Mask {
					t.Errorf("slot %d: mask %d, want %d (open %d)", slot, x.Flags&(256|512|1024), m.Mask, m.Open)
				}
			}
		})
	}
	// Positive control: without it a broken request would look like protection.
	t.Run("control", func(t *testing.T) {
		if flag, kept := drop(func() *Item { return qaMeat(w, 1234, false) }); !flag || kept {
			t.Errorf("ordinary meat must drop: flag=%t kept=%t", flag, kept)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// The native battle path for a chosen item. Expected to hold on both sides.
func TestQAFoodHumanBattle(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "qa-food-fight", 60, 100)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	ps := givePet(t, w, id, enemy, 30)
	w.Do(func() {
		e := w.players[id]
		e.inv, e.pets.Battle = &inventory{}, ps
		en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	for _, m := range qaCooked {
		for _, target := range []int{0, 5} {
			t.Run(fmt.Sprintf("%d/target%d", m.id, target), func(t *testing.T) {
				w.Do(func() {
					e := w.players[id]
					e.inv = &inventory{}
					e.inv[53], e.inv[30] = qaMeat(w, m.id, true), w.newItem(w.game.Items[1501])
					for _, s := range []int{0, 5} {
						e.fight.b.F[s].HP, e.fight.b.F[s].MaxHP = 1, 1000
					}
				})
				x := qaRow(t, qaBag(t, w, cl, id, 2), 53)
				w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "item", Item: 53, Target: target,
					DoseGuard: fmt.Sprintf("%s:%s:%d", x.Guard, x.Instance, x.Pile)})
				w.BattlePetCommand(id, -1, 0)
				if _, ok := find[*proto.BattleTurn](cl.take()); !ok {
					t.Fatal("no battle turn")
				}
				w.Do(func() {
					e := w.players[id]
					if hp := e.fight.b.F[target].HP; !qaHealed(1, hp, m.hp) || e.inv[53] != nil || e.inv[30] == nil {
						t.Errorf("want one dose of %d: HP 1 -> %d, meat left=%t", m.hp, hp, e.inv[53] != nil)
					}
				})
			})
		}
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// qaResident is the live shared campaign of TestResidentSTWTraining, with a
// foe that never dies, so every turn passes through the real resolver.
func qaResident(t *testing.T, w *World, attack int) (*entity, *battle.Fighter, *battle.Fighter) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return nil, nil, nil
	}
	w.EnableAIResidentExpeditions()
	p := w.aiActors.profiles[aiCompanionProfiles]
	e := w.placeAIActor(p, fishingOutskirts, 118, 663)
	e.inv = &inventory{}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y) // the real area, not a made-up index
	if area == nil {
		t.Error("no encounter area under the resident")
		return nil, nil, nil
	}
	tr := &playerAssistTraining{area: area.Index, destination: residentTrainingDestination{campaign: true, floor: area.Floor}}
	e.assistTask = &playerAssistTask{state: "running", training: tr}
	p.resident.sharedAssist = &residentSharedAssist{entity: e, task: e.assistTask}
	tactics := "gu:1"
	if attack > 1 {
		tactics = "at:1"
	}
	foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 1 << 20, MaxHP: 1 << 20, Atk: attack, Def: 9999, Quick: 1, Tactics: tactics, Level: 10}
	w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
	me, pet := e.fight.b.F[e.fight.slot], e.fight.b.F[e.fight.slot+5]
	if !pet.Alive() || !w.residentSTWTraining(e) {
		t.Error("missing campaign or deployed pet")
		return nil, nil, nil
	}
	me.MaxHP, pet.MaxHP, me.MaxMP, me.MP = 1000, 1000, 100, 50
	me.HP, pet.HP, me.Ride = 1000, 1000, nil
	// Known defence keeps each blow near a tenth of full HP.
	me.Def, me.FixDef, pet.Def, pet.FixDef = 100, 100, 100, 100
	return e, me, pet
}

// plain rows are synthetic: only merging creates 12888-12897 in this data set.
// The ten single-meat dishes must be used by a resident, merged or not (PM
// 8253884615). The five mixed ones stay a hand pick, and a reward stays out.
func TestQAFoodResidentDose(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, me, pet := qaResident(t, w, 1)
		if e == nil {
			return
		}
		type row struct {
			id   int
			mark string
			used bool
		}
		var rows []row
		for _, m := range qaCooked {
			rows = append(rows, row{m.id, "plain", true}, row{m.id, "merged", true}, row{m.id, "quest", false})
		}
		for _, id := range []int{1240, 1245, 1811, 2166, 13030} {
			rows = append(rows, row{id, "plain", false})
		}
		rows = append(rows, row{1501, "plain", true}, row{21595, "plain", true})
		for _, m := range qaMixed {
			rows = append(rows, row{m.id, "merged", false})
		}
		rows = append(rows, row{12889, "merged-quest", false}, row{12896, "merged-quest", false})
		for _, r := range rows {
			for _, target := range []int{me.Slot, pet.Slot} {
				t.Run(fmt.Sprintf("%d/%s/target%d", r.id, r.mark, target), func(t *testing.T) {
					me.HP, pet.HP = 1000, 1000
					e.fight.b.F[target].HP = 100
					it := qaMeat(w, r.id, strings.HasPrefix(r.mark, "merged"))
					it.QuestReward = strings.HasSuffix(r.mark, "quest")
					e.inv = &inventory{}
					e.inv[53] = it
					cmd := w.residentTurnRecovery(e, me, true)
					used := cmd != nil && cmd.Kind == battle.UseItem
					if used != r.used || used && (cmd.ItemSlot != 53 || cmd.Target != target) {
						t.Errorf("selected=%t, want %t (%+v)", used, r.used, cmd)
					}
				})
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// Stock counted for leaving town must be stock the fight can use. The field
// column is printed only: eating between fights is a separate capability.
func TestQAFoodResidentStock(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, me, _ := qaResident(t, w, 1)
		if e == nil {
			return
		}
		type load struct {
			id    int
			mark  string
			count int
		}
		for _, c := range []struct {
			name string
			bag  []load
			want int
		}{
			{"two merged 12889", []load{{12889, "merged", 2}}, 2},
			{"merged 12888+12896", []load{{12888, "merged", 1}, {12896, "merged", 1}}, 2},
			{"plain 12888+12896", []load{{12888, "plain", 1}, {12896, "plain", 1}}, 2},
			{"two quest 1501", []load{{1501, "quest", 2}}, 0},
			{"two 1501", []load{{1501, "plain", 2}}, 2},
			{"one of each", []load{{12896, "merged", 1}, {1501, "plain", 1}}, 2},
			{"two mixed 12575", []load{{12575, "merged", 2}}, 0},
			{"two quest merged 12889", []load{{12889, "merged-quest", 2}}, 0},
			{"mixed 12575 and one 1501", []load{{12575, "merged", 1}, {1501, "plain", 1}}, 1},
			{"energy meat only", []load{{1240, "plain", 2}}, 0},
			{"loyalty meat only", []load{{1811, "plain", 2}}, 0},
			{"empty", nil, 0},
		} {
			t.Run(c.name, func(t *testing.T) {
				e.inv = &inventory{}
				slot := data.EquipSlots
				for _, l := range c.bag {
					for range l.count {
						it := qaMeat(w, l.id, strings.HasPrefix(l.mark, "merged"))
						it.QuestReward = strings.HasSuffix(l.mark, "quest")
						e.inv[slot] = it
						slot++
					}
				}
				usable, field := 0, 0
				var doses []int
				me.HP, e.char.HP = 100, 1
				full := *e.inv
				for s := data.EquipSlots; s < slot; s++ {
					e.inv = &inventory{}
					e.inv[s] = full[s]
					if cmd := w.residentTurnRecovery(e, me, true); cmd != nil && cmd.Kind == battle.UseItem {
						usable += full[s].count()
						doses = append(doses, s)
					}
					if w.residentRecoverySlot(e, true, false) == s {
						field++
					}
				}
				e.inv = &full
				state := w.residentDecisionState(e)
				t.Logf("QASTOCK counted=%d battle=%d field=%d spirit=%t", state.Recovery, usable, field, state.HealingSpirit)
				if usable != c.want {
					t.Errorf("battle can use %d, want %d", usable, c.want)
				}
				// Only the stock gate may differ: every other gate is held open.
				state.Gold, state.Reserve, state.Debt, state.HP, state.PetHP = 1, 0, 0, 100, 100
				state.PetLoyalty, state.HealingSpirit = 100, false
				if ready := state.canResumeTraining(); ready != (usable >= 2) {
					t.Errorf("may leave=%t with %d battle doses (counted %d)", ready, usable, state.Recovery)
				}
				if state.Recovery != usable {
					t.Errorf("departure counts %d, battle can use %d", state.Recovery, usable)
				}
				// Two usable doses hide a ghost third one. Ask the same gate
				// again around the line: one dose fewer, then one plain more.
				gate := func(what string, bag inventory, n int) {
					e.inv = &bag
					s := w.residentDecisionState(e)
					s.Gold, s.Reserve, s.Debt, s.HP, s.PetHP = 1, 0, 0, 100, 100
					s.PetLoyalty, s.HealingSpirit = 100, false
					if ready := s.canResumeTraining(); ready != (n >= 2) {
						t.Errorf("%s: may leave=%t with %d battle doses (counted %d)", what, ready, n, s.Recovery)
					}
				}
				for _, s := range doses {
					less, n := full, full[s].count()
					less[s] = nil
					gate(fmt.Sprint("without slot ", s), less, usable-n)
				}
				more := full
				more[data.ItemSlots-1] = w.newItem(w.game.Items[1501])
				gate("one 1501 more", more, usable+1)
				e.inv = &full
			})
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// Real blows, real choice, real deduction, one task from start to finish:
// hurt -> dose -> bag dry -> no longer ready -> restock -> same task goes on.
// The restock is injected. It does not prove that a resident walks to a shop.
func TestQAFoodResidentLoop(t *testing.T) {
	for _, c := range []struct {
		name   string
		id     int
		merged bool
		refuse string // why the resident must leave this food alone
	}{{"1501 control", 1501, false, ""}, {"plain 12896", 12896, false, ""}, {"plain 12888", 12888, false, ""}, {"merged 12889", 12889, true, ""},
		{"refused mixed 12575", 12575, true, "mixed"}, {"refused quest 12889", 12889, true, "quest"}} {
		t.Run(c.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, me, pet := qaResident(t, w, 250)
				if e == nil {
					return
				}
				task := e.assistTask
				cl := &fakeClient{}
				e.client = cl
				_, amount := battle.ItemRecovery(w.game.Items[c.id].Argument)
				const doses = 3
				for i := range doses {
					slot := data.EquipSlots + i*22
					if c.refuse != "" {
						slot = data.EquipSlots + 2 + i*20 // the restock slots stay free
					}
					e.inv[slot] = qaMeat(w, c.id, c.merged)
					e.inv[slot].QuestReward = c.refuse == "quest"
				}
				left := func() (n int) {
					for s := data.EquipSlots; s < data.ItemSlots; s++ {
						if it := e.inv[s]; it != nil && it.ID == c.id {
							n += it.count()
						}
					}
					return
				}
				hurt, used, due := false, 0, 0
				for turn := 1; turn <= 60 && left() > 0 && e.fight != nil && (c.refuse == "" || due < 2); turn++ {
					hurt = hurt || me.HP < me.MaxHP || pet.HP < pet.MaxHP
					if me.HP <= 0 || pet.HP <= 0 {
						t.Errorf("turn %d: fell before the bag was empty (%d/%d), left=%d", turn, me.HP, pet.HP, left())
						return // never t.Fatal here: this is the world goroutine
					}
					before, hp, bag := left(), [2]int{me.HP, pet.HP}, qaBagState(e)
					cmd := w.residentTurnRecovery(e, me, true)
					dose := cmd != nil && cmd.Kind == battle.UseItem
					// STW #130 lines: owner under 60, pet under 70.
					want := me.HP*100 < me.MaxHP*60 || pet.HP*100 < pet.MaxHP*70
					if want {
						due++
					}
					if dose != (want && c.refuse == "") {
						t.Errorf("turn %d: dose=%t at %d/%d and %d/%d, refuse=%q, left=%d", turn, dose, me.HP, me.MaxHP, pet.HP, pet.MaxHP, c.refuse, left())
						return
					}
					if !dose {
						cmd = &battle.Command{Kind: battle.Guard}
					}
					e.fight.cmd, e.fight.petCmd = cmd, &battle.Command{Kind: battle.Guard}
					e.fight.b.Surprised = -1
					slot, target, start, top := -1, me.Slot, me.HP, me.MaxHP
					if dose {
						slot, target = cmd.ItemSlot, cmd.Target
					}
					if target == pet.Slot {
						start, top = pet.HP, pet.MaxHP
					}
					cl.take()
					w.resolveTurn(e.fight.room)
					now := left()
					if why := qaRound(cl, bag, qaBagState(e), me.Slot, target, slot, start, top, amount*9/10-1, amount*11/10+1); why != "" {
						t.Errorf("turn %d: %s", turn, why)
						return
					}
					t.Logf("QALOOP turn=%d me=%d->%d pet=%d->%d dose=%t left=%d->%d", turn, hp[0], me.HP, hp[1], pet.HP, dose, before, now)
					if delta := before - now; delta < 0 || delta > 1 || delta == 1 && !dose {
						t.Errorf("turn %d: dose=%t but stock %d -> %d", turn, dose, before, now)
						return
					}
					used += before - now
				}
				if !hurt {
					t.Error("never hurt: proves nothing about medicine")
					return
				}
				wantUsed := doses
				if c.refuse != "" {
					wantUsed = 0
				}
				if used != wantUsed || left() != doses-wantUsed || due == 0 {
					t.Errorf("used %d, want %d, left %d, due %d", used, wantUsed, left(), due)
				}
				if e.assistTask != task || task.state != "running" {
					t.Error("the training task was replaced or stopped")
				}
				dry := w.residentDecisionState(e)
				if dry.Recovery != 0 {
					t.Errorf("nothing usable is left but %d doses were counted", dry.Recovery)
				}
				dry.Gold, dry.Reserve, dry.Debt, dry.HP, dry.PetHP = 1, 0, 0, 100, 100
				dry.PetLoyalty, dry.HealingSpirit = 100, false
				if dry.canResumeTraining() {
					t.Error("may leave without a usable dose")
				}
				e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = w.newItem(w.game.Items[1501]), w.newItem(w.game.Items[1501])
				me.HP = 100
				if cmd := w.residentTurnRecovery(e, me, true); cmd == nil || cmd.Kind != battle.UseItem || cmd.ItemSlot != data.EquipSlots ||
					w.residentDecisionState(e).Recovery != 2 || e.assistTask != task {
					t.Error("restock did not resume medicine on the same task")
					return
				}
				// Choosing proves nothing: settle the dose, then win on the same task.
				if e.fight == nil {
					t.Error("fight ended before the restock could be used")
					return
				}
				foe := e.fight.b.F[battle.EnemySlot(0)]
				for _, act := range []string{"dose", "win"} {
					wins := task.training.wins
					if act == "win" {
						// Only the enemy is weakened. Orders come from the resident.
						foe.HP, foe.Atk, foe.FixAtk, foe.Def, foe.FixDef = 1, 1, 1, 0, 0
					}
					for range 20 {
						bag, start := qaBagState(e), me.HP
						if act == "dose" {
							e.fight.cmd = w.residentTurnRecovery(e, me, true)
							e.fight.petCmd = &battle.Command{Kind: battle.Guard}
							cl.take()
							w.resolveTurn(e.fight.room)
							if why := qaRound(cl, bag, qaBagState(e), me.Slot, me.Slot, data.EquipSlots, start, me.MaxHP, 179, 221); why != "" {
								t.Errorf("restocked dose: %s", why)
								return
							}
							break
						}
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
						if e.fight == nil {
							break
						}
					}
					if act == "win" && (e.fight != nil || task.training.wins != wins+1) {
						t.Errorf("no progress after restock: fighting=%t wins %d -> %d", e.fight != nil, wins, task.training.wins)
					}
				}
				if e.assistTask != task || task.state != "running" {
					t.Error("the training task did not survive the restock")
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

// One resident, one virtual clock, one campaign from the village: travel,
// blows, doses, clinic, return and the next win are all decided by the live
// server ticks. Only the enemy's numbers are set here, so that it wounds
// without killing. A condition that never comes up is reported as the first
// gap and fails. It is never skipped and never counted as a pass.
func TestQAFoodResidentClock(t *testing.T) {
	for _, c := range []struct {
		name   string
		id     int
		merged bool
	}{{"1501 control", 1501, false}, {"two merged 12889", 12889, true}} {
		t.Run(c.name, func(t *testing.T) {
			w, _, _ := trainingCampaignTestWorld(t)
			w.Do(func() {
				const doses = 2
				start, clock := time.Unix(1800000000, 0).UTC(), w.now
				now := start
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				w.rnd = rand.New(rand.NewPCG(2540, 25))
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.char.Level, p.char.Hometown, p.char.Elder = 20, 1, -1
				p.char.Vital, p.char.Str, p.char.Tgh, p.char.Dex = 60, 30, 30, 20
				p.char.HP, p.char.Gold, p.char.Charm = -1, 20000, 100
				e := w.placeAIActor(p, fishingVillage, 61, 56)
				if e == nil {
					t.Error("could not place the resident")
					return
				}
				cl := &fakeClient{}
				e.client, e.inv = cl, &inventory{}
				for i := range doses {
					e.inv[data.EquipSlots+20+i] = qaMeat(w, c.id, c.merged)
				}
				counted := w.residentDecisionState(e).Recovery
				if counted != doses {
					t.Errorf("departure counted %d doses, want %d", counted, doses)
					return
				}
				if !w.startResidentSharedAssist(e, trainingCampaignID, "练级") {
					_, why := w.trainingCampaignPlan(e, residentTrainingDestination{campaign: true})
					t.Error("first gap: campaign did not start: ", why)
					return
				}
				task := e.assistTask
				tr := task.training
				gap := func(stage string) {
					t.Errorf("first gap at %s, virtual %s: task same=%t %s %q, floor %d (%d,%d), HP %d, wins %d, visits %d, clinic=%t",
						stage, now.Sub(start), e.assistTask == task, task.state, task.detail, e.floor, e.x, e.y, e.char.HP, tr.wins, tr.visits, tr.clinic)
				}
				tick := func() {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.tickAIActors()
					w.tickPlayerAssistTasks()
				}
				until := func(stage string, limit time.Duration, done func() bool) bool {
					for end := now.Add(limit); now.Before(end); {
						if done() {
							return true
						}
						if e.assistTask != task || task.state != "running" {
							break
						}
						tick()
					}
					if done() {
						return true
					}
					gap(stage)
					return false
				}
				left := func() (n int) {
					for _, it := range e.inv {
						if it != nil && it.ID == c.id {
							n += it.count()
						}
					}
					return
				}
				fighting := func() bool { return e.fight != nil }
				idle := func() bool { return e.fight == nil }

				// Fights on the road are the resident's own business (it flees).
				if !until("first encounter in the training area", 30*time.Minute, func() bool {
					return e.fight != nil && tr.area != 0 && e.fight.room.practiceArea != nil && e.fight.room.practiceArea.Index == tr.area
				}) {
					return
				}
				if left() != doses {
					gap("supplies kept until the fight")
					return
				}
				area, floor := tr.area, tr.destination.floor
				b := e.fight.b
				me, pet := b.F[e.fight.slot], b.F[e.fight.slot+5]
				var foe *battle.Fighter
				for i, f := range b.F {
					if f == nil || !f.Enemy() {
						continue
					}
					if foe == nil {
						foe = f
					} else {
						b.F[i] = nil
					}
				}
				if foe == nil || !pet.Alive() {
					gap("a foe and a deployed pet")
					return
				}
				b.Surprised = -1
				foe.HP, foe.MaxHP, foe.Tactics = 1<<20, 1<<20, "at:1"
				foe.Def, foe.FixDef, foe.Quick, foe.FixQuick = 9999, 9999, 1, 1
				for foe.Atk = 1; foe.Atk < 1<<16; foe.Atk += 1 + foe.Atk/20 {
					if b.EstimateNormalHit(foe, me)*8 >= me.MaxHP || b.EstimateNormalHit(foe, pet)*8 >= pet.MaxHP {
						break
					}
				}
				foe.FixAtk = foe.Atk

				low := func() bool { return me.HP*100 < me.MaxHP*80 || pet.HP*100 < pet.MaxHP*80 }
				_, amount := battle.ItemRecovery(w.game.Items[c.id].Argument)
				used, hurt := 0, false
				for round := 1; round <= 200 && !(used == doses && hurt && low()); round++ {
					bag, hp, petHP := qaBagState(e), me.HP, pet.HP
					cl.take()
					if !until("next round", time.Minute, func() bool {
						return e.fight == nil || b.Turn >= round
					}) {
						return
					}
					after := qaBagState(e)
					slot, target, from, top := -1, me.Slot, hp, me.MaxHP
					if spent, _ := qaSpent(bag, after); len(spent) > 0 {
						slot = spent[0]
					}
					frames := cl.take()
					for _, m := range frames {
						if x, ok := m.(*proto.BattleTurn); ok {
							for _, ev := range x.Events {
								if ev.Kind == string(battle.UseItem) && ev.Actor == me.Slot && ev.Target == pet.Slot {
									target, from, top = pet.Slot, petHP, pet.MaxHP
								}
							}
						}
						cl.Send(m)
					}
					// A mount takes part of the dose, so only its upper end is fixed here.
					why := qaRound(cl, bag, after, me.Slot, target, slot, from, top, 1, amount*11/10+1)
					t.Logf("QACLOCK t=%s round=%d me=%d->%d/%d pet=%d->%d/%d slot=%d left=%d", now.Sub(start), round, hp, me.HP, me.MaxHP, petHP, pet.HP, pet.MaxHP, slot, left())
					if why != "" {
						t.Errorf("round %d: %s", round, why)
						return
					}
					if slot >= 0 {
						used++
					}
					hurt = hurt || me.HP < me.MaxHP || pet.HP < pet.MaxHP
					if e.fight == nil {
						break
					}
				}
				t.Logf("QACLOCK counted=%d used=%d left=%d hurt=%t", counted, used, left(), hurt)
				if !hurt {
					gap("a wound")
					return
				}
				// Both rows are allowed food: no dose, or one, is a failure here.
				// Refused food has its own rows in Dose, Stock and Loop.
				if used != doses || left() != 0 {
					t.Errorf("departure counted %d doses, the fight used %d of %d, left %d", counted, used, doses, left())
					gap("doses")
					return
				}
				if e.fight != nil {
					foe.HP, foe.Atk, foe.FixAtk, foe.Def, foe.FixDef = 1, 1, 1, 0, 0
					if !until("end of the first fight", 5*time.Minute, idle) {
						return
					}
				}

				visits, gold := tr.visits, e.char.Gold
				if !until("clinic", 30*time.Minute, func() bool { return tr.visits > visits }) {
					return
				}
				if w.belowEncounterHP(e, 85) {
					gap("healed by the clinic")
					return
				}
				t.Logf("QACLOCK t=%s clinic visits=%d gold=%d->%d", now.Sub(start), tr.visits, gold, e.char.Gold)
				// Counted only now: a win on the way to the clinic is not a return.
				wins := tr.wins
				for try := 0; try < 5 && tr.wins <= wins; try++ {
					if !until("encounter after the clinic", 30*time.Minute, fighting) {
						return
					}
					for _, f := range e.fight.b.F {
						if f != nil && f.Enemy() {
							f.HP, f.Atk, f.FixAtk, f.Def, f.FixDef = 1, 1, 1, 0, 0
						}
					}
					if !until("end of the next fight", 5*time.Minute, idle) {
						return
					}
				}
				if tr.wins <= wins || e.assistTask != task || task.training != tr || task.state != "running" ||
					tr.area != area || tr.destination.floor != floor {
					t.Errorf("wins %d -> %d, area %d -> %d, floor %d -> %d", wins, tr.wins, area, tr.area, floor, tr.destination.floor)
					gap("a win on the same task and target after the clinic")
					return
				}
				t.Logf("QACLOCK done t=%s wins=%d->%d used=%d", now.Sub(start), wins, tr.wins, used)
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
