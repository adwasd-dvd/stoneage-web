package world

import (
	"fmt"
	"maps"
	"reflect"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// QA #2800. This file names no symbol added by the department change, so the
// same bytes can be run on the base and on the candidate.
func qaDepartmentCounter(x, y int) *entity {
	return &entity{id: 9000997, floor: fishingVillage, x: x, y: y, name: fishingDepartmentStore, kind: "npc",
		npc: &data.NPC{Floor: fishingVillage, Name: fishingDepartmentStore, Function: "ItemShop",
			Source: "scipt_plus/test2nd/test2nd.create", Arg: "EVENT|sell_rate:0.8|LimitItemNo:19629-19632|ItemList:0"}}
}

// Every counter on the village floor that the department change would accept,
// including one brought in by external data.
func qaDepartmentCounters(w *World) []*entity {
	var found []*entity
	for _, n := range w.floors[fishingVillage] {
		if n.npc != nil && n.floor == fishingVillage && n.npc.Function == "ItemShop" && n.npc.Name == fishingDepartmentStore &&
			n.npc.Source == "scipt_plus/test2nd/test2nd.create" && !n.hidden() {
			found = append(found, n)
		}
	}
	return found
}

// A bag slot before the run: the instance and its own copy of every value. A
// copied pointer alone would follow an edit made in place.
type qaKeptItem struct {
	item  *Item
	value Item
}

func qaKeepBag(inv *inventory) []qaKeptItem {
	kept := make([]qaKeptItem, len(inv))
	for slot, it := range inv {
		if it == nil {
			continue
		}
		value := *it
		if it.Resist != nil {
			resist := *it.Resist
			value.Resist = &resist
		}
		if it.InlaidDamage != nil {
			inlaid := *it.InlaidDamage
			value.InlaidDamage = &inlaid
		}
		if it.Magic != nil {
			magic := *it.Magic
			value.Magic = &magic
		}
		kept[slot] = qaKeptItem{it, value}
	}
	return kept
}

func (k qaKeptItem) unchanged(it *Item) bool {
	return it == k.item && (it == nil || reflect.DeepEqual(*it, k.value))
}

// A full bag, a full warehouse and a bound fare. The base throws away what no
// shop takes and can hunt again. A counter that refuses the same goods must
// not take that way out from the resident.
func TestQADepartmentRefusedJunkStillFreesRoom2800(t *testing.T) {
	const zero, vanish, unmailable, claw = 99121, 99122, 99123, 2006
	for _, tc := range []struct {
		name    string
		item    int
		quest   bool
		counter bool
		frees   bool
	}{
		{"zero_price_with_counter", zero, false, true, true},
		{"zero_price_without_counter", zero, false, false, true},
		{"vanishing_junk_with_counter", vanish, false, true, true},
		{"unmailable_junk_with_counter", unmailable, false, true, true},
		{"surplus_claws_2006_with_counter", claw, false, true, true},
		{"quest_reward_stays", zero, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := *testWorldGame(t)
			g.Items = maps.Clone(g.Items)
			g.Items[zero] = &data.ItemDef{ID: zero, Type: data.ItemOther, Name: "验收砂砾", MagicID: -1, CanPetMail: true}
			g.Items[vanish] = &data.ItemDef{ID: vanish, Type: data.ItemOther, Name: "验收残片", MagicID: -1, CanPetMail: true, VanishDrop: true}
			g.Items[unmailable] = &data.ItemDef{ID: unmailable, Type: data.ItemOther, Name: "验收废签", MagicID: -1}
			if d := g.Items[claw]; d == nil || !d.VanishDrop || d.CanPetMail || d.Cost != 0 {
				t.Fatalf("item %d is no longer the vanishing, unmailable drop: %+v", claw, d)
			}
			w, _, _ := setupWithGame(t, &g)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				var counter *entity
				if n := qaDepartmentCounters(w); len(n) != 0 {
					t.Errorf("the game data already has %d department counters", len(n))
					return
				}
				if tc.counter {
					counter = qaDepartmentCounter(e.x+1, e.y)
					w.addToFloor(counter)
				}
				counterStands := func() bool {
					n := qaDepartmentCounters(w)
					return counter == nil && len(n) == 0 || counter != nil && len(n) == 1 && n[0] == counter
				}
				if !counterStands() || counter != nil && !residentCounter(counter).reached(e.x, e.y) {
					t.Errorf("this arm does not have the counter it names: want=%t", tc.counter)
					return
				}
				e.char.Level, e.char.Gold, e.char.HP, e.char.Trans = 102, 1197, -1, 1
				e.setEventDone(4)
				e.eqRand = 100
				e.inv = &inventory{}
				for slot := data.EquipSlots; slot < len(e.inv); slot++ {
					e.inv[slot] = &Item{ID: zero, QuestReward: true}
				}
				for i := range 4 {
					e.inv[data.EquipSlots+i] = &Item{ID: tc.item, QuestReward: tc.quest}
				}
				pool := make([]*Item, itemPoolLimit(e))
				for i := range pool {
					pool[i] = &Item{ID: zero}
				}
				e.char.Pool = poolString(pool)
				w.aiActors.workLedger = residentLedgerOn
				const quest = "hero-island-entry"
				prog := &residentHeroIslandEntryScript
				w.aiActors.activityScripts = map[string]*activities.Script{quest: prog}
				w.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
				goal := &residentEarnGoal{For: residentLedgerQuestTitle(quest), Target: 8680, Until: now.Add(time.Hour)}
				r.earnGoal = goal
				r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{
					Key: "script:" + prog.ID, Bid: residentBid{Goal: "quest", Quest: quest, Script: prog.ID},
					Reason: residentBlockGold, NeedGold: goal.Target, At: *now, RetryAfter: goal.Until,
					earnStartUntil: goal.Until, earnQuest: quest,
				}}}
				if w.freeBagSlots(e) != 0 || !r.training.gateLayover || w.residentFareBlock(e) == nil || w.canSortResidentBag(e) {
					t.Error("fixture is not a bound fare with a full bag and no other organizer")
					return
				}
				gold, poolBefore, kept := e.char.Gold, e.char.Pool, *e.inv
				bagBefore, goalBefore := qaKeepBag(e.inv), *goal
				for range 4 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.prepareAIResident(e)
					if w.freeBagSlots(e) >= residentForageSlots {
						break
					}
				}
				free := w.freeBagSlots(e)
				t.Logf("QA2800 %s free=%d gold=%d/%d counters=%d", tc.name, free, gold, e.char.Gold, len(qaDepartmentCounters(w)))
				if !counterStands() {
					t.Error("the counter of this arm changed during the run")
				}
				if tc.frees && free < residentForageSlots || !tc.frees && free != 0 {
					t.Errorf("free slots = %d, want room=%t", free, tc.frees)
				}
				if e.char.Gold != gold || e.char.Pool != poolBefore || r.earnGoal != goal {
					t.Error("clearing worthless goods changed money, the warehouse or the original goal")
				}
				for slot := data.EquipSlots + 4; slot < len(e.inv); slot++ {
					if e.inv[slot] != kept[slot] || !e.inv[slot].QuestReward {
						t.Errorf("protected slot %d changed", slot)
					}
				}
				// Only the four goods under test may leave, whole, and only
				// where the arm must make room. Everything else, the four
				// quest rewards included, is the same instance and value.
				for slot, was := range bagBefore {
					mayLeave := tc.frees && slot >= data.EquipSlots && slot < data.EquipSlots+4
					if mayLeave && e.inv[slot] == nil {
						continue
					}
					if !was.unchanged(e.inv[slot]) {
						t.Errorf("slot %d is not the item it was: %+v, want %+v", slot, e.inv[slot], was.value)
					}
				}
				if *goal != goalBefore {
					t.Errorf("the original goal was edited in place: %+v, want %+v", *goal, goalBefore)
				}
			})
			if w.Panics() != 0 {
				t.Error("World panicked")
			}
		})
	}
}

