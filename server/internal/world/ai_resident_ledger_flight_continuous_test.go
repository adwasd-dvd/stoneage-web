package world

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

// A local fixed answer, not the combined branch's projection or transport.
// A non-ledger call cannot pick an activity. Its normal scheduler/budget
// effects are retained in this single-branch fixture.
type ledger714FixedModel struct {
	option  string
	input   chan actorObservation
	observe func(actorObservation)
}

func (m ledger714FixedModel) Reply(ctx context.Context, _ string, raw string) (string, error) {
	choices := LedgerChoices(ctx)
	if len(choices) == 0 {
		return "", fmt.Errorf("fixed fixture only answers ledger choices")
	}
	if m.input != nil || m.observe != nil {
		var obs actorObservation
		ok := json.Unmarshal([]byte(raw), &obs) == nil && slices.Equal(choices, obs.Options)
		if m.input != nil {
			if !ok {
				return "", fmt.Errorf("fixed fixture did not receive the advertised choices")
			}
			select {
			case m.input <- obs:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		if ok && m.observe != nil {
			m.observe(obs)
		}
	}
	answer := "keep"
	if slices.Contains(choices, m.option) {
		answer = m.option
	}
	return `{"goal":` + strconv.Quote(answer) + `}`, nil
}

// This fixture deliberately fails if none of the independent learner arms
// recovers: the trace is not a pass for the gameplay claim. Unlike the focused
// checkpoint tests, both residents walk all 240 virtual seconds independently.
func TestResidentLedgerFlightContinuous714(t *testing.T) {
	ledgerFlightPair714(t, false)
}

// Keep the same population, seed, visibility, interruption and 240 turns,
// but require a first answer to advance directly without a retry. The
// legacy event-staleness/reask case above stays a separate assertion.
func TestResidentLedgerFlightNaturalFirst714(t *testing.T) {
	ledgerFlightPair714(t, true)
}

func ledgerFlightPair714(t *testing.T, naturalFirst bool) {
	t.Helper()
	recovered := 0
	for _, seed := range []int{1941, 1942, 2670} {
		for _, shown := range []bool{true, false} {
			name := "hidden"
			if shown {
				name = "shown"
			}
			t.Run(fmt.Sprintf("seed_%d_%s", seed, name), func(t *testing.T) {
				w, _, _ := setup(t)
				completed := false
				w.Do(func() {
					w.rnd = rand.New(rand.NewPCG(uint64(seed), 2670))
					residents, now := bbsResidents(t, w, 2, true)
					seedLedgerFlightPets714(t, w, residents, seed)
					w.EnableAIResidentExpeditions()
					if err := w.EnableResidentWorkLedger("on"); err != nil {
						t.Fatal(err)
					}
					author, learner := residents[0], residents[1]
					if author == learner || author.char.ID == learner.char.ID || author.aiActor.resident == learner.aiActor.resident {
						t.Fatal("the two starts are not independent residents")
					}
					author.char.Level = 50
					first, second := author.aiActor, learner.aiActor
					second.suspended = true
					w.removeAIActor(second)
					if !w.warpForAny(author, fishingVillage, 91, 90, false) || len(w.aiActors.bbs.posts) != 0 {
						t.Fatal("fixture: author needs the normal start and no seeded post")
					}
					program := &activities.Script{ID: "ledger-share-test", Title: "补给脚本", RunMinutes: 5}
					w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
					ledgerFlightContinuous714(t, w, author, now, program, false, 0, nil, false)
					first.suspended = true
					w.removeAIActor(first)
					*now = now.Add(time.Second)
					second.suspended = false
					learner = w.placeAIActor(second, fishingVillage, 91, 90)
					if learner == nil || learner.aiActor.resident.workLedger == author.aiActor.resident.workLedger {
						t.Fatal("learner has no independent ledger")
					}
					learner.char.Level = 50
					w.rnd = rand.New(rand.NewPCG(uint64(seed), 2670))
					w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
					// No fabricated post. Only the first resident's actual evidence
					// for this program is masked. Log absence rather than assigning
					// an effect to an unexposed learner.
					var posts int
					w.aiActors.bbs.posts = slices.DeleteFunc(w.aiActors.bbs.posts, func(p *ResidentBBSPost) bool {
						matching := p.Experience != nil && p.Experience.Key.Program == program.ID
						if matching {
							posts++
						}
						return matching && !shown
					})
					t.Logf("author matching posts=%d visible=%t experience_enabled=%t", posts, shown, w.residentSupplySharingEnabled())
					visible := 0
					if shown {
						visible = posts
					}
					if ledgerFlightContinuous714(t, w, learner, now, program, true, visible, nil, naturalFirst) {
						recovered++
					}
					completed = true
				})
				if !completed || w.Panics() != 0 {
					t.Fatal("incomplete 240-second world sample")
				}
			})
		}
	}
	if !naturalFirst && recovered == 0 {
		t.Error("natural_recovery: no learner reasked, made one bound purchase, and used it at the original PC within 240s")
	}
}

func seedLedgerFlightPets714(t *testing.T, w *World, residents []*entity, seed int) {
	t.Helper()
	for i, e := range residents {
		d := w.game.Battle
		for k, pet := range e.pets.Pets {
			if pet == nil {
				continue
			}
			enemy := d.Enemies[pet.EnemyID]
			spec := battle.EnemySpec{Enemy: enemy, Temp: d.Temps[enemy.TempNo], Level: 1}
			rng := rand.New(rand.NewPCG(uint64(seed), uint64(1000*i+10*k+2670)))
			given := petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(0), d.Skills, rng), e.char.ID)
			if given.TempNo != pet.TempNo || pet.Level != 1 {
				t.Fatal("unexpected starting pet")
			}
			if k == e.pets.Battle && w.petLoyalty(e, given) < 85 {
				given.addVariableAI((85 - w.petLoyalty(e, given)) * 100)
			}
			e.pets.Pets[k] = given
		}
		e.char.Pets = e.pets.String()
		e.aiActor.char.Pets = e.char.Pets
	}
}

