package world

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

// Pin only the quest choice, leaving door selection, walking, payment and
// travel to the resident rules. A lower catalogue level makes the guard
// check observable independently of the usual plan level. Keep serial.
func TestGenouGuardAfterExit(t *testing.T) {
	scripts := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if scripts == "" {
		t.Skip("requires resident scripts")
	}
	saved := residentActivities
	defer func() { residentActivities = saved }()
	residentActivities = slices.Clone(saved)
	for i := range residentActivities {
		if residentActivities[i].ID == "genou-cave" {
			residentActivities[i].Level = 69
		}
	}
	plan := activityPlanByID(t, "genou-cave")
	if plan.Level != 69 || plan.EntryEvent != 4 || plan.StartFeather != 1400 {
		t.Fatal("unexpected Genou plan")
	}
	for side := range fishingCircuit.leaveHome {
		for _, tc := range []struct{ when, loss string }{
			{"normal", ""}, {"exit", "level"}, {"exit", "rite"}, {"counter", "level"}, {"counter", "rite"}, {"paid", "level"}, {"paid", "rite"},
		} {
			t.Run(fmt.Sprintf("door-%d/%s-%s", side, tc.when, tc.loss), func(t *testing.T) {
				w, _, g := setup(t)
				w.Do(func() {
					e, now, _ := ledgerResident(t, w, "on")
					if _, err := w.LoadAIResidentScripts(scripts); err != nil || w.aiActors.activityScripts[plan.ID] == nil {
						t.Error("missing Genou program")
						return
					}
					r := e.aiActor.resident
					r.circuit, r.doorOffset = w.fishingResidentCircuit(), side
					door := r.circuit.leaveHome[side]
					exit, ok := g.WarpAt(fishingElderHouse, door.x, door.y)
					if !ok || exit.ToFloor != fishingVillage {
						t.Error("missing village exit")
						return
					}
					e.char.Hometown, e.char.Elder = 1, -1
					const gold = 30000
					e.char.Level, e.char.Gold = 70, gold
					e.char.HP, e.char.MP = w.maxHPMP(e)
					e.setEventDone(4)
					pet := w.petAt(e, e.pets.Battle)
					pet.Level, pet.VariableAI = 70, 10000
					pet.HP = w.petMaxHP(pet)
					e.inv = &inventory{}
					const ticket = genouPreflightTicket
					offer := w.residentFeatherOffer(e, fishingVillage, ticket, maxGold(e.char.Trans))
					if offer.shop == nil || offer.good.price != 7500 {
						t.Error("missing fare")
						return
					}
					price := offer.good.price
					w.addItem(e.inv, w.newItem(offer.good.def))
					w.placeOnFloor(e, fishingElderHouse, door.x, door.y-5, 0)
					start := genouPreflightCase{level: 70, adult: true}
					if !start.ready(t, w, e) {
						return
					}
					bid := residentBid{Goal: "quest", Quest: plan.ID, Script: w.aiActors.activityScripts[plan.ID].ID}
					renewals, bought, exitAt := 0, 0, 0
					for n := 1; n <= 110; n++ {
						if n == 1 || !now.Before(r.intent.Until) {
							if n > 1 {
								renewals++
							}
							if !w.setResidentIntentRanking(e, bid.Goal, "test", &[13]residentBid{bid}, nil) {
								t.Error("missing dispatch")
								return
							}
						}
						floor, x, y := e.floor, e.x, e.y
						before := w.residentQuestFeatherCount(e, ticket)
						atCounter := floor == fishingVillage && residentCounter(offer.shop).reached(x, y)
						block := false
						if floor == fishingVillage {
							q, ready := w.residentQuestTravelQuote(e, plan)
							if exitAt == 0 || !ready || q.cost != (2-before)*price || before == 1 && q.offer.shop != offer.shop {
								t.Errorf("step=%d exit=%d ready=%t quote=%d tickets=%d", n, exitAt, ready, q.cost, before)
								return
							}
							block = tc.when == "exit" && n == exitAt+1 || tc.when == "counter" && atCounter && bought == 0 || tc.when == "paid" && bought == 1
							if block {
								if tc.loss == "level" {
									e.char.Level = 69
								} else {
									e.clearEvent(4)
								}
								stale, valid := w.residentQuestTravelQuote(e, plan)
								if valid || stale.cost != 0 || stale.offer.shop != nil || stale.goldGap != nil || !genouGuardExplained(w.genouDepartureBlock(e, plan)) {
									t.Error("invalidated fare still available or unexplained")
									return
								}
							}
						}
						e.stepTokens = StepBurst
						w.stepResidentRuleAction(e)
						*now = now.Add(residentStepGap)
						left := w.residentQuestFeatherCount(e, ticket)
						if e.eventNow(41) || e.eventDone(41) || e.eventNow(42) || e.eventDone(42) {
							t.Error("unexpected quest change")
							return
						}
						if block {
							if e.floor != fishingVillage || left != before || left != 1+bought || e.char.Gold != gold-bought*price {
								t.Error("invalidated trip charged or departed")
								return
							}
							t.Logf("exit=%d blocked=%d renewals=%d spent=%d left=%d", exitAt, n, renewals, gold-e.char.Gold, left)
							return
						}
						if left > before {
							if !atCounter || e.floor != floor || before != 1 || left != 2 || bought != 0 {
								t.Error("invalid purchase")
								return
							}
							bought++
						}
						if e.char.Gold != gold-bought*price {
							t.Error("unexpected fare")
							return
						}
						if floor == fishingElderHouse {
							if left != 1 {
								t.Error("ticket changed inside house")
								return
							}
							if e.floor == floor {
								if max(abs(x-e.x), abs(y-e.y)) != 1 {
									t.Errorf("expected walking at step %d", n)
									return
								}
							} else {
								if e.floor != exit.ToFloor || e.x != exit.ToX || e.y != exit.ToY || r.pathX != door.x || r.pathY != door.y || max(abs(door.x-x), abs(door.y-y)) != 1 {
									t.Error("wrong door or landing")
									return
								}
								exitAt = n
							}
							continue
						}
						if e.floor == plan.StartFeather {
							if tc.when != "normal" || before != 2 || left != 1 || bought != 1 {
								t.Error("invalid trip or missing reserve")
								return
							}
							t.Logf("exit=%d landed=%d renewals=%d spent=%d left=%d", exitAt, n, renewals, gold-e.char.Gold, left)
							return
						}
						if e.floor != fishingVillage || left != 1+bought {
							t.Error("detour or lost ticket")
							return
						}
					}
					t.Errorf("unreached checkpoint: exit=%d bought=%d", exitAt, bought)
				})
			})
		}
	}
}
