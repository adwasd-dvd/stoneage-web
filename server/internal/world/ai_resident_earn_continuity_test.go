package world

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// This is a preflight interruption at PC 0 of the native island-entry script,
// not rehabilitation of a serialized interpreter checkpoint. After the one
// selected dispatch creates the shortfall, the test only ticks the same
// resident, resolves its fights, and (in injected controls) jumps the clock.
type continuityOrder2178 uint8

const (
	continuityLive2178 continuityOrder2178 = iota
	continuityExpireBeforeRelease2178
	continuityExpireDuringReturn2178
	continuityRevokeDuringReturn2178
	continuityClinicBoundary2178
	continuityNaturalExpiry2178
)

func TestResidentFullBagFareContinuity2178(t *testing.T) {
	// setup ordinarily skips missing data; this required replay must not
	// turn that into a green run with both named cases absent.
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatal("required isolated game data unavailable; replay not run")
	}
	// Reproduce the original red on the same live_order path and assertions:
	// STONEAGE_TEST_2178_LEGACY_EARLY_REST=1 go test -run '^TestResidentFullBagFareContinuity2178$/^live_order$' .
	// This selects the old driver, not an expected-failure test.
	legacyEarlyRest := os.Getenv("STONEAGE_TEST_2178_LEGACY_EARLY_REST") == "1"
	var directRest continuityRestBoundary2178
	directAssets := make(map[continuityAssetPoint2178]continuityAssets2178)
	for _, tc := range []struct {
		name  string
		order continuityOrder2178
		paced bool
	}{
		{"live_order", continuityLive2178, false},
		{"expired_before_release", continuityExpireBeforeRelease2178, false},
		{"expired_during_bag_return", continuityExpireDuringReturn2178, false},
		{"revoked_during_bag_return", continuityRevokeDuringReturn2178, false},
		{"clinic_ownership_and_invalidation", continuityClinicBoundary2178, false},
		{"live_order_native_rest_scheduler", continuityLive2178, true},
		{"natural_intent_expiry_unpaid_no_requeue", continuityNaturalExpiry2178, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var firstCooldown continuityCooldownFirst2178
			if tc.order == continuityLive2178 && !tc.paced {
				// Publish the original step's witness from the test goroutine,
				// even when the continuity assertions have already failed.
				defer func() {
					if legacyEarlyRest || firstCooldown.done {
						firstCooldown.runVerdict(t)
					}
				}()
			}
			game := *testWorldGame(t)
			if game.Battle == nil {
				t.Fatal("required isolated encounter data unavailable")
			}
			battleData := *game.Battle
			game.Battle = &battleData // the second encounter's data must never reach another world
			w, _, _ := setupWithGame(t, &game)
			w.Do(func() {
				testResidentFullBagFareContinuity2178(t, w, &game, tc.order, tc.paced, legacyEarlyRest, &directRest, directAssets, &firstCooldown)
			})
			if w.Panics() != 0 {
				t.Fatal("world panicked; not a resident behavior result")
			}
		})
	}
}

