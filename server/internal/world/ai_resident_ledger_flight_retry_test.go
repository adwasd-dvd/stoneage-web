package world

import (
	"strconv"
	"testing"
	"time"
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
				option := "action/supply/" + key
				model := ledgerPlannerTestModel{input: make(chan actorObservation, 4), reply: `{"goal":` + strconv.Quote(option) + `}`}
				brain := NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(brain)
				if !tc.queued {
					w.observeResidentWorkLedger(e) // no new-life event on the following scheduler step
					p.clearQueuedPlan()
				}
				p.next = *now
				p.queue(ledgerPlanBlocked, *now)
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
					if q.replied != wantCurrent || wantCurrent && q.reply != option {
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
				*now = p.next.Add(-time.Second)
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
				// Just inside the live wait: no purchase and the same request.
				*now = second.waitUntil.Add(-time.Nanosecond)
				if !w.stepResidentLedgerPlanner(e) || p.pending != second || e.char.Gold != f.gold {
					t.Fatal("live recovery did not retain the non-spending wait")
				}
				input := read(second, true)
				if len(input.Options) != 2 || input.Options[0] != "keep" || input.Options[1] != option ||
					second.supply[option].run != f.run || second.supply[option].pc != 2 || second.supply[option].fact.Gold != f.price {
					t.Fatal("fresh question did not isolate the currently priced original step")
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
					if w.contractItemCount(e, f.missing) == 1 && e.char.Gold == f.gold-f.price && stats.FlightsPaid == 1 {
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
					w.contractItemCount(e, f.missing) != 0 || e.char.Gold != f.gold-f.price {
					t.Fatalf("expected one real debit, feather and use at the original PC: bought=%t advanced=%t paid=%d advanced receipts=%d debit=%d", bought, advanced, stats.FlightsPaid, stats.FlightsAdvanced, f.gold-e.char.Gold)
				}
				completed = true
			})
			if !completed || w.Panics() != 0 {
				t.Fatal("world did not finish the recovery assertions")
			}
		})
	}
}
