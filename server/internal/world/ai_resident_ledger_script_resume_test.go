package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentLedgerItemFillerRequiresContractShortfall(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		e.inv = &inventory{}
		program.Floor = e.floor
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		r.lastScript, r.lastScriptUntil = program.ID, now.Add(time.Minute)
		key := "script:" + program.ID
		item := activities.ContractItem{Name: "feather:3000", Count: 1}
		r.workLedger.Blocked = []residentWorkBlock{{
			Key: key, Reason: residentBlockItem, NeedItem: item, NeedCount: 1,
			Filler: &residentWorkFiller{Key: key, Until: now.Add(time.Minute)},
		}}
		program.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}}).Contract
		if !w.residentScriptReady(e, program) {
			t.Fatal("the booked supply order should be ready")
		}
		// A runtime item gap alone must not let a fully prepared script restart.
		program.Contract = contractProgram(e, activities.ContractRequires{}).Contract
		if w.residentScriptReady(e, program) {
			t.Fatal("a satisfied contract bypassed script cooldown before resume")
		}
	})
}

func TestResidentLedgerBuysMissingFeatherAndContinuesScript(t *testing.T) {
	t.Run("same map", func(t *testing.T) { testResidentLedgerFlight(t, false, false) })
	t.Run("away from start", func(t *testing.T) { testResidentLedgerFlight(t, true, false) })
	t.Run("return to waypoint", func(t *testing.T) { testResidentLedgerFlight(t, true, true) })
}

func testResidentLedgerFlight(t *testing.T, away, returnToPoint bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		runResidentLedgerFlight(t, w, e, now, program, away, returnToPoint)
	})
}

func runResidentLedgerFlight(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, away, returnToPoint bool) {
	t.Helper()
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
	if away && !w.warpForAny(e, 3000, 94, 97, false) {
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
	successes := w.aiActors.spotDiag["experience:exploration:good"] + w.aiActors.spotDiag["experience:shared:good"]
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
	if e.floor != 2000 || program.Starts(e.floor) == away || r.script == nil || r.script.pc != 2 || w.contractItemCount(e, home) != 0 {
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
	for range 120 {
		if l.Resume != nil {
			break
		}
		step()
	}
	if count := w.contractItemCount(e, missing); count != 1 || e.char.Gold != gold-price {
		t.Fatalf("expected one purchased feather and a debit of %d, got count=%d debit=%d (fillers=%d, queued=%d)", price, count, gold-e.char.Gold, stats.Fillers, stats.ResumeQueued)
	}
	if l.Resume == nil || l.Resume.Entry != entryID || l.Resume.Key != key ||
		stats.FillersClosed != 1 || stats.ResumeQueued != 1 || stats.Resumed != 0 {
		t.Fatalf("expected one completed filler and one pending resume for the original entry: resume=%+v stats=%+v", l.Resume, stats)
	}
	if successes != w.aiActors.spotDiag["experience:exploration:good"]+w.aiActors.spotDiag["experience:shared:good"] {
		t.Fatal("buying the item credited an original step that had not run")
	}
	if away {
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
	}
	// Model a saved walk instruction followed by a detour to the shop.
	if returnToPoint {
		for _, dx := range []int{4, -4, 3, -3} {
			goal := aiWaypoint{x: e.x + dx, y: e.y}
			if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 8)) != 0 {
				interrupted.lastFloor = e.floor
				interrupted.lastPoint = activities.Point{goal.x, goal.y}
				break
			}
		}
		if interrupted.lastFloor != e.floor {
			t.Fatal("no reachable waypoint near shop")
		}
	}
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
	if returnToPoint {
		if r.script != interrupted || interrupted.pc != 2 || w.contractItemCount(e, missing) != 1 {
			t.Fatal("resumed flight consumed the feather before returning to the waypoint")
		}
		for range 30 {
			if interrupted.pc != 2 {
				break
			}
			step()
		}
	}
	if r.script != interrupted || r.script.entryID != program.ID || r.script.pc != 3 || e.floor != 3000 {
		t.Fatalf("the original script did not advance past the blocked flight: floor=%d run=%+v", e.floor, r.script)
	}
	for range 3 {
		step()
	}
	if x := l.find(residentTierShort, key); x == nil || x.ID != entryID || x.Status != residentWorkActive ||
		w.contractItemCount(e, missing) != 0 || w.contractItemCount(e, home) != 0 || e.char.Gold != gold-price ||
		stats.ResumeQueued != 1 || stats.Resumed != 1 || stats.ResumeFailed != 0 || l.Resume != nil || len(l.ResumeNext) != 0 {
		t.Fatalf("expected one debit, one consumption and one resume of the original entry: stats=%+v", stats)
	}
	fromQueue, fromCurrent := resumed.Sub(queued), resumed.Sub(current)
	const window = 600 * time.Second // Both #689 windows include the deadline.
	if resumed.IsZero() || resumed.Before(current) || fromQueue > window || fromCurrent > window {
		t.Fatalf("resume outside simulation windows: queue=%v current=%v", fromQueue, fromCurrent)
	}
	t.Logf("feather cost %d; controlled simulation offsets: queued=%v current=%v resumed=%v queue-to-resume=%v current-to-resume=%v",
		price, queued.Sub(start), current.Sub(start), resumed.Sub(start), fromQueue, fromCurrent)
}
