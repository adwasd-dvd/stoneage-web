package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentForageSpace(t *testing.T) {
	for _, tc := range []string{
		"pair", "spare", "extra", "cancel", "reassign", "full-zero", "full-zero-protected",
		"no-key", "transport", "reward", "reserved", "custom", "different",
		"unstackable", "over-limit", "ready", "full", "expired", "funded", "trade", "shadow",
	} {
		t.Run(tc, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(151, 19))
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				e.char.Level, e.char.Gold, e.char.Trans = 102, 1000, 0
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(4)
				w.aiActors.workLedger = residentLedgerOn
				w.Rules.DropRate = 1
				r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:gate", Reason: residentBlockGold, NeedGold: 8102, At: *now, RetryAfter: now.Add(time.Hour)}}}
				r.training.gateRecheck = now.Add(45 * time.Second)
				e.inv = &inventory{}
				const a = data.EquipSlots
				for i := a; i < data.ItemSlots-1; i++ {
					e.inv[i] = w.newItem(game.Items[1612])
					e.inv[i].QuestReward = true
				}
				for i := a; i < a+2; i++ {
					e.inv[i] = w.newItem(game.Items[1234])
				}
				switch tc {
				case "spare":
					for i := a + 2; i < a+22; i++ {
						e.inv[i].QuestReward = false
					}
				case "extra":
					e.inv[a+2] = w.newItem(game.Items[1234])
					e.inv[a+3] = w.newItem(game.Items[1234])
				case "no-key":
					r.workLedger.Blocked[0].Key = ""
				case "transport":
					r.training.gateTransport = trainingTransportStops[0]
				case "reward":
					e.inv[a].QuestReward = true
				case "reserved":
					r.workLedger.Blocked = append(r.workLedger.Blocked, residentWorkBlock{Key: "script:next", Reason: residentBlockItem, NeedItem: activities.ContractItem{ID: 1234}, RetryAfter: now.Add(time.Hour)})
				case "custom":
					e.inv[a].Merged = true
				case "different":
					e.inv[a].Dur++
				case "unstackable":
					e.inv[a] = w.newItem(game.Items[1612])
					e.inv[a+1] = w.newItem(game.Items[1612])
				case "over-limit":
					e.inv[a].Pile = w.inventoryPileLimit(e)
				case "ready":
					e.inv[data.ItemSlots-2] = nil
				case "full":
					e.inv[data.ItemSlots-1] = w.newItem(game.Items[1612])
					e.inv[data.ItemSlots-1].QuestReward = true
				case "full-zero", "full-zero-protected":
					e.char.Gold = 0
					r.earnGoal = &residentEarnGoal{For: "gate", Target: 8102, Until: now.Add(time.Hour)}
					e.inv[data.ItemSlots-1] = w.newItem(game.Items[1612])
					e.inv[data.ItemSlots-1].QuestReward = true
					if tc == "full-zero" {
						w.Rules.BattleGold = 100
						e.inv[a+2] = w.newItem(game.Items[1234])
					} else {
						e.inv[a].QuestReward, e.inv[a+1].QuestReward = true, true
					}
				case "expired":
					r.workLedger.Blocked[0].RetryAfter = *now
				case "funded":
					e.char.Gold = 8102
				case "trade":
					e.trade = &trade{}
				case "shadow":
					w.aiActors.workLedger = residentLedgerShadow
				}
				before := e.inv.String()
				if tc != "pair" && tc != "spare" && tc != "extra" && tc != "cancel" && tc != "reassign" && tc != "full-zero" {
					if w.packBeforeForage(e) || r.packedForage != nil || e.inv.String() != before {
						t.Error("unexpected packing")
					}
					e.trade = nil
					if tc == "full-zero-protected" {
						for range 30 {
							*now = now.Add(time.Second)
							e.stepTokens = StepBurst
							w.stepAIResident(e)
							w.observeResidentWorkLedger(e)
						}
						if e.inv.String() != before || e.char.Gold != 0 || e.floor != fishingVillage || e.fight != nil ||
							r.workLedger.block("script:gate") == nil || e.aiActor.goal != "任务缺钱，打猎需留2格，背包现有0格空位" {
							t.Errorf("unsafe retry on protected inventory: goal=%q floor=%d gold=%d", e.aiActor.goal, e.floor, e.char.Gold)
						}
					}
					return
				}
				wantInitial, wantPile, originalGold, protectedStart := 1, 2, e.char.Gold, a+2
				if tc == "full-zero" {
					wantInitial, wantPile, protectedStart = 0, 3, a+3
					if w.residentDiscretionaryGold(e) != 0 || !w.residentBufferCommitted(e) || w.canSortResidentBag(e) {
						t.Fatal("fixture does not exercise the funded-work exclusion")
					}
				}
				if w.freeBagSlots(e) != wantInitial || w.residentLedgerForageAvailable(e, w.residentDecisionState(e)) || !game.Items[1234].CanPile {
					t.Error("bad missing-space fixture")
					return
				}
				_, market := w.gateForageMarket(e)
				_, pool := w.planResidentStock(e, nil)
				if (tc == "pair" || tc == "full-zero") && (market || pool) || tc == "spare" && !market {
					t.Errorf("unexpected fixture sale=%v pool=%v", market, pool)
					return
				}
				pet := w.petAt(e, e.pets.Battle)
				petSlot := e.pets.Battle
				// Keep gear upgrades outside this observation and provide a
				// level-matched escort so it stays deployed at first contact.
				r.nextGearSupply = now.Add(time.Hour)
				for pet.Level < e.char.Level {
					pet.Level++
					w.petLevelUp(pet)
				}
				pet.VariableAI = 10000
				pet.HP = w.petMaxHP(pet)
				w.rnd = rand.New(rand.NewPCG(151, 19))
				meat := w.countItem(e, 1234)
				stock := w.countItem(e, 1612)
				oldPool := e.char.Pool
				const first = "任务缺钱，打猎需留2格，背包现有1格空位"
				waits, field, shop, combat := 0, 0, 0, 0
				for sec := 1; sec <= 150; sec++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
					if sec == 1 {
						saved := parseInventory(e.char.Items)
						if w.freeBagSlots(e) != 2 || r.packedForage == nil || r.packedForage.key != "script:gate" ||
							saved[a] == nil || saved[a].count() != wantPile || saved[a+1] != nil || e.char.Gold != originalGold ||
							w.countItem(e, 1234) != meat || e.pets.Battle != petSlot {
							t.Errorf("did not recover %d slot(s) for blocked work: free=%d goal=%q handoff=%v", 2-wantInitial, w.freeBagSlots(e), e.aiActor.goal, r.packedForage != nil)
							return
						}
						if tc == "cancel" {
							r.workLedger.Blocked = nil
						}
						if tc == "reassign" {
							r.intent = residentIntent{Goal: "freight", Until: now.Add(time.Minute)}
						}
						if tc == "cancel" || tc == "reassign" {
							if w.resumePackedForage(e) || r.packedForage != nil {
								t.Error("stale handoff")
							}
							return
						}
					}
					if e.aiActor.goal == first {
						waits++
					}
					if e.floor == r.circuit.marketFloor || e.floor == 2009 {
						shop++
					}
					if e.floor == fishingOutskirts && e.aiActor.goal == "打猎攒口粮和补给钱" && field == 0 {
						field = sec
					}
					if e.fight != nil {
						combat = sec
						break
					}
				}
				t.Logf("field=%d combat=%d waits=%d shop=%d free=%d", field, combat, waits, shop, w.freeBagSlots(e))
				if field == 0 || combat == 0 || waits != 0 || shop != 0 || e.floor != fishingOutskirts || e.aiActor.goal != "打猎攒口粮和补给钱" {
					t.Errorf("missed hunt, goal=%s", e.aiActor.goal)
				}
				if w.countItem(e, 1234) != meat || w.countItem(e, 1612) != stock || w.freeBagSlots(e) != 2 ||
					e.char.Gold != originalGold || oldPool != e.char.Pool || w.petAt(e, e.pets.Battle) != pet || e.pets.Battle != petSlot {
					t.Error("unexpected change to food, cash, storage or escort")
				}
				original := parseInventory(before)
				protectedEnd := data.ItemSlots - 1
				if tc == "full-zero" {
					protectedEnd = data.ItemSlots
				}
				for i := protectedStart; i < protectedEnd; i++ {
					if e.inv[i] == nil || original[i] == nil || *e.inv[i] != *original[i] {
						t.Errorf("other stock changed at slot %d", i)
						break
					}
				}
				if tc == "full-zero" && combat > 0 {
					for i := 0; i < 120 && e.fight != nil; i++ {
						*now = now.Add(time.Second)
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					}
					if e.fight != nil || e.char.Gold-originalGold != 100 || e.char.Pool != oldPool || r.workLedger.block("script:gate") == nil {
						t.Errorf("no native net income with original gap retained: gold=%d pool unchanged=%v", e.char.Gold, e.char.Pool == oldPool)
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
