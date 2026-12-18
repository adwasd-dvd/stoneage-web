package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentShinkuStock(t *testing.T) {
	for _, tc := range []struct {
		name   string
		free   int
		stored bool
	}{
		{"full", 0, false}, {"two", 2, false}, {"withdraw", 3, true}, {"exchange", 0, true}, {"cancel", 0, true}, {"spare cash", 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			done := false
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				w.aiActors.workLedger = residentLedgerOn
				r := e.aiActor.resident
				r.workLedger = &residentWorkLedger{Life: e.char.ID}
				e.setEventNow(40)
				e.setEventDone(4)
				e.char.Level, e.char.HP, e.char.Gold = 85, -1, 0
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 80, 10000
				pet.HP = w.petMaxHP(pet)
				e.inv = &inventory{}
				e.inv[data.EquipSlots] = w.newItem(w.playerFeatherOfferAt(e, 2000, 3300).good.def)
				q, _ := w.residentQuestTravelQuote(e, activityPlanByID(t, "shinku-cave"))
				if q.goldGap == nil {
					t.Fatal("no travel quote")
				}
				clerk, _ := w.stockCounter(e)
				if clerk == nil {
					t.Fatal("no storage")
				}
				deposits := 3 - tc.free
				fee := deposits * poolCost(clerk.npc.Arg)
				price := 8000
				if tc.stored {
					item := w.newItem(w.playerFeatherOfferAt(e, 2000, 30502).good.def)
					if !poolable(w.itemDef(item)) {
						t.Fatal("ticket cannot be stored")
					}
					e.char.Pool = poolString([]*Item{item})
					price = 0
				}
				start := q.goldGap.Need - 8000 + price + fee
				if tc.name == "spare cash" {
					start += 8000
				}
				e.char.Gold = start
				for i := data.EquipSlots + 1; i < data.ItemSlots-tc.free; i++ {
					e.inv[i] = w.newItem(game.Items[11899])
					e.inv[i].Pile = w.inventoryPileLimit(e)
					e.inv[i].QuestReward = i >= data.EquipSlots+6
				}
				bag, stored := e.inv.String(), e.char.Pool
				if plan, ok := w.shinkuStock(e); !ok || plan.fee != fee || plan.ticketCost != price || len(plan.deposit) != deposits || (len(plan.withdraw) > 0) != tc.stored {
					t.Fatalf("wrong quote %+v", plan)
				}
				if !tc.stored {
					e.char.Gold--
					if _, ok := w.shinkuStock(e); ok {
						t.Error("spent ticket reserve")
					}
					e.char.Gold++
					pool := make([]*Item, itemPoolLimit(e))
					for i := range pool {
						pool[i] = w.newItem(game.Items[1572])
					}
					e.char.Pool = poolString(pool)
					if _, ok := w.shinkuStock(e); ok {
						t.Error("accepted full storage")
					}
					e.char.Pool = stored
				}
				if bag != e.inv.String() || stored != e.char.Pool || e.char.Gold != start {
					t.Fatal("quote mutated inventory")
				}
				before := w.countItem(e, 11899)
				reward := e.inv[data.EquipSlots+6]
				if tc.name == "cancel" {
					bid := residentBid{Goal: "quest", Quest: "shinku-cave"}
					e.stepTokens = StepBurst
					if !w.setResidentIntentRanking(e, "quest", "深红洞窟", &[13]residentBid{bid}, nil) || !w.runResidentScoredAction(e, bid) || r.stockTrip == nil {
						t.Fatal("no immediate storage dispatch")
					}
					r.intent = residentIntent{Goal: "train"}
					w.stepResidentStock(e)
					if r.stockTrip != nil || e.inv.String() != bag || e.char.Pool != stored || e.char.Gold != start || r.earnGoal != nil {
						t.Error("changed intent retained authority")
					}
					done = true
					return
				}
				for i := range 360 {
					*now = now.Add(time.Second)
					if now.Before(e.aiActor.nextStep) {
						continue
					}
					e.stepTokens = StepBurst
					e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					w.stepAIResident(e)
					if i == 0 || e.floor == 3300 {
						t.Logf("tick=%d floor=%d paid=%d action=%s", i, e.floor, start-e.char.Gold, e.aiActor.goal)
					}
					if e.floor == 3300 {
						break
					}
				}
				pool := parsePool(e.char.Pool)
				total := w.countItem(e, 11899)
				for _, it := range pool {
					if it.ID != 11899 || it.QuestReward {
						t.Error("wrong item stored")
					}
					total += it.count()
				}
				if total != before || e.inv[data.EquipSlots+6] != reward || len(pool) != deposits || e.floor != 3300 || start-e.char.Gold != price+fee || w.residentQuestFeatherCount(e, "feather:30502") != 1 || w.residentQuestFeatherCount(e, "feather:3300") != 0 || r.earnGoal != nil || r.stockTrip != nil {
					t.Errorf("floor=%d paid=%d expected=%d pool=%d goal=%s", e.floor, start-e.char.Gold, price+fee, len(pool), e.aiActor.goal)
				}
				done = true
			})
			if !done || w.Panics() != 0 {
				t.Fatal("incomplete")
			}
		})
	}
}
