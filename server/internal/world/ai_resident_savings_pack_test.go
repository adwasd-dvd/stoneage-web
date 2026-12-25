package world

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentSavingsPack(t *testing.T) {
	const meat, stock, need = 1234, 1612, 8102
	const firstSlot = data.EquipSlots
	for _, tc := range []struct {
		name          string
		gold, rations int
		protected     bool
		wantFree      int
	}{
		{"zero", 0, 3, false, 2},
		{"partial", 500, 3, false, 2},
		{"one-slot", 500, 2, false, 1},
		{"protected", 500, 3, true, 0},
		{"funded", need, 3, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(151, 19))
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				e.char.Level, e.char.Gold, e.char.Trans = 102, tc.gold, 0
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(4)
				w.aiActors.workLedger = residentLedgerOn
				w.Rules.DropRate, w.Rules.BattleGold = 1, 100
				at := *now
				bindSavingsPackFixture(w, e, at, need)
				r.training.gateRecheck = now.Add(45 * time.Second)
				r.nextGearSupply = now.Add(time.Hour)
				e.inv = &inventory{}
				for slot := firstSlot; slot < data.ItemSlots; slot++ {
					if slot < firstSlot+tc.rations {
						e.inv[slot] = w.newItem(game.Items[meat])
						e.inv[slot].QuestReward = tc.protected
					} else {
						e.inv[slot] = w.newItem(game.Items[stock])
						e.inv[slot].QuestReward = true
					}
				}
				before, pool := e.inv.String(), e.char.Pool
				reserve := w.residentProtectedGold(e)
				if !r.training.gateLayover || w.freeBagSlots(e) != 0 || !game.Items[meat].CanPile || !w.residentBufferCommitted(e) || w.canSortResidentBag(e) ||
					tc.gold == 500 && (reserve != 102 || w.residentDiscretionaryGold(e) != 398) {
					t.Errorf("not the full-bag savings fixture: reserve=%d available=%d", reserve, w.residentDiscretionaryGold(e))
					return
				}
				if tc.gold == need {
					if w.packBeforeForage(e) || r.packedForage != nil || e.inv.String() != before || e.char.Gold != need {
						t.Error("a funded task was diverted to hunt")
					}
					return
				}

				petSlot := e.pets.Battle
				pet := w.petAt(e, petSlot)
				for pet.Level < e.char.Level {
					pet.Level++
					w.petLevelUp(pet)
				}
				pet.VariableAI, pet.HP = 10000, w.petMaxHP(pet)
				w.rnd = rand.New(rand.NewPCG(151, 19))
				first, field, combat := "", 0, 0
				for sec := 1; sec <= 60; sec++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
					if e.char.Gold != tc.gold || e.char.Pool != pool || e.pets.Battle != petSlot || w.petAt(e, petSlot) != pet {
						t.Error("spent funds, changed storage or replaced escort before earning")
						return
					}
					if sec == 1 {
						first = e.inv.String()
						if w.freeBagSlots(e) != tc.wantFree || (r.packedForage != nil) != (tc.wantFree == 2) ||
							tc.wantFree > 0 && (e.inv[firstSlot] == nil || e.inv[firstSlot].count() != tc.rations || e.char.Items != first) {
							t.Errorf("first tick: free=%d want=%d handoff=%v", w.freeBagSlots(e), tc.wantFree, r.packedForage != nil)
						}
					}
					if tc.wantFree < 2 && (r.packedForage != nil || e.floor != fishingVillage || first != e.inv.String()) {
						t.Errorf("continued packing or left town without two slots at second %d", sec)
						return
					}
					if e.floor == fishingOutskirts && e.aiActor.goal == "打猎攒口粮和补给钱" && field == 0 {
						field = sec
					}
					if e.fight != nil {
						combat = sec
						break
					}
				}
				if tc.wantFree < 2 {
					want := fmt.Sprintf("任务缺钱，打猎需留2格，背包现有%d格空位", tc.wantFree)
					if combat != 0 || e.aiActor.goal != want || tc.protected && e.inv.String() != before {
						t.Errorf("missing safe wait: combat=%d goal=%q", combat, e.aiActor.goal)
					}
				} else if field == 0 || combat == 0 || w.freeBagSlots(e) != 2 {
					t.Errorf("no native hunt in 60 seconds: field=%d combat=%d free=%d goal=%q", field, combat, w.freeBagSlots(e), e.aiActor.goal)
				}
				prior := parseInventory(before)
				for slot := firstSlot + tc.rations; slot < data.ItemSlots; slot++ {
					if e.inv[slot] == nil || *e.inv[slot] != *prior[slot] {
						t.Errorf("protected stock changed in slot %d", slot)
						break
					}
				}
				if w.countItem(e, meat) != tc.rations {
					t.Error("packing consumed rations")
				}
				if combat != 0 {
					for i := 0; i < 120 && e.fight != nil; i++ {
						*now = now.Add(time.Second)
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					}
					if e.fight != nil || e.char.Gold-tc.gold != 100 || e.char.Pool != pool || w.residentProtectedGold(e) != reserve {
						t.Errorf("battle did not yield net 100 with reserve intact: %d→%d", tc.gold, e.char.Gold)
					}
				}
				if b := r.workLedger.block("script:gate"); b == nil || b.Reason != residentBlockGold || !b.At.Equal(at) || b.NeedGold != need || !b.blocked(*now) || w.residentWorkGapClosed(e, b) {
					t.Error("original funding block was lost, replaced or closed early")
				}
				t.Logf("free=%d→%d field=%d combat=%d wallet=%d→%d", 0, w.freeBagSlots(e), field, combat, tc.gold, e.char.Gold)
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

// Bind the synthetic gate shortfall through the same selected-dispatch
// bookkeeping used by the resident. A score or block by itself is not enough.
func bindSavingsPackFixture(w *World, e *entity, now time.Time, need int) {
	r := e.aiActor.resident
	p := &activities.Script{ID: "gate", Title: "gate"}
	bid := residentBid{Goal: "script", Script: p.ID}
	if w.aiActors.scripts == nil {
		w.aiActors.scripts = make(map[string]*activities.Script)
	}
	w.aiActors.scripts[p.ID] = p
	r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{
		Key: "script:gate", Bid: bid, Reason: residentBlockGold, NeedGold: need, At: now, RetryAfter: now.Add(time.Hour),
	}}}
	r.earnGoal = &residentEarnGoal{For: p.Title, Target: need, Until: now.Add(time.Hour)}
	w.rememberSelectedFare(e, bid, p, "", p.Title, &scriptShortfall{Kind: shortfallGold, Need: need})
}

