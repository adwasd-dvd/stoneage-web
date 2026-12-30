package world

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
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
	t.Run("planner supply generates shared script", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now, program := ledgerResident(t, w, "on")
			w.EnableExperienceScripts()
			runResidentLedgerFlight(t, w, e, now, program, true, false, nil)
			finishExperienceIntegrationFlight(w, e, now)
			if len(w.experienceScripts) != 1 {
				t.Fatal("the planner-dispatched purchase did not publish a validated script")
			}
		})
	})
}

func testResidentLedgerFlight(t *testing.T, away, returnToPoint bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		runResidentLedgerFlight(t, w, e, now, program, away, returnToPoint)
	})
}

func runResidentLedgerFlight(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, away, returnToPoint bool, throughPlanner ...func(residentLedgerSupplyQuote)) {
	t.Helper()
	runResidentLedgerFlightTo(t, w, e, now, program, 3000, away, returnToPoint, throughPlanner...)
}

func runResidentLedgerFlightTo(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, destination int, away, returnToPoint bool, throughPlanner ...func(residentLedgerSupplyQuote)) {
	t.Helper()
	runResidentLedgerFlightPlan(t, w, e, now, program, destination, away, returnToPoint, "", nil, throughPlanner...)
}

func runResidentLedgerFlightPlan(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, destination int, away, returnToPoint bool, detour string, invalidate func(*residentScriptRun), throughPlanner ...func(residentLedgerSupplyQuote)) {
	t.Helper()
	runResidentFlightChoice(t, w, e, now, program, destination, away, returnToPoint, detour, invalidate, nil, throughPlanner...)
}

type blockedLedgerFlight struct {
	home, missing        activities.ContractItem
	awayDef              *data.ItemDef
	price, gold, entryID int
	run                  *residentScriptRun
}

func interruptLedgerFlight(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, destination int, away bool, step func()) blockedLedgerFlight {
	t.Helper()
	return interruptLedgerFlightWithBag714(t, w, e, now, program, destination, away, step, &inventory{})
}

// A real listing must retain the same bag object while a new PC2 gap is made.
func interruptLedgerFlightWithBag714(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, destination int, away bool, step func(), bag *inventory) blockedLedgerFlight {
	t.Cleanup(func() {
		if w.Panics() != 0 {
			t.Error("resident flight interrupted by world panic")
		}
	})
	t.Helper()
	r := e.aiActor.resident
	e.inv = bag
	e.char.Gold = 100000
	// Keep routine gear shopping out of the purchase accounting.
	r.nextGearSupply = now.Add(time.Hour)
	_, e.char.MP = w.maxHPMP(e)
	home := activities.ContractItem{Name: "feather:2000", Count: 1}
	missing := activities.ContractItem{Name: "feather:" + strconv.Itoa(destination), Count: 1}
	homeDef, _ := w.residentScriptFeatherQuote(e, 2000)
	awayDef, price := w.residentScriptFeatherQuote(e, destination)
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
	stats := &w.aiActors.workLedgerStats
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
	wantRouting := w.aiActors.scriptHelp.Routing
	wantRouting.InterpreterRetries += residentScriptRetries - 1
	wantRouting.InterpreterItemHandbacks++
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
	if got := w.aiActors.scriptHelp.Routing; got != wantRouting {
		t.Fatalf("unexpected missing item routing %+v", got)
	}
	if b := l.block(key); b == nil || b.NeedItem.Name != missing.Name || b.NeedCount != 1 {
		t.Fatalf("the original goal did not retain its item gap: %+v", b)
	}
	if stats.ResumeQueued != 0 || stats.Resumed != 0 {
		t.Fatal("the ledger queued or resumed work before the purchase")
	}
	return blockedLedgerFlight{home, missing, awayDef, price, gold, entryID, interrupted}
}

