package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Controlled counter, not the real fishing overlay. Exercise the native
// prepare/resume boundary in World.Do without unrelated earlier controllers.
// Each case preserves the initial fare binding; nothing sets a success flag.
func TestResidentDepartmentNextDecision2178(t *testing.T) {
	for _, tc := range []string{
		"space_first_blocked_hunt_no_third_sale",
		"money_first_no_second_sale",
		"one_free_slot_no_second_sale",
		"one_eligible_pile_of_two_slots_first_sale_commits",
		"same_goal_after_local_deadline_does_not_reopen_sale",
		"refused_native_checkout_does_not_replay_after_deadline",
		"protected_or_unknown_is_not_disposal",
		"new_bound_order_can_quote_after_refusal",
		"unrecognized_counter_leaves_ordinary_piles",
		"in_place_pile_change_reprices_next_real_sale",
	} {
		t.Run(tc, func(t *testing.T) {
			w, n, _, _, _ := usedFixture(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				// Re-seat the same resident at the controlled counter; no route
				// or existing resident movement receipt is credited.
				w.removeFromFloor(e)
				e.x, e.y = n.x-1, n.y
				w.addToFloor(e)
				e.char.Level, e.char.Gold, e.char.HP = 102, 1197, -1
				e.char.Trans = 1
				e.setEventDone(4)
				e.eqRand = 100 // explicit no-encounter negative control
				e.inv = &inventory{}
				for slot := bagFirst; slot < len(e.inv); slot++ {
					e.inv[slot] = &Item{ID: testTrash, QuestReward: true}
				}
				if w.inventoryPileLimit(e) != 4 {
					t.Errorf("fixture is not the four-per-pile case: %d", w.inventoryPileLimit(e))
					return
				}
				for i := 0; i < 3; i++ {
					e.inv[bagFirst+i] = &Item{ID: testMaterial, Pile: 4}
				}
				initialFree := 0
				if tc == "one_free_slot_no_second_sale" {
					initialFree = 1
					e.inv[len(e.inv)-1] = nil
				}
				pool := make([]*Item, itemPoolLimit(e))
				for i := range pool {
					pool[i] = &Item{ID: testMaterial}
				}
				e.char.Pool = poolString(pool)
				poolBefore := e.char.Pool
				w.aiActors.workLedger = residentLedgerOn
				const quest = "hero-island-entry"
				prog := &residentHeroIslandEntryScript
				w.aiActors.activityScripts = map[string]*activities.Script{quest: prog}
				w.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
				keep := prog.Requirements().Items
				q := w.quoteLivelihoodDepartmentSlot(e, n, bagFirst, keep)
				if q.offer.shop != n || q.offer.count != 4 || q.offer.total <= 0 || w.freeBagSlots(e) != initialFree {
					t.Errorf("fixture has no eligible positive first pile at counter: %+v", q)
					return
				}
				const target = 8680
				if tc == "money_first_no_second_sale" {
					e.char.Gold = target - q.offer.total
				}
				if tc == "one_eligible_pile_of_two_slots_first_sale_commits" || tc == "protected_or_unknown_is_not_disposal" {
					e.inv[bagFirst+1].QuestReward = true
					e.inv[bagFirst+2].QuestReward = true
				}
				goal := &residentEarnGoal{For: residentLedgerQuestTitle(quest), Target: target, Until: now.Add(time.Hour)}
				r.earnGoal = goal
				r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{
					Key: "script:" + prog.ID, Bid: residentBid{Goal: "quest", Quest: quest, Script: prog.ID},
					Reason: residentBlockGold, NeedGold: target, At: *now, RetryAfter: goal.Until,
					earnStartUntil: goal.Until, earnQuest: quest,
				}}}
				if w.residentFareBlock(e) != &r.workLedger.Blocked[0] || !r.training.gateLayover || !dispositionReady(e) {
					t.Error("fixture did not reach the bound resident sale admission")
					return
				}
				ledger, _, ok := w.readUsedShelf()
				if !ok {
					t.Error("missing native shelf state")
					return
				}
				gold0, serial0 := e.char.Gold, ledger.Serial
				// Identity verifies which instance stayed; freeze exact values
				// separately so a mutation through that same pointer is visible.
				type slotValue struct {
					id, count int
					protected bool
				}
				valueOf := func(it *Item) slotValue {
					if it != nil {
						return slotValue{it.ID, it.count(), it.QuestReward}
					}
					return slotValue{}
				}
				original := *e.inv
				values := make([]slotValue, len(original))
				for slot, it := range original {
					values[slot] = valueOf(it)
				}
				var secondSaleAdjustment int // second native quote minus the first, if deliberately re-sized
				step := func(delta time.Duration) (prepared, resumed bool) {
					*now = now.Add(delta)
					e.stepTokens = StepBurst
					// ai_resident.go:559 then :562; no re-entry if prepare acted.
					prepared = w.prepareAIResident(e)
					if !prepared && r.packedForage != nil {
						resumed = w.resumePackedForage(e)
					}
					return
				}
				check := func(label string, sales int) bool {
					t.Helper()
					s, _, shelfOK := w.readUsedShelf()
					if !shelfOK || int(s.Serial-serial0) != sales || e.char.Gold != gold0+sales*q.offer.total+secondSaleAdjustment || w.freeBagSlots(e) != sales+initialFree || e.char.Pool != poolBefore {
						t.Errorf("%s: settlements=%v/%v gold=%d free=%d pool unchanged=%v", label, serial0, s.Serial, e.char.Gold, w.freeBagSlots(e), e.char.Pool == poolBefore)
						return false
					}
					for slot := bagFirst; slot < len(e.inv); slot++ {
						it := e.inv[slot]
						if slot < bagFirst+sales && it != nil || slot >= bagFirst+sales && (it != original[slot] || valueOf(it) != values[slot]) {
							t.Errorf("%s: wrong slot identity/value: %d got=%+v before=%+v", label, slot, valueOf(it), values[slot])
							return false
						}
					}
					return true
				}
				if tc == "unrecognized_counter_leaves_ordinary_piles" {
					source := n.npc.Source
					n.npc.Source += ".unresolved"
					if department(n) || e.inv[bagFirst].QuestReward || e.inv[bagFirst+1].QuestReward ||
						w.quoteLivelihoodDepartmentSlot(e, n, bagFirst, keep).offer.shop != nil {
						t.Error("fixture is not an unknown counter with ordinary quote-eligible stock")
						return
					}
					for i := 0; i < 2; i++ {
						step(time.Second)
						if !check("ordinary piles still present at unknown counter", 0) {
							return
						}
					}
					n.npc.Source = source // same live items, independently recognized counter
					if a, h := step(time.Second); !a || h || !check("recognized counter actually settles", 1) {
						t.Error("restored counter did not perform the native sale")
					}
					return
				}
				if tc == "refused_native_checkout_does_not_replay_after_deadline" || tc == "new_bound_order_can_quote_after_refusal" {
					// Native commitUsed refuses this, without changing quote.
					e.savingFollowTalk = true
					a, _ := step(time.Second)
					p := r.packedForage
					if !a || p == nil || !p.saleFailed || !check("native refusal", 0) {
						t.Error("native refusal was not reached")
						return
					}
					e.savingFollowTalk = false
					step(time.Second)
					if !check("same intent immediately after refusal", 0) {
						return
					}
					if r.packedForage != nil {
						t.Error("refusal retained a forage handoff as the commerce guard")
					}
					if tc == "new_bound_order_can_quote_after_refusal" {
						b := &r.workLedger.Blocked[0]
						clone := *goal
						r.earnGoal = &clone // same order, merely a new pointer
						step(time.Second)
						if !check("same ledger episode with replacement pointer", 0) {
							return
						}
						b.At = *now // timing refresh without a new economic binding is not a new order
						step(time.Second)
						if !check("timing refresh with the same economic binding", 0) {
							return
						}
						fresh := &residentEarnGoal{For: goal.For, Target: target + 100, Until: now.Add(time.Hour)}
						b.At, b.NeedGold, b.RetryAfter, b.earnStartUntil = *now, fresh.Target, fresh.Until, fresh.Until
						r.earnGoal = fresh
						if w.residentFareBlock(e) != b || !b.At.After(p.at) {
							t.Error("fixture did not bind a new order")
							return
						}
						a, h := step(time.Second)
						if !a || h || !check("new bound order uses current native quote", 1) || r.packedForage == nil || r.packedForage.savings != fresh {
							t.Error("new order did not independently reprice and settle")
						}
						return
					}
					step(p.until.Sub(*now))
					check("refused intent at deadline", 0)
					step(time.Second)
					check("refused intent after deadline", 0)
					return
				}
				a, _ := step(time.Second)
				p := r.packedForage
				if !a || p == nil || p.savings != goal || !check("first commit", 1) {
					t.Error("lost first exact sale handoff")
					return
				}
				switch tc {
				case "space_first_blocked_hunt_no_third_sale":
					step(time.Second)
					if !check("two real sales", 2) {
						return
					}
					if a, h := step(time.Second); a || h || e.fight != nil {
						t.Error("release with blocked hunt is not work")
					}
					step(time.Second)
					check("following tick after unsuccessful resume", 2)
				case "in_place_pile_change_reprices_next_real_sale":
					slot := bagFirst + 1
					same := e.inv[slot]
					before := values[slot]
					if same != original[slot] || before.count != 4 {
						t.Error("fixture did not retain the same four-unit instance")
						return
					}
					same.Pile = 3 // preserve the pointer and slot; only the quantity changes
					after := valueOf(e.inv[slot])
					if after == before || after.count != 3 || after.id != before.id || after.protected != before.protected {
						t.Error("independent quantity snapshot failed to capture the in-place change")
						return
					}
					q2 := w.quoteLivelihoodDepartmentSlot(e, n, slot, keep)
					if q2.offer.shop != n || q2.offer.slot != slot || q2.offer.count != after.count || q2.offer.total <= 0 || q2.offer.total >= q.offer.total {
						t.Errorf("not a positive revised native quote: %+v", q2)
						return
					}
					secondSaleAdjustment = q2.offer.total - q.offer.total
					step(time.Second)
					if !check("settled exactly three units", 2) {
						return
					}
					step(time.Second)
					step(time.Second)
					check("no third sale after repricing", 2)
				case "money_first_no_second_sale", "one_free_slot_no_second_sale":
					step(time.Second)
					check("enough to hand off", 1)
					step(time.Second)
					check("following tick if original task did not run", 1)
					if tc == "money_first_no_second_sale" {
						// Earning scores can clear a funded goal before the original work
						// advances. The same blocked row still identifies the order.
						r.earnGoal = nil
						step(time.Second)
						check("funded goal pointer cleared, original row still present", 1)
					}
				case "same_goal_after_local_deadline_does_not_reopen_sale":
					step(p.until.Sub(*now))
					check("expired at equality", 1)
					step(time.Second)
					check("expired on next decision", 1)
				case "protected_or_unknown_is_not_disposal":
					// Cache/offer uncertainty and reward protection are not
					// authorization to drop another ordinary pile.
					n.npc.Source += ".unresolved"
					fallthrough
				case "one_eligible_pile_of_two_slots_first_sale_commits":
					step(time.Second)
					check("only one actually eligible", 1)
					if a, b := e.inv[bagFirst+1], e.inv[bagFirst+2]; a == nil || b == nil || !a.QuestReward || !b.QuestReward {
						t.Error("protection changed")
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("World panicked")
			}
		})
	}
}

