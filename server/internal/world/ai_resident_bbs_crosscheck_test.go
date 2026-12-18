package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentBBSPassingEvidence(t *testing.T) {
	w, _, _ := setup(t)
	var id int
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		e := residents[0]
		e.char.Level = 20
		p := bbsTrainingPost(w, fishingOutskirts, 7, 150, 620, 20, 1)
		id = p.ID
		p.Training.Pace = 1
		*now = now.Add(time.Minute)
		// A real sequence of field runs qualifies even if the author is on cooldown.
		e.aiActor.resident.nextBBSPost = now.Add(time.Hour)
		for i := 1; i <= 12; i++ {
			fieldBattle(w, e, now, i, 100, "win")
			*now = now.Add(40 * time.Second)
			if i < 12 && len(p.CrossChecks) != 0 {
				t.Error("premature comparison")
			}
		}
		if p.CrossChecks[e.aiActor.key] != "close" || p.Adopted != 0 || p.Points != 0 || len(p.Votes) != 0 || len(bbsTrainingPosts(w)) != 1 || w.aiActors.workLedgerStats.Model.Calls != 0 {
			t.Error("expected one passive observation only")
		}
	})
	if !w.Flush(time.Minute) {
		t.Fatal("flush")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		p := w.residentBBSPost(id)
		if p == nil || len(p.CrossChecks) != 1 {
			t.Error("not persisted")
			return
		}
		e := w.aiActors.profiles[aiCompanionProfiles].entity
		if !w.recordResidentBBSAdoption(e, id, bbsWindow(7, 20, 100)) || p.Adopted != 1 || len(p.CrossChecks) != 0 {
			t.Error("double attribution")
		}
	})
}

func TestResidentBBSPassingEligibility(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		e.char.Level = 54
		route := residentNativeRouteByID("giiru-danna-training")
		d := route.Destination
		p := bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, 54, 3)
		p.Training.Pace = 1
		*now = now.Add(10 * time.Minute)
		a := residentBBSTally{first: now.Add(-6 * time.Minute), pace: 1, floor: d.Floor, area: d.Encounter, levelMin: 54, levelMax: 54, party: 1, minutes: 6, baseXP: 300}
		for _, mutate := range []func(*residentBBSTally){
			func(a *residentBBSTally) { a.pace = 2 }, func(a *residentBBSTally) { a.pace = 0 }, func(a *residentBBSTally) { a.floor++ }, func(a *residentBBSTally) { a.area++ }, func(a *residentBBSTally) { a.party++ }, func(a *residentBBSTally) { a.levelMin -= 5 }, func(a *residentBBSTally) { a.first = now.Add(-time.Hour) },
		} {
			c := a
			mutate(&c)
			w.crossCheckTraining(e, &c, *now)
		}
		w.crossCheckTraining(e, &a, now.Add(residentBBSFresh))
		author := p.Author
		p.Author = e.aiActor.key
		w.crossCheckTraining(e, &a, *now)
		p.Author = author
		w.markResidentBBSCandidate(e, d.Floor, d.Encounter, p.ID)
		w.crossCheckTraining(e, &a, *now)
		e.aiActor.resident.bbsCandidates = nil
		if len(p.CrossChecks) != 0 {
			t.Error("ineligible observation")
		}
		w.crossCheckTraining(e, &a, *now)
		a.baseXP = 4000
		w.crossCheckTraining(e, &a, *now)
		if len(p.CrossChecks) != 1 || p.CrossChecks[e.aiActor.key] != "lower" {
			t.Error("repeated or lost witness")
		}
		var q residentTrainingQuote
		w.trainingCrossChecks(e, &q, route)
		if q.fact.Forum != "" {
			t.Error("self evidence")
		}
		p.CrossChecks["other-private"] = "higher"
		w.trainingCrossChecks(e, &q, route)
		raw, _ := json.Marshal(q.fact)
		if q.forumPost != p.ID || !strings.Contains(string(raw), "高于两倍 1 人") || strings.Contains(string(raw), "private") {
			t.Errorf("bad anonymous fact %s", raw)
		}
	})
}