func runResidentFlightChoice(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, destination int, away, returnToPoint bool, detour string, invalidate func(*residentScriptRun), model DialogueModel, throughPlanner ...func(residentLedgerSupplyQuote)) {
	t.Helper()
	r := e.aiActor.resident
	start := *now
	stats := &w.aiActors.workLedgerStats
	paid, advanced := stats.Model.FlightsPaid, stats.Model.FlightsAdvanced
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
	f := interruptLedgerFlight(t, w, e, now, program, destination, away, step)
	home, missing, awayDef := f.home, f.missing, f.awayDef
	price, gold, entryID, interrupted := f.price, f.gold, f.entryID, f.run
	key := "script:" + program.ID
	l := r.workLedger
	if w.residentSupplySharingEnabled() {
		// Refused starts must leave the same checkpoint available for a real purchase.
		bank := r.decision.experienceFor(e)
		remedy := residentScriptRemedy{kind: remedyBuy, count: 1, npc: e, good: shopGood{def: awayDef, price: price}}
		retry, priorTries := r.nextSupplyRetry, bank.supplyTries
		for _, busy := range []bool{false, true} {
			if busy {
				r.sharedAssist = &residentSharedAssist{}
			} else {
				r.nextSupplyRetry = now.Add(time.Minute)
			}
			if w.prepareResidentScript(e, program, remedy) || bank.supply != nil || bank.supplyTries != priorTries {
				t.Fatalf("refused supply counted as a trial (busy=%t)", busy)
			}
			r.sharedAssist = nil
			r.nextSupplyRetry = retry
		}
	}
	var fillersClosed uint64 = 1
	if len(throughPlanner) > 0 {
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
		option := facts.Supply[0].Option
		if check := throughPlanner[0]; check != nil {
			check(quotes[option])
		}
		q := &residentLedgerPlanRequest{options: []string{"keep", option}, reply: option, supply: quotes}
		if detour != "" {
			q.blocked, q.reply = true, detour
			q.options = append(q.options, detour)
		}
		var started bool
		if model != nil {
			if _, dual := model.(dualFlightModel); dual {
				// Preserve a second, independently priced checkpoint, but leave
				// lastScript pointing at the only run that can still be resumed.
				other := *program
				other.ID = "ledger-share-alt"
				other.Code = slices.Clone(program.Code)
				other.Code[2] = []string{"useitem", "feather:4000"}
				otherItem := activities.ContractItem{Name: "feather:4000", Count: 1}
				contract2 := *program.Contract
				contract2.Requires.Items = []activities.ContractItem{otherItem}
				other.Contract = &contract2
				w.aiActors.scripts[other.ID] = &other
				br := *block
				br.Key, br.Bid.Script, br.NeedItem = "script:"+other.ID, other.ID, otherItem
				run2 := *interrupted
				run2.entryID, run2.script = other.ID, &other
				cp := *br.checkpoint
				cp.run = &run2
				br.checkpoint = &cp
				br.Filler = nil
				entry2 := *l.find(residentTierShort, key)
				entry2.ID, entry2.Key, entry2.Bid = l.NextID, br.Key, &br.Bid
				l.NextID++
				l.Entries = append(l.Entries, entry2)
				l.Blocked = append(l.Blocked, br)

				otherQ := w.ledgerSupplyQuote(e, l.block(br.Key), true)
				if otherQ.fact.Option != "" || otherQ.attempt != nil || otherQ.fact.Failure != "stale_checkpoint" {
					t.Fatalf("stale checkpoint offered %s %d", otherQ.fact.Failure, otherQ.fact.Gold)
				}

				_, offers := w.residentLedgerPlanFacts(e, l, ranking, state)
				if len(offers) != 1 || offers[option].fact.Option != option {
					t.Fatal("stale flight displaced the current quote")
				}
			}
			started = dispatchSharedFlight(t, w, e, l, model, key, option)
		} else {
			started = option != "" && w.applyResidentLedgerPlan(e, l, q)
		}
		if !started {
			t.Fatalf("planner failed to start native supply: %+v ready=%t resume=%t filler=%t assist=%t busy=%t", facts.Supply, w.residentLedgerPlanReady(e, l), l.Resume != nil, w.residentWorkFillerPending(e), r.sharedAssist != nil, e.busy())
		}
		if detour != "" {
			if l.planner.revisit == nil || e.char.Gold != gold || stats.Model.Dispatched != 1 || stats.Model.SuppliesBought != 0 || r.intent.Goal != "quest" {
				t.Error("alternative must start first without spending")
				return
			}
		} else if block.Filler == nil {
			fillersClosed = 0
		}
	}
	if invalidate != nil {
		for range 100 {
			if r.sharedAssist != nil {
				break
			}
			step()
		}
		if r.sharedAssist == nil || r.sharedAssist.care != careSupply || e.char.Gold != gold {
			t.Error("expected bound supply before checkout")
			return
		}
		invalidate(interrupted)
		runResidentSupply(t, w, e)
		if e.char.Gold != gold || w.contractItemCount(e, missing) != 0 || stats.ResumeQueued != 0 || r.decision.experience.supply != nil || l.planner.revisit != nil {
			t.Error("invalidated order paid, resumed or remained armed")
		}
		return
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
	if len(throughPlanner) > 0 && detour == "" {
		paid++
	}
	if stats.Model.FlightsPaid != paid || stats.Model.FlightsAdvanced != advanced {
		t.Fatalf("paid=%d want %d, advanced before use=%d", stats.Model.FlightsPaid, paid, stats.Model.FlightsAdvanced)
	}
	if l.Resume == nil || l.Resume.Entry != entryID || l.Resume.Key != key ||
		stats.FillersClosed != fillersClosed || stats.ResumeQueued != 1 || stats.Resumed != 0 {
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
	if r.script != interrupted || r.script.entryID != program.ID || r.script.pc != 3 || e.floor != destination {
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
	if len(throughPlanner) > 0 && detour == "" {
		advanced++
	}
	if stats.Model.FlightsPaid != paid || stats.Model.FlightsAdvanced != advanced || interrupted.flight != nil {
		t.Fatalf("flight advanced=%d want %d", stats.Model.FlightsAdvanced, advanced)
	}
	fromQueue, fromCurrent := resumed.Sub(queued), resumed.Sub(current)
	const window = 600 * time.Second // Both #689 windows include the deadline.
	if resumed.IsZero() || resumed.Before(current) || fromQueue > window || fromCurrent > window {
		t.Fatalf("resume outside simulation windows: queue=%v current=%v", fromQueue, fromCurrent)
	}
	t.Logf("feather cost %d; controlled simulation offsets: queued=%v current=%v resumed=%v queue-to-resume=%v current-to-resume=%v",
		price, queued.Sub(start), current.Sub(start), resumed.Sub(start), fromQueue, fromCurrent)
}

func finishExperienceIntegrationFlight(w *World, e *entity, now *time.Time) {
	for range 60 {
		if e.aiActor.resident.script == nil {
			return
		}
		*now = now.Add(time.Second)
		w.stepResidentScript(e)
	}
}

func TestResidentLedgerRevisitAfterQuest(t *testing.T) {
	t.Run("experience checkout", func(t *testing.T) { testLedgerQuestDetour(t, false, true) })
	t.Run("experience expired on walk", func(t *testing.T) { testLedgerQuestDetour(t, true, true) })
	t.Run("resume", func(t *testing.T) { testLedgerQuestDetour(t, false, false) })
	t.Run("expired on walk", func(t *testing.T) { testLedgerQuestDetour(t, true, false) })
}
func testLedgerQuestDetour(t *testing.T, expireOnWalk, experience bool) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		if experience {
			w.EnableExperienceScripts()
		}
		p.RunMinutes = 5
		runResidentLedgerFlight(t, w, e, now, p, true, false, nil)
		finishExperienceIntegrationFlight(w, e, now)
		*now = now.Add(20 * time.Minute)
		w.warpForAny(e, fishingVillage, 91, 90, false)
		w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
		var invalidate func(*residentScriptRun)
		if expireOnWalk {
			invalidate = func(run *residentScriptRun) { run.expires = *now }
		}
		runResidentLedgerFlightPlan(t, w, e, now, p, 3000, true, false, "action/quest/adult-rite/", invalidate, func(offer residentLedgerSupplyQuote) {
			l := e.aiActor.resident.workLedger
			b := l.block(offer.fact.Work)
			if !w.revisitableSupply(offer) || b == nil {
				t.Error("missing known supply")
				return
			}
			check := func(reason string) {
				t.Helper()
				l.planner.revisit = &offer
				state := w.residentDecisionState(e)
				if w.revisitLedgerSupply(e, l, residentBid{Goal: "quest"}, state) || l.planner.revisit != nil || b.filling(*now) || e.aiActor.resident.sharedAssist != nil {
					t.Errorf("revisited invalid gap: %s", reason)
				}
			}
			gold := e.char.Gold
			e.char.Gold = 0
			check("cash")
			e.char.Gold = gold
			run := b.checkpoint.run
			expiry := run.expires
			run.expires = *now
			check("expired")
			run.expires = expiry
			title := p.Title
			p.Title += "改"
			check("revision")
			p.Title = title
			post := w.aiActors.bbs.posts[0]
			post.Failed = 2
			check("contradiction")
			post.Failed = 0
			floor := b.checkpoint.floor
			b.checkpoint.floor++
			check("map")
			b.checkpoint.floor = floor
		})
		stats := w.aiActors.workLedgerStats
		if expireOnWalk {
			return
		}
		if experience && w.experienceUsage.Resident.Purchased != 1 {
			t.Errorf("expected one experience checkout: %+v", w.experienceUsage)
		}
		if stats.Model.SuppliesBought != 0 || stats.Model.SupplyGold != 0 || stats.Model.Dispatched != 1 || stats.Resumed != 1 || e.aiActor.resident.workLedger.planner.revisit != nil {
			t.Errorf("native resumption attributed to planner or not consumed: %+v", stats.Model)
		}
	})
}