func ledgerFlightContinuous714(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, learner bool, visible int, authorSample *ledger714AuthorSample, naturalFirst bool) bool {
	t.Helper()
	actor, r := e.aiActor, e.aiActor.resident
	step := func() { *now = now.Add(time.Second); w.stepAIActors(*now, true, true, false) }
	gear := r.nextGearSupply
	f := interruptLedgerFlight(t, w, e, now, program, 5000, true, step)
	r.nextGearSupply = gear // undo interruption fixture's gear suppression before sampling
	l, key := r.workLedger, "script:"+program.ID
	p, stats := &l.planner, &w.aiActors.workLedgerStats.Model
	originalBlock := l.block(key)
	if b := originalBlock; b == nil || b.checkpoint == nil || b.checkpoint.run != f.run || f.run.pc != 2 {
		t.Fatal("fixture: no interrupted original instance at PC2")
	} else if learner && !naturalFirst {
		// Match the spent-filler arm of the source observation. No changes
		// to intent, scheduler timers, eligibility or the original expiry.
		if b.Filler != nil {
			b.Filler.Until = *now
		}
		b.Fill = true
	}
	role := "author"
	var brain *AIActorBrain
	var input chan actorObservation
	option := "action/supply/" + key
	if learner {
		role = "learner"
		input = make(chan actorObservation, 1)
		model := ledger714FixedModel{option: option, observe: func(obs actorObservation) {
			// Evidence only. Missing samples must not change the fixed answer.
			select {
			case input <- obs:
			default:
			}
		}}
		brain = NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
		w.EnableResidentLedgerModel()
		w.UseAIActorBrain(brain)
		defer w.UseAIActorBrain(nil)
		if !naturalFirst {
			p.next = *now
			p.queue(ledgerPlanBlocked, *now)
		}
	}
	start, life, trans := *now, e.char.ID, e.char.Trans
	checkpoint, gap := originalBlock.checkpoint, ledgerGapOf(originalBlock)
	var firstOwned *residentLedgerPlanRequest
	var firstOwnedAt, appliedAt, repeatedOffers int
	var firstOwnedBound, directPaid, checkoutMatches bool
	var boundTask *playerAssistTask
	var boundOrder *residentLedgerSupplyQuote
	first, firstEligible, second, paidAt, advancedAt := 0, 0, 0, 0, 0
	checkouts, debit, priorAnswers, reasks := 0, 0, 0, 0
	covered, firstRetiredOnEvent, modelPaidThenAdvanced := false, false, false
	var cleared, stages []string
	var chargeThisTick int
	w.aiActors.ledgerFlightTrace = func(subject *entity, stage string, amount int) {
		if subject != e {
			return
		}
		n := int(now.Sub(start) / time.Second)
		stages = append(stages, stage)
		switch stage {
		case "quote_eligible":
			if firstEligible == 0 {
				firstEligible = n
			}
		case "reasked":
			reasks++
			second = n
		case "checkout":
			checkouts++
			debit += amount
			chargeThisTick += amount
			if naturalFirst && boundOrder != nil {
				// The purchase callback runs before the supply cursor advances.
				task, order := ledger714ActiveSupplyOrder(e)
				checkoutMatches = task == boundTask && order == boundOrder && amount == boundOrder.fact.Gold
			}
		default:
			if strings.HasPrefix(stage, "clear:") || strings.HasPrefix(stage, "not_armed:") || strings.HasPrefix(stage, "retire:") {
				cleared = append(cleared, strconv.Itoa(n)+":"+stage)
			}
		}
	}
	defer func() { w.aiActors.ledgerFlightTrace = nil }()
	var acquired *Item
	var window []string
	var firstRequest, lastRequest *residentLedgerPlanRequest
	firstSent, returned, firstActionHome, firstPlannerHome, firstReadyHome := 0, 0, 0, 0, 0
	if authorSample != nil {
		authorSample.init(e, f, program)
	}
	for i := 1; i <= 240; i++ {
		stages, chargeThisTick, checkoutMatches = stages[:0], 0, false
		next := now.Add(time.Second)
		// Label actual outer scheduler exclusions. Inner gates arrive via
		// the diagnostic hook; a branch not instrumented stays unknown.
		outer := ""
		switch {
		case actor.entity != e || actor.suspended:
			outer = "not_current"
		case e.fight != nil:
			outer = "battle"
		case e.busy():
			outer = "busy_watch_or_trade"
		case next.Before(actor.nextStep) && !actor.nextStep.Equal(actor.pacedStep):
			outer = "next_step"
		case actor.owner != nil || e.party != nil && !residentOwnTeam(e):
			outer = "owner_or_party"
		}
		floor, pc, before := e.floor, f.run.pc, e.char.Gold
		eventsBefore, dueBefore, untilBefore, pacedBefore := p.events, p.next, p.until, actor.pacedStep
		pre := ledger714FlightFrame(e, l, key, checkpoint, gap, next)
		pendingBefore := p.pending
		var taskBefore *playerAssistTask
		var orderBefore *residentLedgerSupplyQuote
		if naturalFirst {
			taskBefore, orderBefore = ledger714ActiveSupplyOrder(e)
		}
		spendableBefore, reservedBefore := 0, 0
		if authorSample != nil {
			spendableBefore, reservedBefore = w.residentDiscretionaryGold(e), w.residentProtectedGold(e)
		}
		items := w.contractItemCount(e, f.missing)
		_, ticketBefore := w.residentScriptNamedItem(e, f.missing.Name)
		step()
		if brain != nil {
			// Deliver the local answer without advancing virtual time. The
			// following native step still owns all revalidation and actions.
			select {
			case brain.decisions <- struct{}{}:
				<-brain.decisions
			case <-time.After(10 * time.Second):
				t.Fatalf("local reply did not finish at +%ds", i)
			}
			w.drain()
		}
		q := p.pending
		if learner && returned == 0 && floor == 2001 && e.floor == fishingVillage {
			returned = i
		}
		var offered actorObservation
		if brain != nil {
			select {
			case offered = <-input:
			default:
			}
		}
		asked := slices.Contains(stages, "asked")
		if learner && (asked || i == 51 || i >= 72 && i <= 75 || i == 111) {
			deferredOriginal := q != nil && q.flightDeferred != nil && q.flightDeferred.gaps[key] == gap
			t.Logf("714 flight edge t=%d %s before=[%+v] after=[%+v] deferred_original=%t %s", i, strings.Join(stages, "/"), pre,
				ledger714FlightFrame(e, l, key, checkpoint, gap, *now), deferredOriginal, ledger714Question(q, offered, option, f))
		}
		wasOwned := pre.Owned && eventsBefore&ledgerPlanBlocked != 0 || pre.Parked || pre.Restored || pre.RetryOwned
		if naturalFirst && asked && q != nil && q.blocked {
			// A parked original gap can coexist with a real question for other
			// work. Count only a request actually carrying its quote.
			if offer, quoted := q.supply[option]; quoted {
				switch {
				case firstOwned != nil && offer.run == f.run && offer.pc == 2:
					repeatedOffers++
				case firstOwned == nil && wasOwned && (q.flightDeferred == nil || q.flightDeferred.gaps[key] != gap):
					firstOwnedAt, firstOwned = i, q
					check := q.flightCheck
					firstOwnedBound = q.replied && q.reply == option && q.floor == fishingVillage && q.flightRecheck == nil &&
						check != nil && check.life == life && check.entry == f.entryID && check.key == key && check.gap == gap &&
						check.checkpoint == checkpoint && check.pc == 2 && offer.run == f.run && offer.pc == 2 &&
						offer.fact.Count == 1 && offer.fact.Gold == f.price && slices.Contains(offered.Options, option)
				}
			}
		}
		if asked && firstSent == 0 {
			firstSent = i
			t.Logf("714 %s first question t=%d %s", role, i, ledger714Question(q, offered, option, f))
		}
		if returned > 0 && i > returned && floor == fishingVillage {
			if firstActionHome == 0 && !pacedBefore.Equal(actor.pacedStep) && actor.pacedStep.Equal(next.Add(residentStepGap)) {
				firstActionHome = i
				t.Logf("714 %s first dispatch after return: t=%d return=%d end_floor=%d outer=%q stages=%s", role, i, returned, e.floor, outer, strings.Join(stages, "/"))
			}
			entered := slices.ContainsFunc(stages, ledger714PlannerStage)
			ready := slices.Contains(stages, "asked") || slices.Contains(stages, "reasked") || slices.Contains(stages, "actor_planning") || slices.Contains(stages, "decision_slot") || slices.Contains(stages, "budget_pool") || slices.Contains(stages, "budget_actor")
			if e.floor == fishingVillage && (entered && firstPlannerHome == 0 || ready && firstReadyHome == 0) {
				block := l.block(key)
				checkpoint := block != nil && block.checkpoint != nil && block.checkpoint.run == f.run && block.checkpoint.valid(e, program, *now)
				t.Logf("714 %s planner after return: t=%d return=%d reached_request_gate=%t stages=%s events_before=%d next_in=%s window_remaining=%s original_checkpoint_after=%t %s",
					role, i, returned, ready, strings.Join(stages, "/"), eventsBefore, dueBefore.Sub(next).Round(time.Second), untilBefore.Sub(next).Round(time.Second), checkpoint, ledger714Question(q, offered, option, f))
				if firstPlannerHome == 0 {
					firstPlannerHome = i
				}
				if ready && firstReadyHome == 0 {
					firstReadyHome = i
				}
			}
		}
		if firstRequest != nil && lastRequest == firstRequest && q != firstRequest && slices.Contains(stages, "retire:event") {
			firstRetiredOnEvent = true
		}
		if q != nil && q != lastRequest && q.replied && q.reply == option {
			priorAnswers++
			if first == 0 {
				first, firstRequest = i, q
				offer := q.supply[option]
				covered = q.flightCheck != nil && offer.run == f.run && offer.pc == 2 && offer.fact.Gold == f.price
			}
		}
		lastRequest = q
		afterItems := w.contractItemCount(e, f.missing)
		same := actor.entity == e && e.char.ID == life && e.char.Trans == trans && actor.resident == r && r.workLedger == l
		entry := l.find(residentTierShort, key)
		// The native planner clears pending when it applies the answer. Bind
		// the new order then, not on a later checkout step.
		if naturalFirst && firstOwnedBound && pendingBefore == firstOwned && q == nil && !asked &&
			slices.Contains(stages, "pending") && same && entry != nil && entry.ID == f.entryID && pre.SamePC2 && f.run.pc == 2 {
			task, order := ledger714ActiveSupplyOrder(e)
			offer := firstOwned.supply[option]
			if task != nil && task != taskBefore && order != nil && order.directFlight() && order.run == f.run && order.pc == 2 &&
				order.fact.Gold == f.price && order.sameSource(offer) && order.sameGuide(offer) {
				boundTask, boundOrder, appliedAt = task, order, i
			}
		}
		if authorSample != nil {
			sameEntry := same && entry != nil && entry.ID == f.entryID
			authorSample.observe(w, e, i, next, before, spendableBefore, reservedBefore, pc, items, afterItems, ticketBefore, sameEntry)
		}
		if same && entry != nil && entry.ID == f.entryID && f.run.flight != nil && f.run.pc == 2 &&
			slices.Contains(stages, "checkout") && items == 0 && afterItems == 1 && before-e.char.Gold == f.price {
			acquired, paidAt = f.run.flight.ticket, i
			if naturalFirst {
				directPaid = checkoutMatches && taskBefore == boundTask && orderBefore == boundOrder && appliedAt < i
			}
		}
		if slices.Contains(stages, "advance") && acquired != nil && ticketBefore == acquired && paidAt < i && same && entry != nil && entry.ID == f.entryID &&
			r.script == f.run && pc == 2 && f.run.pc == 3 && e.floor == 5000 && items == 1 && afterItems == 0 {
			advancedAt = i
			modelPaidThenAdvanced = true
		}
		if outer == "" && len(stages) == 0 {
			outer = "not_observed_at_planner"
		}
		window = append(window, fmt.Sprintf("%d:%d>%d,%s,%s,w%t,q%t,b%d,m%d,d%d,%d>%d,%d>%d,g%d,c%d", i,
			floor, e.floor, outer, strings.Join(stages, "/"), p.flightRetry != nil, q != nil, stats.Budget, stats.Calls, stats.Dispatched,
			pc, f.run.pc, items, afterItems, e.char.Gold-before, chargeThisTick))
		if i%12 == 0 {
			t.Logf("714 %s ticks(t:map,outer,stages,waiting,pending,budget,calls,dispatch,pc,item,goldDelta,boundCharge) %s", role, strings.Join(window, ";"))
			window = window[:0]
		}
	}
	t.Logf("714 %s ticks=240 visible=%d candidate=%t first=%d firstEventRetired=%t firstEligible=%d reasked=%d retired=%v accepted=%d calls=%d before=%+v after=%+v budget=%d paidAt=%d advanceAt=%d checkouts=%d boundDebit=%d netDelta=%d",
		role, visible, covered, first, firstRetiredOnEvent, firstEligible, second, cleared, priorAnswers, stats.Calls, stats.StaleBeforeCallback, stats.StaleAfterCallback, stats.Budget,
		paidAt, advancedAt, checkouts, debit, e.char.Gold-f.gold)
	if learner {
		t.Logf("714 natural learner: first_question=%d same_step_answer=%d return=%d first_turn_home=%d first_traced_planner_home=%d first_request_gate_home=%d (first_turn_home=scheduled turn, not work; 0=not_observed)", firstSent, first, returned, firstActionHome, firstPlannerHome, firstReadyHome)
	}
	if now.Sub(start) != 240*time.Second || checkouts > 1 || reasks > 1 || stats.FlightsAdvanced > stats.FlightsPaid {
		t.Fatal("sample skipped a second, paid repeatedly, or credited an unbought ticket")
	}
	if naturalFirst {
		t.Logf("714 natural first: first_owned=%d bound=%t applied=%d direct_checkout=%t paid=%d advance=%d repeated_offers=%d reasks=%d",
			firstOwnedAt, firstOwnedBound, appliedAt, directPaid, paidAt, advancedAt, repeatedOffers, reasks)
		if firstOwnedAt == 0 || appliedAt <= firstOwnedAt || !directPaid || paidAt <= appliedAt || advancedAt <= paidAt || !modelPaidThenAdvanced ||
			repeatedOffers != 0 || reasks != 0 || firstRetiredOnEvent || checkouts != 1 || debit != f.price || stats.FlightsPaid != 1 || stats.FlightsAdvanced != 1 {
			t.Error("natural_first: no first owned answer with one bound debit and same-ticket PC2→3 without reasking within 240s")
			return false
		}
		return true
	}
	// This remains the natural-arm assertion. The isolated same-layer
	// answered-event positive (StaleFlightRechecksOriginalStep/native
	// event after callback) cannot satisfy it.
	if learner && (!covered || !firstRetiredOnEvent) {
		t.Error("fixture did not reproduce the original answered candidate followed by event-staleness")
	}
	return learner && covered && firstRetiredOnEvent && second > first && modelPaidThenAdvanced && checkouts == 1 && debit == f.price &&
		stats.FlightsPaid == 1 && stats.FlightsAdvanced == 1
}