func testResidentFullBagFareContinuity2178(t *testing.T, w *World, game *data.Game, order continuityOrder2178, paced, legacyEarlyRest bool, directRest *continuityRestBoundary2178, directAssets map[continuityAssetPoint2178]continuityAssets2178, firstCooldown *continuityCooldownFirst2178) {
	t.Helper()
	const (
		quest    = "hero-island-entry"
		fare     = 7500
		reward   = 4100 // accelerated fixture; one win cannot pay the original quote
		feather  = "feather:1000"
		meat     = 1234
		firstBag = data.EquipSlots
	)
	w.now = func() time.Time { return time.Unix(saEra+3600, 0) }
	w.rnd = rand.New(rand.NewPCG(151, 19))
	e, now, _ := waitCapResident(t, w, false)
	assetTrace := continuityAssetTrace2178{direct: directAssets, paced: paced}
	traceAssets := func(tick int, stage string, paid int) {
		if order == continuityLive2178 {
			assetTrace.observe(t, continuityAssetPoint2178{tick, stage}, continuityAssetsAt2178(w, e, paid))
		}
	}
	if order == continuityLive2178 || order == continuityNaturalExpiry2178 {
		if err := continuitySeedStarterPets2178(game.Battle, e.pets); err != nil {
			t.Fatal(err)
		}
		if paced {
			got := continuityAssetsAt2178(w, e, 0)
			want, ok := directAssets[continuityAssetPoint2178{0, "spawn"}]
			if !ok {
				t.Fatal("starter calibration missing independent A spawn")
			}
			if err := continuityStarterControl2178(want, got); err != nil {
				t.Error(err) // keep the trace and original pre-rest assertions
			} else {
				t.Log("starter calibration: independent equal inputs and pet-only negative control passed")
			}
		}
	}
	traceAssets(0, "spawn", 0)
	if err := w.EnableResidentWorkLedger("on"); err != nil {
		t.Fatal(err)
	}
	w.Rules.BattleGold, w.Rules.DropRate = reward, 1
	p, r := e.aiActor, e.aiActor.resident
	program := &residentHeroIslandEntryScript
	if len(program.Code) != 1 || len(program.Code[0]) != 2 || program.Code[0][0] != "activity" || program.Code[0][1] != quest {
		t.Fatal("fixture requires the native island-entry activity at PC 0")
	}
	plan := activityPlanByID(t, quest)
	w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
	w.aiActors.activityScripts = map[string]*activities.Script{quest: program}
	e.char.Level, e.char.Gold, e.char.Trans = 102, 0, 0
	e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 180, 180, 180, 100
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventDone(4)
	e.setEventNow(2)
	r.nextGearSupply = now.Add(time.Hour)
	r.training.gateRecheck = now.Add(45 * time.Second)
	petSlot := e.pets.Battle
	pet := w.petAt(e, petSlot)
	if pet == nil {
		t.Fatal("fixture needs a battle pet")
	}
	for pet.Level < e.char.Level {
		pet.Level++
		w.petLevelUp(pet)
	}
	pet.VariableAI, pet.HP = 10000, w.petMaxHP(pet)
	traceAssets(0, "after-fixture-pet-growth", 0)
	for _, id := range []int{meat, 1612, 2414} {
		if game.Items[id] == nil {
			t.Fatalf("fixture data missing item %d", id)
		}
	}
	e.inv = &inventory{}
	for i := firstBag; i < firstBag+3; i++ {
		e.inv[i] = w.newItem(game.Items[meat])
	}
	for i := firstBag + 3; i < data.ItemSlots; i++ {
		id := 1612
		if i == firstBag+3 {
			id = 2414 // reusable shell required by this route
		}
		e.inv[i] = w.newItem(game.Items[id])
		e.inv[i].QuestReward = true
	}
	traceAssets(0, "after-fixture-bag", 0)
	protected := *e.inv
	protectedValues := make(map[*Item]Item)
	for _, item := range protected[firstBag+3:] {
		protectedValues[item] = *item
	}
	checkProtected := func() bool {
		found := 0
		for _, item := range e.inv[firstBag:] {
			if value, ok := protectedValues[item]; ok && *item == value {
				found++
			}
		}
		return found == len(protectedValues)
	}
	if e.floor != fishingVillage || w.freeBagSlots(e) != 0 || w.residentDiscretionaryGold(e) != 0 ||
		w.countItem(e, meat) != 3 || w.residentQuestFeatherCount(e, feather) != 0 {
		t.Fatal("fixture must start in fishing village with a full bag, plain rations, no feather and zero discretionary cash")
	}
	rng := rand.NewPCG(151, 19)
	w.rnd = rand.New(rng)
	w.observeResidentWorkLedger(e)
	bid := residentBid{Goal: "quest", Quest: quest, Script: program.ID}
	r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
	e.stepTokens = StepBurst
	dispatchedAt := w.now()
	w.runResidentScoredAction(e, bid)
	traceAssets(0, "after-preflight", 0)
	l := r.workLedger
	key, resumeKey := "script:"+program.ID, residentBidWorkKey(bid)
	initial := l.block(key)
	if initial == nil || initial.Reason != residentBlockGold || initial.earnQuest != quest || initial.earnStartUntil.IsZero() ||
		r.earnGoal == nil || !initial.earnStartUntil.Equal(r.earnGoal.Until) || initial.NeedGold != r.earnGoal.Target || initial.NeedGold <= fare || !(reward < initial.NeedGold && initial.NeedGold <= 2*reward) ||
		r.script != nil || r.sharedAssist != nil || e.char.Gold != 0 || w.freeBagSlots(e) != 0 {
		t.Fatalf("first divergence: native preflight did not bind the unchanged paid step (PC 0): floor=%d gold=%d slots=%d block=%+v goal=%+v action=%q",
			e.floor, e.char.Gold, w.freeBagSlots(e), initial, r.earnGoal, p.goal)
	}
	at, until, need, life, rebirth := initial.At, initial.earnStartUntil, initial.NeedGold, e.char.ID, e.char.Trans
	originalBagFare := initial.heroBagFare
	offer := w.residentFeatherOffer(e, fishingVillage, feather, maxGold(rebirth))
	t.Logf("bag-return preflight quote: captured=%t offer=%t price=%d original-target=%d target-components=%d+%d+%d+%d",
		originalBagFare != nil, offer.shop != nil, offer.good.price, need, offer.good.price, w.residentProtectedGold(e), w.residentTravelWorkingGold(e, plan), heroStorageReserve(e, plan))
	if !at.Equal(dispatchedAt) || !until.Equal(dispatchedAt.Add(prepEarnHold)) {
		t.Fatalf("first divergence: original block/authorization at=%s until=%s; want dispatch and dispatch+%s", at.Sub(dispatchedAt), until.Sub(dispatchedAt), prepEarnHold)
	}
	pool := e.char.Pool
	resumedAtStart := w.aiActors.workLedgerStats.Resumed
	t.Logf("preflight at=%d key=%s pc=0 floor=%d gold=%d slots=0 target=%d", at.Unix(), key, e.floor, e.char.Gold, need)

	var packed, leftVillage, refilled, release, funded, invalidated, advanced bool
	var originalRun *residentScriptRun
	var releasedHead *residentWorkResume
	var returnWitness bool
	var originalDeadline, originalNextTry, originalIntentUntil time.Time
	var originalTries int
	var originalQueued, originalApplied uint64
	var lastDispatch string
	var checkout continuityCheckoutClock2178
	var headTrace continuityHeadTrace2178
	var headLossLogged bool
	lineup := continuityLineupTrace2178{paced: paced}
	var restTick int
	var restUntil time.Time
	correctedDirect := order == continuityLive2178 && !paced && !legacyEarlyRest
	var directWaited int
	var directReady bool
	var approach continuityApproachTrace2178
	var naturalExpiry continuityNaturalExpiryTrace2178
	var nativeGate continuityNativeRestGate2178
	var nativeInStep continuityPaceFrame2178
	var watchNativeGate bool
	if order == continuityLive2178 {
		defer func() {
			if !paced {
				if legacyEarlyRest || firstCooldown.done {
					firstCooldown.report(t, dispatchedAt)
				}
				return
			}
			if !nativeGate.ok() {
				t.Errorf("first-cooldown-write B native rest gate not witnessed: %+v", nativeGate)
			} else {
				t.Logf("first-cooldown-write B native-wait-then-paired-ready: waited=%d first-step=%d fast=false", nativeGate.waited, nativeGate.readyTick)
			}
		}()
	}
	if order == continuityLive2178 {
		defer func() {
			if t.Failed() {
				approach.report(t, dispatchedAt)
			}
		}()
	}
	if order == continuityLive2178 {
		clock := w.now
		w.now = func() time.Time {
			if firstCooldown.active {
				firstCooldown.sample(e)
			}
			if checkout.active {
				checkout.sample(r.nextPetQuest)
			}
			if lineup.active {
				if stage, site := continuityLineupClock2178(); stage != "" {
					if watchNativeGate && stage == "resident-step" && nativeInStep.next.IsZero() {
						nativeInStep = continuityPaceFrameAt2178(e)
					}
					lineup.sample(stage, site, continuityLineupAt2178(w, e, l, releasedHead, paced))
				}
			}
			if headTrace.active && l.Resume == releasedHead && !releasedHead.ticketPaid {
				stage, site := continuityHeadClock2178()
				if stage != "" && !headTrace.has(stage) {
					// Reuse the same clock, with tracing disabled inside the read-only snapshot.
					checkoutActive, lineupActive, cooldownActive := checkout.active, lineup.active, firstCooldown.active
					checkout.active, lineup.active, headTrace.active, firstCooldown.active = false, false, false, false
					headTrace.sites = append(headTrace.sites, continuityHeadSite2178{stage, site,
						continuityHeadState2178(w, e, l, releasedHead, plan)})
					checkout.active, lineup.active, headTrace.active, firstCooldown.active = checkoutActive, lineupActive, true, cooldownActive
				}
			}
			return clock()
		}
		defer func() { w.now = clock }()
	}
	beginLineup := func() {
		if order == continuityLive2178 && releasedHead != nil && l.Resume == releasedHead && !releasedHead.ticketPaid {
			lineup.begin(continuityLineupAt2178(w, e, l, releasedHead, paced), w.aiActors.nativeSteps)
		}
	}
	endLineup := func(tick int, phase string, watchRest bool) {
		if lineup.active {
			lineup.end(t, tick, phase, watchRest, continuityLineupAt2178(w, e, l, releasedHead, paced), w.aiActors.nativeSteps, w.aiActors.adaptiveTraining, *now, dispatchedAt)
		}
	}
	checkoutSeen := make(map[string]bool)
	traceCheckout := func(tick int, phase string, before time.Time, calls, lastClock string) {
		step, ok := w.residentActivityStep(e, plan)
		q, quoted := w.residentQuestTravelQuote(e, plan)
		atCounter := false
		if shop := q.offer.shop; shop != nil {
			atCounter = residentCounter(shop).reached(e.x, e.y)
		}
		stamp := func(at time.Time) string {
			if at.IsZero() {
				return "unset"
			}
			return at.Sub(dispatchedAt).String()
		}
		review := ""
		if a := r.activityReview; a != nil {
			review = stamp(a.deadline.Add(-activityReviewWindow)) + ": " + a.label
		}
		state := fmt.Sprintf("from=%s until=%s cooldown=%t original=%t intent-until=%s intent-live=%t returning=%t action=%q probe-step=%t/%s→%d blocked=%q probe-quote=%t/%d at-counter=%t review=%q clock-sites=%s last-clock-before-first-change=%s",
			stamp(before), stamp(r.nextPetQuest), now.Before(r.nextPetQuest), l.Resume == releasedHead, stamp(r.intent.Until), now.Before(r.intent.Until), r.returning, p.goal,
			ok, step.Target.Action, step.Target.To, step.Blocked, quoted, q.cost, atCounter, review, calls, lastClock)
		key := phase + state
		if !checkoutSeen[key] {
			checkoutSeen[key] = true
			t.Logf("checkout trace tick=%d phase=%s remaining=%s floor=%d at=(%d,%d) destination=(%d,%d) %s",
				tick, phase, max(time.Duration(0), r.nextPetQuest.Sub(*now)), e.floor, e.x, e.y, r.destination.x, r.destination.y, state)
		}
	}
	var dispatchDone bool
	traceDispatch := func(tick int, phase string) {
		if releasedHead == nil || dispatchDone && phase != "budget" {
			return
		}
		state, changedHead := continuityDispatchState2178(w, e, l, releasedHead, at, plan)
		if state == lastDispatch && phase != "budget" {
			return
		}
		lastDispatch = state
		step, hasStep := w.residentActivityStep(e, plan)
		q, ready := w.residentQuestTravelQuote(e, plan)
		lacksFeather := hasStep && step.Lack != nil && step.Lack.Name == feather
		gap := 0
		if q.goldGap != nil {
			gap = q.goldGap.Need
		}
		t.Logf("original dispatch tick=%d phase=%s %s step=%t/%s→%d lacks-ticket=%t step-blocked=%t quote=%t cost=%d needs-space=%t gold-target=%d dispatch-deferred=%t departure-block=%q action=%q",
			tick, phase, state, hasStep, step.Target.Action, step.Target.To, lacksFeather, step.Blocked != "", ready, q.cost, q.needsBagSpace, gap,
			lacksFeather && !ready && !q.needsBagSpace, w.residentQuestDepartureBlock(e), p.goal)
		dispatchDone = changedHead
	}
	traceHeadLoss := func(tick int, phase string) {
		if !headTrace.active {
			return
		}
		headTrace.active = false
		if l.Resume == releasedHead || releasedHead.ticketPaid {
			return
		}
		headLossLogged = true
		for _, sample := range headTrace.sites {
			t.Logf("unpaid head first loss tick=%d phase=%s sample=%s site=%q [%s]", tick, phase, sample.stage, sample.site, sample.state)
		}
		for _, event := range p.history {
			if event.Seq > headTrace.historySeq && (event.Kind == "台账" || event.Kind == "补给" || strings.HasPrefix(event.Kind, "脚本")) {
				t.Logf("unpaid head first loss tick=%d phase=%s event=%q text=%q", tick, phase, event.Kind, event.Text)
			}
		}
		t.Logf("unpaid head first loss tick=%d phase=%s samples=%d [%s]", tick, phase, len(headTrace.sites),
			continuityHeadState2178(w, e, l, releasedHead, plan))
	}
	var extraTicks, settlements, paid int
	var refillArea *data.EncountArea
	var refillRoom *battleRoom
	originalEnemies := game.Battle.Enemies
	defer func() { game.Battle.Enemies = originalEnemies }()
	for tick := 1; tick <= 1200; tick++ {
		*now = now.Add(time.Second)
		lossNow := false
		if returnWitness && !invalidated && r.returning {
			switch order {
			case continuityExpireDuringReturn2178:
				// Expire the applied intent first, while the ledger deadline is
				// still live. No second dispatch may replace it even briefly.
				if !originalIntentUntil.Before(originalDeadline) {
					t.Fatal("fixture requires the dispatched intent to expire before the ledger deadline")
				}
				*now = originalIntentUntil
				lossNow = true
			case continuityRevokeDuringReturn2178:
				r.intent = residentIntent{}
				lossNow = true
			}
			invalidated = lossNow
		}
		traceDispatch(tick, "before-step")
		var bagBeforeStep string
		var historySeq int
		if releasedHead != nil && !returnWitness && !r.returning {
			bagBeforeStep = continuityBagReturnState2178(w, e, l, releasedHead, plan)
			if n := len(p.history); n != 0 {
				historySeq = p.history[n-1].Seq
			}
		}
		before, beforeSlots := e.char.Gold, w.freeBagSlots(e)
		beforeFee := r.nativeRouteFees[heroEntryFareKey]
		ft := e.fight
		hunt := ft != nil && ft.room.npc == nil && e.floor == fishingOutskirts && e.party == nil
		// Snapshot outside the clock instrumentation. A native scheduler sample
		// includes its own observation; never run an extra observer for tracing.
		var sample continuityApproachTick2178
		if order == continuityLive2178 && releasedHead != nil && paid == 0 &&
			!releasedHead.ticketPaid && (restTick != 0 || returnWitness) && !approach.done() {
			sample.tick = tick
			sample.before = continuityApproachAt2178(w, e, l, releasedHead, plan, *now)
		}
		// The real step is the only source of clock call sites. The read-only
		// route/quote probes below never enter this window.
		watchCheckout := order == continuityLive2178 && ft == nil && releasedHead != nil && l.Resume == releasedHead &&
			releasedHead.heroBagReturn != nil && (releasedHead.heroBagReturn.returned || !r.returning ||
			releasedHead.heroBagReturn.clinic != nil && releasedHead.heroBagReturn.clinic.phase == heroBagClinicExited)
		cooldownBefore := r.nextPetQuest
		if watchCheckout {
			checkout = continuityCheckoutClock2178{active: true, until: cooldownBefore}
		}
		// A still calls the direct step and observer; it must not dispatch
		// through an explicit rest. B still uses the native scheduler, which
		// owns both waiting and its one observation per action.
		scheduled := paced && ft == nil && restTick != 0 && !advanced && (paid != 0 || l.Resume == releasedHead)
		checkDirectRest := correctedDirect && restTick != 0 && !directReady
		waitDirect := checkDirectRest && now.Before(restUntil)
		directAction := !scheduled && !waitDirect
		if checkDirectRest && (ft != nil || !p.nextStep.Equal(restUntil) || releasedHead == nil || l.Resume != releasedHead || releasedHead.ticketPaid ||
			residentSelectedBid(r.intent).fundedDispatch != releasedHead || !r.intent.Until.Equal(originalIntentUntil) ||
			!releasedHead.Deadline.Equal(originalDeadline) || !now.Before(originalIntentUntil) || !now.Before(originalDeadline)) {
			t.Fatalf("direct rest lost its original clock or unpaid order before the first ready step at tick=%d", tick)
		}
		var preRest continuityRestBoundary2178
		if order == continuityLive2178 && restTick == 0 && ft == nil && returnWitness && l.Resume == releasedHead &&
			r.returning && e.floor == r.circuit.homeFloor && r.circuit.home.reached(e.x, e.y) {
			state, err := rng.MarshalBinary() // no draw or reseed
			if err != nil {
				t.Fatal(err)
			}
			traceAssets(tick, "before-rest", paid)
			preRest = continuityRestBoundary2178{
				tick: tick, frame: continuityPaceFrameAt2178(e), restDelay: w.residentRestDelay(r.index), walkSpeed: w.walkSpeed(),
				resources: [6]int{e.char.Gold, e.char.HP, e.char.MP, beforeSlots, w.residentDiscretionaryGold(e), paid},
				binding:   [3]time.Time{releasedHead.Deadline, r.intent.Until, releasedHead.NextTry},
				tries:     releasedHead.Tries, bound: residentSelectedBid(r.intent).fundedDispatch == releasedHead,
				inventory: e.inv.String(), pets: e.pets.String(), random: string(state),
			}
		}
		// Keep the original token supply on an action, never on a wait.
		tokensBefore := e.stepTokens
		if ft == nil && (directAction || scheduled && !now.Before(p.nextStep) && !e.busy()) {
			e.stepTokens = StepBurst
		}
		beforePace := continuityPaceFrameAt2178(e)
		watchHead := !waitDirect && watchCheckout && !headLossLogged && !releasedHead.ticketPaid
		if watchHead {
			headTrace = continuityHeadTrace2178{active: true}
			if n := len(p.history); n > 0 {
				headTrace.historySeq = p.history[n-1].Seq
			}
		}
		var expiryBefore, expiryAfter continuityExpiryFrame2178
		watchExpiry := order == continuityNaturalExpiry2178 && returnWitness
		if watchExpiry {
			expiryBefore = continuityExpiryAt2178(w, e, l, releasedHead, feather, *now, paid)
		}
		if !waitDirect {
			beginLineup()
		}
		stepsBefore := w.aiActors.nativeSteps
		watchNativeGate = scheduled && nativeGate.readyTick == 0 && lineup.active
		nativeInStep = continuityPaceFrame2178{}
		if order == continuityLive2178 && directAction && !paced && !firstCooldown.done && watchCheckout && restTick != 0 && !releasedHead.ticketPaid {
			*firstCooldown = continuityCooldownFirst2178{active: true, tick: tick, now: *now, rest: restUntil,
				before: continuityCooldownPoint2178{beforePace, r.destination, len(r.path)}}
		}
		if scheduled {
			w.stepAIActors(*now, true, false, w.sharedResidentPace())
		} else if ft != nil {
			w.aiBattleCommands(e)
			w.tryResolve(ft.room)
		} else if directAction {
			w.stepAIResident(e)
		}
		if checkDirectRest {
			steps := w.aiActors.nativeSteps - stepsBefore
			if waitDirect {
				if steps != 0 || tokensBefore != e.stepTokens || beforePace != continuityPaceFrameAt2178(e) {
					t.Fatalf("direct explicit rest dispatched or changed its step state early at tick=%d", tick)
				}
				directWaited++
			} else {
				if directWaited == 0 || steps != 1 {
					t.Fatalf("direct explicit rest must wait and then issue one ready step: waited=%d tick=%d steps=%d", directWaited, tick, steps)
				}
				directReady = true
				t.Logf("direct explicit rest waited=%d first direct step tick=%d", directWaited, tick)
			}
		}
		if firstCooldown.active {
			firstCooldown.active = false
			if !r.nextPetQuest.Equal(firstCooldown.before.frame.cooldown) || firstCooldown.changed || firstCooldown.truncated {
				firstCooldown.done = true
				firstCooldown.after = continuityCooldownPoint2178{continuityPaceFrameAt2178(e), r.destination, len(r.path)}
			}
		}
		if watchNativeGate {
			nativeGate.observe(tick, *now, restUntil, beforePace, continuityPaceFrameAt2178(e), nativeInStep,
				w.aiActors.nativeSteps-stepsBefore, watchCheckout && checkout.site("observeResidentWorkLedger") != "", false)
			watchNativeGate = false
		}
		if watchExpiry {
			expiryAfter = continuityExpiryAt2178(w, e, l, releasedHead, feather, *now, paid)
		}
		switch {
		case scheduled:
			endLineup(tick, "native-step-and-ledger", tick <= restTick+4)
		case ft != nil:
			endLineup(tick, "battle", false)
		default:
			endLineup(tick, "direct-step", false)
		}
		checkout.active = false
		if scheduled {
			traceHeadLoss(tick, "native-step-and-ledger")
		} else {
			traceHeadLoss(tick, "direct-step")
		}
		if sample.tick != 0 {
			sample.mode = "direct-step"
			if scheduled {
				sample.mode = "native-step+ledger"
			} else if ft != nil {
				sample.mode = "battle"
			} else if waitDirect {
				sample.mode = "direct-rest-wait"
			}
			sample.noPath = watchCheckout && checkout.site("noteResidentNoPath") != ""
			sample.after = continuityApproachAt2178(w, e, l, releasedHead, plan, *now)
			// Preserve early-failing ticks even when the original observer is
			// never reached. A missing phase is logged as unsampled.
			approach.pending = sample
		}
		afterPace := continuityPaceFrameAt2178(e)
		if watchCheckout {
			checkout.noteChange(r.nextPetQuest)
			phase := "after-step"
			if scheduled {
				phase = "after-scheduler" // includes native ledger observation, if it ran
			} else if waitDirect {
				phase = "direct-rest-wait"
			}
			traceCheckout(tick, phase, cooldownBefore, checkout.sites(), continuityClockSite2178(checkout.beforeChange))
		}
		if preRest.tick != 0 && !r.returning && p.goal == "rest" {
			restTick, restUntil = tick, p.nextStep
			preRest.restUntil = restUntil
			if paced {
				t.Logf("rest calibration assets tick=%d %s", tick, continuityAssets2178{directRest.resources, directRest.inventory, directRest.pets}.delta(continuityAssets2178{preRest.resources, preRest.inventory, preRest.pets}))
			}
			if !paced {
				*directRest = preRest
			} else if preRest != *directRest || !preRest.bound || !restUntil.Equal(now.Add(preRest.restDelay)) {
				t.Fatalf("rest A/B mismatch: A-tick=%d B-tick=%d frame=%t delay=%t speed=%t deadlines=%t binding=%t assets=%t random=%t",
					directRest.tick, tick, preRest.frame == directRest.frame, preRest.restDelay == directRest.restDelay, preRest.walkSpeed == directRest.walkSpeed,
					preRest.binding == directRest.binding && restUntil.Equal(directRest.restUntil),
					preRest.tries == directRest.tries && preRest.bound && directRest.bound,
					preRest.resources == directRest.resources && preRest.inventory == directRest.inventory && preRest.pets == directRest.pets,
					preRest.random == directRest.random)
			}
			arm := "A-direct-reference"
			if paced {
				arm = "B-native-matched-A"
			}
			t.Logf("rest calibration %s tick=%d delay=%s rest-until=%s intent-until=%s",
				arm, tick, preRest.restDelay, restUntil.Sub(dispatchedAt), r.intent.Until.Sub(dispatchedAt))
		}
		if restTick != 0 && ft == nil {
			noPath, observed := "", ""
			if watchCheckout {
				// noteResidentNoPath is only called from the empty-path
				// branch, unlike the route-level roadblock message.
				noPath = checkout.site("noteResidentNoPath")
				observed = checkout.site("observeResidentWorkLedger")
			}
			if scheduled && now.Before(restUntil) && (beforePace != afterPace || observed != "") {
				t.Errorf("native explicit rest advanced before its deadline at tick=%d", tick)
			}
			if tick <= restTick+6 || beforePace.at[0] != afterPace.at[0] || beforePace.cooldown != afterPace.cooldown || noPath != "" {
				t.Logf("rest walk tick=%d scheduled=%t ready=%t explicit-rest=%t before=[%s] after=[%s] no-path-site=%q native-ledger-site=%q",
					tick, scheduled, !now.Before(beforePace.next), now.Before(restUntil), beforePace.describe(dispatchedAt), afterPace.describe(dispatchedAt), noPath, observed)
			}
		}
		if ft == nil {
			if refillArea != nil && refillRoom == nil && e.fight != nil {
				refillRoom = e.fight.room
				game.Battle.Enemies = originalEnemies // spawning already rolled the drops
				if refillRoom.practiceArea != refillArea || refillRoom.npc != nil || e.floor != fishingOutskirts || e.party != nil {
					t.Fatalf("first divergence: second native hunt left the first encounter area at tick=%d floor=%d", tick, e.floor)
				}
			}
		}
		after, slots := e.char.Gold, w.freeBagSlots(e)
		if p.entity != e || e.aiActor != p || r.workLedger != l || e.char.ID != life || e.char.Trans != rebirth || l.Life != life {
			t.Fatal("first divergence: resident or ledger identity changed")
		}
		if !checkProtected() || e.char.Pool != pool {
			t.Fatalf("first divergence: protected stock or bank balance changed at tick %d", tick)
		}
		if !packed && slots != 0 {
			b := r.packedForage
			saved := parseInventory(e.char.Items)
			if slots != 2 || b == nil || b.key != key || !b.at.Equal(at) || b.need != need || after != 0 ||
				e.floor != fishingVillage || w.countItem(e, meat) != 3 || saved[firstBag] == nil || saved[firstBag].count() != 3 || e.pets.Battle != petSlot {
				t.Fatalf("first divergence: first bag change was not a free, bound 0→2 merge: tick=%d floor=%d slots=%d gold=%d action=%q", tick, e.floor, slots, after, p.goal)
			}
			packed = true
			t.Logf("packed tick=%d slots=%d gold=%d", tick, slots, after)
		}
		if e.floor != fishingVillage && !leftVillage {
			if !packed || e.floor != fishingOutskirts {
				t.Fatalf("first divergence: left without the original forage handoff: tick=%d floor=%d action=%q", tick, e.floor, p.goal)
			}
			leftVillage = true
			t.Logf("native departure tick=%d floor=%d", tick, e.floor)
		}
		if packed && leftVillage && !funded && !refilled && ft != nil && e.fight == nil && beforeSlots > 0 && slots == 0 {
			refilled = true
			t.Logf("native drops filled the bag again at tick=%d gold=%d", tick, after)
		}
		if hunt && e.fight == nil && after > before && !funded {
			settlements++
			owner := ft.b.F[ft.slot]
			if owner == nil {
				t.Fatalf("first divergence: no battle loot owner after settlement at tick=%d", tick)
			}
			loot := owner.Loot
			t.Logf("hunt settlement %d tick=%d net=%+d wallet=%d/%d slots=%d→%d assignedDrops=%v", settlements, tick, after-before, after, need, beforeSlots, slots, loot)
			if settlements == 1 {
				// Keep the first encounter at the original settings, including the
				// seed and odds. The original red pair kept both slots empty.
				if after != reward || beforeSlots != 2 || slots != 2 || ft.room.practiceArea == nil {
					t.Fatalf("first divergence: first hunt no longer matches the unmodified fixture: tick=%d gold=%d slots=%d→%d assignedDrops=%v", tick, after, beforeSlots, slots, loot)
				}
				refillArea = ft.room.practiceArea
				game.Battle.Enemies = continuityRefillEnemies2178(t, game, refillArea)
			} else if settlements == 2 && (ft.room != refillRoom || beforeSlots != 2 || slots != 0 || len(loot) < 2) {
				t.Fatalf("first divergence: second native settlement did not take the isolated drop input: tick=%d gold=%d slots=%d→%d assignedDrops=%v", tick, after, beforeSlots, slots, loot)
			}
		}
		if !funded {
			b := l.block(key)
			if b == nil || !b.At.Equal(at) || b.NeedGold != need || b.earnQuest != quest || !b.earnStartUntil.Equal(until) {
				t.Fatalf("first divergence: original gap lost/replaced before funding: tick=%d gold=%d/%d slots=%d action=%q", tick, after, need, slots, p.goal)
			}
		}
		justFunded := !funded && after >= need
		if justFunded {
			if !packed || !leftVillage || !refilled || settlements < 2 || !now.Before(until) {
				t.Fatalf("first divergence: threshold reached without the complete earning sequence: tick=%d settles=%d packed=%t left=%t refilled=%t gold=%d/%d slots=%d", tick, settlements, packed, leftVillage, refilled, after, need, slots)
			}
			funded = true
			if order == continuityExpireBeforeRelease2178 {
				// Same earned cash and inventory as the live case. Expire only
				// the original authorization, before the observer can release it.
				*now = until.Add(time.Second)
				invalidated = true
				t.Logf("expired original authorization before release at tick=%d wallet=%d", tick, after)
			}
		}
		if after < before {
			if correctedDirect && (!now.Before(originalIntentUntil) || !now.Before(originalDeadline)) {
				t.Fatalf("direct replay debited after the original authorization expired at tick=%d", tick)
			}
			if paced && !now.Before(originalIntentUntil) {
				t.Fatalf("scheduled replay debited after the original intent expired at tick=%d", tick)
			}
			if !funded || !release || invalidated || before-after != fare || paid != 0 || !r.nativeRouteFees[heroEntryFareKey].After(beforeFee) {
				t.Fatalf("first divergence: unexpected debit: tick=%d delta=%d funded=%t originalRelease=%t expired=%t paid=%d action=%q", tick, after-before, funded, release, invalidated, paid, p.goal)
			}
			paid++
			t.Logf("one native fare debit tick=%d net=%d wallet=%d", tick, after-before, after)
		}
		if restTick == 0 {
			stage := "after-step"
			if ft != nil && e.fight == nil {
				stage = "after-battle-settle"
			}
			traceAssets(tick, stage, paid)
		}
		// Snapshot before observation: release can remove the block and its
		// filler, and promotion can overwrite the queued resume's Since.
		var timingBefore string
		var frameAt, releaseAt time.Time
		queuedBefore := w.aiActors.workLedgerStats.ResumeQueued
		if justFunded {
			// The direct control in TestResidentEarnsFirstFeatherBeforeScriptEntry
			// uses the block's At. This replay must use its own booked filler.
			b := l.block(key) // still bound to the original At and until, as checked above
			if b.Filler == nil || b.Filler.Frame.Key != key || !b.Filler.Frame.Resumable || !b.Released.IsZero() {
				t.Fatalf("first divergence: missing original resumable filler before release at tick=%d", tick)
			}
			frameAt, releaseAt = b.Filler.Frame.At, w.now()
			if !frameAt.Equal(dispatchedAt.Add(time.Second)) {
				t.Fatalf("first divergence: filler booked at dispatch+%s, want the first tick (+1s)", frameAt.Sub(dispatchedAt))
			}
			if !invalidated && (l.Resume != nil || len(l.ResumeNext) != 0 || !releaseAt.Equal(dispatchedAt.Add(time.Duration(tick)*time.Second))) {
				t.Fatalf("first divergence: live funding did not reach an empty resume queue at tick=%d elapsed=%s", tick, releaseAt.Sub(dispatchedAt))
			}
		}
		if funded && !release && (!invalidated || justFunded) {
			timingBefore = continuityLedgerTiming2178(w, l, key, resumeKey, at, until)
		}
		if !scheduled {
			traceDispatch(tick, "before-ledger")
		}
		if order == continuityClinicBoundary2178 && releasedHead != nil && r.sharedAssist != nil && r.sharedAssist.care == careClinic {
			testHeroBagClinicBoundary2178(t, w, e, l, releasedHead, plan, now)
			return
		}
		firstReturn := bagBeforeStep != "" && r.returning
		if firstReturn {
			var reasons []string
			for _, event := range p.history {
				if event.Seq <= historySeq || event.Kind != "补给" {
					continue
				}
				switch event.Text {
				case "背包已满，有货可出售，回村卸货":
					reasons = append(reasons, "native-full-bag") // emitted only after beginHeroBagReturn
				case "连续战败，回村休整", "耐久不足一半且野外无法继续补血，回村治疗", "耐久连续两分钟低于三成，回村治疗", "回医院治疗战宠，再评估后续行程":
					reasons = append(reasons, event.Text)
				default:
					reasons = append(reasons, "other-supply")
				}
			}
			t.Logf("bag-return tick=%d native-reasons=%v before-step=[%s] before-ledger=[%s]", tick, reasons, bagBeforeStep,
				continuityBagReturnState2178(w, e, l, releasedHead, plan))
		}
		cooldownBeforeLedger := r.nextPetQuest
		if directAction {
			headTrace.active = watchHead && !headLossLogged && l.Resume == releasedHead && !releasedHead.ticketPaid
			beginLineup()
			w.observeResidentWorkLedger(e)
			endLineup(tick, "direct-ledger", false)
			traceHeadLoss(tick, "direct-ledger")
		}
		if watchExpiry {
			expiryLedger := continuityExpiryAt2178(w, e, l, releasedHead, feather, *now, paid)
			if err := naturalExpiry.observe(tick, expiryBefore, expiryAfter, expiryLedger); err != nil {
				t.Fatalf("natural intent expiry tick=%d: %v; before=%+v after=%+v ledger=%+v", tick, err, expiryBefore, expiryAfter, expiryLedger)
			}
		}
		if sample.tick != 0 {
			if directAction {
				sample.ledger = continuityApproachAt2178(w, e, l, releasedHead, plan, *now)
			}
			// Rest and battle can legitimately have no displacement. A still
			// sample during a ready, eligible approach is evidence, not a stall verdict.
			sample.ready = restTick != 0 && tick > restTick && !now.Before(restUntil) &&
				ft == nil && !sample.before.busy && !now.Before(sample.before.pace.next)
			approach.observe(sample)
		}
		if restTick == 0 {
			traceAssets(tick, "after-ledger", paid)
		}
		if paced && tick == restTick && l.Resume != releasedHead {
			t.Fatal("original dispatch lost before the scheduled replay could begin")
		}
		if directAction && watchCheckout && (!r.nextPetQuest.Equal(cooldownBeforeLedger) || l.Resume != releasedHead) {
			traceCheckout(tick, "after-ledger", cooldownBeforeLedger, "not-sampled", "not-sampled")
		}
		if firstReturn {
			t.Logf("bag-return tick=%d after-ledger=[%s]", tick, continuityBagReturnState2178(w, e, l, releasedHead, plan))
		}
		if lossNow {
			if l.Resume == releasedHead || len(l.Stack) != 0 || len(l.ResumeNext) != 0 ||
				w.aiActors.workLedgerStats.ResumeQueued != originalQueued || w.aiActors.workLedgerStats.ResumeApplied != originalApplied {
				t.Fatalf("first divergence: cancelled or expired dispatch survived or was requeued during return at tick=%d", tick)
			}
			t.Logf("unpaid authorization invalidated during the original return at tick=%d; no requeue", tick)
		}
		if !invalidated && releasedHead != nil && r.returning && paid == 0 {
			if l.Resume != releasedHead || releasedHead.heroBagReturn == nil || len(l.Stack) != 0 || len(l.ResumeNext) != 0 ||
				residentSelectedBid(r.intent).fundedDispatch != releasedHead || !w.validSupplyResume(e, releasedHead) ||
				!releasedHead.Deadline.Equal(originalDeadline) || !releasedHead.NextTry.Equal(originalNextTry) ||
				!r.intent.Until.Equal(originalIntentUntil) || releasedHead.Tries != originalTries || originalTries != 1 ||
				w.aiActors.workLedgerStats.ResumeQueued != originalQueued || w.aiActors.workLedgerStats.ResumeApplied != originalApplied {
				stats := &w.aiActors.workLedgerStats
				t.Logf("bag-return failed assertion fields: same-head=%t armed=%t stack=%d queue=%d selected=%t valid=%t deadline-delta=%s next-try-delta=%s intent-until-delta=%s tries=%d/%d queued=%d/%d applied=%d/%d",
					l.Resume == releasedHead, releasedHead.heroBagReturn != nil, len(l.Stack), len(l.ResumeNext), residentSelectedBid(r.intent).fundedDispatch == releasedHead,
					w.validSupplyResume(e, releasedHead), releasedHead.Deadline.Sub(originalDeadline), releasedHead.NextTry.Sub(originalNextTry), r.intent.Until.Sub(originalIntentUntil),
					releasedHead.Tries, originalTries, stats.ResumeQueued, originalQueued, stats.ResumeApplied, originalApplied)
				t.Fatalf("first divergence: native bag return did not keep exactly the original unpaid dispatch in place at tick=%d", tick)
			}
			if !returnWitness {
				if snap := w.aiActorSnapshot(e, e.char); snap.WorkLedger == nil || snap.WorkLedger.Resume != nil || snap.Intent != nil {
					t.Fatal("first divergence: a new session would inherit unpaid bag-return authorization")
				}
				t.Logf("original unpaid dispatch kept in place at tick=%d, with unchanged intent and ledger deadlines", tick)
				returnWitness = true
			}
		}
		res := l.Resume
		matched := res != nil && res.Key == resumeKey && res.Bid.Quest == quest && res.Bid.Script == program.ID
		if timingBefore != "" && (justFunded || matched || w.aiActors.workLedgerStats.ResumeQueued != queuedBefore) {
			t.Logf("ledger handoff tick=%d funded=%t invalidated=%t before=[%s] after=[%s]", tick, funded, invalidated, timingBefore,
				continuityLedgerTiming2178(w, l, key, resumeKey, at, until))
		}
		if matched {
			if !funded || invalidated {
				t.Fatalf("first divergence: resume without live funding at tick=%d funded=%t invalidated=%t", tick, funded, invalidated)
			}
			if res.Deadline.After(until) {
				t.Fatalf("first divergence: resume deadline extended by %s at tick=%d", res.Deadline.Sub(until), tick)
			}
		}
		if justFunded {
			queued := w.aiActors.workLedgerStats.ResumeQueued - queuedBefore
			if invalidated {
				if queued != 0 {
					t.Fatalf("first divergence: expired authorization queued %d resumes", queued)
				}
			} else {
				if !matched || queued != 1 || !res.Since.Equal(releaseAt) {
					t.Fatalf("first divergence: original task not queued once at release: tick=%d matched=%t queued=%d head=%+v", tick, matched, queued, res)
				}
				// Away is enqueue minus filler booking; total elapsed also includes
				// the wait before booking. Neither expected value uses res.Away.
				away := time.Duration(res.Away) * time.Second
				if want := releaseAt.Sub(frameAt); away != want || frameAt.Sub(at)+away != releaseAt.Sub(at) {
					t.Fatalf("first divergence: resume time segments at tick=%d wait=%s away=%s want-away=%s total=%s", tick, frameAt.Sub(at), away, want, releaseAt.Sub(at))
				}
				deadline := releaseAt.Add(residentLedgerResumeWindow)
				if until.Before(deadline) {
					deadline = until
				}
				if !res.Deadline.Equal(deadline) {
					t.Fatalf("first divergence: resume deadline at tick=%d offset=%s want=%s (relative to original until)", tick, res.Deadline.Sub(until), deadline.Sub(until))
				}
				releasedHead = res
				t.Logf("bag-return release quote: saved=%t carried=%t same=%t", originalBagFare != nil, res.heroBagFare != nil, originalBagFare != nil && res.heroBagFare == originalBagFare)
				originalDeadline, originalNextTry, originalIntentUntil = res.Deadline, res.NextTry, r.intent.Until
				originalTries = res.Tries
				originalQueued, originalApplied = w.aiActors.workLedgerStats.ResumeQueued, w.aiActors.workLedgerStats.ResumeApplied
			}
		}
		if scheduled {
			traceDispatch(tick, "after-scheduler")
		} else {
			traceDispatch(tick, "after-ledger")
		}
		release = release || matched
		if run := r.script; run != nil && run.entryID == program.ID {
			if invalidated || !funded || !release || run.script != program || originalRun != nil && run != originalRun {
				t.Fatalf("first divergence: original script re-created or started without its funded handoff at tick %d", tick)
			}
			if originalRun == nil && run.pc != 0 {
				t.Fatalf("first divergence: original activity was not observed at PC 0: tick=%d pc=%d", tick, run.pc)
			}
			originalRun = run
		}
		if order == continuityNaturalExpiry2178 {
			if naturalExpiry.followed == continuityNaturalExpiryFollow2178 {
				t.Logf("natural intent expiry witnessed at tick=%d: pre-step ineligible, step unbound, ledger cleared; %d further ticks without debit or requeue", naturalExpiry.lossTick, naturalExpiry.followed)
				return
			}
		} else if invalidated {
			if paid != 0 || originalRun != nil || e.floor == 500 || !r.nativeRouteFees[heroEntryFareKey].IsZero() ||
				w.residentQuestFeatherCount(e, feather) != 0 || w.aiActors.workLedgerStats.Resumed != resumedAtStart {
				t.Fatalf("first divergence: expired order had an effect at tick=%d floor=%d gold=%d", tick, e.floor, after)
			}
			extraTicks++
			if extraTicks == 120 {
				return
			}
		} else if !advanced && originalRun != nil && originalRun.pc > 0 && e.floor == 500 && w.nativeActivityComplete(e, plan) {
			if correctedDirect && !directReady {
				t.Fatal("direct replay reached island entry without witnessing explicit rest and the ready step")
			}
			if paced && (!scheduled || restTick == 0) {
				t.Fatal("scheduled replay did not reach island entry from the calibrated rest")
			}
			if paid != 1 || w.residentQuestFeatherCount(e, feather) != 0 || w.aiActors.workLedgerStats.Resumed != resumedAtStart+1 {
				t.Fatalf("first divergence: activity advanced without exactly one bound and consumed fare: paid=%d resumed=%d", paid, w.aiActors.workLedgerStats.Resumed-resumedAtStart)
			}
			if !returnWitness {
				t.Fatal("advanced without observing the original unpaid bag return")
			}
			advanced = true
			t.Logf("original script advanced pc=0→%d; reached floor=%d", originalRun.pc, e.floor)
		}
		if advanced {
			// Let the native scheduler try again; any repeat debit fails above.
			extraTicks++
			if extraTicks == 31 {
				t.Log("30 further ticks without duplicate payment")
				return
			}
		}
		if tick == 150 && !leftVillage {
			t.Fatalf("first divergence: no autonomous departure within 150 ticks: packed=%t floor=%d slots=%d wallet=%d/%d action=%q", packed, e.floor, slots, after, need, p.goal)
		}
	}
	if order == continuityNaturalExpiry2178 {
		t.Fatalf("natural intent expiry not fully sampled: return=%t loss-tick=%d follow-up=%d/%d", returnWitness, naturalExpiry.lossTick, naturalExpiry.followed, continuityNaturalExpiryFollow2178)
	}
	traceDispatch(1200, "budget")
	t.Fatalf("first incomplete phase at tick budget: packed=%t left=%t refilled=%t settles=%d funded=%t released=%t paid=%d run=%t expired=%t floor=%d slots=%d wallet=%d/%d action=%q",
		packed, leftVillage, refilled, settlements, funded, release, paid, originalRun != nil, invalidated, e.floor, w.freeBagSlots(e), e.char.Gold, need, p.goal)
}