func TestResidentBBSTrainingAdoptionFacts(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 2, true)
		reader, witness := actors[0], actors[1]
		reader.char.Level, witness.char.Level = 54, 54
		route := residentNativeRouteByID("giiru-danna-training")
		d := route.Destination
		post := bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, 54, 3)
		post.Training.XPPerMinute = 2000
		*now = now.Add(10 * time.Minute)
		post.CrossChecks = map[string]string{witness.aiActor.key: "higher"}
		quote := func() string {
			var q residentTrainingQuote
			w.trainingCrossChecks(reader, &q, route)
			return q.fact.Forum
		}
		if !strings.Contains(quote(), "高于两倍 1 人") {
			t.Fatal("missing passing sample")
		}
		trial := bbsWindow(d.Encounter, 54, 90)
		trial.floor = d.Floor
		trial.started = now.Add(-3 * time.Minute)
		trial.xp = 10 * trial.baseXP
		if !w.recordResidentBBSAdoption(witness, post.ID, trial) || post.Poor != 1 || len(post.CrossChecks) != 0 {
			t.Fatal("expected low base rate despite personal boost")
		}
		if fact := quote(); !strings.Contains(fact, "采信实测") || !strings.Contains(fact, "不足一半 1 人") || strings.Contains(fact, "2000") || strings.Contains(fact, "高于两倍 1 人") {
			t.Errorf("lost or duplicated adoption: %q", fact)
		}
		trial.baseXP = trial.xp
		if !w.recordResidentBBSAdoption(witness, post.ID, trial) {
			t.Fatal("expected updated result")
		}
		post.CrossChecks[witness.aiActor.key] = "higher"
		post.Readers[reader.aiActor.key] = ResidentBBSResultFail
		post.Readers[post.Author] = ResidentBBSResultPoor
		post.Readers["private-unknown"] = "unknown"
		if fact := quote(); !strings.Contains(fact, "达到原帖一半以上 1 人，不足一半 0 人，遇险 0 人") || strings.Contains(fact, "顺路") || strings.Contains(fact, "private") {
			t.Errorf("incorrect aggregate: %q", fact)
		}
		*now = now.Add(residentBBSFresh)
		if quote() != "" {
			t.Error("expired result")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentBBSAdoptionPlanner(t *testing.T) {
	checkPassingPlanner(t, passingScenario{withdraw: true, adopted: true})
}

func TestResidentBBSPassingPlanner(t *testing.T) {
	checkPassingPlanner(t, passingScenario{withdraw: true})
}

func TestResidentBBSPassingPlannerKeep(t *testing.T) {
	checkPassingPlanner(t, passingScenario{keep: true})
}

func TestResidentBBSPassingPlannerDispatch(t *testing.T) {
	t.Run("quoted-sale", func(t *testing.T) { checkPassingPlanner(t, passingScenario{limitSale: true}) })
	t.Run("window-deadline", func(t *testing.T) { checkPassingPlanner(t, passingScenario{limitSale: true, deadline: true}) })
	t.Run("autonomous", func(t *testing.T) { checkPassingPlanner(t, passingScenario{limitSale: true, autonomous: true}) })
	t.Run("extra-junk", func(t *testing.T) { checkPassingPlanner(t, passingScenario{}) })
}

type passingScenario struct{ withdraw, limitSale, deadline, autonomous, adopted, keep bool }

func checkPassingPlanner(t *testing.T, scenario passingScenario) {
	t.Helper()
	w, _, _ := setup(t)
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/training/sell-junk"}`}
	var e *entity
	if scenario.keep {
		model.reply = `{"goal":"keep"}`
	}
	var original *ResidentBBSPost
	var routeID string
	w.Do(func() {
		w.UseAIDialogue(t.Context())
		_, e0, _, _ := bagFullResident(t, w)
		e = e0
		if scenario.limitSale {
			// Match the Giiru journey combat fixture for the bridge guard.
			e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 72, 110, 72, 75
			pet := w.petAt(e, e.pets.Battle)
			pet.Str, pet.Tgh = 9000, 6500
			e.noenemy = 1
			// Leave only the two piles needed for the quoted route sellable.
			for _, item := range e.inv[data.EquipSlots+2:] {
				item.QuestReward = true
			}
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Points = 55, -1, 100, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 53, 10000
		pet.HP = w.petMaxHP(pet)
		l, q := trainingOffer(t, w, e, residentBlockNoSpot, ledgerSellJunk)
		if q == nil {
			return
		}
		routeID = q.training.route
		route := residentNativeRouteByID(routeID)
		if route == nil {
			t.Error("missing eligible destination")
			return
		}
		d := route.Destination
		original = bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, 55, 0)
		original.Training.Pace = 1
		original.CrossChecks = map[string]string{"private-reader": "lower"}
		if scenario.adopted {
			original.Readers = map[string]string{"private-reader": ResidentBBSResultFail}
		}
		l.planner.events = ledgerPlanBlocked
		w.askResidentLedgerPlanner(e, l, w.now())
		if l.planner.pending == nil {
			t.Error("no request")
		}
	})
	if t.Failed() {
		return
	}
	var slots int
	select {
	case obs := <-model.input:
		if obs.LedgerPlanFacts == nil || obs.LedgerPlanFacts.Training == nil || obs.LedgerPlanFacts.Training.Option != ledgerSellJunk {
			t.Fatal("missing sale quote")
		}
		slots = obs.LedgerPlanFacts.Training.Recoverable
		raw, _ := json.Marshal(obs.LedgerPlanFacts)
		expected := "低于一半 1 人"
		if scenario.adopted {
			expected = "遇险 1 人"
		}
		if !strings.Contains(string(raw), expected) || strings.Contains(string(raw), "private-reader") || len(obs.Options) != 2 || obs.Options[1] != ledgerSellJunk {
			t.Errorf("unexpected model input or options %s %v", raw, obs.Options)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no planner input")
	}
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		stats := &w.aiActors.workLedgerStats.Model
		r := e.aiActor.resident
		want := ledgerForumTrainingStats{Sale: ledgerTrainingStages{Offers: 1}}
		if scenario.keep {
			if w.stepResidentLedgerPlanner(e) || stats.Kept != 1 || stats.ForumTraining != want || r.sharedAssist != nil {
				t.Errorf("keep credited a sale: %+v", stats.ForumTraining)
			}
			return
		}
		want.Sale.Replies++
		if stats.ForumTraining != want {
			t.Errorf("before revalidation: %+v", stats.ForumTraining)
		}
		if scenario.withdraw {
			if scenario.adopted {
				original.Readers["private-reader"] = ResidentBBSResultPoor
			} else {
				original.CrossChecks = nil
			}
			if w.stepResidentLedgerPlanner(e) || stats.StaleAfterCallback.TrainingQuote != 1 || stats.ForumTraining != want || w.freeBagSlots(e) != 0 || r.sharedAssist != nil {
				t.Error("old advice dispatched after evidence changed")
			}
			return
		}
		want.Sale.Dispatched++
		if !w.stepResidentLedgerPlanner(e) || stats.ForumTraining != want || stats.TrainingPreparations != 1 || stats.TrainingRouteStarts != 0 ||
			r.sharedAssist == nil || slots <= 0 || w.freeBagSlots(e) != 0 {
			t.Errorf("expected only a sale dispatch: slots=%d stats=%+v", slots, stats)
			return
		}
		runResidentSupply(t, w, e)
		if w.freeBagSlots(e) != slots || stats.TrainingRouteStarts != 0 || stats.ForumTraining != want {
			t.Errorf("sale freed %d slots, expected %d, route starts=%d", w.freeBagSlots(e), slots, stats.TrainingRouteStarts)
			return
		}
		// Follow the resident's own decisions from the counter to the exit.
		if !residentShopInterior(e) {
			t.Errorf("expected sale in shop, floor=%d", e.floor)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		visitedVillage, exited := false, false
		for range 300 {
			now = now.Add(time.Second)
			if now.Before(e.aiActor.nextStep) {
				continue
			}
			w.stepAIResident(e)
			visitedVillage = visitedVillage || e.floor == fishingVillage
			exited = exited || visitedVillage && e.floor == fishingOutskirts
			if stats.TrainingRouteStarts != 0 || r.nativeRouteID != "" {
				break
			}
		}
		if !exited {
			t.Errorf("no village exit: floor=%d goal=%s", e.floor, e.aiActor.goal)
		}
		free := w.freeBagSlots(e)
		t.Logf("sale=%d free at start=%d quote=%s active=%s starts=%d", slots, free, routeID, r.nativeRouteID, stats.TrainingRouteStarts)
		if scenario.limitSale {
			want.Sale.Progressed++
			if free != slots || r.nativeRouteID != routeID || stats.TrainingRouteStarts != 1 || stats.ForumTraining != want {
				t.Error("expected the quoted route to start once")
				return
			}
			dest := residentNativeRouteByID(routeID).Destination
			trial := &r.training
			for range 1800 {
				now = now.Add(2 * time.Second)
				if e.fight != nil {
					w.aiBattleCommands(e)
					w.tryResolve(e.fight.room)
					continue
				}
				if now.Before(e.aiActor.nextStep) {
					continue
				}
				w.stepAIResident(e)
				if !trial.start.IsZero() && trial.assigned && trial.area == dest.Encounter && trial.floor == dest.Floor {
					break
				}
			}
			area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
			if e.floor != dest.Floor || area == nil || area.Index != dest.Encounter || trial.start.IsZero() ||
				!trial.assigned || trial.area != dest.Encounter || trial.floor != dest.Floor || stats.TrainingRouteStarts != 1 {
				t.Errorf("no quoted training window: floor=%d pos=%d,%d route=%s step=%d goal=%s trial=%d/%d starts=%d",
					e.floor, e.x, e.y, r.nativeRouteID, r.nativeRouteStep, e.aiActor.goal, trial.floor, trial.area, stats.TrainingRouteStarts)
				return
			}
			// Restore wild encounters only after the journey, as in testResidentGiiruJourney.
			if w.aiActors.spotDiag[spotMeasured] != 0 || trial.known[dest.Encounter].Spot != nil || trial.spotXP != 0 || e.fight != nil {
				t.Error("expected arrival before the first training battle")
				return
			}
			start := trial.start
			e.noenemy = 0
			for range 170 {
				now = now.Add(time.Second)
				if e.fight != nil {
					w.aiBattleCommands(e)
					w.tryResolve(e.fight.room)
					if e.fight == nil {
						break
					}
				} else if !now.Before(e.aiActor.nextStep) {
					w.stepAIResident(e)
				}
			}
			xp := trial.spotXP
			if trial.start != start || trial.area != dest.Encounter || trial.floor != dest.Floor ||
				e.fight != nil || xp <= 0 || trial.outcome.Wins != 1 {
				t.Errorf("expected first training win in the original window: xp=%d wins=%d goal=%s", xp, trial.outcome.Wins, e.aiActor.goal)
				return
			}
			if scenario.autonomous {
				checkPassingClinicReturn(t, w, e, original, routeID, &now)
				return
			}
			if scenario.deadline {
				// Hold the training goal after the first win. A free choice can
				// switch to exploration and pause the window before it expires.
				diag := w.aiActors.spotDiag
				ends := diag["settle:window_end"]
				base := trial.forumYield.base()
				battles := trial.outcome.Wins + trial.outcome.Escapes
				deadline := start.Add(residentTrainingWindow)
				now = deadline.Add(-time.Second)
				w.residentTrainingGoal(e, trial.anchor)
				if trial.start != start || diag[spotMeasured] != 0 || diag["settle:window_end"] != ends || original.Adopted != 0 {
					t.Error("training window settled before its deadline")
					return
				}
				now = deadline
				w.residentTrainingGoal(e, trial.anchor)
				sample := trial.known[dest.Encounter]
				minutes := now.Sub(start).Minutes()
				if diag["settle:window_end"] != ends+1 ||
					diag[spotMeasured] != 1 || stats.TrainingRouteStarts != 1 || sample.Floor != dest.Floor ||
					sample.Spot == nil || sample.Minutes != minutes || sample.Spot.XPPerMinute != float64(xp)/minutes {
					t.Errorf("expected one complete quoted window: minutes=%v xp=%d starts=%d diag=%v", minutes, xp, stats.TrainingRouteStarts, diag)
					return
				}
				key := residentBBSSpotKey{floor: dest.Floor, area: dest.Encounter, party: sample.Spot.PartySize, band: sample.Level / residentBBSLevelBand}
				tally := r.bbsTallies[key]
				if tally == nil || tally.first != start || tally.windows != 1 || tally.fieldRuns != 0 ||
					tally.minutes != minutes || tally.battles != battles || battles < 1 || tally.xp != float64(xp) ||
					base <= 0 || tally.baseXP != base || len(bbsTrainingPosts(w)) != 1 || w.residentBBSPost(original.ID) != original ||
					len(original.CrossChecks) != 1 || original.CrossChecks["private-reader"] != "lower" {
					t.Errorf("expected a single unpublished window: battles=%d xp=%d base=%v tally=%+v diag=%v", battles, xp, base, tally, diag)
					return
				}
				// One window can settle the route reader's adoption even though
				// the resident lacks enough evidence to publish a new post.
				if original.Adopted != 1 || original.Succeeded != 1 || len(original.Adoptions) != 1 ||
					original.Readers[e.aiActor.key] != ResidentBBSResultGood {
					t.Errorf("expected one successful adoption: adopted=%d good=%d records=%d", original.Adopted, original.Succeeded, len(original.Adoptions))
					return
				}
				a := original.Adoptions[0]
				if a.Reader != e.aiActor.key || a.Minutes != minutes || a.Battles != battles ||
					a.BaseXPPerMinute != roundTenth(base/minutes) || a.XPPerMinute != roundTenth(float64(xp)/minutes) {
					t.Error("adoption does not match the quoted training window")
					return
				}
				t.Logf("floor=%d area=%d minutes=%v battles=%d xp=%d base=%v windows=%d", dest.Floor, dest.Encounter, minutes, battles, xp, base, tally.windows)
				return
			}
			// Settle the partial window at a controlled pause after at least one minute.
			if now.Sub(start) < time.Minute {
				now = start.Add(time.Minute)
			}
			w.pauseResidentTraining(e)
			sample := trial.known[dest.Encounter]
			t.Logf("floor=%d area=%d xp=%d minutes=%v measured=%d", sample.Floor, dest.Encounter, xp, sample.Minutes, w.aiActors.spotDiag[spotMeasured])
			if sample.Floor != dest.Floor || sample.Spot == nil || sample.Spot.XPPerMinute != float64(xp)/now.Sub(start).Minutes() ||
				w.aiActors.spotDiag[spotMeasured] != 1 || stats.TrainingRouteStarts != 1 {
				t.Errorf("expected one measured window at the quoted destination: sample=%+v diag=%v", sample, w.aiActors.spotDiag)
			}
		} else if stats.ForumTraining != want || free <= slots || r.nativeRouteID == "" || r.nativeRouteID == routeID || stats.TrainingRouteStarts != 0 {
			t.Error("expected additional sales and a different route without credit for the quote")
		}
	})
}

func TestResidentBBSPassingLimits(t *testing.T) {
	var c bbsConditions
	c.observe(20, 2)
	c.observe(24, 4)
	c.observe(21, 2)
	if c.speed != 0 || c.low != 20 || c.high != 24 {
		t.Error(c)
	}
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 1, true)
		e := actors[0]
		old := bbsTrainingPost(w, 100, 7, 0, 0, 22, 1)
		recent := bbsTrainingPost(w, 100, 7, 0, 0, 20, 1)
		old.Training.Pace, recent.Training.Pace = 2, 2
		*now = now.Add(10 * time.Minute)
		tally := residentBBSTally{first: now.Add(-5 * time.Minute), floor: 100, area: 7, party: 1, minutes: 5, baseXP: 1000, levelMin: 21, levelMax: 21, pace: 4}
		w.crossCheckTraining(e, &tally, *now)
		if len(recent.CrossChecks)+len(old.CrossChecks) != 0 {
			t.Error("mixed multipliers")
		}
		tally.pace = 2
		w.crossCheckTraining(e, &tally, *now)
		tally.levelMax = 24
		w.crossCheckTraining(e, &tally, *now)
		if len(recent.CrossChecks) != 1 || len(old.CrossChecks) != 0 {
			t.Error("same tally credited twice")
		}
	})
}