func TestResidentLedgerDirectCheckout(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	for _, mode := range []string{"counterexample", "experience", "expired", "another counterexample", "wider price range", "overflow with both warnings"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			checked := false
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				if err := w.EnableResidentBBS(); err != nil {
					t.Error(err)
					return
				}
				if mode == "experience" {
					w.EnableExperienceScripts()
				}
				p.RunMinutes = 5
				runResidentLedgerFlightTo(t, w, e, now, p, 5000, true, false, nil)
				finishExperienceIntegrationFlight(w, e, now)
				post := w.aiActors.bbs.posts[0]
				overflow := mode == "overflow with both warnings"
				wantVotes := 1
				extra := &entity{aiActor: &aiActorProfile{key: "extra"}}
				if overflow {
					wantVotes = residentBBSRing
					for i := 1; i < wantVotes; i++ {
						witness := &entity{aiActor: &aiActorProfile{key: "witness-" + strconv.Itoa(i)}}
						w.recordResidentSupplyWitness(witness, post, ResidentBBSResultGood, post.Experience.MaxCost)
					}
					w.recordResidentSupplyWitness(extra, post, ResidentBBSResultFail, post.Experience.MaxCost)
					w.recordResidentSupplyWitness(extra, post, ResidentBBSResultGood, post.Experience.MaxCost+1)
				} else if mode == "another counterexample" {
					post.Failed = 2
				} else if mode == "wider price range" {
					w.recordResidentSupplyWitness(e, post, ResidentBBSResultGood, post.Experience.MaxCost+1)
				}
				*now = now.Add(20 * time.Minute)
				w.warpForAny(e, fishingVillage, 91, 90, false)
				w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
				runResidentLedgerFlightPlan(t, w, e, now, p, 5000, true, false, "", func(run *residentScriptRun) {
					task := e.aiActor.resident.sharedAssist.task
					if (task.experienceScript != nil) != (mode == "experience") || task.care.supply.lines[0].ledgerOrder == nil {
						t.Error("wrong route or missing order at checkout")
					}
					if overflow {
						order := task.care.supply.lines[0].ledgerOrder
						if order == nil || order.attempt == nil {
							t.Error("missing bound trial")
							return
						}
						// Only the underlying range changes while walking to the counter.
						maxCost := post.Experience.MaxCost + 1
						w.recordResidentSupplyWitness(extra, post, ResidentBBSResultGood, maxCost)
						fresh := residentLedgerSupplyQuote{attempt: order.attempt}
						w.addLedgerSupplyEvidence(&fresh)
						caution := order.fact.ForumCaution
						if !strings.Contains(caution, "数量未减少") || !strings.Contains(caution, "异价") ||
							fresh.fact.ForumCaution != caution || post.Experience.MaxCost != maxCost || post.Failed != 1 {
							t.Error("expected wider range with unchanged warnings")
						}
					} else if mode == "expired" {
						run.expires = *now
					} else if mode == "wider price range" {
						w.recordResidentSupplyWitness(e, post, ResidentBBSResultGood, post.Experience.MaxCost+1)
					} else {
						post.Failed++
					}
					checked = true
				}, func(q residentLedgerSupplyQuote) {
					if q.fact.PersonalStep == "" || (q.fact.ForumCaution != "") != (overflow || mode == "another counterexample" || mode == "wider price range") {
						t.Error("unexpected initial evidence")
					}
				})
				stats := w.aiActors.workLedgerStats
				if stats.Model.SuppliesBought != 0 || stats.Model.SupplyGold != 0 || stats.Resumed != 0 || post.Succeeded != wantVotes || w.experienceUsage.Resident.Purchased != 0 {
					t.Error("invalidated checkout recorded a purchase or resume")
				}
			})
			if !checked || w.Panics() != 0 {
				t.Fatal("checkout was not exercised")
			}
		})
	}
}

