package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentLedgerReloginTiming(t *testing.T) {
	for _, timing := range []string{"rules", "before", "after", "delivered", "replaced", "replenished"} {
		t.Run(timing, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() { checkLedgerRelogin(t, w, timing, false) })
		})
		t.Run(timing+" from landing", func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() { checkLedgerRelogin(t, w, timing, true) })
		})
	}
}

func checkLedgerRelogin(t *testing.T, w *World, timing string, fromLanding bool) {
	t.Helper()
	e, now, program := ledgerResident(t, w, "on")
	step := func() {
		*now = now.Add(time.Second)
		w.stepAIActors(*now, true, true, false)
	}
	f := interruptLedgerFlight(t, w, e, now, program, 3000, true, step)
	actor := e.aiActor
	r := actor.resident
	l := r.workLedger
	key := "script:" + program.ID
	b := l.block(key)
	// The normal filler already had its chance, in every arm.
	if b.Filler != nil {
		b.Filler.Until = *now
	}
	b.Fill = true
	e.char.Points = 0
	stats := &w.aiActors.workLedgerStats
	m := &stats.Model
	// Stage the same two-step approach to the counter before timing
	// the login. Walk around the obstructions by the feather landing.
	shop := w.residentFeatherOffer(e, e.floor, f.missing.Name, e.char.Gold).shop
	if shop == nil {
		t.Fatal("missing departure shop")
	}
	counter := residentCounter(shop)
	path := w.aiResidentPath(e, counter)
	if len(path) != 8 {
		t.Fatalf("unexpected route from the original landing: %v", path)
	}
	// Replay the two steps recorded on ba304b533 before #2523. The
	// first diagonal cannot clear both sides. The detour must obey
	// the same corner and occupancy checks as any ordinary trip.
	floor := w.game.Floors[e.floor]
	t.Logf("landing %d,%d shop %d,%d path %v old step sides %t/%t target open %t/%t", e.x, e.y, shop.x, shop.y, path, w.game.Tiles.Walkable(floor, 66, 59), w.game.Tiles.Walkable(floor, 65, 60), w.residentWalkTile(e, 66, 60, true), w.residentWalkable(e, 67, 60))
	if e.x != 65 || e.y != 59 || shop.x != 67 || shop.y != 62 || !counter.reached(67, 60) || w.game.Tiles.ClearStepSides(floor, 65, 59, 66, 60) || w.residentCanStep(e, 66, 60) {
		t.Error("unexpected historical shortcut")
	}
	if short := w.searchAIResidentPath(e, e.x, e.y, counter, 7); len(short) != 0 {
		t.Fatalf("faster legal route %v", short)
	}
	x, y := e.x, e.y
	for i, dir := range path {
		u, v := x+MOVE[dir][0], y+MOVE[dir][1]
		if !w.game.Tiles.ClearStepSides(floor, x, y, u, v) || !w.residentWalkTile(e, u, v, i+1 < len(path)) {
			t.Fatalf("illegal step %d", i)
		}
		x, y = u, v
	}
	if !counter.reached(x, y) {
		t.Fatal("route misses counter")
	}
	if !fromLanding {
		for _, dir := range path[:len(path)-2] {
			*now = now.Add(time.Second)
			w.movePlayer(e, e.x, e.y, dir)
		}
		if len(w.aiResidentPath(e, counter)) != 2 {
			t.Fatal("unexpected walk to checkout")
		}
	}
	start := *now
	option := "action/supply/" + key
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + option + `"}`}
	brain := NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
	previous := w.aiActors.brain
	w.UseAIActorBrain(brain)
	p := &l.planner
	if timing != "rules" {
		w.EnableResidentLedgerModel()
		p.queue(ledgerPlanBlocked, start)
		p.triggers = map[string]ledgerGapIdentity{key: ledgerGapOf(b)}
		if timing == "after" {
			p.next = start.Add(2 * time.Second)
		}
	}

	// Let the worker post its answer before changing the entity. Only the
	// world callback is delayed, by four simulated seconds in every model arm.
	checkRequest := func() *residentLedgerPlanRequest {
		t.Helper()
		q := p.pending
		if q == nil || q.replied || q.supply[option].run != f.run || q.supply[option].pc != 2 || m.Calls != 1 || m.Blocked != 1 {
			t.Fatal("expected one request bound to the original second flight")
		}
		select {
		case brain.decisions <- struct{}{}:
			<-brain.decisions
		case <-time.After(10 * time.Second):
			t.Fatal("planner did not release its slot")
		}
		select {
		case input := <-model.input:
			if !slices.Contains(input.Options, "keep") || !slices.Contains(input.Options, option) ||
				input.LedgerPlanFacts == nil || len(input.LedgerPlanFacts.Supply) != 1 {
				t.Fatal("missing flight choices")
			}
			s := input.LedgerPlanFacts.Supply[0]
			if s.Work != key || s.Option != option || s.Gold != f.price || s.ItemID != f.awayDef.ID ||
				s.Have != 0 || s.Need != 1 || s.TravelQuote.Destination != 3000 {
				t.Fatal("model did not receive the same gap and price")
			}
		default:
			t.Fatal("missing model input")
		}
		return q
	}

	// In the last three arms the old entity receives the answer at +4s.
	// Leave at +5s, before the planner can execute it. In the original
	// comparison the actor leaves at +1s, before any answer is delivered.
	delivered := timing == "delivered" || timing == "replaced" || timing == "replenished"
	askBefore := timing == "before" || delivered
	if w.stepResidentLedgerPlanner(e) || (p.pending != nil) != askBefore {
		t.Fatal("unexpected request before leaving")
	}
	var q *residentLedgerPlanRequest
	if askBefore {
		q = checkRequest()
	}
	if delivered {
		*now = start.Add(4 * time.Second)
		w.drain()
		if !q.replied || q.reply != option || q.timedOut || p.pending != q ||
			m.Dispatched != 0 || r.sharedAssist != nil || e.char.Gold != f.gold {
			t.Fatal("expected a delivered choice awaiting execution")
		}
	}
	*now = now.Add(time.Second)
	w.removeAIActor(actor)
	*now = now.Add(time.Second)
	old := e
	e = w.placeAIActor(actor, old.floor, old.x, old.y)
	if e == nil || e == old || actor.resident.workLedger != l || e.char.Gold != f.gold ||
		l.block(key) != b || b.checkpoint == nil || b.checkpoint.run != f.run || f.run.pc != 2 || w.contractItemCount(e, f.missing) != 0 {
		t.Fatal("re-entry changed the interrupted flight")
	}
	if askBefore && p.pending != q {
		t.Fatal("pending request replaced during re-entry")
	}
	switch timing {
	case "replaced":
		// Same program, step, item and current price, different run.
		replacement := *f.run
		b.checkpoint.run = &replacement
		fresh := w.ledgerSupplyQuote(e, b, true)
		if fresh.run != &replacement || fresh.pc != 2 || fresh.fact.Option != option || !fresh.sameSource(q.supply[option]) {
			t.Fatal("expected the same offer for a different checkpoint instance")
		}
	case "replenished":
		w.addItem(e.inv, w.newItem(f.awayDef))
		if w.contractItemCount(e, f.missing) != 1 || w.ledgerSupplyQuote(e, b, true).fact.Failure != "gap_closed" {
			t.Fatal("the second flight should no longer need a purchase")
		}
	}
	wantStart := timing == "delivered"
	if w.stepResidentLedgerPlanner(e) != wantStart {
		t.Fatal("only the unchanged, delivered choice should start supply on re-entry")
	}
	if delivered {
		if p.pending != nil || (r.sharedAssist != nil) != wantStart {
			t.Fatal("re-entry did not settle the delivered choice")
		}
		if !wantStart && m.StaleAfterCallback.SupplyQuote != 1 {
			t.Fatal("expected an immediate rejection of the delivered supply quote")
		}
	} else if timing == "before" || timing == "after" {
		if timing == "after" {
			q = checkRequest()
		}
		if p.pending != q {
			t.Fatal("pending request replaced before delivery")
		}
		*now = start.Add(4 * time.Second)
		if timing == "after" {
			*now = start.Add(6 * time.Second)
		}
		w.drain()
		if timing == "before" {
			if q.replied || m.Callbacks.Discarded != 1 || w.stepResidentLedgerPlanner(e) {
				t.Fatal("old entity's callback survived re-entry")
			}
		} else if !q.replied || q.reply != option || m.Callbacks.Discarded != 0 || !w.stepResidentLedgerPlanner(e) {
			t.Fatal("fresh quote did not start native supply")
		}
	}

	// Resume native ticks at the same time, with the original brain.
	w.UseAIActorBrain(previous)
	*now = start.Add(6 * time.Second)
	if e.char.Gold != f.gold || stats.ResumeQueued != 0 || stats.Resumed != 0 {
		t.Fatal("charge or resume before native movement")
	}
	var queued, resumed, advanced time.Duration
	for range 120 {
		step()
		if stats.ResumeQueued != 0 && queued == 0 {
			queued = now.Sub(start)
			if w.contractItemCount(e, f.missing) != 1 || l.Resume == nil || l.Resume.Key != key ||
				l.Resume.Entry != f.entryID || l.Resume.checkpoint == nil || l.Resume.checkpoint.run != f.run {
				t.Fatal("queued a different flight")
			}
		}
		if stats.Resumed != 0 && resumed == 0 {
			resumed = now.Sub(start)
		}
		if f.run.pc != 2 {
			if r.script != f.run || f.run.pc != 3 || e.floor != 3000 {
				t.Fatal("did not complete the original flight")
			}
			advanced = now.Sub(start)
			for range 3 {
				step()
			}
			break
		}
	}
	t.Logf("price=%d calls=%d discarded=%d stale=%d dispatched=%d debit=%d queued=%v resumed=%v advanced=%v observed=%v",
		f.price, m.Calls, m.Callbacks.Discarded, m.Stale, m.Dispatched, f.gold-e.char.Gold, queued, resumed, advanced, now.Sub(start))
	var calls, discarded, rejected, bought, completed uint64
	switch timing {
	case "before":
		calls, discarded = 1, 1
	case "after", "delivered":
		calls, bought, completed = 1, 1, 1
	case "replaced":
		calls, rejected = 1, 1
	case "replenished":
		calls, rejected, completed = 1, 1, 1
	}
	if m.Calls != calls || m.Callbacks.Discarded != discarded || m.Stale != discarded+rejected ||
		m.StaleAfterCallback.SupplyQuote != rejected || m.Timeout != 0 ||
		m.Dispatched != bought || m.DispatchFailed != 0 || m.SuppliesBought != bought || m.SupplyFailed != 0 ||
		m.FlightsPaid != bought || m.FlightsAdvanced != bought || p.pending != nil || r.sharedAssist != nil {
		t.Fatal("unexpected planner or supply settlement")
	}
	if m.SupplyGold != bought*uint64(f.price) || f.gold-e.char.Gold != int(bought)*f.price ||
		w.contractItemCount(e, f.missing) != 0 || w.contractItemCount(e, f.home) != 0 {
		t.Fatal("unexpected charge or unconsumed feather")
	}
	if stats.ResumeInherited != 0 || stats.ResumeQueued != completed || stats.ResumeApplied != completed ||
		stats.Resumed != completed || stats.ResumeFailed != 0 || stats.ResumePending != 0 || l.Resume != nil || len(l.ResumeNext) != 0 {
		t.Fatal("unexpected ledger resume accounting")
	}
	entry := l.find(residentTierShort, key)
	if entry == nil || entry.ID != f.entryID {
		t.Fatal("original ledger entry changed")
	}
	if completed != 0 {
		wantQueue, wantResume := 9*time.Second, 11*time.Second
		if fromLanding {
			// Walk all eight tiles. The ledger still must settle at the same
			// cadence once the resident reaches the counter.
			wantQueue, wantResume = 15*time.Second, 17*time.Second
		}
		if timing == "replenished" {
			// No shopping trip. The first tick queues the gap and the next uses the feather.
			wantQueue, wantResume = 7*time.Second, 8*time.Second
		}
		if queued != wantQueue || resumed != wantResume || advanced != resumed ||
			entry.Status != residentWorkActive || l.block(key) != nil {
			t.Fatal("did not resume and advance the original flight on time")
		}
	} else if gap := l.block(key); gap == nil || gap.NeedItem.Name != f.missing.Name || gap.NeedCount != 1 ||
		f.run.pc != 2 || advanced != 0 || now.Sub(start) != 126*time.Second {
		t.Fatal("expected the original second flight to remain short one feather")
	}
}