// Only the resident's held task and current line can identify the checkout.
func ledger714ActiveSupplyOrder(e *entity) (*playerAssistTask, *residentLedgerSupplyQuote) {
	task, hold := e.assistTask, e.aiActor.resident.sharedAssist
	if task == nil || hold == nil || hold.task != task || task.care == nil || task.care.supply == nil {
		return task, nil
	}
	supply := task.care.supply
	if supply.next >= len(supply.lines) {
		return task, nil
	}
	return task, supply.lines[supply.next].ledgerOrder
}

type ledger714FlightFrameState struct {
	Floor, X, Y, Exit, Steps, Owners                    int
	Events                                              residentLedgerPlanEvents
	Activity                                            residentActivity
	Intent                                              string
	Owned, Parked, Restored, RetryOwned, SamePC2        bool
	NativeRoute, Training, Returning                    bool
	Age, NextIn, Window, RunLeft, BlockLeft, ResumeLeft time.Duration
}

func ledger714FlightFrame(e *entity, l *residentWorkLedger, key string, checkpoint *residentItemCheckpoint, gap ledgerGapIdentity, at time.Time) ledger714FlightFrameState {
	r, p := e.aiActor.resident, &l.planner
	owner, exists := p.triggers[key]
	b := l.block(key)
	s := ledger714FlightFrameState{
		Floor: e.floor, X: e.x, Y: e.y, Exit: r.destination.exitFloor, Steps: len(r.path), Owners: len(p.triggers),
		Events: p.events, Activity: r.activity, Intent: r.intent.Goal, Owned: exists && owner == gap,
		Parked:      p.localFirstFlight != nil && p.localFirstFlight.key == key && p.localFirstFlight.gap == gap,
		Restored:    p.firstFlightRestored != nil && p.firstFlightRestored.gaps[key] == gap,
		NativeRoute: r.nativeRouteID != "", Training: r.trainingRoute != nil, Returning: r.returning,
		RunLeft: checkpoint.run.expires.Sub(at),
	}
	if retry := p.gapRetry; retry != nil {
		owner, exists := retry.gaps[key]
		s.RetryOwned = exists && owner == gap && at.Before(retry.until) && !at.After(retry.deadline)
	}
	if b != nil {
		s.Age = at.Sub(b.Since)
		s.BlockLeft = b.RetryAfter.Sub(at)
		s.SamePC2 = b.checkpoint == checkpoint && b.checkpoint.run.pc == 2 && ledgerGapOf(b) == gap
	}
	if !r.lastScriptUntil.IsZero() {
		s.ResumeLeft = r.lastScriptUntil.Sub(at)
	}
	if !p.next.IsZero() {
		s.NextIn = p.next.Sub(at)
	}
	if !p.until.IsZero() {
		s.Window = p.until.Sub(at)
	}
	return s
}