func TestResidentLedgerCheckoutWithoutForumTrial(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	for _, mode := range []string{"disabled", "cooldown", "limit", "valid"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			checked := false
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				if mode != "disabled" {
					if err := w.EnableResidentBBS(); err != nil {
						t.Fatal(err)
					}
				}
				bank := e.aiActor.resident.decision.experienceFor(e)
				if mode == "cooldown" {
					bank.supplyRetry = now.Add(time.Hour)
				}
				if mode == "limit" || mode == "valid" {
					bank.supplyTries = residentSupplyExperienceAttempts
					bank.supplyWindow = now.Add(time.Hour)
				}
				before := bank.supplyTries
				p.RunMinutes = 5
				var invalidate func(*residentScriptRun)
				if mode != "valid" {
					invalidate = func(run *residentScriptRun) {
						if mode == "disabled" {
							// Simulate a checkpoint in the outskirts with checkout
							// inside the village. Only the matched pair is valid.
							r := e.aiActor.resident
							line := r.sharedAssist.task.care.supply.lines[0]
							order := *line.ledgerOrder
							line.ledgerOrder = &order
							c := r.workLedger.block(order.fact.Work).checkpoint
							original := c.floor
							c.floor = fishingOutskirts
							if w.validLedgerCheckout(e, line) {
								t.Error("changed return floor authorized")
							}
							order.originFloor = c.floor
							if !w.validLedgerCheckout(e, line) || c.valid(e, p, *now) {
								t.Error("checkout floor confused with script resume floor")
							}
							c.floor = original
						}
						run.expires = *now
					}
				}
				runResidentLedgerFlightPlan(t, w, e, now, p, 5000, true, false, "", invalidate, func(q residentLedgerSupplyQuote) {
					if q.attempt != nil {
						t.Error("unexpected trial")
					}
				})
				if bank.supplyTries != before || bank.supply != nil || len(bank.supplyMemory) != 0 {
					t.Error("ordinary checkout charged as a trial")
				}
				checked = true
			})
			if !checked || w.Panics() != 0 {
				t.Fatal("checkout incomplete")
			}
		})
	}
}