// Check the native visit at its real startup, before the first ledger tick.
// Mutate one witness at a time, restore it, then cancel the actual dispatch.
func testHeroBagClinicBoundary2178(t *testing.T, w *World, e *entity, l *residentWorkLedger, res *residentWorkResume, plan activities.Plan, now *time.Time) {
	t.Helper()
	r := e.aiActor.resident
	run, task := r.sharedAssist, e.assistTask
	trip := res.heroBagReturn
	if trip == nil || trip.clinic == nil || trip.clinic.run != run || !w.residentReturnNeedsClinic(e) || !w.canKeepHeroBagFare(e, l, res) {
		t.Fatal("native necessary clinic did not bind the original unpaid dispatch")
	}
	clinic := trip.clinic
	assertDenied := func(why string, restore func()) {
		t.Helper()
		kept := w.canKeepHeroBagFare(e, l, res)
		restore()
		if kept || !w.canKeepHeroBagFare(e, l, res) {
			t.Fatalf("clinic boundary %s: kept under invalid condition=%t, or valid binding lost after restoration", why, kept)
		}
	}
	trip.clinic = nil
	assertDenied("unattributed clinic", func() { trip.clinic = clinic })
	other := *run
	r.sharedAssist = &other
	assertDenied("same script, different run", func() { r.sharedAssist = run })
	otherTask := *task
	e.assistTask = &otherTask
	assertDenied("replacement executor", func() { e.assistTask = task })
	e.moveEpoch++
	assertDenied("new map arrival", func() { e.moveEpoch-- })
	r.returning = false
	assertDenied("original return ended", func() { r.returning = true })
	r.nativeRouteID = "other"
	assertDenied("competing route", func() { r.nativeRouteID = "" })
	petSlot := -1
	for i, pet := range e.pets.Pets {
		if pet != nil {
			petSlot = i
			break
		}
	}
	if petSlot < 0 {
		t.Fatal("test cannot exercise patient substitution without a pet")
	}
	pet := e.pets.Pets[petSlot]
	replacement := *pet
	e.pets.Pets[petSlot] = &replacement
	assertDenied("replacement patient", func() { e.pets.Pets[petSlot] = pet })
	state, resume := task.state, task.resume
	task.state, task.resume = "paused", assistResumeCondition{}
	assertDenied("manual pause", func() { task.state, task.resume = state, resume })
	e.assistTask = nil
	assertDenied("lost or stopped visit", func() { e.assistTask = task })
	clock := *now
	*now = r.intent.Until
	assertDenied("expiry", func() { *now = clock })
	if snap := w.aiActorSnapshot(e, e.char); snap.WorkLedger == nil || snap.WorkLedger.Resume != nil || snap.Intent != nil {
		t.Fatal("relogin snapshot retained the clinic's unpaid dispatch")
	}
	gold, fee := e.char.Gold, r.nativeRouteFees[heroEntryFareKey]
	if w.stepResidentQuestTravel(e, plan) || e.char.Gold != gold || !r.nativeRouteFees[heroEntryFareKey].Equal(fee) || w.residentQuestFeatherCount(e, heroBagReturnFeather) != 0 {
		t.Fatal("clinic opened a route or changed fare assets before handback")
	}
	w.observeResidentWorkLedger(e)
	if l.Resume != res || l.current.Key != "" || len(l.Stack) != 0 || len(l.ResumeNext) != 0 {
		t.Fatal("bound clinic changed the head, became competing work, or queued a dispatch")
	}
	r.intent = residentIntent{}
	w.observeResidentWorkLedger(e)
	if l.Resume != nil || len(l.Stack) != 0 || len(l.ResumeNext) != 0 || r.sharedAssist != run || e.assistTask != task ||
		e.char.Gold != gold || !r.nativeRouteFees[heroEntryFareKey].Equal(fee) {
		t.Fatal("revocation revived the fare or cancelled independent native care")
	}
}