func TestResidentSavingsPackRequiresMatchingGoal(t *testing.T) {
	for _, tc := range []struct {
		name     string
		wantFree int
	}{
		{"matching", 2}, {"absent", 0}, {"expired", 0}, {"different-purpose", 0},
		{"different-target", 0}, {"unbound", 0}, {"second-block", 2}, {"expires-before-walk", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				e.char.Level, e.char.Gold, e.char.Trans = 102, 500, 0
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(4)
				w.aiActors.workLedger = residentLedgerOn
				bindSavingsPackFixture(w, e, *now, 8102)
				b := r.workLedger.block("script:gate")
				if b == nil || !b.earnStartUntil.Equal(r.earnGoal.Until) || w.residentDiscretionaryGold(e) <= 0 {
					t.Error("expected session-bound goal and positive discretionary cash")
					return
				}
				switch tc.name {
				case "absent":
					r.earnGoal = nil
				case "expired":
					*now = r.earnGoal.Until
					b.RetryAfter = now.Add(time.Minute) // the block is still valid; only the goal lapsed
				case "different-purpose":
					r.earnGoal.For = "other"
				case "different-target":
					r.earnGoal.Target++
				case "unbound":
					b.earnStartUntil = time.Time{}
				case "second-block":
					other := *b
					other.Key, other.Bid.Script = "script:other", "other"
					w.aiActors.scripts["other"] = &activities.Script{ID: "other", Title: "other"}
					r.workLedger.Blocked = append([]residentWorkBlock{other}, *b)
				case "expires-before-walk":
					r.earnGoal.Until = now.Add(time.Second)
					b.earnStartUntil = r.earnGoal.Until
				}
				e.inv = &inventory{}
				const first = data.EquipSlots
				for slot := first; slot < data.ItemSlots; slot++ {
					if slot < first+3 {
						e.inv[slot] = w.newItem(game.Items[1234])
					} else {
						e.inv[slot] = w.newItem(game.Items[1612])
						e.inv[slot].QuestReward = true
					}
				}
				before, pool := e.inv.String(), e.char.Pool
				b = r.workLedger.block("script:gate")
				at := b.At
				packed := w.packBeforeForage(e)
				if got := w.freeBagSlots(e); got != tc.wantFree || packed != (tc.wantFree > 0) ||
					(tc.wantFree == 0 && (e.inv.String() != before || r.packedForage != nil)) ||
					(tc.wantFree > 0 && (r.packedForage == nil || r.packedForage.key != b.Key || !r.packedForage.at.Equal(at))) {
					t.Errorf("packed=%v free=%d want=%d handoff=%+v", packed, got, tc.wantFree, r.packedForage)
				}
				if e.char.Gold != 500 || e.char.Pool != pool || w.countItem(e, 1234) != 3 || b.NeedGold != 8102 || !b.At.Equal(at) || !b.blocked(*now) {
					t.Error("packing changed funds, rations or original block")
				}
				if tc.name == "expires-before-walk" && r.packedForage != nil {
					*now = r.earnGoal.Until
					if w.resumePackedForage(e) || r.packedForage != nil || !r.training.gateLayover {
						t.Error("expired goal still authorized the handoff")
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
