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
	option string
	input  chan actorObservation
}

func (m ledger714FixedModel) Reply(ctx context.Context, _ string, raw string) (string, error) {
	choices := LedgerChoices(ctx)
	if len(choices) == 0 {
		return "", fmt.Errorf("fixed fixture only answers ledger choices")
	}
	if m.input != nil {
		var obs actorObservation
		if err := json.Unmarshal([]byte(raw), &obs); err != nil || !slices.Equal(choices, obs.Options) {
			return "", fmt.Errorf("fixed fixture did not receive the advertised choices")
		}
		select {
		case m.input <- obs:
		case <-ctx.Done():
			return "", ctx.Err()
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
					ledgerFlightContinuous714(t, w, author, now, program, false, 0)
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
					t.Logf("author matching posts=%d visible=%t", posts, shown)
					visible := 0
					if shown {
						visible = posts
					}
					if ledgerFlightContinuous714(t, w, learner, now, program, true, visible) {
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
	if recovered == 0 {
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

func ledgerFlightContinuous714(t *testing.T, w *World, e *entity, now *time.Time, program *activities.Script, learner bool, visible int) bool {
	t.Helper()
	actor, r := e.aiActor, e.aiActor.resident
	step := func() { *now = now.Add(time.Second); w.stepAIActors(*now, true, true, false) }
	gear := r.nextGearSupply
	f := interruptLedgerFlight(t, w, e, now, program, 5000, true, step)
	r.nextGearSupply = gear // undo interruption fixture's gear suppression before sampling
	l, key := r.workLedger, "script:"+program.ID
	p, stats := &l.planner, &w.aiActors.workLedgerStats.Model
	if b := l.block(key); b == nil || b.checkpoint == nil || b.checkpoint.run != f.run || f.run.pc != 2 {
		t.Fatal("fixture: no interrupted original instance at PC2")
	} else if learner {
		// Match the spent-filler arm of the source observation. No changes
		// to intent, scheduler timers, eligibility or the original expiry.
		if b.Filler != nil {
			b.Filler.Until = *now
		}
		b.Fill = true
	}
	role := "author"
	var brain *AIActorBrain
	option := "action/supply/" + key
	if learner {
		role = "learner"
		brain = NewAIDialogue(ledger714FixedModel{option: option}, fishingVillage, "", "").NewActorBrain()
		w.EnableResidentLedgerModel()
		w.UseAIActorBrain(brain)
		defer w.UseAIActorBrain(nil)
		p.next = *now
		p.queue(ledgerPlanBlocked, *now)
	}
	start, life, trans := *now, e.char.ID, e.char.Trans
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
	for i := 1; i <= 240; i++ {
		stages, chargeThisTick = stages[:0], 0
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
		if same && entry != nil && entry.ID == f.entryID && f.run.flight != nil && f.run.pc == 2 &&
			slices.Contains(stages, "checkout") && items == 0 && afterItems == 1 && before-e.char.Gold == f.price {
			acquired, paidAt = f.run.flight.ticket, i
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
	if now.Sub(start) != 240*time.Second || checkouts > 1 || reasks > 1 || stats.FlightsAdvanced > stats.FlightsPaid {
		t.Fatal("sample skipped a second, paid repeatedly, or credited an unbought ticket")
	}
	if learner && (!covered || !firstRetiredOnEvent) {
		t.Error("fixture did not reproduce the original answered candidate followed by event-staleness")
	}
	return learner && covered && firstRetiredOnEvent && second > first && modelPaidThenAdvanced && checkouts == 1 && debit == f.price &&
		stats.FlightsPaid == 1 && stats.FlightsAdvanced == 1
}