// Label the operands of the real keep predicate at the step/observer boundaries.
// These snapshots are not calls from the inside of beginHeroBagReturn; only
// the native supply milestone and the trip marker witness that entry/path.
func continuityBagReturnState2178(w *World, e *entity, l *residentWorkLedger, res *residentWorkResume, plan activities.Plan) string {
	r, now := e.aiActor.resident, w.now()
	fare, trip := res.heroBagFare, res.heroBagReturn
	var fails []string
	fail := func(label string, rejected bool) {
		if rejected {
			fails = append(fails, label)
		}
	}
	fail("quote-missing", fare == nil)
	if fare != nil {
		fail("quote-resident", fare.entity != e || fare.life != e.char.ID || fare.trans != e.char.Trans)
		fail("quote-program", fare.program != w.aiActors.activityScripts[res.Bid.Quest])
		fail("quote-deadline", res.Deadline.After(fare.until) || !now.Before(fare.until))
		fail("quote-offer-changed", w.residentFeatherOffer(e, fishingVillage, heroBagReturnFeather, maxGold(e.char.Trans)) != fare.offer)
		fail("death-cooldown", w.residentActivityCoolingAfterDeath(e, fare.program))
	}
	fail("dispatch", e.aiActor.entity != e || !res.fundedActivity() || res.Bid.Quest != heroBagReturnQuest || res.Tries != 1)
	fail("intent-deadline", r.intent.Until.After(res.Deadline))
	fail("other-receipt", res.ticketPaid || res.paidFeatherID != 0 || res.ticketReturn || res.checkpoint != nil || res.marketFare != nil || res.freightFunded)
	fail("stack-or-queue", len(l.Stack) != 0 || len(l.ResumeNext) != 0)
	fail("current-work", l.current.Key != "" && l.current.Key != res.Key)
	fail("health-or-bag", r.defeats != 0 || e.char.HP <= 0 || e.inv == nil)
	fail("script-or-supply", r.script != nil || r.scriptCheckpoint != nil || r.afterSupply != nil || r.prepTrip != nil)
	fail("assist-or-session", !heroBagClinicFits(e, trip) || e.assistOffer != nil || e.aiActor.owner != nil || e.aiActor.retiring)
	fail("busy-or-transport", e.busy() || e.party != nil || e.bus != nil || e.window != nil)
	fail("route", r.trainingRoute != nil || r.nativeRouteID != "" || r.circuit != &fishingCircuit)
	commitment := w.residentTripCommitment(e)
	fail("commitment-or-review", commitment != "" || !r.livelihoodDue().IsZero())
	fail("fallback-or-pet-storage", r.intent.heroFallback != nil || r.intent.heroStorage != nil || needsHeroStorage(e))
	fail("rebirth", w.fixedResidentReadyForRebirth(e))
	fail("selected-binding", residentSelectedBid(r.intent).fundedDispatch != res)
	fail("invalid-supply-resume", !w.validSupplyResume(e, res))
	if x := l.entry(res.Entry); x != nil {
		fail("ledger-entry", x.Key != res.Key || residentWorkClosed(x.Status))
	}
	if trip != nil {
		fail("trip-intent", trip.ranking != r.intent.Ranking || !trip.until.Equal(r.intent.Until))
		fail("trip-clock", !trip.deadline.Equal(res.Deadline) || !trip.nextTry.Equal(res.NextTry))
		fail("trip-returned", trip.returned && r.returning)
	}
	switch e.floor {
	case fishingOutskirts:
		fail("field-after-return", trip != nil && !r.returning)
	case fishingVillage, fishingElderHouse, fishingCircuit.marketFloor, fishingCircuit.gearShopFloor, fishingCircuit.accessoryShopFloor, fishingClinic:
	default:
		fail("floor", true)
	}
	fail("plan-entry", e.char.Level < plan.Level || !plan.EntryReady(e.eventDone) || !w.hasItem(e, 2414))
	fail("plan-complete", w.nativeActivityComplete(e, plan))
	fail("fare-hold", w.holdHeroEntryFare(e, plan, heroBagReturnFeather))
	fail("held-ticket", w.residentQuestFeatherCount(e, heroBagReturnFeather) != 0)
	expedition := 0
	if r.circuit != nil {
		expedition = len(r.circuit.expedition)
	}
	return fmt.Sprintf("head=%t quote=%t armed=%t keep=%t failing=%v commitment=%q work=%q floor=%d full=%t returning=%t was-returning=%t route(training=%t native=%q base=%t expedition=%d)",
		l.Resume == res, fare != nil, trip != nil, w.canKeepHeroBagFare(e, l, res), fails, commitment, l.current.Key, e.floor, residentFullBag(e), r.returning, l.wasReturning,
		r.trainingRoute != nil, r.nativeRouteID, r.circuit == &fishingCircuit, expedition)
}

