package world

import (
	"fmt"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentLedgerPlanningSupply(t *testing.T) {
	for _, scenario := range []string{
		"buy", "other_feather_after_dispatch", "exact_after_dispatch", "reserve_after_dispatch",
		"no_gold", "wrong_feather", "changed_budget",
		"capability_disabled", "cooldown_after_quote", "full_bag_after_quote",
		"full_bag_after_dispatch", "short_after_dispatch", "gap_closed",
		"gap_closed_after_dispatch", "last_slot_after_dispatch", "need_cleared",
		"gap_closed_while_walking",
	} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := setup(t)
			filledAfterDispatch := scenario == "gap_closed_while_walking" || scenario == "gap_closed_after_dispatch" || scenario == "last_slot_after_dispatch"
			failAfterDispatch := scenario == "reserve_after_dispatch" || scenario == "full_bag_after_dispatch" || scenario == "short_after_dispatch"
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
				fillBag := func() {
					for i := data.EquipSlots; i < data.ItemSlots; i++ {
						e.inv[i] = w.newItem(w.game.Items[1568])
					}
					if w.freeBagSlots(e) != 0 || w.contractItemCount(e, want) != 0 {
						t.Error("expected a full bag without the requested feather")
					}
				}
				if scenario == "full_bag_after_quote" {
					fillBag()
				}
				if scenario == "need_cleared" {
					b.NeedCount = 0
				}
				if scenario == "gap_closed" {
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[fact.ItemID])
				}
				before := e.char.Gold
				bag := e.inv.String()
				acted := w.applyResidentLedgerSupply(e, l, quotes[fact.Option], best, w.residentDecisionState(e))
				buy := scenario == "buy" || scenario == "other_feather_after_dispatch" || scenario == "exact_after_dispatch"
				if !buy && !failAfterDispatch && !filledAfterDispatch {
					stats := w.aiActors.workLedgerStats.Model
					wantReason := ledgerStaleReasons{SupplyQuote: 1}
					if scenario == "need_cleared" {
						wantReason = ledgerStaleReasons{SupplyNeed: 1}
					}
					if acted || r.sharedAssist != nil || e.char.Gold != before || e.inv.String() != bag || stats.Stale != 1 || stats.StaleAfterCallback != wantReason || stats.Dispatched != 0 {
						t.Errorf("changed quote: acted=%t stale=%d dispatched=%d gold delta=%d bag changed=%t", acted, stats.Stale, stats.Dispatched, e.char.Gold-before, e.inv.String() != bag)
					}
					return
				}
				if !acted || w.aiActors.workLedgerStats.Model.DispatchByAction != (ledgerDispatchActions{Buy: 1}) || e.char.Gold != before || w.contractItemCount(e, want) != 0 {
					t.Fatal("dispatch must only start the native supply task")
				}
				switch scenario {
				case "other_feather_after_dispatch":
					other := 13061 // destination 1000
					if c.villageFloor == 1000 {
						other = 13062 // destination 2000
					}
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[other])
					if w.contractItemCount(e, want) != 0 {
						t.Fatal("another destination satisfied the supply contract")
					}
					defer func() {
						if w.countItem(e, other) != 1 {
							t.Error("expected to retain the other feather")
						}
					}()
				case "last_slot_after_dispatch":
					fillBag()
					e.char.Gold = fact.Gold - 1
					e.inv[data.ItemSlots-1] = w.newItem(w.game.Items[fact.ItemID])
				case "gap_closed_while_walking":
					floor, x, y := e.floor, e.x, e.y
					now := w.now()
					w.now = func() time.Time { return now }
					for range 900 {
						now = now.Add(time.Second)
						w.stepResidentSharedAssist(e)
						if e.floor != floor || e.x != x || e.y != y || r.sharedAssist == nil {
							break
						}
					}
					if (e.floor == floor && e.x == x && e.y == y) || r.sharedAssist == nil ||
						e.char.Gold != before || e.inv.String() != bag {
						t.Fatal("expected movement with a pending purchase")
					}
					fallthrough
				case "gap_closed_after_dispatch":
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[fact.ItemID])
				case "full_bag_after_dispatch":
					fillBag()
				case "exact_after_dispatch":
					e.char.Gold = w.residentProtectedGold(e) + fact.Gold
				case "reserve_after_dispatch":
					// Paying the quoted price would consume the resident's reserve.
					e.char.Gold = fact.Gold
				case "short_after_dispatch":
					e.char.Gold = w.residentProtectedGold(e) + fact.Gold - 1
				}
				before, bag = e.char.Gold, e.inv.String()
				runResidentSupply(t, w, e)
				stats := w.aiActors.workLedgerStats.Model
				if filledAfterDispatch {
					if r.sharedAssist != nil || e.char.Gold != before || e.inv.String() != bag || w.contractItemCount(e, want) != 1 ||
						stats.Dispatched != 1 || stats.Stale != 0 || stats.SupplyFailed != 0 || stats.SuppliesBought != 0 || stats.SupplyGold != 0 {
						t.Errorf("already supplied: held=%t gold delta=%d bag changed=%t stats=%+v", r.sharedAssist != nil, e.char.Gold-before, e.inv.String() != bag, stats)
					}
					return
				}
				if failAfterDispatch {
					if r.sharedAssist != nil || e.char.Gold != before || e.inv.String() != bag ||
						stats.Dispatched != 1 || stats.Stale != 0 || stats.SupplyFailed != 1 || stats.SuppliesBought != 0 || stats.SupplyGold != 0 {
						t.Errorf("failed supply after dispatch: held=%t gold delta=%d bag changed=%t stats=%+v", r.sharedAssist != nil, e.char.Gold-before, e.inv.String() != bag, stats)
					}
					return
				}
				if r.sharedAssist != nil || stats.Dispatched != 1 || stats.Stale != 0 || stats.SupplyFailed != 0 ||
					w.contractItemCount(e, want) != 1 || before-e.char.Gold != fact.Gold || stats.SupplyGold != uint64(fact.Gold) || stats.SuppliesBought != 1 {
					t.Fatalf("native purchase and receipt mismatch: %+v", stats)
				}
			})
			if n := w.Panics(); n != 0 {
				t.Fatalf("world recovered %d panics", n)
			}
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

