package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Start with a load already collected at the village gate. From dispatch
// onward only native drops, shop sales and travel may change stock or cash.
func TestResidentFareBatch(t *testing.T) {
	for _, mode := range []string{"multiple", "small", "cancel", "reassign", "expired", "loss", "reserve"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(32, 99))
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				w.aiActors.workLedger = residentLedgerOn
				w.Rules.DropRate = 1
				const id = "shinku-cave"
				plan := activityPlanByID(t, id)
				p := &activities.Script{ID: "fare-shinku", Title: plan.Title, Category: "任务", Code: [][]string{{"activity", id}}}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.aiActors.activityScripts = map[string]*activities.Script{id: p}
				e.setEventDone(4)
				e.setEventDone(31)
				e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 85, 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petAt(e, e.pets.Battle)
				for pet.Level < 80 {
					pet.Level++
					w.petLevelUp(pet)
				}
				pet.VariableAI = 10000
				pet.HP = w.petMaxHP(pet)
				w.rnd = rand.New(rand.NewPCG(151, 19))
				e.inv = &inventory{}
				reward := w.newItem(game.Items[1612])
				reward.QuestReward = true
				e.inv[data.EquipSlots] = reward
				stock := 10
				if mode == "reserve" {
					stock = 4
				}
				for i := 1; i <= stock; i++ {
					e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
				}
				reserve := w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan)
				target := 23000 + reserve
				gap := 110
				if mode == "small" {
					gap = 10
				}
				initial := target - gap
				e.char.Gold = initial
				w.observeResidentWorkLedger(e)
				bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
				r.intent = residentIntent{Goal: bid.Goal, Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
				w.runResidentScoredAction(e, bid)
				w.observeResidentWorkLedger(e)
				b := w.residentFareBlock(e)
				if b == nil || b.NeedGold != target || b.Filler == nil || b.Filler.Bid.Goal != "forage" {
					t.Error("missing selected forage filler")
					return
				}
				goal := r.earnGoal
				deadline := goal.Until
				if mode == "loss" || mode == "reserve" {
					if mode == "loss" {
						// Two real treatments cost more than the available six spare rations.
						for _, n := range w.floors[r.circuit.clinicFloor] {
							if n.npc != nil && n.npc.Function == "WindowHealer" {
								for range 2 {
									e.char.HP = 1
									w.healerReply(e, n, healHP, BtnYes, "")
								}
								break
							}
						}
						if initial-e.char.Gold <= 60 {
							t.Error("missing clinic expense")
						}
					}
					if slot := w.residentRecoverySlotFor(e, true, false, 10); slot == data.EquipSlots {
						t.Error("reward used for recovery")
					}
					if w.gateSaleDue(e) {
						t.Error("unprofitable or protected trip")
					}
					return
				}
				e.stepTokens = StepBurst
				if !w.stepResidentGateLayover(e) || r.gateFare == nil || (r.gateBatch != nil) != (mode != "small") {
					t.Errorf("no market trip goal=%s due=%v", r.intent.Goal, w.gateSaleDue(e))
					return
				}
				visits, income, cost, peak := 0, 0, 0, initial
				cancelled := false
				for step := 1; step <= 2000; step++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					floor, gold := e.floor, e.char.Gold
					if e.fight != nil {
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					} else {
						w.stepAIResident(e)
						w.observeResidentWorkLedger(e)
					}
					if floor == r.circuit.marketFloor && e.floor == fishingVillage && !cancelled && visits == 1 && mode == "multiple" {
						if income != 60 || w.countItem(e, 1612) != residentMeatReserve+1 || r.gateBatch == nil || r.gateBatch.balance != initial+income || r.gateBatch.proceeds != 0 || w.gateSaleDue(e) {
							t.Error("first batch did not retain rations or settle actual proceeds")
							return
						}
					}
					if floor != e.floor && e.floor == r.circuit.marketFloor {
						visits++
						switch mode {
						case "cancel":
							r.earnGoal = nil
							cancelled = true
						case "expired":
							*now = r.gateForageUntil
							cancelled = true
						case "reassign":
							r.intent = residentIntent{Goal: "freight", Until: now.Add(time.Minute)}
							cancelled = true
						}
					}
					if e.char.Gold > gold {
						if e.floor != r.circuit.marketFloor {
							t.Error("non-market receipt")
							return
						}
						income += e.char.Gold - gold
					}
					cost += max(0, gold-e.char.Gold)
					peak = max(peak, e.char.Gold)
					stats := w.aiActors.workLedgerStats
					if peak < target && (stats.ResumeQueued != 0 || stats.Resumed != 0 || cost != 0) {
						t.Error("early dispatch or payment")
						return
					}
					if e.inv[data.EquipSlots] != reward || !reward.QuestReward || w.petAt(e, e.pets.Battle) != pet {
						t.Error("reward or pet changed")
						return
					}
					if cancelled && e.floor == fishingVillage {
						if income != 0 || r.gateBatch != nil || r.gateFare != nil || r.workLedger.Resume != nil {
							t.Errorf("cancelled sale survived income=%d batch=%t fare=%t resume=%t", income, r.gateBatch != nil, r.gateFare != nil, r.workLedger.Resume != nil)
						}
						return
					}
					if !cancelled && peak < target && (r.earnGoal != goal || !goal.Until.Equal(deadline) || w.residentFareBlock(e) == nil) {
						t.Error("lost fare")
						return
					}
					if r.script != nil && r.script.activityID == id {
						break
					}
				}
				stats := w.aiActors.workLedgerStats
				t.Logf("actual visits=%d receipts=%d cost=%d balance=%d queued=%d resumed=%d", visits, income, cost, e.char.Gold, stats.ResumeQueued, stats.Resumed)
				if cancelled || mode == "small" && (visits != 1 || income != gap) || mode == "multiple" && visits < 2 || income < gap || cost != 23000 || e.char.Gold < reserve || e.floor != plan.StartFeather || r.script == nil || r.script.activityID != id || stats.ResumeQueued != 1 || stats.Resumed != 1 {
					t.Error("expected exactly one funded departure")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