// StarterPetBag draws its own random seed, outside the world's PCG. Regenerate
// only the birth roll of the two native starters, by their own template and
// slot, before growth. No other state or RNG is sourced from the other arm.
func continuitySeedStarterPets2178(d *data.BattleData, bag *petBag) error {
	if bag == nil || bag.freeCount() != PetSlots-2 || bag.Pets[0] == nil || bag.Pets[1] == nil {
		return fmt.Errorf("starter calibration requires the two native starters in slots 0 and 1")
	}
	for slot, pet := range bag.Pets[:2] {
		enemy := d.Enemies[pet.EnemyID]
		if pet.Level != 1 || pet.GetLevel != 1 || pet.Born == nil || enemy == nil ||
			enemy.TempNo != pet.TempNo || d.Temps[enemy.TempNo] == nil {
			return fmt.Errorf("starter calibration requires an untrained native roll at slot %d", slot)
		}
		spec := battle.EnemySpec{Enemy: enemy, Temp: d.Temps[enemy.TempNo], Level: 1}
		rnd := rand.New(rand.NewPCG(151, 0x2178+uint64(slot)))
		roll := petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(0), d.Skills, rnd), pet.Owner)
		pet.Alloc, pet.Born, pet.HP = roll.Alloc, roll.Born, roll.HP
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = roll.Vital, roll.Str, roll.Tgh, roll.Dex
	}
	return nil
}