// Observer-only classification. In particular, rule exit and controller
// events do not prove entry into the planner. A silent edge stays unobserved.
func ledger714PlannerStage(s string) bool {
	switch s {
	case "pending", "no_trigger", "cadence", "intent_due", "recheck_due_idle", "actor_planning", "decision_slot", "budget_pool", "budget_actor", "asked", "reasked":
		return true
	default:
		return strings.HasPrefix(s, "not_idle:")
	}
}

func ledger714Question(q *residentLedgerPlanRequest, obs actorObservation, option string, f blockedLedgerFlight) string {
	if q == nil || obs.LedgerPlanFacts == nil {
		return "new_question=not_observed"
	}
	quote, offered := q.supply[option]
	failure := "not_in_item_facts"
	for _, fact := range obs.LedgerPlanFacts.Supply {
		if "action/supply/"+fact.Work == option {
			failure = fact.Failure
			if failure == "" {
				failure = "none"
			}
			break
		}
	}
	return fmt.Sprintf("question_floor=%d advertised=%t same_pc2=%t flight_candidate=%t refusal=%s",
		q.floor, offered && slices.Contains(obs.Options, option), quote.run == f.run && quote.pc == 2,
		q.flightCheck != nil && quote.run == f.run, failure)
}

// Retain the native registration, the inventory object at checkout, and its
// consumption separately. The ordinary author doesn't use the model's
// checkout trace and a debit by itself does not prove experience or a post.
type ledger714AuthorSample struct {
	f                            blockedLedgerFlight
	key                          residentSupplyExperienceKey
	attempt                      *residentSupplyExperienceAttempt
	ticket                       *Item
	registered, bought, consumed int
	buys, disposable, price      int
	registrationObservedFloor    int
	budgetObserved, ownedDebit   bool
	settled                      bool
}