func TestResidentGoldGapMatchesLedgerAndPlanner(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		e.char.Gold = 1000
		w.observeResidentWorkLedger(e)
		w.noteResidentWorkSkip(e, p, &scriptShortfall{Kind: shortfallGold, Need: 7500})
		l := e.aiActor.resident.workLedger
		for _, cash := range []int{1000, 7499, 7500, 7600, 0} {
			e.char.Gold = cash
			brief := w.residentWorkLedgerBrief(e)
			state := w.residentDecisionState(e)
			facts, _ := w.residentLedgerPlanFacts(e, l, w.residentLedgerPlanRanking(e, state), state)
			if cash >= 7500 {
				if len(brief.Blocked) != 0 || len(facts.GoldGaps) != 0 {
					t.Fatal("already funded gap in snapshot")
				}
			} else {
				if len(brief.Blocked) != 1 || len(facts.GoldGaps) != 1 {
					t.Fatalf("missing gap at %d", cash)
				}
				b, g := brief.Blocked[0], facts.GoldGaps[0]
				if b.GoldTarget != 7500 || g.Need != 7500 || b.GoldShortfall != 7500-cash || g.Shortfall != 7500-cash {
					t.Fatalf("cash %d brief %+v facts %+v", cash, b, g)
				}
			}
		}
		l.Blocked[0].NeedGold = 0
		if blocks := w.residentWorkLedgerBrief(e).Blocked; len(blocks) != 1 || blocks[0].GoldTarget != 0 || blocks[0].GoldShortfall != 0 {
			t.Fatalf("unknown target: %+v", blocks)
		}
	})
}