func continuityStarterControl2178(want, got continuityAssets2178) error {
	if want != got {
		return fmt.Errorf("starter calibration differs at spawn: %s", want.delta(got))
	}
	// Perturb a detached view, never either simulation. Both the full asset
	// equality and the first-difference path must detect a single birth field.
	negative := got
	bag := parsePets(negative.pets)
	if bag.Pets[1] == nil || bag.Pets[1].Born == nil {
		return fmt.Errorf("starter negative control requires the second pet's birth roll")
	}
	bag.Pets[1].Born[0]++
	negative.pets = bag.String()
	if negative == want || want.delta(negative) != "resource-fields=[] inventory-fields=[] pet-fields=[pets.pets[1].born]" {
		return fmt.Errorf("starter negative control did not isolate the second pet's birth field: %s", want.delta(negative))
	}
	return nil
}

// Keep fixture snapshots in memory only. A and B each acquire their own
// native assets; the reference is used for comparison, never for initialization.
type continuityAssetPoint2178 struct {
	tick  int
	stage string
}

type continuityAssets2178 struct {
	resources       [6]int
	inventory, pets string
}

func continuityAssetsAt2178(w *World, e *entity, paid int) continuityAssets2178 {
	return continuityAssets2178{
		[6]int{e.char.Gold, e.char.HP, e.char.MP, w.freeBagSlots(e), w.residentDiscretionaryGold(e), paid},
		e.inv.String(), e.pets.String(),
	}
}

type continuityAssetTrace2178 struct {
	direct map[continuityAssetPoint2178]continuityAssets2178
	paced  bool
	seen   uint8
}

func (a *continuityAssetTrace2178) observe(t *testing.T, point continuityAssetPoint2178, got continuityAssets2178) {
	if !a.paced {
		a.direct[point] = got
		return
	}
	want, ok := a.direct[point]
	if !ok {
		if a.seen&8 == 0 {
			a.seen |= 8
			t.Logf("asset calibration missing A frame tick=%d stage=%s", point.tick, point.stage)
		}
		return
	}
	var diff uint8
	if want.resources != got.resources {
		diff |= 1
	}
	if want.inventory != got.inventory {
		diff |= 2
	}
	if want.pets != got.pets {
		diff |= 4
	}
	if first := diff &^ a.seen; first != 0 {
		a.seen |= first
		t.Logf("asset calibration first category difference tick=%d stage=%s resources=%t inventory=%t pets=%t %s",
			point.tick, point.stage, first&1 != 0, first&2 != 0, first&4 != 0, want.delta(got))
	}
}

func (a continuityAssets2178) delta(b continuityAssets2178) string {
	var resources []string
	for i, name := range [...]string{"wallet", "HP", "MP", "free-slots", "discretionary", "payments"} {
		if a.resources[i] != b.resources[i] {
			resources = append(resources, name)
		}
	}
	var inventory, pets []string
	continuityAssetPaths2178(&inventory, "inventory", []byte(a.inventory), []byte(b.inventory), 2)
	continuityAssetPaths2178(&pets, "pets", []byte(a.pets), []byte(b.pets), 3)
	return fmt.Sprintf("resource-fields=%v inventory-fields=%v pet-fields=%v", resources, inventory, pets)
}

// Field paths and slot indices only: never print contents, identities or saves.
func continuityAssetPaths2178(paths *[]string, path string, a, b []byte, depth int) {
	if bytes.Equal(a, b) || len(*paths) >= 16 {
		return
	}
	if depth > 0 && len(a) > 0 && len(b) > 0 {
		if a[0] == '{' && b[0] == '{' {
			var left, right map[string]json.RawMessage
			if json.Unmarshal(a, &left) == nil && json.Unmarshal(b, &right) == nil {
				keys := make(map[string]bool, len(left)+len(right))
				for k := range left {
					keys[k] = true
				}
				for k := range right {
					keys[k] = true
				}
				for _, k := range slices.Sorted(maps.Keys(keys)) {
					continuityAssetPaths2178(paths, path+"."+k, left[k], right[k], depth-1)
				}
				return
			}
		}
		if a[0] == '[' && b[0] == '[' {
			var left, right []json.RawMessage
			if json.Unmarshal(a, &left) == nil && json.Unmarshal(b, &right) == nil && len(left) == len(right) {
				for i := range left {
					continuityAssetPaths2178(paths, fmt.Sprintf("%s[%d]", path, i), left[i], right[i], depth-1)
				}
				return
			}
		}
	}
	*paths = append(*paths, path)
}

// Compare independently replayed states, never copy A's clocks or assets into B.
type continuityRestBoundary2178 struct {
	tick                    int
	frame                   continuityPaceFrame2178
	restDelay               time.Duration
	walkSpeed               float64
	restUntil               time.Time
	resources               [6]int
	binding                 [3]time.Time
	tries                   int
	bound                   bool
	inventory, pets, random string
}

type continuityPaceFrame2178 struct {
	at                                     [3]int
	next, paced, moved, lastStep, cooldown time.Time
	tokens                                 float64
	goal                                   string
}

func continuityPaceFrameAt2178(e *entity) continuityPaceFrame2178 {
	p, r := e.aiActor, e.aiActor.resident
	return continuityPaceFrame2178{[3]int{e.floor, e.x, e.y}, p.nextStep, p.pacedStep, r.lastMoved, e.lastStep, r.nextPetQuest, e.stepTokens, p.goal}
}

func (f continuityPaceFrame2178) describe(at time.Time) string {
	offset := func(stamp time.Time) string {
		if stamp.IsZero() {
			return "unset"
		}
		return stamp.Sub(at).String()
	}
	return fmt.Sprintf("floor/xy=%v next=%s paced=%s moved=%s last-step=%s tokens=%.2f cooldown=%s action=%q",
		f.at, offset(f.next), offset(f.paced), offset(f.moved), offset(f.lastStep), f.tokens, offset(f.cooldown), f.goal)
}

// Observe actual calls to the existing fake clock, not calls made by fixture
// probes. A site is positive evidence only: a branch can return before calling
// the clock. The last clock site before a change is a lead, not a writer hook.
type continuityCheckoutClock2178 struct {
	active, changed     bool
	until               time.Time
	prior, beforeChange uintptr
	seen                []uintptr
}

func (c *continuityCheckoutClock2178) noteChange(until time.Time) {
	if !until.Equal(c.until) {
		c.until = until
		if !c.changed {
			c.changed, c.beforeChange = true, c.prior
		}
	}
}

func (c *continuityCheckoutClock2178) sample(until time.Time) {
	c.noteChange(until)
	var pc [1]uintptr
	if runtime.Callers(3, pc[:]) == 1 { // skip Callers, sample, and the fake clock closure
		c.prior = pc[0]
		if !slices.Contains(c.seen, pc[0]) {
			c.seen = append(c.seen, pc[0])
		}
	}
}

func continuityClockSite2178(pc uintptr) string {
	if pc == 0 {
		return "not-sampled"
	}
	f, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	_, name, _ := strings.Cut(f.Function, ").")
	if name == "" {
		return "not-sampled"
	}
	return fmt.Sprintf("%s:%d", name, f.Line)
}

// A clock site is positive evidence, not an invocation count.
func (c *continuityCheckoutClock2178) site(function string) string {
	for _, pc := range c.seen {
		s := continuityClockSite2178(pc)
		if name, _, _ := strings.Cut(s, ":"); name == function {
			return s
		}
	}
	return ""
}

func (c *continuityCheckoutClock2178) sites() string {
	var selected []string
	for _, pc := range c.seen {
		s := continuityClockSite2178(pc)
		switch name, _, _ := strings.Cut(s, ":"); name {
		case "stepResidentSelectedSkill", "runResidentScoredAction", "pursueResidentActivity", "stepResidentQuestTravel", "residentActivityBlocked", "executeResidentActivity", "shopBuyUnits":
			if !slices.Contains(selected, s) {
				selected = append(selected, s)
			}
		}
	}
	if len(selected) == 0 {
		return "not-sampled"
	}
	return strings.Join(selected, ",")
}

type continuityHeadSite2178 struct{ stage, site, state string }

type continuityHeadTrace2178 struct {
	active     bool
	historySeq int
	sites      []continuityHeadSite2178
}

func (h continuityHeadTrace2178) has(stage string) bool {
	return slices.ContainsFunc(h.sites, func(s continuityHeadSite2178) bool { return s.stage == stage })
}

// Observe only native clock calls. When RecordAIHistory is on, the clock in
// recordResumeInterrupted's profile write is before its caller clears the head.
// Retain that caller too: the hold check and the detour-stack push share it.
// A missing sample is not proof that a path did not run.
func continuityHeadClock2178() (stage, sites string) {
	var pc [4]uintptr
	n := runtime.Callers(3, pc[:]) // Callers, this helper, fake clock closure
	if n == 0 {
		return "", ""
	}
	frames := runtime.CallersFrames(pc[:n])
	f, more := frames.Next()
	_, name, _ := strings.Cut(f.Function, ").")
	if name == "recordAIProfile" && more {
		f, more = frames.Next()
		_, name, _ = strings.Cut(f.Function, ").")
	}
	switch name {
	case "observeResidentWorkLedger", "recordResumeInterrupted", "noteResidentWorkScriptEnd", "blockResidentWork", "recordResidentWorkResume":
		sites = fmt.Sprintf("%s:%d", name, f.Line)
		if more {
			parent, _ := frames.Next()
			_, caller, method := strings.Cut(parent.Function, ").")
			if !method {
				caller = parent.Function[strings.LastIndex(parent.Function, "/")+1:]
			}
			sites += fmt.Sprintf(" <- %s:%d", caller, parent.Line)
		}
		return name, sites
	}
	return "", ""
}