func TestResidentBBSPassingMidBattleSpeed(t *testing.T) {
	w, _, _ := setup(t)
	var now *time.Time
	w.Do(func() {
		_, now = bbsResidents(t, w, 1, true)
		w.EnableResidentPacing()
		*now = now.Add(residentIdleDelay + time.Second)
	})
	w.ResidentStatus(2)
	start := *now
	w.Do(func() { *now = now.Add(time.Second) })
	w.ResidentStatus(4)
	w.Do(func() { *now = now.Add(time.Second) })
	w.ResidentStatus(2)
	w.Do(func() {
		*now = now.Add(time.Second)
		if w.stableBBSPace(start, *now, 2) != 0 || w.stableBBSPace(*now, *now, 2) != 2 {
			t.Error("missed a mid-battle speed change")
		}
		w.residentPace.resumeAt = now.Add(time.Second)
		start = *now
		*now = now.Add(2 * time.Second)
		if w.stableBBSPace(start, *now, 2) != 0 {
			t.Error("grace period crossed")
		}
	})
}

type bbsSettlementClient struct {
	Client
	end *proto.BattleEnd
}

func (c *bbsSettlementClient) Send(m proto.Message) {
	if end, ok := m.(*proto.BattleEnd); ok {
		c.end = end
	}
	c.Client.Send(m)
}

