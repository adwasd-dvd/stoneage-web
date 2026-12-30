package world

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Use the same legal supply answer for each model call. The test only
// controls the clock and delivery of the callback; the new question, order,
// purchase, resume, and useitem all go through the resident scheduler.
func TestResidentLedgerStaleFlightRechecksOriginalStep(t *testing.T) {
	for _, tc := range []struct {
		name                string
		queued, beforeReply bool
		change              string
	}{
		{name: "native event after callback", queued: true},
		{name: "goal rerank before callback", beforeReply: true, change: "rerank"},
		{name: "committed replacement", change: "other quest"},
		{name: "wait boundary with late callback", beforeReply: true, change: "wait expiry"},
		{name: "reply past plan deadline", change: "plan expiry"},
		{name: "gap closes before recheck", change: "gift"},
		{name: "entry replaced before recheck", change: "entry"},
		{name: "run advances before recheck", change: "pc"},
		{name: "new question loses eligibility before checkout", change: "no funds"},
		{name: "second stale reply does not rearm", change: "second stale"},
		{name: "waiting price changes before reask", queued: true, change: "repriced"},
		{name: "reply invalidated by newer counter price", queued: true, change: "repriced again"},
		{name: "unrelated blocked goal waits for focused reply", queued: true, change: "independent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			completed := false
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				step := func() {
					*now = now.Add(time.Second)
					w.stepAIActors(*now, true, true, false)
				}
				f := interruptLedgerFlight(t, w, e, now, program, 5000, true, step)
				key := "script:" + program.ID
				l, p := r.workLedger, &r.workLedger.planner
				stats := &w.aiActors.workLedgerStats.Model
				block := l.block(key)
				if block == nil || block.checkpoint == nil || block.checkpoint.run != f.run || e.floor != fishingVillage {
					t.Fatal("fixture: missing original fishing-village flight checkpoint")
				}
				// Model the same earlier native opportunity used by event001.
				if block.Filler != nil {
					block.Filler.Until = *now
				}
				block.Fill = true
				e.char.Points = 0
				r.nextGift, r.nextBehaviorSpend = now.Add(time.Hour), now.Add(time.Hour)
				r.nextEnergySupply, r.nextDoctor = now.Add(time.Hour), now.Add(time.Hour)
				// An unrelated walk-to-training route is already on backoff.
				r.retryTrainingRoute = now.Add(time.Hour)
				r.intent = residentIntent{Goal: "explore", Until: now.Add(3 * time.Minute)}
				if tc.change == "rerank" {
					r.intent.Goal = ""
				}
				const otherKey = "script:ledger-other-714"
				option := "action/supply/" + key
				model := ledgerPlannerTestModel{input: make(chan actorObservation, 4), reply: `{"goal":` + strconv.Quote(option) + `}`}
				var client DialogueModel = model
				if tc.change == "independent" {
					client = ledger714FixedModel{option: option, input: model.input}
				}
				brain := NewAIDialogue(client, fishingVillage, "", "").NewActorBrain()
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(brain)
				if !tc.queued {
					w.observeResidentWorkLedger(e) // no new-life event on the following scheduler step
					p.clearQueuedPlan()
				}
				p.next = *now
				p.queue(ledgerPlanBlocked, *now)
				p.triggers = map[string]ledgerGapIdentity{key: ledgerGapOf(block)}
				if tc.queued {
					step()
				} else {
					w.stepResidentLedgerPlanner(e)
				}
				first := p.pending
				if first == nil || first.supply[option].run != f.run || stats.Calls != 1 || first.replied {
					t.Fatalf("fixture: first question missing: calls=%d pending=%t floor=%d", stats.Calls, first != nil, e.floor)
				}
				read := func(q *residentLedgerPlanRequest, wantCurrent bool) actorObservation {
					t.Helper()
					select {
					case brain.decisions <- struct{}{}:
						<-brain.decisions
					case <-time.After(10 * time.Second):
						t.Fatal("fixed reply did not post")
					}
					w.drain()
					wantReply := option
					if tc.change == "independent" && !slices.Contains(q.options, option) {
						wantReply = "keep"
					}
					if q.replied != wantCurrent || wantCurrent && q.reply != wantReply {
						t.Fatalf("callback recorded=%t expected=%t", q.replied, wantCurrent)
					}
					select {
					case input := <-model.input:
						return input
					default:
						t.Fatal("no fixed model input received")
						return actorObservation{}
					}
				}
				if !tc.beforeReply {
					read(first, true)
				}
				wantPrice := f.price
				var changePrice func(int)
				if tc.change == "repriced" || tc.change == "repriced again" {
					offer := first.supply[option]
					if offer.fact.Gold != f.price || offer.remedy.npc == nil || f.price < 3 {
						t.Fatal("fixture: quote must start with the real P1 counter")
					}
					seller, originalNPC := offer.remedy.npc, offer.remedy.npc.npc
					defer func() { seller.npc = originalNPC }()
					changePrice = func(price int) {
						// Same NPC/item, new ordinary catalog. No mutation of shared
						// game definitions, offered facts, or the resident's order.
						local := *originalNPC
						local.Source = "fixture-714"
						local.Arg = fmt.Sprintf("ItemList:%d|ChangeItemCost:%d", offer.fact.ItemID, price)
						seller.npc = &local
						fresh := w.ledgerSupplyQuote(e, l.block(key), true)
						if fresh.remedy.npc != seller || fresh.fact.ItemID != offer.fact.ItemID || fresh.fact.Gold != price {
							t.Fatalf("fixture: new live quote=%d, want %d from original seller", fresh.fact.Gold, price)
						}
					}
				}
				switch tc.change {
				case "rerank":
					r.intent.Goal = "explore" // no new quest/script has actually started
				case "other quest":
					r.intent = residentIntent{Goal: "quest", Until: r.intent.Until, Ranking: &[13]residentBid{{Goal: "quest", Quest: "other"}}}
					r.activity = activityQuest
				case "wait expiry":
					*now = first.waitUntil.Add(-time.Second)
				case "plan expiry":
					*now = first.deadline.Add(-time.Second)
				default:
					if !tc.queued {
						r.intent.Until = r.intent.Until.Add(time.Second) // renewal, not a new job
					}
				}
				if tc.queued {
					step() // event raised by observation on the preceding native step
				} else {
					*now = now.Add(time.Second)
					if w.stepResidentLedgerPlanner(e) {
						t.Fatal("stale or expired reply displaced ordinary fallback")
					}
				}
				if tc.beforeReply {
					read(first, false)
					if stats.Callbacks.Discarded != 1 {
						t.Fatal("retired question accepted its late callback")
					}
				}
				if p.pending != nil || stats.Dispatched != 0 || e.char.Gold != f.gold || w.contractItemCount(e, f.missing) != 0 {
					t.Fatal("the old question executed or paid")
				}
				switch tc.change {
				case "wait expiry", "plan expiry", "other quest":
					if p.flightRetry != nil || block.checkpoint.flightReasked || tc.change == "other quest" && stats.StaleAfterCallback.Goal != 1 ||
						tc.change == "wait expiry" && stats.TimeoutReasons.BeforeCallback != 1 ||
						tc.change == "plan expiry" && stats.TimeoutReasons.AfterCallback != 1 {
						t.Fatal("true expiry or replacement was not classified and retired")
					}
					completed = true
					return
				}
				if p.flightRetry == nil || !block.checkpoint.flightReasked ||
					tc.queued && stats.StaleAfterCallback.Event != 1 || tc.change == "rerank" && stats.StaleBeforeCallback.Goal != 1 {
					t.Fatal("stale reply did not leave the original gap eligible for one fresh question")
				}
				switch tc.change {
				case "gift":
					w.addItem(e.inv, w.newItem(f.awayDef))
				case "entry":
					l.find(residentTierShort, key).ID = l.NextID + 1
				case "pc":
					f.run.pc++
				}
				// Advance to one tick before the existing planner cadence.
				// Do not renew the original gap or the first question.
				if changePrice != nil {
					wantPrice = f.price - 1
					changePrice(wantPrice)
				}
				if tc.change == "independent" {
					since := now.Add(-30 * time.Second)
					l.Blocked = append(l.Blocked, residentWorkBlock{
						Key: otherKey, Title: "独立补件", Reason: residentBlockItem, Since: since, At: since,
						RetryAfter: now.Add(5 * time.Minute), Fill: true,
						NeedItem: activities.ContractItem{Name: "feather:3000", Count: 1}, NeedCount: 1,
					})
					w.observeResidentLedgerPlanner(e, l, *now)
					if _, early := p.triggers[otherKey]; early {
						t.Fatal("other goal should not ask before 60s")
					}
				}
				*now = p.next.Add(-time.Second)
				if tc.change == "independent" {
					w.observeResidentLedgerPlanner(e, l, *now)
					if b := l.block(otherKey); b == nil || p.triggers[otherKey] != ledgerGapOf(b) || p.events&ledgerPlanBlocked == 0 {
						t.Fatal("fixture: other goal never naturally queued")
					}
				}
				switch tc.change {
				case "gift", "entry", "pc":
					*now = p.next
					w.stepResidentLedgerPlanner(e)
					if p.flightRetry != nil || p.pending != nil || stats.Calls != 1 || e.char.Gold != f.gold {
						t.Fatal("invalidated checkpoint caused another question or debit")
					}
					completed = true
					return
				}
				step()
				second := p.pending
				if second == nil || second == first || second.flightRecheck == nil || second.replied || stats.Calls != 2 || stats.Dispatched != 0 || p.events != 0 {
					t.Fatalf("no distinct native recovery request: calls=%d floor=%d pending=%t", stats.Calls, e.floor, second != nil)
				}
				if tc.name == "native event after callback" && second.flightDeferred != nil {
					t.Fatal("control: the same original event was treated as independent work")
				}
				// Just inside the live wait: no purchase and the same request.
				*now = second.waitUntil.Add(-time.Nanosecond)
				if !w.stepResidentLedgerPlanner(e) || p.pending != second || e.char.Gold != f.gold {
					t.Fatal("live recovery did not retain the non-spending wait")
				}
				input := read(second, true)
				if len(input.Options) != 2 || input.Options[0] != "keep" || input.Options[1] != option ||
					second.supply[option].run != f.run || second.supply[option].pc != 2 || second.supply[option].fact.Gold != wantPrice {
					t.Fatal("fresh question did not isolate the currently priced original step")
				}
				if changePrice != nil && (input.LedgerPlanFacts == nil || len(input.LedgerPlanFacts.Supply) != 1 ||
					input.LedgerPlanFacts.Supply[0].Gold != wantPrice || input.LedgerPlanFacts.Supply[0].Option != option) {
					t.Fatal("fixed model did not see precisely the fresh P2 quote")
				}
				if tc.change == "repriced again" {
					changePrice(f.price - 2)
					if w.stepResidentLedgerPlanner(e) || p.pending != nil || p.flightRetry != nil || stats.Dispatched != 0 ||
						stats.StaleAfterCallback.SupplyQuote != 1 || stats.FlightsPaid != 0 || stats.SuppliesBought != 0 || stats.SupplyGold != 0 || e.char.Gold != f.gold || w.contractItemCount(e, f.missing) != 0 {
						t.Fatal("post-reply P3 did not retire the P2 authorization without an order or debit")
					}
					*now = p.next
					w.stepResidentLedgerPlanner(e)
					if p.pending != nil || p.flightRetry != nil || stats.Calls != 2 || stats.Dispatched != 0 || e.char.Gold != f.gold {
						t.Fatal("P3 rejection reopened the original authorization at the next cadence")
					}
					completed = true
					return
				}
				if tc.change == "no funds" || tc.change == "second stale" {
					if tc.change == "no funds" {
						e.char.Gold = 0
					} else {
						r.intent.Until = r.intent.Until.Add(time.Second)
					}
					if w.stepResidentLedgerPlanner(e) || p.pending != nil || p.flightRetry != nil || stats.Dispatched != 0 || stats.FlightsPaid != 0 {
						t.Fatal("second stale or unqualified question started supply or rearmed the block")
					}
					completed = true
					return
				}
				step()
				if stats.Dispatched != 1 || p.pending != nil || e.char.Gold != f.gold {
					t.Fatal("new reply did not dispatch exactly one order before native checkout")
				}
				bought, advanced := false, false
				for range 120 {
					step()
					if w.contractItemCount(e, f.missing) == 1 && e.char.Gold == f.gold-wantPrice && stats.FlightsPaid == 1 {
						bought = true
					}
					if r.script == f.run && f.run.pc == 3 && e.floor == 5000 {
						advanced = true
						break
					}
				}
				for range 3 {
					step()
				}
				x := l.find(residentTierShort, key)
				if !bought || !advanced || x == nil || x.ID != f.entryID || stats.FlightsPaid != 1 || stats.FlightsAdvanced != 1 ||
					stats.Calls != 2 || stats.Dispatched != 1 || w.contractItemCount(e, f.home) != 0 ||
					w.contractItemCount(e, f.missing) != 0 || e.char.Gold != f.gold-wantPrice {
					t.Fatalf("expected one real debit, feather and use at the original PC: bought=%t advanced=%t paid=%d advanced receipts=%d debit=%d", bought, advanced, stats.FlightsPaid, stats.FlightsAdvanced, f.gold-e.char.Gold)
				}
				if tc.change == "repriced" && (stats.SuppliesBought != 1 || stats.SupplyGold != uint64(wantPrice)) {
					t.Fatal("B1: counter did not receipt exactly one purchase at P2")
				}
				if tc.change == "independent" {
					if b := l.block(otherKey); b == nil || p.triggers[otherKey] != ledgerGapOf(b) || p.events&ledgerPlanBlocked == 0 || stats.StaleAfterCallback.Event != 1 {
						t.Fatal("focused reply must survive the earlier event and return the independent trigger once")
					}
					// Keep the prior purchase/PC assertions on the native path.
					// The separate planning check uses a known idle counter after
					// the native delay ends, so travel at destination is not C's gate.
					for range 40 {
						if r.script == nil {
							break
						}
						step()
					}
					if r.script != nil || !w.warpForAny(e, fishingVillage, 91, 90, false) {
						t.Fatal("fixture: other goal needs an idle resident at the counter")
					}
					if now.Before(p.next) {
						*now = p.next
					}
					w.stepResidentLedgerPlanner(e)
					third := p.pending
					otherOption := "action/supply/" + otherKey
					if third == nil || third.flightRecheck != nil || third.supply[otherOption].fact.Work != otherKey ||
						stats.Calls != 3 || p.events&ledgerPlanBlocked != 0 || stats.Dispatched != 1 || e.char.Gold != f.gold-wantPrice {
						t.Fatal("other goal missed its independent plan or the focused question ran again")
					}
					if thirdInput := read(third, true); !slices.Contains(thirdInput.Options, otherOption) {
						t.Fatal("other goal was only a fact, not an actual choice")
					}
					if w.stepResidentLedgerPlanner(e) || p.pending != nil || stats.Kept != 1 || stats.Calls != 3 || stats.Dispatched != 1 {
						t.Fatal("the independent planner did not settle its one fixed keep reply")
					}
				}
				completed = true
			})
			if !completed || w.Panics() != 0 {
				t.Fatal("world did not finish the recovery assertions")
			}
		})
	}
}
