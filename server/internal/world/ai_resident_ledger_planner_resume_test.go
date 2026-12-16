package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentLedgerPlannerSuppliesMissingFeatherAndContinuesScript(t *testing.T) {
	t.Run("purchase", func(t *testing.T) { testPlannerFlight(t, 0) })
	t.Run("supplied_while_walking", func(t *testing.T) { testPlannerFlight(t, 3000) })
	t.Run("wrong_feather_while_walking", func(t *testing.T) { testPlannerFlight(t, 2000) })
}

func testPlannerFlight(t *testing.T, giftFloor int) {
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
		w.EnableResidentLedgerModel()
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
		q := &residentLedgerPlanRequest{options: []string{"keep", option}, reply: option, supply: quotes}
		if option == "" || !w.applyResidentLedgerPlan(e, l, q) {
			t.Fatalf("planner failed to start native supply: %+v ready=%t resume=%t filler=%t assist=%t busy=%t", facts.Supply, w.residentLedgerPlanReady(e, l), l.Resume != nil, w.residentWorkFillerPending(e), r.sharedAssist != nil, e.busy())
		}
		if block.Filler == nil {
			fillersClosed = 0
		}
		wantDebit, wantBought := price, uint64(1)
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
		fromQueue, fromCurrent := resumed.Sub(queued), resumed.Sub(current)
		const window = 600 * time.Second // Both #689 windows include the deadline.
		if resumed.IsZero() || resumed.Before(current) || fromQueue > window || fromCurrent > window {
			t.Fatalf("resume outside simulation windows: queue=%v current=%v", fromQueue, fromCurrent)
		}
		t.Logf("controlled simulation offsets: queued=%v current=%v resumed=%v queue-to-resume=%v current-to-resume=%v",
			queued.Sub(start), current.Sub(start), resumed.Sub(start), fromQueue, fromCurrent)
	})
}