// Follow real resident steps after the first win. The clinic trip is expected,
// but the observation horizon is not a deadline for resuming training.
func checkPassingClinicReturn(t *testing.T, w *World, e *entity, original *ResidentBBSPost, routeID string, now *time.Time) {
	t.Helper()
	r := e.aiActor.resident
	trial := &r.training
	start, floor, area := trial.start, trial.floor, trial.area
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || !w.residentNeedsTrainingPetClinic(e) {
		t.Error("expected the post-battle pet to trigger a clinic return")
		return
	}
	t.Logf("post-battle pet HP=%d/%d", pet.HP, w.petMaxHP(pet))
	var paused, clinic, healed, rest time.Duration
	var visit *residentSharedAssist
	var lastGoal string
	var leftRest bool
	sameTarget := func() bool { return trial.assigned && trial.floor == floor && trial.area == area }
	var reopened, won bool
	var reentered, activated, moved, foughtAtTarget bool
	var lastMove time.Duration
	var rematch *fight
	var window time.Time
	var score residentTrainingScore
	var spotXP int
	var settled, secondHealed bool
	var secondVisit *residentSharedAssist
	var settledAt time.Time
	var intervening int
	receipt := &bbsSettlementClient{Client: e.client}
	defer func() { e.client = receipt.Client }()
	sea := residentDungeonAt(31401)
	entrance := sea.approach[len(sea.approach)-1]
	if entrance.exitFloor != sea.floor || residentNativeRouteByID(routeID).Approach != "giiru-sea" {
		t.Error("expected the Giiru sea approach")
		return
	}
	var initial, closest, last, repeats, traced, closer, moves int
	var approaching, entered bool
	seen := make(map[assistRoutePoint]bool)
	callsAfterWin := w.aiActors.workLedgerStats.Model.Calls
	afterWin := *now
	for range 2400 {
		beforeHP := pet.HP
		wasReturning, beforeVisit := r.returning, r.sharedAssist
		waitingForClinic := settled && secondVisit == nil
		if waitingForClinic && e.fight != nil {
			receipt.end = nil
			e.client = receipt
		}
		activeBefore, stepBefore := r.nativeRouteID == routeID, r.nativeRouteStep
		x, y, inBattle := e.x, e.y, e.fight != nil
		rules, calls, floorBefore := w.aiActors.ruleDecisions, w.aiActors.workLedgerStats.Model.Calls, e.floor
		treating := visit != nil && r.sharedAssist == visit && e.floor == r.circuit.clinicFloor
		*now = now.Add(time.Second)
		if e.fight != nil {
			w.aiBattleCommands(e)
			w.tryResolve(e.fight.room)
		} else if !now.Before(e.aiActor.nextStep) {
			w.stepAIResident(e)
		}
		// Read settlement before the next resident step can close the window.
		if rematch != nil && !settled && e.fight != rematch {
			settled = true
			settledAt = *now
			e.client = receipt.Client
			// Risk settlement can clear assigned and the route before crediting
			// the still-open window. Check its identity separately.
			if receipt.end == nil || trial.start != window || trial.floor != floor || trial.area != area {
				t.Error("missing return battle receipt or changed training window")
				return
			}
			end, result := trial.outcome, receipt.end
			t.Logf("return settlement at %v: result=%s XP=%d wins=%d escapes=%d defeats=%d deaths=%d spotXP=%d petDowns=%d HP=%d->%d",
				now.Sub(afterWin), result.Result, result.Exp, end.Wins-score.Wins, end.Escapes-score.Escapes, end.Defeats-score.Defeats,
				end.Deaths-score.Deaths, trial.spotXP-spotXP, end.PetDowns-score.PetDowns, beforeHP, pet.HP)
			t.Logf("post-settlement assigned=%t returning=%t pet risk=%t withdrawal attempted=%t needsClinic=%t",
				trial.assigned, r.returning, trial.known[area].UnsafePetLoss, rematch.withdrawalLoadout != nil, w.residentNeedsTrainingPetClinic(e))
			credited := result.Result == "win" && result.Exp > 0 && end.Deaths == score.Deaths
			if (end.Wins == score.Wins+1) != credited {
				t.Error("training win credit does not match return battle receipt and survival")
			}
			won = end.Wins == score.Wins+1 && trial.spotXP > spotXP
			if trial.spotXP-spotXP != result.Exp {
				t.Error("spot XP does not match return battle receipt")
			}
		}
		if waitingForClinic {
			if inBattle {
				e.client = receipt.Client
				if receipt.end != nil {
					intervening++
					t.Logf("intervening battle +%v result=%s XP=%d pet HP=%d->%d",
						now.Sub(settledAt), receipt.end.Result, receipt.end.Exp, beforeHP, pet.HP)
				}
			}
			if r.returning != wasReturning {
				t.Logf("after settlement +%v returning=%t floor=%d pet HP=%d needsClinic=%t",
					now.Sub(settledAt), r.returning, e.floor, pet.HP, w.residentNeedsTrainingPetClinic(e))
			}
		}
		if settled && secondVisit == nil && r.sharedAssist != nil && r.sharedAssist != visit && r.sharedAssist.id == clinicCareScript.ID {
			secondVisit = r.sharedAssist
			t.Logf("second clinic started +%v after settlement: intervening receipts=%d pet HP=%d", now.Sub(settledAt), intervening, pet.HP)
		}
		// Free pet care can succeed even when the character cannot pay.
		// Track the original pet's HP separately from script completion.
		if secondVisit != nil && beforeVisit == secondVisit {
			samePet := w.petAt(e, e.pets.Battle) == pet
			if floorBefore == r.circuit.clinicFloor && samePet && pet.HP > beforeHP {
				secondHealed = pet.HP == w.petMaxHP(pet)
				t.Logf("second clinic +%v original pet HP=%d->%d/%d", now.Sub(settledAt), beforeHP, pet.HP, w.petMaxHP(pet))
			}
			if r.sharedAssist != secondVisit {
				state := secondVisit.lastResult.State
				t.Logf("second clinic ended +%v state=%s samePet=%t healed=%t", now.Sub(settledAt), state, samePet, secondHealed)
				if state == assistTaskCompleted && samePet && pet.HP != w.petMaxHP(pet) {
					t.Error("completed second clinic left the original battle pet injured")
				}
			}
		}
		elapsed := now.Sub(start)
		if paused == 0 {
			if trial.start == start {
				continue
			}
			diag := w.aiActors.spotDiag
			if !trial.start.IsZero() || !r.returning || e.aiActor.goal != "explore" ||
				diag["left_for:explore"] != 1 || diag[spotMeasured] != 1 {
				t.Errorf("expected return at %v: returning=%v goal=%s diag=%v", elapsed, r.returning, e.aiActor.goal, diag)
				return
			}
			// Another encounter can extend the first window past a minute.
			// Reader adoption and the threshold for a new post are separate.
			if elapsed < time.Minute {
				if diag[spotShortWindow] != 1 || diag["bbs:not_counted"] != 1 || len(r.bbsTallies) != 0 || original.Adopted != 0 {
					t.Errorf("expected an uncredited short window at %v: diag=%v", elapsed, diag)
				}
			} else if diag[spotShortWindow] != 0 || diag["bbs:below_min"] != 1 || len(r.bbsTallies) != 1 ||
				original.Adopted != 1 || len(original.Adoptions) != 1 || original.Adoptions[0].Reader != e.aiActor.key ||
				original.Adoptions[0].Minutes != roundTenth(elapsed.Minutes()) || len(bbsTrainingPosts(w)) != 1 {
				t.Errorf("expected one adoption without a new post at %v: adopted=%d tallies=%d diag=%v", elapsed, original.Adopted, len(r.bbsTallies), diag)
			}
			t.Logf("first window=%v adopted=%d", elapsed, original.Adopted)
			paused = elapsed
		}
		if visit == nil && r.sharedAssist != nil && r.sharedAssist.id == clinicCareScript.ID {
			visit = r.sharedAssist
			clinic = elapsed
			t.Logf("clinic start HP=%d", pet.HP)
		}
		if treating && healed == 0 && pet.HP > beforeHP {
			healed = elapsed
			t.Logf("during clinic at %v HP=%d->%d floor=%d", elapsed, beforeHP, pet.HP, e.floor)
		}
		if rest == 0 && clinic != 0 && !r.returning && e.floor == r.circuit.homeFloor && e.aiActor.goal == "rest" {
			rest = elapsed
			if !sameTarget() {
				t.Error("lost the original training assignment on the clinic trip")
			}
			if visit.lastResult.State != assistTaskCompleted || healed == 0 || w.petAt(e, e.pets.Battle) != pet || pet.HP != w.petMaxHP(pet) {
				t.Errorf("expected the same battle pet healed before rest: healed=%v HP=%d/%d", healed, pet.HP, w.petMaxHP(pet))
			}
		}
		if rest != 0 && lastGoal != e.aiActor.goal {
			if lastGoal == "rest" && !leftRest {
				leftRest = true
				// The home floor is outside the quoted route. Generic exploration
				// in the rule ranking does not mean the route was offered again.
				route := residentNativeRouteByID(routeID)
				if floorBefore != r.circuit.homeFloor || floorBefore == fishingOutskirts || route == nil ||
					route.IncludesFloor(floorBefore) || r.nativeRouteID == routeID {
					t.Errorf("unexpected route eligibility or activation at rest exit: floor=%d route=%s", floorBefore, r.nativeRouteID)
				}
				if w.aiActors.ruleDecisions != rules+1 || w.aiActors.workLedgerStats.Model.Calls != calls ||
					r.intent.Ranking == nil || r.intent.Goal != "quest" || r.intent.Ranking[0].Quest != "adult-rite" ||
					!strings.HasPrefix(e.aiActor.goal, "成人礼") {
					t.Errorf("expected a fresh adult rite rule decision without another planner call, got %s", e.aiActor.goal)
					return
				}
				best := r.intent.Ranking[0]
				var train, explore residentBid
				for _, bid := range r.intent.Ranking {
					switch bid.Goal {
					case "train":
						train = bid
					case "explore":
						explore = bid
					}
				}
				if train.Goal == "" || explore.Goal == "" || best.Rate <= max(train.Rate, explore.Rate) {
					t.Error("expected the rite to outrank both training and exploration")
				}
				t.Logf("home=%d quest=%s %.2f explore=%.2f train=%.2f", floorBefore, best.Quest, best.Rate, explore.Rate, train.Rate)
				if !sameTarget() {
					t.Error("lost the original training assignment when leaving rest")
				}
			}
			lastGoal = e.aiActor.goal
			t.Logf("at %v goal=%s intent=%s original route=%t original assignment=%t HP=%d", elapsed, lastGoal, r.intent.Goal, r.nativeRouteID == routeID, sameTarget(), pet.HP)
		}
		if leftRest && !reentered && e.floor == fishingOutskirts {
			// Probe the route ranking at entry, separately from what the
			// resident actually starts on this and subsequent steps.
			reentered = true
			best, ok := w.residentNativeTrainingDestination(e)
			if !ok || best.script.ID != routeID || !sameTarget() {
				t.Errorf("expected the original training destination on return to the outskirts at %v", elapsed)
				return
			}
			t.Logf("outskirts at %v candidate=%s intent=%s active=%s", elapsed, best.script.ID, r.intent.Goal, r.nativeRouteID)
		}
		active := r.nativeRouteID == routeID
		if reentered && active && !activated {
			activated = true
			// Follow only the first uninterrupted approach after activation.
			approaching = e.floor == fishingOutskirts
			if approaching {
				initial = chebyshevPoint(e, entrance)
				closest, last = initial, initial
				seen[assistRoutePoint{e.floor, e.x, e.y}] = true
			}
			t.Logf("original route active again at %v", elapsed)
		}
		if approaching && activeBefore {
			switch {
			case e.floor != fishingOutskirts:
				entered = e.floor == sea.floor
				t.Logf("first approach changed floor %d -> %d after win at %v", floorBefore, e.floor, now.Sub(afterWin))
				approaching = false
			case !active:
				approaching = false
			case x != e.x || y != e.y:
				moves++
				previous := last
				last = chebyshevPoint(e, entrance)
				closest = min(closest, last)
				to := assistRoutePoint{e.floor, e.x, e.y}
				if seen[to] {
					repeats++
				}
				seen[to] = true
				// The native route ID can persist while another controller walks.
				travel := &r.assistTravel
				if n := len(travel.trace); n > 0 && travel.source == "training-dungeon-31401" {
					move := travel.trace[n-1]
					if move.From == (assistRoutePoint{floorBefore, x, y}) && move.To == to {
						traced++
						if last < previous && last < initial {
							closer++
						}
					}
				}
			}
		}
		// A route cursor can be realigned without taking a step.
		if activated && active && activeBefore && (x != e.x || y != e.y || floorBefore != e.floor) {
			moved = true
			lastMove = elapsed
		}
		if activated && (active || activeBefore) && (active != activeBefore || stepBefore != r.nativeRouteStep || floorBefore != e.floor) {
			t.Logf("at %v active=%t step=%d floor=%d", elapsed, active, r.nativeRouteStep, e.floor)
		}
		if activated && !foughtAtTarget && !inBattle && e.fight != nil && e.floor == floor {
			room := e.fight.room
			if spot := room.practiceArea; spot != nil && spot.Floor == floor && spot.Index == area &&
				!room.pvp && room.npc == nil && room.onEnd == nil && sameTarget() && trial.start.After(start) {
				rematch, window, score, spotXP = e.fight, trial.start, trial.outcome, trial.spotXP
				e.client = receipt
				foughtAtTarget = true
				t.Logf("new battle at original area %d/%d after win at %v", floor, area, now.Sub(afterWin))
			}
		}
		// A retained area ID or a new intent alone does not indicate a restart.
		if trial.start.After(start) && sameTarget() {
			if !reopened {
				t.Logf("original training window restarted after win at %v", now.Sub(afterWin))
			}
			reopened = true
		}
	}
	t.Logf("pause=%v clinic=%v rest=%v reopened=%t first return encounter credited=%t observed since arrival=%v", paused, clinic, rest, reopened, won, now.Sub(start))
	t.Logf("reentered=%t activated=%t planner calls after win=%d", reentered, activated, w.aiActors.workLedgerStats.Model.Calls-callsAfterWin)
	t.Logf("last move=%v final active=%t step=%d floor=%d in battle=%t new battle at target=%t", lastMove, r.nativeRouteID == routeID, r.nativeRouteStep, e.floor, e.fight != nil, foughtAtTarget)
	t.Logf("first sea approach: distance start/min/last=%d/%d/%d moves=%d revisits=%d sea trace matches=%d closer than previous and start=%d entered=%t", initial, closest, last, moves, repeats, traced, closer, entered)
	if !entered || closer == 0 {
		t.Error("expected trace-matched progress toward the sea entrance and entry into floor 31401")
	}
	if !reentered || !activated || !moved {
		t.Error("expected movement on the original route after returning to the outskirts")
	}
	if paused == 0 || clinic <= paused || rest <= clinic || w.aiActors.workLedgerStats.Model.TrainingRouteStarts != 1 {
		t.Error("expected a clinic trip and rest after a single quoted start")
	}
	if paused < time.Minute && !reopened && original.Adopted != 0 {
		t.Error("credited the quoted post without a new window")
	}
}