// A clock sample is inside a real call, not an entry/exit hook. A call that
// never reads the clock can only be bracketed by adjacent observations.
type continuityBattlePet2178 struct {
	seen, available    bool
	hp, maxHP, loyalty int
}

type continuityLineupFrame2178 struct {
	battle, ride, clinicBattle, clinicRide int
	battlePet                              continuityBattlePet2178
	clinic                                 *residentHeroBagClinic
	phase                                  residentHeroBagClinicPhase
	samePatients, care                     bool
	goal, quest, script, run               string
	pc                                     int
	bound, head, mountChosen, battleChosen bool
	intent, deadline, next, review         time.Time
}

func continuityLineupAt2178(w *World, e *entity, l *residentWorkLedger, res *residentWorkResume, paced bool) continuityLineupFrame2178 {
	p, r := e.aiActor, e.aiActor.resident
	bid := residentSelectedBid(r.intent)
	f := continuityLineupFrame2178{
		battle: -1, ride: -1, clinicBattle: -1, clinicRide: -1, pc: -1,
		goal: bid.Goal, quest: bid.Quest, script: bid.Script, bound: bid.fundedDispatch == res, head: l.Resume == res,
		intent: r.intent.Until, deadline: res.Deadline, next: p.nextStep, review: r.nextMountReview,
		care: r.sharedAssist != nil || e.assistTask != nil || r.fundingTreatment,
	}
	if e.pets != nil {
		f.battle, f.ride = e.pets.Battle, e.pets.Ride
	}
	if run := r.script; run != nil {
		f.run, f.pc, f.mountChosen, f.battleChosen = run.entryID, run.pc, run.mountChosen, run.battleChosen
	}
	if trip := res.heroBagReturn; trip != nil && trip.clinic != nil {
		f.clinic = trip.clinic
		f.phase, f.clinicBattle, f.clinicRide = f.clinic.phase, f.clinic.battle, f.clinic.ride
		f.samePatients = e.pets != nil && e.pets.Pets == f.clinic.pets
		if paced && f.phase == heroBagClinicExited {
			// Read-only, no virtual-clock call: distinguish an optional
			// improvement from an injured or unusable battle pet in B.
			if pet := w.petAt(e, f.battle); pet != nil {
				f.battlePet = continuityBattlePet2178{true, w.residentBattlePetAvailable(e, f.battle), pet.HP, w.petMaxHP(pet), w.petLoyalty(e, pet)}
			}
		}
	}
	return f
}

func (f continuityLineupFrame2178) describe(now, origin time.Time) string {
	at := func(v time.Time) string {
		if v.IsZero() {
			return "none"
		}
		return v.Sub(origin).String()
	}
	clinic := "none"
	if f.clinic != nil {
		clinic = fmt.Sprintf("phase=%d same-patients=%t bound-slots=%d/%d", f.phase, f.samePatients, f.clinicBattle, f.clinicRide)
	}
	vitals := ""
	if pet := f.battlePet; pet.seen {
		vitals = fmt.Sprintf(" battle-hp=%d/%d battle-loyalty=%d battle-role-available=%t", pet.hp, pet.maxHP, pet.loyalty, pet.available)
	}
	return fmt.Sprintf("slots=%d/%d%s clinic=[%s] care=%t selected=%s/%s/%s bound=%t head=%t run=%s:%d chosen=%t/%t intent=%s live=%t deadline=%s live=%t next=%s mount-review=%s",
		f.battle, f.ride, vitals, clinic, f.care, f.goal, f.quest, f.script, f.bound, f.head, f.run, f.pc, f.mountChosen, f.battleChosen,
		at(f.intent), now.Before(f.intent), at(f.deadline), now.Before(f.deadline), at(f.next), at(f.review))
}

type continuityLineupPoint2178 struct {
	stage, site string
	frame       continuityLineupFrame2178
}

type continuityLineupTrace2178 struct {
	paced, active                        bool
	clinic, battle, ride, train, unbound bool // first witnesses per arm, not counters
	steps                                uint64
	last                                 continuityLineupPoint2178
	points                               []continuityLineupPoint2178
	changes                              []string
}

func (h *continuityLineupTrace2178) begin(before continuityLineupFrame2178, steps uint64) {
	h.active, h.steps = true, steps
	h.last = continuityLineupPoint2178{"before", "phase-boundary", before}
	h.points, h.changes = append(h.points[:0], h.last), h.changes[:0]
}

func (h *continuityLineupTrace2178) sample(stage, site string, frame continuityLineupFrame2178) {
	p := continuityLineupPoint2178{stage, site, frame}
	mark := func(seen *bool, name string, changed bool) {
		if !*seen && changed {
			*seen = true
			h.changes = append(h.changes, fmt.Sprintf("%s between %s[%s] and %s[%s]", name, h.last.stage, h.last.site, stage, site))
			if h.points[len(h.points)-1] != h.last {
				h.points = append(h.points, h.last)
			}
		}
	}
	prior := h.last.frame
	if h.paced {
		mark(&h.clinic, "clinic-binding", frame.clinic != nil)
		if frame.clinic != nil {
			battle, ride := frame.clinicBattle, frame.clinicRide
			if frame.clinic == prior.clinic {
				battle, ride = prior.battle, prior.ride
			}
			mark(&h.battle, "first-battle-change", frame.battle != battle)
			mark(&h.ride, "first-ride-change", frame.ride != ride)
		}
	} else {
		mark(&h.train, "first-train", frame.goal == "train" && prior.goal != "train")
		mark(&h.unbound, "first-unbound", prior.bound && !frame.bound)
	}
	// Keep distinct positive mount sites (including the native profile event
	// after comparison and the publication on invalid ride), stage boundaries,
	// and changed states only. Consecutive identical clock samples add nothing.
	prev := h.points[len(h.points)-1]
	if p.stage != prev.stage || p.frame != prev.frame || p.stage == "mount" && p.site != prev.site {
		h.points = append(h.points, p)
	}
	h.last = p
}

func (h *continuityLineupTrace2178) end(t *testing.T, tick int, phase string, watchRest bool, after continuityLineupFrame2178, steps uint64, adaptive bool, now, origin time.Time) {
	h.active = false
	h.sample("after", "phase-boundary", after)
	if len(h.changes) == 0 && !watchRest && after.head {
		return
	}
	mount, battle := "not-scheduled-here", "not-scheduled-here"
	if phase == "native-step-and-ledger" {
		if steps == h.steps {
			mount, battle = "no-native-resident-step", "no-native-resident-step"
		} else {
			mount, battle = "no-clock-witness (skip or silent)", "no-clock-witness (skip or silent)"
		}
	}
	for _, p := range h.points {
		if p.stage == "mount" {
			mount = "clock-witness"
		}
		if p.stage == "battle-pet" {
			battle = "clock-witness"
		}
	}
	t.Logf("lineup first difference tick=%d phase=%s changes=%v adaptive=%t ready-before=%t mount=%q battle-pet=%q resident-step-count=%d",
		tick, phase, h.changes, adaptive, !now.Before(h.points[0].frame.next), mount, battle, steps-h.steps)
	for _, p := range h.points {
		t.Logf("lineup sample tick=%d stage=%s site=%q [%s]", tick, p.stage, p.site, p.frame.describe(now, origin))
	}
}

func continuityLineupClock2178() (stage, site string) {
	var pc [64]uintptr
	n := runtime.Callers(3, pc[:]) // Callers, this helper, fake clock closure
	if n == 0 {
		return "", ""
	}
	frames := runtime.CallersFrames(pc[:n])
	var leaf, outer runtime.Frame
	for i := 0; ; i++ {
		f, more := frames.Next()
		if i == 0 {
			leaf = f
		}
		_, method, _ := strings.Cut(f.Function, ").")
		// The outermost known phase wins. A step's nested helper is not a
		// second scheduler call. Keep the native caller and exact clock site.
		switch method {
		case "pendingCavePair":
			stage, outer = "pending-pair", f
		case "maintainAIActorMount":
			stage, outer = "mount", f
		case "improveResidentBattlePet":
			stage, outer = "battle-pet", f
		case "stepAIResident":
			stage, outer = "resident-step", f
		case "observeResidentWorkLedger":
			stage, outer = "ledger", f
		case "tryResolve":
			stage, outer = "battle-settlement", f
		}
		if !more {
			break
		}
	}
	if stage == "" {
		return "", ""
	}
	_, method, _ := strings.Cut(outer.Function, ").")
	_, caller, _ := strings.Cut(leaf.Function, ").")
	return stage, fmt.Sprintf("%s:%d via %s:%d", method, outer.Line, caller, leaf.Line)
}

func continuityHeadState2178(w *World, e *entity, l *residentWorkLedger, res *residentWorkResume, plan activities.Plan) string {
	r, stats := e.aiActor.resident, &w.aiActors.workLedgerStats
	now := w.now()
	bid := residentSelectedBid(r.intent)
	step, ok := w.residentActivityStep(e, plan)
	entry, stage := "", ""
	if x := l.entry(res.Entry); x != nil {
		entry = string(x.Status)
	}
	if r.script != nil {
		stage = fmt.Sprintf("%s:%d", r.script.entryID, r.script.pc)
	}
	clinic := "none"
	if trip := res.heroBagReturn; trip != nil && trip.clinic != nil && e.pets != nil {
		c := trip.clinic
		clinic = fmt.Sprintf("phase=%d same-patients=%t battle=%d/%d ride=%d/%d competing-care=%t", c.phase,
			c.pets == e.pets.Pets, c.battle, e.pets.Battle, c.ride, e.pets.Ride, r.sharedAssist != nil || e.assistTask != nil || r.fundingTreatment)
	}
	return fmt.Sprintf("at=%d/%d,%d head=%t replaced=%t selected=%s/%s/%s bound=%t intent-live=%t deadline-live=%t entry=%q stale=%t supply-valid=%t step=%t/%s→%d step-reason=%q run=%q stack=%d queue=%d counters(resume-interrupted=%d stack-push=%d script-interrupted=%d) clinic=[%s] keep=[%s]",
		e.floor, e.x, e.y, l.Resume == res, l.Resume != nil && l.Resume != res, bid.Goal, bid.Quest, bid.Script, bid.fundedDispatch == res,
		now.Before(r.intent.Until), now.Before(res.Deadline), entry, w.staleFundedActivity(res, now), w.validSupplyResume(e, res),
		ok, step.Target.Action, step.Target.To, step.Blocked, stage, len(l.Stack), len(l.ResumeNext),
		stats.ResumeMisses.Interrupted, stats.Interrupts, stats.Model.ScriptOutcomes.Interrupted, clinic, continuityBagReturnState2178(w, e, l, res, plan))
}

