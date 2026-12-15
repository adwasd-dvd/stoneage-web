package world

import (
	"fmt"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentLedgerPlanningSupply(t *testing.T) {
	for _, scenario := range []string{"buy", "no_gold", "wrong_feather", "changed_budget", "capability_disabled", "cooldown_after_quote", "gap_closed"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, _, p := ledgerResident(t, w, "on")
				w.EnableResidentLedgerModel()
				r := e.aiActor.resident
				e.char.Gold, e.char.Points = 100000, 0
				c := r.circuit
				w.placeOnFloor(e, c.homeFloor, c.home.x, c.home.y, 0)
				e.inv = &inventory{}
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				want := activities.ContractItem{Name: fmt.Sprintf("feather:%d", c.villageFloor)}
				if scenario == "wrong_feather" {
					want.Name = "feather:99999999"
				}
				p.Contract = &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}
				p.Floor = e.floor
				w.noteResidentWorkSkip(e, p, w.explainBlocked(itemShortfall(want, 0), "未补给"))
				key := "script:" + p.ID
				b := l.block(key)
				if b == nil {
					t.Fatal("missing item was not recorded")
				}
				if scenario == "no_gold" {
					e.char.Gold = 0
				}
				if scenario == "capability_disabled" {
					r.nextSupplyRetry = w.now().Add(residentLedgerPlanGap)
				}
				state := w.residentDecisionState(e)
				best := residentBid{Goal: "explore"}
				facts, quotes := w.residentLedgerPlanFacts(e, l, &[13]residentBid{best}, state)
				fact := facts.Supply[0]
				if len(facts.Scripts) != 1 || facts.Scripts[0].Status != activities.ContractPending || len(facts.Scripts[0].Missing) == 0 {
					t.Fatalf("missing contract evidence: %+v", facts.Scripts)
				}
				switch scenario {
				case "no_gold", "wrong_feather", "capability_disabled":
					if fact.Option != "" || fact.Failure == "" || len(quotes) != 0 {
						t.Fatalf("infeasible supply was quoted: %+v", fact)
					}
					return
				}
				if fact.Option == "" || fact.Method != remedyBuy || fact.Use != "ITEM_useWarp" || fact.Gold <= 0 {
					t.Fatalf("missing native feather quote: %+v", fact)
				}
				if scenario == "changed_budget" {
					e.char.Gold = 0
				}
				if scenario == "cooldown_after_quote" {
					r.nextSupplyRetry = w.now().Add(residentLedgerPlanGap)
				}
				if scenario == "gap_closed" {
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[fact.ItemID])
				}
				before := e.char.Gold
				items := w.contractItemCount(e, want)
				acted := w.applyResidentLedgerSupply(e, l, quotes[fact.Option], best, w.residentDecisionState(e))
				if scenario != "buy" {
					stats := w.aiActors.workLedgerStats.Model
					if acted || r.sharedAssist != nil || e.char.Gold != before || w.contractItemCount(e, want) != items || stats.Stale != 1 || stats.Dispatched != 0 {
						t.Fatal("changed quote reached the executor")
					}
					return
				}
				if !acted || e.char.Gold != before || w.contractItemCount(e, want) != 0 {
					t.Fatal("dispatch must only start the native supply task")
				}
				runResidentSupply(t, w, e)
				stats := w.aiActors.workLedgerStats.Model
				if w.contractItemCount(e, want) != 1 || before-e.char.Gold != fact.Gold || stats.SupplyGold != uint64(fact.Gold) || stats.SuppliesBought != 1 {
					t.Fatalf("native purchase and receipt mismatch: %+v", stats)
				}
			})
		})
	}
}

func TestResidentLedgerPlanningGoldGap(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		w.EnableResidentLedgerModel()
		w.placeOnFloor(e, fishingOutskirts, 116, 662, 0)
		e.char.Level, e.char.Gold, e.char.Points = 52, 1000, 0
		w.observeResidentWorkLedger(e)
		w.noteResidentWorkSkip(e, p, &scriptShortfall{Kind: shortfallGold, Need: 2000})
		l := e.aiActor.resident.workLedger
		for _, enabled := range []bool{true, false} {
			if !enabled {
				w.Rules.EncounterRate = 0
			}
			state := w.residentDecisionState(e)
			ranking := w.residentLedgerPlanRanking(e, state)
			facts, _ := w.residentLedgerPlanFacts(e, l, ranking, state)
			if facts.Encounters != enabled || len(facts.GoldGaps) != 1 || facts.GoldGaps[0].Forage != enabled {
				t.Fatalf("encounters=%t, gold gap=%+v", enabled, facts.GoldGaps)
			}
		}
	})
}