func TestResidentBBSTrainingEvidenceBeforeRanking(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		e.char.Level = 54
		route := residentNativeRouteByID("giiru-danna-training")
		d := route.Destination
		p := bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, 54, 2)
		p.CrossChecks = map[string]string{"private-peer": "close"}
		*now = now.Add(10 * time.Minute)
		bbs := w.aiActors.bbs
		for _, mode := range []string{"future", "wrong-board", "mixed", "levels", "duplicate", "expired"} {
			bad := *p
			bad.ID++
			x := *p.Training
			bad.Training = &x
			x.Score = 6
			x.BaseXPPerMinute = 999
			bad.CrossChecks = nil
			bad.Author = "private-invalid"
			invalid := []*ResidentBBSPost{&bad}
			switch mode {
			case "future":
				bad.Created = now.Unix() + 1
			case "wrong-board":
				bad.Board = "help"
			case "mixed":
				bad.Event = &ResidentBBSEvent{}
			case "levels":
				x.LevelMin, x.LevelMax = 55, 53
			case "duplicate":
				copy := bad
				invalid = append(invalid, &copy)
			case "expired":
				bad.Created = now.Add(-residentBBSFresh).Unix()
			}
			bbs.posts = invalid
			if w.residentBBSDuplicate(e.aiActor.key, p.Training, *now) || w.recordResidentBBSAdoption(e, bad.ID, bbsWindow(d.Encounter, 54, 500)) {
				t.Errorf("%s suppressed posting or received credit", mode)
			}
			bbs.posts = append([]*ResidentBBSPost{p}, invalid...)
			score, id, ok := w.residentBBSEstimate(e, d.Floor, d.Encounter)
			var q residentTrainingQuote
			w.trainingCrossChecks(e, &q, route)
			if !ok || id != p.ID || score != 2 || q.forumPost != id || !strings.Contains(q.fact.Forum, "200.0") || strings.Contains(q.fact.Forum, "private") {
				t.Errorf("%s shadowed evidence: %d %v %s", mode, id, score, q.fact.Forum)
			}
			delete(p.CrossChecks, e.aiActor.key)
			a := residentBBSTally{first: now.Add(-6 * time.Minute), pace: 1, floor: d.Floor, area: d.Encounter, levelMin: 54, levelMax: 54, party: 1, minutes: 6, baseXP: 1200}
			w.crossCheckTraining(e, &a, *now)
			if p.CrossChecks[e.aiActor.key] != "close" || len(bad.CrossChecks) != 0 {
				t.Errorf("%s misdirected cross-check", mode)
			}
		}
	})
}

