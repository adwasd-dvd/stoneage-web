package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentLedgerPlannerSuppliesMissingFeatherAndContinuesScript(t *testing.T) {
	t.Run("purchase", func(t *testing.T) { testPlannerFlight(t, 0, "") })
	t.Run("supplied_while_walking", func(t *testing.T) { testPlannerFlight(t, 3000, "") })
	t.Run("wrong_feather_while_walking", func(t *testing.T) { testPlannerFlight(t, 2000, "") })
}

func TestResidentLedgerQuoteTiming(t *testing.T) {
	for _, timing := range []string{"rules", "immediate", "deferred"} {
		t.Run(timing, func(t *testing.T) { testPlannerFlight(t, 0, timing) })
	}
}

func testPlannerFlight(t *testing.T, giftFloor int, timing string) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.inv = &inventory{}
		e.char.Gold = 100000
		// Keep routine gear shopping out of the purchase accounting.
		r.nextGearSupply = now.Add(time.Hour)
		_, e.char.MP = w.maxHPMP(e)
		home := activities.ContractItem{Name: "feather:2000", Count: 1}
		missing := activities.ContractItem{Name: "feather:3000", Count: 1}
		homeDef, _ := w.residentScriptFeatherQuote(e, 2000)
		awayDef, price := w.residentScriptFeatherQuote(e, 3000)
		if homeDef == nil || awayDef == nil || price <= 0 {
			t.Fatal("the fixture needs ordinary feathers sold in the fishing village")
		}
		w.addItem(e.inv, w.newItem(homeDef))
		w.addItem(e.inv, w.newItem(awayDef))
		if !w.warpForAny(e, 3000, 94, 97, false) {
			t.Fatal("cannot reach departure village")
		}
		// The consumed first feather is the checkpoint. Re-entering the script
		// must skip that action and proceed with the flight that was blocked.
		program.Floor = e.floor
		program.Code = [][]string{
			{"ifitem", home.Name, "=", "0", "+2"},
			{"useitem", home.Name},
			{"useitem", missing.Name},
			{"delay", "30000"},
			{"end"},
		}
		program.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{missing}}).Contract
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{
			e.floor: {{program: program, anchor: activities.Point{e.x, e.y}, trial: true}},
		}
		start := *now
		stats := &w.aiActors.workLedgerStats
		var queued, resumed time.Time
		step := func() {
			*now = now.Add(time.Second)
			w.stepAIActors(*now, true, true, false)
			// Sample the first counter transitions on the simulation clock.
			if stats.ResumeQueued != 0 && queued.IsZero() {
				queued = *now
			}
			if stats.Resumed != 0 && resumed.IsZero() {
				resumed = *now
			}
		}
		// Initialize observation, then arrange for the fixture program to be
		// the work in progress before the inventory interruption.
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, program)
		step()
		key := "script:" + program.ID
		l := r.workLedger
		entry := l.find(residentTierShort, key)
		if entry == nil {
			t.Fatal("the original program was not booked")
		}
		entryID := entry.ID
		if e.floor != 2000 || program.Starts(e.floor) || r.script == nil || r.script.pc != 2 || w.contractItemCount(e, home) != 0 {
			t.Fatal("the first flight did not consume its feather and reach the second flight")
		}

		// Remove the second feather after the first native action.
		slot, item := w.residentScriptNamedItem(e, missing.Name)
		if item == nil {
			t.Fatal("the second feather was missing before the interruption")
		}
		e.inv[slot] = nil
		gold := e.char.Gold
		step()
		if r.script == nil || r.script.pc != 2 || r.script.retryReason == "" {
			t.Fatal("the interpreter did not stop on the missing feather")
		}
		interrupted := r.script
		for range 30 {
			if r.script == nil {
				break
			}
			step()
		}
		if r.script != nil || interrupted.retries != residentScriptRetries {
			t.Fatalf("expected the interpreter to hand back after %d retries, got %d", residentScriptRetries, interrupted.retries)
		}
		if b := l.block(key); b == nil || b.NeedItem.Name != missing.Name || b.NeedCount != 1 {
			t.Fatalf("the original goal did not retain its item gap: %+v", b)
		}
		if stats.ResumeQueued != 0 || stats.Resumed != 0 {
			t.Fatal("the ledger queued or resumed work before the purchase")
		}
		var fillersClosed uint64 = 1
		if timing != "rules" {
			w.EnableResidentLedgerModel()
		}
		// The ordinary filler already had an opportunity. A fresh quote
		// can now close this same episode through the shared executor.
		block := l.block(key)
		if block.Filler != nil {
			// Model an earlier filler whose opportunity elapsed.
			block.Filler.Until = *now
		}
		block.Fill = true
		e.char.Points = 0
		state := w.residentDecisionState(e)
		ranking := w.residentLedgerPlanRanking(e, state)
		facts, quotes := w.residentLedgerPlanFacts(e, l, ranking, state)
		if len(facts.Supply) != 1 {
			t.Fatal("expected one native supply option")
		}
		option := facts.Supply[0].Option
		wantDebit, wantBought := price, uint64(1)
		decision := *now
		if timing != "" {
			offer := quotes[option]
			if option == "" || offer.run != interrupted || offer.pc != 2 || offer.fact.Gold != price || offer.fact.ItemID != awayDef.ID {
				t.Fatal("expected the same second-flight quote before the gift")
			}
			checkFlightQuoteTiming(t, w, e, now, block, offer, timing)
			wantDebit, wantBought = 0, 0
		} else {
			q := &residentLedgerPlanRequest{options: []string{"keep", option}, reply: option, supply: quotes}
			if option == "" || !w.applyResidentLedgerPlan(e, l, q) {
				t.Fatalf("planner failed to start native supply: %+v ready=%t resume=%t filler=%t assist=%t busy=%t", facts.Supply, w.residentLedgerPlanReady(e, l), l.Resume != nil, w.residentWorkFillerPending(e), r.sharedAssist != nil, e.busy())
			}
		}
		if block.Filler == nil {
			fillersClosed = 0
		}
		wantHome := 0
		if giftFloor != 0 {
			x, y := e.x, e.y
			for range 120 {
				step()
				if e.x != x || e.y != y || r.sharedAssist == nil {
					break
				}
			}
			if (e.x == x && e.y == y) || r.sharedAssist == nil || e.char.Gold != gold || w.contractItemCount(e, missing) != 0 {
				t.Fatal("expected movement before the purchase")
			}
			switch giftFloor {
			case 3000:
				w.addItem(e.inv, w.newItem(awayDef))
				wantDebit, wantBought = 0, 0
			case 2000:
				// A fresh start would consume this feather again at pc 1.
				w.addItem(e.inv, w.newItem(homeDef))
				wantHome = 1
				if w.contractItemCount(e, home) != 1 || w.contractItemCount(e, missing) != 0 {
					t.Fatal("the gift should leave the original flight blocked")
				}
			default:
				t.Fatalf("unexpected gift destination %d", giftFloor)
			}
		}
		for range 120 {
			if l.Resume != nil {
				break
			}
			step()
		}
		if count := w.contractItemCount(e, missing); count != 1 || e.char.Gold != gold-wantDebit {
			t.Fatalf("expected one feather and a debit of %d, got count=%d debit=%d (fillers=%d, queued=%d)", wantDebit, count, gold-e.char.Gold, stats.Fillers, stats.ResumeQueued)
		}
		if l.Resume == nil || l.Resume.Entry != entryID || l.Resume.Key != key ||
			stats.FillersClosed != fillersClosed || stats.ResumeQueued != 1 || stats.Resumed != 0 {
			t.Fatalf("expected one completed filler and one pending resume for the original entry: resume=%+v stats=%+v", l.Resume, stats)
		}
		if !program.Starts(e.floor) && len(w.aiActors.scriptStarts[e.floor]) != 0 {
			t.Fatal("unexpected script entrance")
		}
		if _, blocked := w.residentScriptPreparation(e, program); blocked == nil || blocked.Kind != shortfallStart {
			t.Fatal("fresh start should still require its entry map")
		}
		c := l.Resume.checkpoint
		if c == nil || c.run != interrupted {
			t.Fatal("lost interrupted run")
		}
		c.floor = program.Floor
		if w.residentScriptReady(e, program) {
			t.Fatal("checkpoint allowed on wrong map")
		}
		c.floor = e.floor
		expires := interrupted.expires
		interrupted.expires = *now
		if w.residentScriptReady(e, program) {
			t.Fatal("expired checkpoint was ready")
		}
		interrupted.expires = expires
		current := l.Resume.Since
		if queued.IsZero() || current.Before(queued) || current.After(*now) || len(l.ResumeNext) != 0 {
			t.Fatalf("invalid queue/current times: queued=%v current=%v now=%v", queued, current, *now)
		}
		for range 120 {
			if r.script != nil {
				break
			}
			step()
		}
		if r.script != interrupted || r.script.entryID != program.ID || r.script.pc != 3 || e.floor != 3000 {
			t.Fatalf("the original script did not advance past the blocked flight: floor=%d run=%+v", e.floor, r.script)
		}
		if timing != "" {
			if queued.Sub(decision) != 5*time.Second || resumed.Sub(decision) != 6*time.Second || !now.Equal(resumed) {
				t.Fatalf("unexpected queue/resume/advance offsets: %v/%v/%v", queued.Sub(decision), resumed.Sub(decision), now.Sub(decision))
			}
			t.Logf("price=%d calls=%d stale=%d dispatched=%d debit=%d queued=%v resumed=%v advanced=%v",
				price, stats.Model.Calls, stats.Model.Stale, stats.Model.Dispatched, gold-e.char.Gold,
				queued.Sub(decision), resumed.Sub(decision), now.Sub(decision))
		}
		for range 3 {
			step()
		}
		if x := l.find(residentTierShort, key); x == nil || x.ID != entryID || x.Status != residentWorkActive ||
			w.contractItemCount(e, missing) != 0 || w.contractItemCount(e, home) != wantHome || e.char.Gold != gold-wantDebit ||
			stats.ResumeQueued != 1 || stats.Resumed != 1 || stats.ResumeFailed != 0 || l.Resume != nil || len(l.ResumeNext) != 0 {
			t.Fatalf("expected correct spending, one consumption and one resume of the original entry: stats=%+v", stats)
		}
		if m := stats.Model; m.SuppliesBought != wantBought || m.SupplyGold != uint64(wantDebit) || m.SupplyFailed != 0 || r.sharedAssist != nil {
			t.Fatalf("unexpected supply settlement: %+v", m)
		}
		if timing != "" {
			m := stats.Model
			if m.Calls != m.StaleAfterCallback.SupplyQuote || m.Dispatched != 0 || m.DispatchFailed != 0 || m.FlightsPaid != 0 || m.FlightsAdvanced != 0 ||
				l.planner.pending != nil || stats.ResumeInherited != 0 || stats.ResumeApplied != 1 {
				t.Fatalf("unexpected work after the gift: calls=%d dispatch=%d paid=%d advanced=%d applied=%d",
					m.Calls, m.Dispatched, m.FlightsPaid, m.FlightsAdvanced, stats.ResumeApplied)
			}
		}
		fromQueue, fromCurrent := resumed.Sub(queued), resumed.Sub(current)
		const window = 600 * time.Second // Both #689 windows include the deadline.
		if resumed.IsZero() || resumed.Before(current) || fromQueue > window || fromCurrent > window {
			t.Fatalf("resume outside simulation windows: queue=%v current=%v", fromQueue, fromCurrent)
		}
		t.Logf("controlled simulation offsets: queued=%v current=%v resumed=%v queue-to-resume=%v current-to-resume=%v",
			queued.Sub(start), current.Sub(start), resumed.Sub(start), fromQueue, fromCurrent)
	})
	if w.Panics() != 0 {
		t.Fatal("panic in flight fixture")
	}
}