func TestResidentLedgerFlightRejectsStaleReceipt(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		l := w.ensureResidentWorkLedger(e)
		key := "script:" + p.ID
		entry := l.add(residentWorkEntry{Tier: residentTierShort, Key: key, Status: residentWorkActive}, &w.aiActors.workLedgerStats)
		e.inv = &inventory{}
		e.char.Gold = 100000
		def, _ := w.residentScriptFeatherQuote(e, 5000)
		if def == nil {
			t.Fatal("missing ticket")
		}
		item := w.newItem(def)
		w.addItem(e.inv, item)
		const name = "feather:5000"
		p.Code = [][]string{{"useitem", name}}
		run := &residentScriptRun{entryID: p.ID, residentScriptFrame: residentScriptFrame{script: p}, expires: now.Add(time.Minute)}
		e.aiActor.resident.script = run
		receipt := ledgerFlightReceipt{run: run, ledger: l, life: residentExperienceLifeOf(e), entry: entry.ID, work: key, revision: residentSupplyRevision(p), frame: run.residentScriptFrame, origin: e.floor, ticket: item, travel: TravelFact{ItemID: def.ID, Destination: 5000}}
		for _, mode := range []string{"life", "entry", "floor", "revision", "step", "new run", "replacement", "valid"} {
			f := receipt
			switch mode {
			case "life":
				f.life.trans++
			case "entry":
				f.entry++
			case "floor":
				f.origin++
			case "revision":
				f.revision = "obsolete"
			case "step":
				f.frame.pc++
			case "new run":
				clone := *run
				f.run = &clone
			case "replacement":
				f.ticket = w.newItem(def)
			}
			run.flight = &f
			if got := w.takeLedgerFlight(e, run, name); (got != nil) != (mode == "valid") || run.flight != nil || w.takeLedgerFlight(e, run, name) != nil {
				t.Errorf("receipt binding: %s", mode)
			}
		}
		run.advance()
		w.confirmLedgerFlight(e, run, &receipt)
		if w.aiActors.workLedgerStats.Model.FlightsAdvanced != 0 {
			t.Error("cursor alone counted as arrival")
		}
	})
}