func TestResidentBBSMixedPaceDedupesWithoutRanking(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 1, true)
		p := bbsTrainingPost(w, fishingOutskirts, 7, 150, 620, 20, 2)
		p.Training.Pace = 0
		*now = now.Add(residentBBSAuthorGap)
		if !w.residentBBSDuplicate(p.Author, p.Training, *now) {
			t.Error("mixed pace bypassed deduplication")
		}
		if _, ok := w.residentBBSTrainingIntel(actors[0], fishingOutskirts, 7); ok {
			t.Error("mixed pace used in estimate")
		}
		if w.residentBBSDuplicate(p.Author, p.Training, time.Unix(p.Created, 0).Add(residentBBSDedupe)) {
			t.Error("deduplication did not expire")
		}
	})
}

func TestResidentBBSPoorTrialsChangeRouteEstimate(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 3, true)
		e := actors[0]
		for _, a := range actors {
			a.char.Level = 54
		}
		route := residentNativeRouteByID("giiru-danna-training")
		dest := route.Destination
		d := residentTrainingDestination{name: route.Title, level: route.Level, floor: dest.Floor, script: route}
		prior, ok := w.residentNativeRouteUtility(e, d)
		if !ok {
			t.Fatal("missing prior")
		}
		p := bbsTrainingPost(w, dest.Floor, dest.Encounter, 0, 0, 54, 6)
		*now = now.Add(5 * time.Minute)
		window := bbsWindow(dest.Encounter, 54, 90)
		window.floor, window.started = dest.Floor, now.Add(-3*time.Minute)
		window.xp = 10 * window.baseXP
		p.CrossChecks = map[string]string{"bystander": "lower"}
		if !w.recordResidentBBSAdoption(actors[1], p.ID, window) {
			t.Fatal("first trial")
		}
		p.Readers[p.Author], p.Readers[e.aiActor.key], p.Readers[""] = ResidentBBSResultPoor, ResidentBBSResultPoor, ResidentBBSResultPoor
		if got, ok := w.residentNativeRouteUtility(e, d); !ok || got != (prior+6)/2 {
			t.Fatal("one independent low trial changed the estimate")
		}
		if !w.recordResidentBBSAdoption(actors[2], p.ID, window) {
			t.Fatal("second trial")
		}
		if got, ok := w.residentNativeRouteUtility(e, d); !ok || got != prior || p.Failed != 0 {
			t.Fatal("disputed gain should revert to prior without blocking travel")
		}
		var q residentTrainingQuote
		w.trainingCrossChecks(e, &q, route)
		if q.forumPost != p.ID || !strings.Contains(q.fact.Forum, "不足一半 2 人") || !strings.Contains(q.fact.Forum, "未采用") {
			t.Fatal(q.fact.Forum)
		}
		w.noteResidentBBSRouteChoice(e, d)
		if len(e.aiActor.resident.bbsCandidates) != 0 {
			t.Error("disregarded post received credit")
		}
		p.Training.Score = -2
		if got, ok := w.residentNativeRouteUtility(e, d); !ok || got != (prior-2)/2 {
			t.Error("lost negative evidence")
		}
		p.Training.Score = 6
		other := bbsTrainingPost(w, dest.Floor, dest.Encounter, 0, 0, 54, 3)
		other.Author = "independent"
		other.Readers = map[string]string{"witness": ResidentBBSResultGood}
		if score, id, ok := w.residentBBSEstimate(e, dest.Floor, dest.Encounter); !ok || id != other.ID || score != 3 {
			t.Error("other report shadowed")
		}
		var alt residentTrainingQuote
		w.trainingCrossChecks(e, &alt, route)
		if alt.forumPost != other.ID || strings.Contains(alt.fact.Forum, "未采用") {
			t.Fatal("planner and engine used different reports")
		}
		window.baseXP = window.xp
		if !w.recordResidentBBSAdoption(actors[2], p.ID, window) {
			t.Fatal("updated trial")
		}
		if _, id, ok := w.residentBBSEstimate(e, dest.Floor, dest.Encounter); !ok || id != p.ID {
			t.Error("updated verdict did not restore estimate")
		}
	})
}