// Hold the same world tick in all three arms. The gift arrives four
// simulated seconds later, before either the reply or the budget retry
// reaches the planner. No shop, script or ledger step runs in between.
func checkFlightQuoteTiming(t *testing.T, w *World, e *entity, now *time.Time, block *residentWorkBlock, offer residentLedgerSupplyQuote, timing string) {
	t.Helper()
	l := e.aiActor.resident.workLedger
	p := &l.planner
	stats := &w.aiActors.workLedgerStats.Model
	due := now.Add(4 * time.Second)
	gold := e.char.Gold
	option := offer.fact.Option
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + option + `"}`}
	brain := NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
	defer w.UseAIActorBrain(w.aiActors.brain)
	w.UseAIActorBrain(brain)
	if timing == "deferred" {
		for _, ring := range [][]time.Time{brain.stallCalls[:], brain.planningCalls[:]} {
			for i := range ring {
				ring[i] = due.Add(-aiModelWindow)
			}
		}
	}
	// Inject just the blocked event and its identity, not a new life.
	if timing != "rules" {
		p.queue(ledgerPlanBlocked, *now)
		p.triggers = map[string]ledgerGapIdentity{block.Key: ledgerGapOf(block)}
	}
	if w.stepResidentLedgerPlanner(e) {
		t.Fatal("supply started without a reply")
	}
	q := p.pending
	if timing == "immediate" {
		if q == nil || stats.Calls != 1 || stats.Blocked != 1 || q.supply[option].run != offer.run {
			t.Fatal("missing blocked request for the interrupted flight")
		}
		select {
		case brain.decisions <- struct{}{}:
			<-brain.decisions
		case <-time.After(10 * time.Second):
			t.Fatal("planner did not release its slot")
		}
		select {
		case input := <-model.input:
			if input.LedgerPlanFacts == nil || len(input.LedgerPlanFacts.Supply) != 1 ||
				!slices.Contains(input.Options, option) || !slices.Contains(input.Options, "keep") {
				t.Fatal("missing flight choices")
			}
			f := input.LedgerPlanFacts.Supply[0]
			if f.Work != block.Key || f.Option != option || f.ItemID != offer.fact.ItemID || f.Gold != offer.fact.Gold ||
				f.Have != 0 || f.Need != 1 || f.TravelQuote.Destination != 3000 {
				t.Fatal("model did not receive the original fare and gap")
			}
		default:
			t.Fatal("missing planner observation")
		}
	} else if q != nil || stats.Calls != 0 {
		t.Fatal("unexpected initial request")
	}
	if timing == "deferred" && (stats.BudgetWaits != 1 || p.gapRetry == nil || !p.next.Equal(due)) {
		t.Fatal("missing budget retry at gift time")
	}
	*now = due
	w.addItem(e.inv, w.newItem(w.game.Items[offer.fact.ItemID]))
	if !w.residentWorkGapClosed(e, block) || q != nil && q.replied {
		t.Fatal("gift must close the gap before the callback")
	}
	w.drain()
	if q != nil && (!q.replied || q.reply != option) {
		t.Fatal("expected the quoted choice before revalidation")
	}
	if w.stepResidentLedgerPlanner(e) || p.pending != nil || p.gapRetry != nil || p.events != 0 ||
		stats.Dispatched != 0 || stats.BudgetSent != 0 || e.char.Gold != gold || e.aiActor.resident.sharedAssist != nil {
		t.Fatal("resolved gap started or retained work")
	}
	var stale uint64
	if timing == "immediate" {
		stale = 1
	}
	if stats.Calls != stale || stats.Stale != stale || stats.StaleAfterCallback != (ledgerStaleReasons{SupplyQuote: stale}) {
		t.Fatalf("calls=%d stale=%d after callback=%+v", stats.Calls, stats.Stale, stats.StaleAfterCallback)
	}
}