func TestResidentDepartmentZeroPriceSpace2178(t *testing.T) {
	for _, tc := range []string{"zero_only", "paid_deadline_then_zero", "protected_only", "zero_refusal_is_not_retried"} {
		t.Run(tc, func(t *testing.T) {
			w, n, _, _, _ := usedFixture(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				w.removeFromFloor(e)
				e.x, e.y = n.x-1, n.y
				w.addToFloor(e)
				e.char.Level, e.char.Gold, e.char.HP, e.char.Trans = 102, 1197, -1, 1
				e.setEventDone(4)
				e.eqRand = 100 // room is not proof that the hunt started
				e.inv = &inventory{}
				for slot := bagFirst; slot < len(e.inv); slot++ {
					e.inv[slot] = &Item{ID: testTrash, QuestReward: true}
				}
				for i := 0; i < 3; i++ {
					e.inv[bagFirst+i] = &Item{ID: testTrash, QuestReward: tc == "protected_only"}
				}
				if tc == "paid_deadline_then_zero" {
					for _, offset := range []int{0, 3} {
						e.inv[bagFirst+offset] = &Item{ID: testMaterial, Pile: 4}
					}
				}
				pool := make([]*Item, itemPoolLimit(e))
				for i := range pool {
					pool[i] = &Item{ID: testMaterial}
				}
				e.char.Pool = poolString(pool)
				poolBefore := e.char.Pool
				before := *e.inv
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
				block := &r.workLedger.Blocked[0]
				shelf, _, ok := w.readUsedShelf()
				price, quoted := w.instanceSalePrice(e, n, e.inv[bagFirst+1])
				if !ok || quoted != (tc != "protected_only") || price != 0 || w.residentFareBlock(e) != block ||
					!r.training.gateLayover || !dispositionReady(e) || w.freeBagSlots(e) != 0 {
					t.Error("fixture did not expose a full bag, live zero quote and original fare block")
					return
				}
				step := func(delay time.Duration) bool {
					*now = now.Add(delay)
					e.stepTokens = StepBurst
					return w.prepareAIResident(e)
				}
				gold, serial, lots := e.char.Gold, shelf.Serial, len(shelf.Lots)
				check := func(free int) {
					t.Helper()
					got, _, ok := w.readUsedShelf()
					if !ok || got.Serial != serial+uint64(free) || len(got.Lots) != lots || e.char.Gold != gold ||
						w.freeBagSlots(e) != free || e.char.Pool != poolBefore || r.earnGoal != goal || w.residentFareBlock(e) != block {
						t.Errorf("wrong settlement: free=%d/%d gold=%d/%d shelf=%+v", w.freeBagSlots(e), free, e.char.Gold, gold, got)
					}
					for slot := bagFirst; slot < len(e.inv); slot++ {
						it := e.inv[slot]
						if slot < bagFirst+free && it != nil || slot >= bagFirst+free && (it != before[slot] || (slot >= bagFirst+4 || tc == "protected_only") && !it.QuestReward) {
							t.Errorf("wrong resident slot %d: %+v", slot, it)
						}
					}
				}
				switch tc {
				case "zero_only":
					step(time.Second)
					check(1)
					step(time.Second)
					check(2)
				case "paid_deadline_then_zero":
					q := w.quoteLivelihoodDepartmentSlot(e, n, bagFirst, prog.Requirements().Items)
					if q.offer.total <= 0 || !step(time.Second) || r.packedForage == nil || e.inv[bagFirst] != nil || e.char.Gold != gold+q.offer.total {
						t.Error("positive checkout must settle before the paid handoff expires")
						return
					}
					gold, lots = e.char.Gold, lots+1
					check(1)
					step(r.packedForage.until.Sub(*now))
					check(2)
					if p := r.packedForage; r.departmentSale == nil || !r.departmentSale.stopped || p == nil || p.department || p.savings != goal {
						t.Error("zero recovery must not reopen paid commerce")
					}
				case "protected_only":
					step(time.Second)
					check(0)
					return
				case "zero_refusal_is_not_retried":
					e.savingFollowTalk = true
					if !step(time.Second) || r.departmentSale == nil || !r.departmentSale.zeroFailed {
						t.Error("fixture did not exercise the native zero checkout refusal")
					}
					check(0)
					e.savingFollowTalk = false
					step(time.Second)
					check(0)
					return
				}
				step(time.Second)
				check(2) // no third zero disposal or second positive sale
			})
			if w.Panics() != 0 {
				t.Error("World panicked")
			}
		})
	}
}