func TestResidentBBSPoorTrialsChangeSpotChoice(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		actors, _ := bbsResidents(t, w, 1, true)
		w.EnableAIResidentExpeditions()
		e := actors[0]
		e.char.Level = 13
		here := game.Battle.AreaAt(e.floor, e.x, e.y)
		target := aiWaypoint{x: 156, y: 628}
		there := game.Battle.AreaAt(e.floor, target.x, target.y)
		trial := &e.aiActor.resident.training
		trial.area, trial.floor, trial.anchor = here.Index, e.floor, aiWaypoint{x: e.x, y: e.y}
		trial.latest = &residentTrainingScore{PerMinute: 1, Elapsed: 3}
		trial.latestLocation, trial.locationPace = trial.latest, 1
		p := bbsTrainingPost(w, e.floor, there.Index, target.x, target.y, 13, 6)
		p.Readers = map[string]string{"first": ResidentBBSResultPoor, "second": ResidentBBSResultPoor}
		if _, _, found := w.betterResidentTrainingSpot(e, trial); found {
			t.Fatal("moved on disputed advice")
		}
		p.Readers["second"] = ResidentBBSResultGood
		if anchor, area, found := w.betterResidentTrainingSpot(e, trial); !found || area != there.Index || anchor != target {
			t.Fatal("failed to choose reachable alternative after correction")
		}
	})
}