// A queue entry, the selected funded bid and a running interpreter are
// different witnesses. Keep the original head identity even if it disappears.
// Only report changed state, not movement or the passing clock on every tick.
func continuityDispatchState2178(w *World, e *entity, l *residentWorkLedger, original *residentWorkResume, at time.Time, plan activities.Plan) (string, bool) {
	r, now := e.aiActor.resident, w.now()
	head, entry, run := "", "", ""
	if l.Resume != nil {
		head = l.Resume.Key
	}
	if x := l.entry(original.Entry); x != nil {
		entry = string(x.Status)
	}
	if r.script != nil {
		run = fmt.Sprintf("%s:%d", r.script.entryID, r.script.pc)
	}
	bid, stats := residentSelectedBid(r.intent), &w.aiActors.workLedgerStats
	selected := bid.fundedDispatch == original && bid.Goal == original.Bid.Goal && bid.Quest == original.Bid.Quest && bid.Script == original.Bid.Script
	clinic := "none"
	if trip := original.heroBagReturn; trip != nil && trip.clinic != nil {
		clinic = [...]string{"approach", "inside", "treated", "exited"}[trip.clinic.phase]
	}
	return fmt.Sprintf("head=%q original=%t next=%d entry=%q tries=%d retry-ready=%t deadline=+%s live=%t stale=%t applied/resumed/failed=%d/%d/%d misses=%+v intent=%s/%s/%s bound=%t intent-live=%t valid=%t blocked=%t run=%q assist=%t clinic=%s returning=%t busy=%t in-fight=%t cooldown=%t trials=%d gate-layover=%t floor=%d wallet=%d available=%d working=%d slots=%d held=%d ticket-paid=%t",
		head, l.Resume == original, len(l.ResumeNext), entry, original.Tries, !now.Before(original.NextTry), original.Deadline.Sub(at), now.Before(original.Deadline), w.staleFundedActivity(original, now),
		stats.ResumeApplied, stats.Resumed, stats.ResumeFailed, stats.ResumeMisses, bid.Goal, bid.Quest, bid.Script, selected, now.Before(r.intent.Until), selected && w.validSupplyResume(e, original),
		w.residentWorkBlocked(e, original.Bid), run, r.sharedAssist != nil || e.assistTask != nil, clinic, r.returning, e.busy(), e.fight != nil, now.Before(r.nextPetQuest), w.aiActors.activeScriptTrials, r.training.gateLayover,
		e.floor, e.char.Gold, w.residentDiscretionaryGold(e), w.residentTravelWorkingGold(e, plan)+heroStorageReserve(e, plan), w.freeBagSlots(e), w.residentQuestFeatherCount(e, "feather:1000"), original.ticketPaid), l.Resume != original
}

// Report deltas from the saved preflight times, not from the resume itself.
// Queue and head are captured independently: promotion can reset Since, but
// Away records queue-time minus the source frame's At.
func continuityLedgerTiming2178(w *World, l *residentWorkLedger, blockKey, resumeKey string, at, until time.Time) string {
	block, filler := "absent", "absent"
	if b := l.block(blockKey); b != nil {
		block = fmt.Sprintf("at-original-at=%s released=%t", b.At.Sub(at), !b.Released.IsZero())
		if f := b.Filler; f != nil {
			filler = fmt.Sprintf("at-original-at=%s resumable=%t", f.Frame.At.Sub(at), f.Frame.Resumable)
		}
	}
	resume := func(r *residentWorkResume) string {
		if r == nil {
			return "absent"
		}
		return fmt.Sprintf("key=%s since-original-at=%s away=%ds deadline-original-until=%s", r.Key, r.Since.Sub(at), r.Away, r.Deadline.Sub(until))
	}
	var queued *residentWorkResume
	for i := range l.ResumeNext {
		if l.ResumeNext[i].Key == resumeKey {
			queued = &l.ResumeNext[i]
			break
		}
	}
	stats := &w.aiActors.workLedgerStats
	return fmt.Sprintf("now-original-at=%s now-original-until=%s block=(%s) filler=(%s) head=(%s) next=%d wanted-in-next=(%s) filler-closures=%d resume-queued=%d",
		w.now().Sub(at), w.now().Sub(until), block, filler, resume(l.Resume), len(l.ResumeNext), resume(queued), stats.FillersClosed, stats.ResumeQueued)
}

// The original encounter table can supply zero items in two paid fights. For
// only the second encounter, duplicate each eligible enemy's own native drop
// at 1000/1000 in the private table. A roll can spawn just one enemy; that enemy
// must offer two entries for the test to exercise filling both free slots.
// PickEnemies, NewEnemy, owner assignment and grant-to-bag remain real. Do not
// use this fixture to claim natural rates or modify runtime rules.
func continuityRefillEnemies2178(t *testing.T, game *data.Game, area *data.EncountArea) map[int]*data.Enemy {
	t.Helper()
	if area.Index != 28 || area.EventNow > 0 || area.EventDone > 0 {
		t.Fatalf("fixture needs the original unmodified fishing encounter area 28, got %d", area.Index)
	}
	out := maps.Clone(game.Battle.Enemies)
	var changed int
	for i, id := range area.Groups {
		g := game.Battle.Groups[id]
		if g == nil || area.GroupProbs[i] <= 0 {
			continue
		}
		if g.AppearItem != -1 || g.HideItem != -1 {
			t.Fatalf("fixture does not model gated enemies: group=%d", id)
		}
		for j, id := range g.Enemies {
			e := game.Battle.Enemies[id]
			if e == nil || g.Probs[j] <= 0 {
				continue
			}
			if e.Items[0] <= 0 || e.ItemProbs[0] <= 0 || game.Items[e.Items[0]] == nil || e.Items[1] > 0 || e.ItemProbs[1] > 0 {
				t.Fatalf("fixture needs one defined native drop per eligible enemy: enemy=%d", id)
			}
			row := *e
			row.Items[1] = row.Items[0]
			row.ItemProbs[0], row.ItemProbs[1] = 1000, 1000
			out[id] = &row
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("fixture did not find any eligible drop rows")
	}
	return out
}

// Preserve the actual before/after state, not the de-duplicated checkout key.
// Eligibility is the same original unpaid head and selected bid with a live
// supply authorization; the narrower bag-return keeper is reported separately.
type continuityApproachFrame2178 struct {
	pace                             continuityPaceFrame2178
	clock, intent, deadline, nextTry time.Time
	head, bound, paid, supply, keep  bool
	armed, returning, busy           bool
	selected, entry, action, blocked string
	target                           [4]int
	wallet, tries, stack, queued     int
}

func continuityApproachAt2178(w *World, e *entity, l *residentWorkLedger, head *residentWorkResume, plan activities.Plan, now time.Time) continuityApproachFrame2178 {
	r := e.aiActor.resident
	bid := residentSelectedBid(r.intent)
	step, ok := w.residentActivityStep(e, plan)
	f := continuityApproachFrame2178{
		pace: continuityPaceFrameAt2178(e), clock: now, intent: r.intent.Until, deadline: head.Deadline, nextTry: head.NextTry,
		head: l.Resume == head, bound: bid.fundedDispatch == head, paid: head.ticketPaid,
		armed: head.heroBagReturn != nil, returning: r.returning, busy: e.busy(),
		selected: bid.Goal + "/" + bid.Quest + "/" + bid.Script,
		wallet:   e.char.Gold, tries: head.Tries, stack: len(l.Stack), queued: len(l.ResumeNext),
	}
	if f.head && !f.paid {
		f.supply = w.validSupplyResume(e, head)
		f.keep = w.canKeepHeroBagFare(e, l, head)
	}
	if entry := l.entry(head.Entry); entry != nil {
		f.entry = string(entry.Status)
	}
	if ok {
		f.action, f.blocked = step.Target.Action, step.Blocked
		f.target = [4]int{step.Target.Floor, step.Target.At[0], step.Target.At[1], step.Target.To}
	}
	return f
}

func (f continuityApproachFrame2178) eligible() bool {
	return f.head && f.bound && !f.paid && f.supply && f.clock.Before(f.intent) && f.clock.Before(f.deadline)
}

func (f continuityApproachFrame2178) describe(at time.Time) string {
	if f.clock.IsZero() {
		return "unsampled"
	}
	return fmt.Sprintf("%s eligible=%t head=%t bound=%t paid=%t supply=%t keep=%t armed=%t returning=%t busy=%t intent-left=%s deadline-left=%s next-try-offset=%s selected=%q entry=%q target=%q/%v block=%q wallet=%d tries=%d stack=%d queue=%d",
		f.pace.describe(at), f.eligible(), f.head, f.bound, f.paid, f.supply, f.keep, f.armed, f.returning, f.busy,
		f.intent.Sub(f.clock), f.deadline.Sub(f.clock), f.nextTry.Sub(at), f.selected, f.entry, f.action, f.target, f.blocked,
		f.wallet, f.tries, f.stack, f.queued)
}

type continuityApproachTick2178 struct {
	tick                  int
	mode                  string
	ready, noPath         bool
	before, after, ledger continuityApproachFrame2178
}

func (s continuityApproachTick2178) end() continuityApproachFrame2178 {
	if !s.ledger.clock.IsZero() {
		return s.ledger
	}
	return s.after
}

type continuityApproachTrace2178 struct {
	pending, prev, moved, still, stillPrev, trailingStill continuityApproachTick2178
	lossPrev, loss, lossNext                              continuityApproachTick2178
	lossPhase                                             string
}

func (r *continuityApproachTrace2178) done() bool { return r.lossNext.tick != 0 }

func (r *continuityApproachTrace2178) observe(s continuityApproachTick2178) {
	r.pending = continuityApproachTick2178{}
	if r.loss.tick != 0 {
		if r.lossNext.tick == 0 {
			r.lossNext = s
		}
		return
	}
	end := s.end()
	if !s.after.paid && !end.paid && s.after.wallet >= s.before.wallet && end.wallet >= s.before.wallet {
		switch {
		case r.prev.tick+1 == s.tick && r.prev.end().eligible() && !s.before.eligible():
			r.lossPhase = "between-ticks/before"
		case s.before.eligible() && !s.after.eligible():
			r.lossPhase = s.mode
		case s.after.eligible() && !end.eligible():
			r.lossPhase = "direct-ledger"
		}
	}
	if r.lossPhase != "" {
		r.lossPrev, r.loss = r.prev, s
		return
	}
	if s.before.eligible() && s.after.eligible() && end.eligible() && s.mode != "battle" {
		if s.before.pace.at != s.after.pace.at {
			r.moved = s
			r.trailingStill = continuityApproachTick2178{}
		} else if s.ready {
			if r.still.tick == 0 {
				r.stillPrev, r.still = r.prev, s
			}
			if r.trailingStill.tick == 0 {
				r.trailingStill = s
			}
		}
	}
	r.prev = s
}

func (r continuityApproachTrace2178) report(t *testing.T, at time.Time) {
	t.Helper()
	t.Logf("unpaid approach loss phase=%q (empty means not witnessed); ready-still is not necessarily blocked", r.lossPhase)
	for _, p := range []struct {
		name string
		s    continuityApproachTick2178
	}{
		{"last-eligible-displacement", r.moved}, {"adjacent-before-first-ready-still", r.stillPrev},
		{"first-ready-without-displacement", r.still}, {"first-ready-still-since-last-displacement", r.trailingStill},
		{"adjacent-before-loss", r.lossPrev}, {"first-loss", r.loss}, {"adjacent-after-loss", r.lossNext},
		{"last-complete", r.prev}, {"incomplete", r.pending},
	} {
		if p.s.tick == 0 {
			t.Logf("unpaid approach %s: unsampled", p.name)
			continue
		}
		t.Logf("unpaid approach %s tick=%d mode=%s ready=%t no-path-site-seen=%t before=[%s] after=[%s] direct-ledger=[%s]",
			p.name, p.s.tick, p.s.mode, p.s.ready, p.s.noPath, p.s.before.describe(at), p.s.after.describe(at), p.s.ledger.describe(at))
	}
}