func (a *ledger714AuthorSample) init(e *entity, f blockedLedgerFlight, program *activities.Script) {
	a.f = f
	a.key = residentSupplyExperienceKey{Version: residentSupplyExperienceVersion, Revision: residentSupplyRevision(program),
		Program: program.ID, Floor: e.floor, LevelBand: (e.char.Level - 1) / 5, Step: 3, Item: f.awayDef.ID, Count: 1,
		ShopFloor: e.floor} // actual seller floor checked against the matching quote below
}

func (a *ledger714AuthorSample) observe(w *World, e *entity, tick int, at time.Time, gold, available, reserved, pc, items, afterItems int, beforeTicket *Item, sameEntry bool) {
	bank := e.aiActor.resident.decision.experience
	if bank != nil && bank.supply != nil && bank.supply.run == a.f.run && a.attempt == nil {
		a.attempt, a.registered, a.disposable = bank.supply, tick, available
		a.registrationObservedFloor = e.floor
		// If gold or the reserve changed on this very beat, the before-step
		// sample isn't an exact proof of how much was usable at registration.
		a.budgetObserved = a.attempt.at.Equal(at) && gold == e.char.Gold && reserved == w.residentProtectedGold(e)
	}
	if items == 0 && afterItems == 1 {
		a.buys++
		if sameEntry && pc == 2 && a.f.run.pc == 2 && gold-e.char.Gold == a.f.price && a.ticket == nil {
			_, a.ticket = w.residentScriptNamedItem(e, a.f.missing.Name)
			a.bought, a.price = tick, gold-e.char.Gold
			a.ownedDebit = bank != nil && bank.supply == a.attempt && a.attempt != nil && a.attempt.bought && a.attempt.paid == a.price
		}
	}
	if sameEntry && a.ticket != nil && beforeTicket == a.ticket && pc == 2 && a.f.run.pc == 3 &&
		e.aiActor.resident.script == a.f.run && e.floor == 5000 && items == 1 && afterItems == 0 {
		a.consumed = tick
		if a.attempt != nil && bank == a.attempt.bank && bank.supply == nil {
			memory, found := bank.recentSupply(a.attempt.key, at)
			a.settled = found && memory.at.Equal(at) && memory.purchased && memory.progressed && memory.paid == a.price
		}
	}
}

