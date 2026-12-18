package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentLedgerWithdraw(t *testing.T) {
	for _, kind := range []string{"partial", "full", "changed pool", "new intent", "timeout", "disabled", "changed gap", "no slot", "new plan", "whole pile"} {
		t.Run(kind, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				w.EnableResidentLedgerModel()
				clerk, _ := w.stockCounter(e)
				if clerk == nil {
					t.Error("no clerk")
					return
				}
				w.placeOnFloor(e, 2009, 10, 25, 0)
				if residentCounter(clerk).reached(e.x, e.y) {
					t.Error("already at counter")
					return
				}
				e.char.Gold = 50000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv = &inventory{}
				for i := data.EquipSlots + 1; i < data.ItemSlots; i++ {
					e.inv[i] = &Item{ID: 2418, QuestReward: true}
				}
				herb := activities.ContractItem{ID: waterBreathHerb, Count: 2}
				e.char.Pool = poolString([]*Item{w.newItem(g.Items[waterBreathHerb]), w.newItem(g.Items[waterBreathHerb])})
				want := 1
				if kind == "full" {
					e.inv[data.EquipSlots+1] = nil
					want = 2
				}
				if kind == "whole pile" {
					herb.ID = 1578
					e.char.Pool = poolString([]*Item{{ID: herb.ID, Pile: 3}})
					want = 3
				}
				r := e.aiActor.resident
				l := &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:water", At: *now, Since: *now, Reason: residentBlockItem, NeedItem: herb, NeedCount: 2, RetryAfter: now.Add(time.Hour)}}}
				r.workLedger = l
				state := w.residentDecisionState(e)
				ranking := w.residentLedgerPlanRanking(e, state)
				facts, quotes := w.residentLedgerPlanFacts(e, l, ranking, state)
				if len(facts.Supply) != 1 || facts.Supply[0].Method != remedyWithdraw {
					t.Errorf("no withdraw: %+v best=%s", facts.Supply, ranking[0].Goal)
					return
				}
				offer := facts.Supply[0]
				if offer.Count != want || offer.DrawSlots != w.freeBagSlots(e) || offer.Remaining != max(0, 2-want) {
					t.Errorf("unexpected quote %d", offer.Count)
				}
				q := &residentLedgerPlanRequest{options: []string{"keep", offer.Option}, reply: offer.Option, supply: quotes}
				q.replied = true
				q.floor, q.lifeLevel, q.lifeTrans = e.floor, e.char.Level, e.char.Trans
				q.goal, q.intentUntil = residentLedgerBid(residentSelectedBid(r.intent)), r.intent.Until
				q.deadline = now.Add(time.Minute)
				l.planner.pending = q
				if !w.stepResidentLedgerPlanner(e) || w.aiActors.workLedgerStats.Model.DispatchByAction != (ledgerDispatchActions{Withdraw: 1}) {
					t.Error("rejected")
					return
				}
				if w.countItem(e, herb.ID) != 0 {
					t.Error("collected before reaching clerk")
					return
				}
				switch kind {
				case "changed pool":
					e.char.Pool = poolString([]*Item{w.newItem(g.Items[herb.ID])})
				case "new intent":
					r.intent.Goal = "rest"
				case "timeout":
					*now = now.Add(2 * time.Minute)
				case "disabled":
					w.aiActors.ledgerPlanner = false
				case "changed gap":
					l.Blocked[0].Since = now.Add(time.Second)
				case "no slot":
					e.inv[data.EquipSlots] = &Item{ID: 2418, QuestReward: true}
				case "new plan":
					l.Resume = &residentWorkResume{Deadline: now.Add(time.Minute)}
				}
				if kind != "full" && kind != "partial" && kind != "whole pile" {
					pool := e.char.Pool
					if w.stepLedgerWithdrawal(e, l) || l.planner.withdrawal != nil || pool != e.char.Pool || w.countItem(e, herb.ID) != 0 || w.aiActors.workLedgerStats.Model.SuppliesWithdrawn != 0 {
						t.Error("stale withdrawal")
					}
					return
				}
				for range 60 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					if w.countItem(e, herb.ID) > 0 {
						break
					}
				}
				if !residentCounter(clerk).reached(e.x, e.y) || w.countItem(e, herb.ID) != want || w.poolItemCount(e, herb) != max(0, 2-want) || w.residentWorkGapClosed(e, &l.Blocked[0]) != (want >= 2) || w.aiActors.workLedgerStats.Model.SuppliesWithdrawn != 1 {
					t.Errorf("not withdrawn at counter %d,%d %s", e.x, e.y, e.aiActor.goal)
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
