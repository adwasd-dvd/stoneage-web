package world

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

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
				r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:gate", Reason: residentBlockGold, NeedGold: need, At: at, RetryAfter: now.Add(time.Hour)}}}
				r.earnGoal = &residentEarnGoal{For: "gate", Target: need, Until: now.Add(time.Hour)}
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