// The real 1235 + 12062 recipe, the real 12759 definition and a save round
// trip, then the counter. Nothing here sets Merged by hand.
func TestQADepartmentRealCraft12759StaysUnpaid2800(t *testing.T) {
	const meat, fish, dish = 1235, 12062, 12759
	w, g, id, ps, _ := mergeSetup(t, "qa2800cook", 200)
	for _, item := range []int{meat, fish, dish} {
		if g.Items[item] == nil {
			t.Fatalf("item %d missing from the isolated game data", item)
		}
	}
	slot := data.EquipSlots
	made := false
	for i := 0; i < 200 && !made; i++ {
		w.Do(func() {
			e := w.players[id]
			e.inv = &inventory{}
			e.inv[slot], e.inv[slot+1] = w.newItem(g.Items[meat]), w.newItem(g.Items[fish])
			e.lastMerge = 0
		})
		w.PetSkillUse(id, ps, 0, fmt.Sprintf("%d|%d", slot, slot+1))
		w.Do(func() {
			e := w.players[id]
			for from := slot; from < len(e.inv); from++ {
				if it := e.inv[from]; it != nil && it.ID == dish {
					e.inv[from], e.inv[slot], made = nil, it, true
				}
			}
		})
	}
	if !made {
		t.Fatal("200 real merges made no 12759; the cash-out case was not exercised")
	}
	w.Do(func() {
		e := w.players[id]
		if !e.inv[slot].Merged {
			t.Error("the recipe did not mark its product")
		}
		for i := slot + 1; i < len(e.inv); i++ {
			e.inv[i] = nil
		}
		back := parseInventory(e.inv.String())
		if !reflect.DeepEqual(back[slot], e.inv[slot]) {
			t.Error("save round trip changed the crafted dish")
		}
		e.inv = back
		n := qaDepartmentCounter(91, 90)
		w.addToFloor(n)
		if c := qaDepartmentCounters(w); len(c) != 1 || c[0] != n {
			t.Errorf("want only the test counter, got %d", len(c))
			return
		}
		w.placeOnFloor(e, n.floor, n.x-1, n.y, 2)
		e.char.Gold = 100
		it := e.inv[slot]
		bagBefore := qaKeepBag(e.inv)
		for range 2 {
			if w.shopSell(e, n, fmt.Sprintf("%d|1", slot)) || e.char.Gold != 100 || e.inv[slot] != it {
				t.Errorf("crafted 12759 left the bag or paid out: gold=%d", e.char.Gold)
				return
			}
			for i, was := range bagBefore {
				if !was.unchanged(e.inv[i]) {
					t.Errorf("the refused sale edited slot %d: %+v, want %+v", i, e.inv[i], was.value)
					return
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("World panicked")
	}
}