func TestResidentLedgerReloginAtCheckout(t *testing.T) {
	for _, mode := range []string{"before_payment", "original", "replacement", "duplicate", "after_payment", "replacement_after_login"} {
		t.Run(mode, func(t *testing.T) { checkLedgerCheckoutExit(t, mode) })
	}
}

func checkLedgerCheckoutExit(t *testing.T, mode string) {
	const destination = 5000
	withSharedFlightGuide(t, 50, destination, false, func(w *World, _, e *entity, now *time.Time, program *activities.Script) {
		step := func() {
			*now = now.Add(time.Second)
			w.stepAIActors(*now, true, true, false)
		}
		f := interruptLedgerFlight(t, w, e, now, program, destination, true, step)
		actor := e.aiActor
		r := actor.resident
		l := r.workLedger
		key := "script:" + program.ID
		b := l.block(key)
		if b.Filler != nil {
			b.Filler.Until = *now
		}
		b.Fill = true
		e.char.Points = 0
		w.EnableResidentLedgerModel()
		post := w.aiActors.bbs.posts[0]
		stats := &w.aiActors.workLedgerStats
		m := &stats.Model
		option := "action/supply/" + key
		dispatch := func() *residentSupplyExperienceAttempt {
			t.Helper()
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + option + `"}`}
			if !dispatchSharedFlight(t, w, e, l, model, option) || r.sharedAssist == nil || r.sharedAssist.care != careSupply {
				t.Fatal("model did not dispatch the supply order")
			}
			select {
			case input := <-model.input:
				if !slices.Contains(input.Options, option) || input.LedgerPlanFacts == nil || len(input.LedgerPlanFacts.Supply) != 1 {
					t.Fatal("missing supply choice")
				}
				s := input.LedgerPlanFacts.Supply[0]
				if s.Option != option || s.PriorStep == "" || s.Have != 0 || s.Need != 1 ||
					s.Gold != f.price || s.ItemID != f.awayDef.ID || s.TravelQuote.Destination != destination {
					t.Fatal("model lost the original forum evidence or offer")
				}
			default:
				t.Fatal("missing model input")
			}
			a := r.decision.experience.supply
			if a == nil || a.run != f.run || a.source != "shared" || a.post != post.ID || a.bought || e.char.Gold != f.gold {
				t.Fatal("expected an unpaid trial of the same guide")
			}
			return a
		}

		old := dispatch()
		task := e.assistTask
		remaining := 0
		if mode != "before_payment" {
			for range 120 {
				step()
				if old.bought {
					break
				}
			}
			if !old.bought || e.assistTask != task || f.run.flight == nil || old.paid != f.price || f.run.pc != 2 {
				t.Fatal("expected a paid ticket before the supply task returns")
			}
			receipt := f.run.flight
			slot, ticket := w.residentScriptNamedItem(e, f.missing.Name)
			if ticket == nil || ticket != receipt.ticket || receipt.forum != old || w.countItem(e, ticket.ID) != 1 {
				t.Fatal("payment did not bind the original ticket and guide")
			}
			if mode == "after_payment" || mode == "replacement_after_login" {
				w.removeAIActor(actor)
				if old.bank.supply != old || f.run.flight != receipt || post.Succeeded != 1 || post.Failed != 0 ||
					m.FlightsPaid != 1 || m.FlightsAdvanced != 0 || m.ForumFlights != (ledgerForumFlights{Requests: 1, Replies: 1, Dispatched: 1, Paid: 1}) {
					t.Fatal("leaving after payment lost the receipt or confirmed it before use")
				}
				*now = now.Add(time.Second)
				previous := e
				e = w.placeAIActor(actor, previous.floor, previous.x, previous.y)
				if e == nil || e == previous || r.workLedger != l || f.run.pc != 2 || f.run.flight != receipt ||
					e.char.Gold != f.gold-f.price || e.inv[slot] == nil || e.inv[slot] == ticket || e.inv[slot].ID != ticket.ID {
					t.Fatal("expected a rebuilt inventory holding the paid feather")
				}
			}
			if mode == "replacement" || mode == "replacement_after_login" {
				// Identical even by value, but not the object paid for.
				other := *e.inv[slot]
				e.inv[slot] = &other
			} else if mode == "duplicate" {
				w.addItem(e.inv, w.newItem(f.awayDef))
				_, first := w.residentScriptNamedItem(e, f.missing.Name)
				if first != ticket || w.countItem(e, ticket.ID) != 2 {
					t.Fatal("expected the original ticket followed by a second feather")
				}
				remaining = 1
			}
		} else {
			*now = now.Add(time.Second)
			w.removeAIActor(actor)
			*now = now.Add(time.Second)
			previous := e
			e = w.placeAIActor(actor, previous.floor, previous.x, previous.y)
			if e == nil || e == previous || r.workLedger != l || l.block(key) != b || b.checkpoint.run != f.run || f.run.pc != 2 ||
				task.result().Reason != assistReasonStopped || r.sharedAssist != nil || e.char.Gold != f.gold || w.contractItemCount(e, f.missing) != 0 {
				t.Fatal("leaving did not stop the unpaid order and preserve the original flight")
			}
			fresh := w.ledgerSupplyQuote(e, b, true)
			t.Logf("after re-entry: dispatched=%d debit=%d pendingTrial=%t freshGuide=%t", m.Dispatched, f.gold-e.char.Gold, old.bank.supply == old, fresh.fact.PriorStep != "")
			if old.bank.supply != nil || old.bought || old.bank.supplyTries != 1 || post.Succeeded != 1 || post.Failed != 0 ||
				post.Experience.Reliable || stats.ResumeQueued != 0 || m.FlightsPaid != 0 || fresh.attempt == nil || fresh.attempt.post != post.ID {
				t.Fatal("unpaid order left a pending trial, changed evidence or blocked fresh attribution")
			}
			if dispatch() == old || old.bank.supplyTries != 2 {
				t.Fatal("new dispatch reused the cancelled trial or reset its budget")
			}
		}
		start := *now
		for range 120 {
			step()
			if f.run.pc != 2 {
				break
			}
		}
		entry := l.find(residentTierShort, key)
		if entry == nil || entry.ID != f.entryID || r.script != f.run || f.run.pc != 3 || e.floor != destination || l.block(key) != nil {
			t.Fatal("supply did not advance the original ledger entry and run")
		}
		advanced := now.Sub(start)
		for range 3 {
			step()
		}
		t.Logf("advanced=%v debit=%d flight=%d forum=%+v witnesses=%d reliable=%t",
			advanced, f.gold-e.char.Gold, m.FlightsAdvanced, m.ForumFlights, post.Succeeded, post.Experience.Reliable)
		calls := uint64(1)
		if mode == "before_payment" {
			calls++
		}
		if m.Calls != calls || m.Dispatched != calls || m.SupplyFailed != 0 || m.SuppliesBought != 1 || m.SupplyGold != uint64(f.price) || f.gold-e.char.Gold != f.price ||
			w.contractItemCount(e, f.missing) != remaining || m.FlightsPaid != 1 || stats.ResumeQueued != 1 || stats.Resumed != 1 ||
			stats.ResumeApplied != 1 || stats.ResumeFailed != 0 || stats.ResumePending != 0 ||
			f.run.flight != nil || old.bank.supply != nil || post.Failed != 0 {
			t.Fatal("expected one purchase and one actual resume")
		}
		if mode == "original" || mode == "before_payment" {
			if m.FlightsAdvanced != 1 || m.ForumFlights != (ledgerForumFlights{Requests: calls, Replies: calls, Dispatched: calls, Paid: 1, Advanced: 1, Promoted: 1}) ||
				post.Succeeded != 2 || !post.Experience.Reliable || (mode == "before_payment" && old.bought) {
				t.Fatal("only the completed order may pay, advance and confirm the guide once")
			}
		} else if w.aiActors.spotDiag["experience:unverified:unmatched_item"] != 1 ||
			m.FlightsAdvanced != 0 || m.ForumFlights != (ledgerForumFlights{Requests: 1, Replies: 1, Dispatched: 1, Paid: 1}) ||
			post.Succeeded != 1 || post.Experience.Reliable || old.promoted || len(old.bank.supplyMemory) != 0 || !old.bank.supplyRetry.IsZero() {
			t.Fatal("an unverifiable ticket changed the paid flight or the guide")
		}
	})
}