// An ineligible recent report must not hide an independent report still
// within the freshness window. Personal bonuses are never compared.
func TestResidentBBSEarlierReport(t *testing.T) {
	for _, mode := range []string{"own", "adopted", "checked", "full", "expired", "other-pace", "acting"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				residents, now := bbsResidents(t, w, 2, true)
				witness, reader := residents[0], residents[1]
				witness.char.Level, reader.char.Level = 54, 54
				route := residentNativeRouteByID("giiru-danna-training")
				d := route.Destination
				post := func(score float64) *ResidentBBSPost { return bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, 54, score) }
				oldest := post(1)
				*now = now.Add(residentBBSDedupe + time.Minute)
				earlier := post(4)
				earlier.Author = "independent"
				earlier.Training.XPPerMinute = 2000
				*now = now.Add(residentBBSDedupe + time.Minute)
				latest := post(2)
				key := witness.aiActor.key
				latest.Author = key
				skip := false
				switch mode {
				case "adopted":
					latest.Author = "other"
					latest.Readers = map[string]string{key: ResidentBBSResultGood}
				case "checked":
					latest.Author = "other"
					latest.CrossChecks = map[string]string{key: "lower"}
				case "full":
					latest.Author = "other"
					latest.CrossChecks = map[string]string{}
					for i := 0; i < residentBBSRing; i++ {
						latest.CrossChecks[string(rune('一'+i))] = "close"
					}
				case "expired":
					*now = now.Add(residentBBSFresh - residentBBSDedupe)
					skip = true
				case "other-pace":
					earlier.Training.Pace = 2
					oldest.Training.Pace = 2
					skip = true
				case "acting":
					w.markResidentBBSCandidate(witness, d.Floor, d.Encounter, earlier.ID)
					skip = true
				}
				*now = now.Add(10 * time.Minute)
				tally := residentBBSTally{first: now.Add(-6 * time.Minute), pace: 1, floor: d.Floor, area: d.Encounter, levelMin: 54, levelMax: 54, party: 1, minutes: 6, baseXP: 1200, xp: 1200}
				before := len(latest.CrossChecks)
				w.crossCheckTraining(witness, &tally, *now)
				w.crossCheckTraining(witness, &tally, *now)
				if len(oldest.CrossChecks) != 0 || len(latest.CrossChecks) != before || earlier.Adopted != 0 || earlier.Points != 0 || len(earlier.Votes) != 0 || w.aiActors.workLedgerStats.Model.Calls != 0 {
					t.Error("multiple updates or unintended side effect")
				}
				if skip {
					if tally.checked || len(earlier.CrossChecks) != 0 {
						t.Error("ineligible evidence")
					}
					return
				}
				if !tally.checked || earlier.CrossChecks[key] != "close" {
					t.Error("missed earlier comparable report")
					return
				}
				var q residentTrainingQuote
				w.trainingCrossChecks(reader, &q, route)
				if q.forumPost != earlier.ID || !strings.Contains(q.fact.Forum, "原帖每分钟 200.0") || !strings.Contains(q.fact.Forum, "一半到两倍之间 1 人") || strings.Contains(q.fact.Forum, "2000") || strings.Contains(q.fact.Forum, key) {
					t.Errorf("unexpected evidence %q", q.fact.Forum)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestResidentBBSAdoptionLevelBand(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 4, true)
		route := residentNativeRouteByID("giiru-danna-training")
		d := route.Destination
		p := bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, 54, 5)
		reader := actors[0]
		reader.char.Level = 54
		*now = now.Add(time.Minute)
		for _, e := range actors[1:] {
			e.char.Level = 57 // Two levels above the original 53-55 range.
			if candidate, ok := w.residentBBSTrainingIntel(e, d.Floor, d.Encounter); !ok || candidate != p {
				t.Fatal("missing eligible post")
			}
			w.markResidentBBSCandidate(e, d.Floor, d.Encounter, p.ID)
		}
		*now = now.Add(3 * time.Minute)
		trial := bbsWindow(d.Encounter, 57, 90)
		trial.floor, trial.started = d.Floor, now.Add(-3*time.Minute)
		trial.xp = 10 * trial.baseXP
		trial.bounds = bbsConditions{low: 57, high: 57, speed: 1}
		prior := actors[1].aiActor.key
		p.CrossChecks = map[string]string{prior: "close"}
		out := trial
		out.level, out.unsafe = 59, true
		actors[1].char.Level = 59
		w.adoptResidentBBSTraining(actors[1], out)
		out = trial
		out.bounds.low = 50
		w.adoptResidentBBSTraining(actors[2], out)
		var q residentTrainingQuote
		w.trainingCrossChecks(reader, &q, route)
		if p.Adopted != 0 || p.Failed != 0 || p.Poor != 0 || p.CrossChecks[prior] != "close" || strings.Contains(q.fact.Forum, "采信实测") || !strings.Contains(q.fact.Forum, "一半到两倍之间 1 人") {
			t.Errorf("out-of-band trial changed evidence: %d adopted, %s", p.Adopted, q.fact.Forum)
		}
		w.adoptResidentBBSTraining(actors[3], trial)
		q = residentTrainingQuote{}
		w.trainingCrossChecks(reader, &q, route)
		if p.Adopted != 1 || p.Poor != 1 || !strings.Contains(q.fact.Forum, "不足一半 1 人") || !strings.Contains(q.fact.Forum, "遇险 0 人") {
			t.Errorf("lost comparable base rate at level boundary: %s", q.fact.Forum)
		}
	})
}