// Exercise the same payment, arrival, step and forum receipt assertions
// as the single-checkpoint case with a competing stale ticket (#2187).
type dualFlightModel struct{ ledgerPlannerTestModel }

func TestResidentSharedFlightDualCheckpoint(t *testing.T) {
	const current = "action/supply/script:ledger-share-test"
	const stale = "action/supply/script:ledger-share-alt"
	m := dualFlightModel{ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/supply/script:ledger-share-test"}`}}
	checkSharedFlightModelChoice(t, m)
	select {
	case obs := <-m.input:
		if obs.LedgerPlanFacts == nil || len(obs.LedgerPlanFacts.Supply) != 2 || !slices.Contains(obs.Options, current) || slices.Contains(obs.Options, stale) {
			t.Fatal("unexpected model choices", obs.Options)
		}
		valid, diagnosed := false, false
		for _, f := range obs.LedgerPlanFacts.Supply {
			if f.Work == "script:ledger-share-alt" {
				diagnosed = f.Option == "" && f.Resume == nil && f.Failure == "stale_checkpoint"
			}
			if f.Option == current {
				valid = f.Resume != nil && f.Resume.Step == 3 && f.Gold == 7500 && f.TravelQuote.Destination == 5000
			}
		}
		if !valid || !diagnosed {
			t.Fatalf("current=%v stale diagnostic=%v", valid, diagnosed)
		}
	default:
		t.Fatal("no model observation")
	}
}