// The off/on authors get fresh worlds, the same start and seed, and the
// ordinary gear clock. Neither author has a model or a preloaded guide.
// The same-post probe only measures exposure at a legal quote, not adoption.
func TestResidentLedgerFlightAuthorExperience714(t *testing.T) {
	const seed = 1941
	for _, mode := range []string{"off", "on"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("STONEAGE_AI_LEDGER_MODEL", mode)
			w, _, _ := setup(t)
			var probe func(*testing.T)
			complete := false
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(seed, 2670))
				residents, now := bbsResidents(t, w, 2, true)
				seedLedgerFlightPets714(t, w, residents, seed)
				w.EnableAIResidentExpeditions()
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Fatal(err)
				}
				if w.residentSupplySharingEnabled() != (mode == "on") || len(w.aiActors.bbs.posts) != 0 {
					t.Fatal("fixture: sharing mode not isolated, or a guide was preloaded")
				}
				author, reader := residents[0], residents[1].aiActor
				reader.suspended = true
				w.removeAIActor(reader)
				if !w.warpForAny(author, fishingVillage, 91, 90, false) {
					t.Fatal("fixture: author not at the usual start")
				}
				author.char.Level = 50
				program := &activities.Script{ID: "ledger-share-test", Title: "补给脚本", RunMinutes: 5}
				w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
				var a ledger714AuthorSample
				ledgerFlightContinuous714(t, w, author, now, program, false, 0, &a, false)
				t.Logf("714 author mode=%s registration=%d usable_at_registration=%d stable_budget_sample=%t item_in=%d debit=%d owned_debit=%t same_PC2_to_3_item_out=%d settled=%t purchases=%d",
					mode, a.registered, a.disposable, a.budgetObserved, a.bought, a.price, a.ownedDebit, a.consumed, a.settled, a.buys)
				if a.attempt == nil {
					t.Log("714 author registration_key=not_observed")
				} else {
					k := a.attempt.key
					t.Logf("714 author registration_key_match=%t revision_match=%t program_match=%t version=%d level_band=%d step=%d item=%d count=%d task_floor=%d observed_floor=%d seller_floor=%d quoted=%d actual_debit=%d",
						k == a.key, k.Revision == a.key.Revision, k.Program == a.key.Program, k.Version, k.LevelBand, k.Step, k.Item, k.Count,
						k.Floor, a.registrationObservedFloor, k.ShopFloor, a.attempt.quote, a.price)
				}
				if a.buys != 1 || a.bought == 0 || a.consumed <= a.bought {
					t.Fatal("author missing native debit, exact inventory item consumption or same-instance advance; no exposure verdict")
				}
				matching := func(p *ResidentBBSPost) bool { return p.Experience != nil && p.Experience.Key.Program == program.ID }
				if mode == "off" {
					if a.attempt != nil || a.settled || slices.ContainsFunc(w.aiActors.bbs.posts, matching) {
						t.Fatal("sharing off silently registered or published the native purchase")
					}
					complete = true
					return
				}
				if a.attempt == nil || !a.budgetObserved || a.disposable/10 < a.price || a.attempt.key != a.key || a.attempt.quote != a.price ||
					a.registered >= a.bought || !a.ownedDebit || !a.settled {
					t.Fatal("author experience prerequisite missing: registration, live budget, attributed debit, or exact settlement; no exposure verdict")
				}
				post := w.residentSupplyExperiencePost(a.key, *now)
				n := 0
				for _, p := range w.aiActors.bbs.posts {
					if matching(p) {
						n++
					}
				}
				if n != 1 || post == nil || post.ID == 0 || post.Board != residentExperienceBoard || post.Succeeded != 1 || post.Failed != 0 ||
					post.Experience.MinCost != a.price || post.Experience.MaxCost != a.price ||
					w.aiActors.bbs.experienceWitnesses[post.ID][author.aiActor.key] != ResidentBBSResultGood {
					t.Fatal("no matching published post from the author settlement; no exposure verdict")
				}
				own := author.aiActor
				own.suspended = true
				w.removeAIActor(own)
				*now = now.Add(time.Second)
				reader.suspended = false
				e := w.placeAIActor(reader, fishingVillage, 91, 90)
				if e == nil || e == author || e.char.ID == author.char.ID || reader.key == own.key {
					t.Fatal("author and reader need independent identities")
				}
				e.char.Level = 50
				w.rnd = rand.New(rand.NewPCG(seed, 2670))
				step := func() { *now = now.Add(time.Second); w.stepAIActors(*now, true, true, false) }
				gear := reader.resident.nextGearSupply
				// The author proved settlement and published above. Start the
				// reader's zero-value checks with its own counters, not the
				// author's resume; leave the post and all gameplay state intact.
				t.Logf("714 author to reader: reset stats only, author resume_queued=%d resumed=%d",
					w.aiActors.workLedgerStats.ResumeQueued, w.aiActors.workLedgerStats.Resumed)
				w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
				f := interruptLedgerFlight(t, w, e, now, program, 5000, true, step)
				reader.resident.nextGearSupply = gear
				if f.run == a.f.run || residentSupplyRevision(program) != a.key.Revision {
					t.Fatal("fixture: reader reused author's run, or source revision drifted")
				}
				quote := func(tt *testing.T) residentLedgerSupplyQuote {
					tt.Helper()
					b := reader.resident.workLedger.block("script:" + program.ID)
					if b == nil || b.checkpoint == nil || b.checkpoint.run != f.run || !b.checkpoint.valid(e, program, w.now()) {
						tt.Fatal("reader missing own eligible PC2 checkpoint; no exposure verdict")
					}
					state := w.residentDecisionState(e)
					best := w.residentLedgerPlanRanking(e, state)[0]
					safe := residentLedgerPlanSafe(best, state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
					q := w.ledgerSupplyQuote(e, b, safe)
					if q.fact.Method != remedyBuy || q.fact.Option != "action/supply/"+b.Key || q.run != f.run || q.pc != 2 || q.fact.ItemID != a.key.Item ||
						q.fact.Gold != a.price || q.fact.Count != 1 || q.fact.Floor != a.key.ShopFloor || q.revision != a.key.Revision {
						tt.Fatalf("reader missing legal same-source quote (failure=%q); no exposure verdict", q.fact.Failure)
					}
					return q
				}
				shown := quote(t)
				hidden := func() residentLedgerSupplyQuote {
					posts := w.aiActors.bbs.posts
					defer func() { w.aiActors.bbs.posts = posts }()
					w.aiActors.bbs.posts = slices.DeleteFunc(slices.Clone(posts), func(p *ResidentBBSPost) bool { return p == post })
					return quote(t)
				}()
				if shown.remedy.npc != hidden.remedy.npc || shown.at != hidden.at || shown.attempt == nil || shown.attempt.key != a.key ||
					shown.attempt.post != post.ID || shown.fact.PriorStep == "" || hidden.attempt == nil || hidden.attempt.key != a.key ||
					hidden.attempt.post != 0 || hidden.fact.PriorStep != "" || hidden.fact.ForumCaution != "" {
					t.Fatal("same-source shown/hidden quote did not distinguish the genuine post")
				}
				probe = func(tt *testing.T) {
					if w.residentSupplySharingEnabled() || w.residentSupplyExperiencePost(a.key, *now) != post {
						tt.Fatal("fixture: need the same real post still visible to the off-mode probe")
					}
					q := quote(tt)
					if q.remedy.npc != shown.remedy.npc || q.at != shown.at || q.attempt != nil || q.fact.PriorStep != "" || q.fact.ForumCaution != "" {
						tt.Fatal("sharing off silently carried the genuine post into the quote")
					}
				}
				t.Logf("714 exposure only: native author post present, shown has same-step lead, hidden does not; no learner checkout or adoption claimed")
				complete = true
			})
			if !complete || w.Panics() != 0 {
				t.Fatal("author/reader sample incomplete")
			}
			if probe != nil {
				t.Run("off_with_same_post", func(t *testing.T) {
					t.Setenv("STONEAGE_AI_LEDGER_MODEL", "off")
					ok := false
					w.Do(func() { probe(t); ok = true })
					if !ok || w.Panics() != 0 {
						t.Fatal("off-mode reader sample incomplete")
					}
				})
			}
		})
	}
}
