package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

// waitCapResident places one adaptive resident in the fishing village, waiting
// at the gate for a training route, with a controllable clock.
func waitCapResident(t *testing.T, w *World, brain bool) (*entity, *time.Time, residentStallModel) {
	t.Helper()
	var model residentStallModel
	ctx := t.Context()
	w.UseAIDialogue(ctx)
	if err := w.LoadAIActors(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	if brain {
		model = make(residentStallModel, 4)
		w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
	}
	w.RecordAIHistory = true
	w.Rules.EncounterRate = 12
	now := w.now()
	w.now = func() time.Time { return now }
	w.aiActors.nextTick = now.Add(24 * time.Hour)
	p := w.aiActors.profiles[aiCompanionProfiles]
	e := w.placeAIActor(p, fishingVillage, 91, 90)
	e.char.Level, e.char.HP = 50, -1
	p.resident.training.gateLayover = true
	return e, &now, model
}

func waitEvents(e *entity) []aiActorMilestone {
	var events []aiActorMilestone
	for _, event := range e.aiActor.history {
		if event.Kind == "等待升级" {
			events = append(events, event)
		}
	}
	return events
}

func TestResidentWaitCapKeepsRetryingBeforeTheFirstThreshold(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.HP = 1 // a remedy would apply, but not yet
		for range 9 {
			if w.stepResidentWaitCap(e) {
				t.Fatal("the ladder must not act before the remedy threshold")
			}
			*now = now.Add(time.Minute)
		}
		if r.waitCap.reason != residentVillageWait || r.waitCap.stage != residentWaitRetry ||
			len(waitEvents(e)) != 0 || r.returning || w.residentLowYieldTrainingAllowed(e) {
			t.Fatalf("expected a plain retry wait, got %+v", r.waitCap)
		}
	})
}

func TestResidentWaitCapTriesMatchingRemediesOnce(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		e.char.HP = 1
		*now = now.Add(residentWaitRemedyAfter)
		if !w.stepResidentWaitCap(e) {
			t.Fatal("after the remedy threshold a matching remedy should take the step")
		}
		c := r.waitCap
		if c.stage != residentWaitRemedy || !r.returning || !w.residentLowYieldTrainingAllowed(e) ||
			len(c.remedies) != 2 || c.remedies[0] != "改用低一档练级区" || c.remedies[1] != "回村治疗补给" {
			t.Fatalf("expected the lower-tier rule and a clinic trip, got stage %v remedies %v returning %v", c.stage, c.remedies, r.returning)
		}
		events := waitEvents(e)
		if len(events) != 2 || events[1].Wait == nil || events[1].Wait.Stage != int(residentWaitRemedy) ||
			events[1].Wait.Reason != residentVillageWait || events[1].Wait.Minutes != 10 ||
			!strings.Contains(events[1].Text, "回村治疗补给") {
			t.Fatalf("each remedy should leave a structured history event: %+v", events)
		}
		if got := w.aiActors.waitEscalations; got.Episodes != 1 || got.Remedies != 2 || got.ByReason[residentVillageWait] != 1 {
			t.Fatalf("aggregate marker: %+v", got)
		}
		// Back at the gate and still hurt: within the gap nothing new, and a
		// tried remedy is never repeated in the same episode.
		r.returning, r.training.gateLayover = false, true
		*now = now.Add(time.Minute)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyGap)
		w.stepResidentWaitCap(e)
		if r.returning || len(r.waitCap.remedies) < 2 || r.waitCap.remedies[1] != "回村治疗补给" {
			t.Fatalf("the clinic remedy was repeated: %v", r.waitCap.remedies)
		}
		for i, name := range r.waitCap.remedies {
			for _, other := range r.waitCap.remedies[i+1:] {
				if name == other {
					t.Fatalf("remedy %s tried twice", name)
				}
			}
		}
	})
}

func TestResidentWaitCapSwitchesToProductiveWork(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitAlternativeAfter)
		r.waitCap.remedies = []string{"改用低一档练级区", "回村治疗补给", "练宠、换宠或找替补", "找队友带练", "共享辅助执行器"}
		if !w.stepResidentWaitCap(e) {
			t.Fatal("after the alternative threshold the resident should do other productive work")
		}
		switch r.intent.Goal {
		case "", "train", "explore", "rest", "team", "build":
			t.Fatalf("the alternative must be productive work, got %q", r.intent.Goal)
		}
		if !r.intent.Until.Equal(now.Add(residentWaitAlternativeWindow)) || r.waitCap.stage != residentWaitAlternative ||
			len(r.waitCap.alternatives) != 1 || w.aiActors.waitEscalations.Alternatives != 1 {
			t.Fatalf("the alternative should be kept for its window and recorded: %+v %+v", r.intent, r.waitCap)
		}
		events := waitEvents(e)
		if last := events[len(events)-1]; last.Wait == nil || last.Wait.Stage != int(residentWaitAlternative) {
			t.Fatalf("missing the alternative marker: %+v", events)
		}
		if w.aiActors.waitEscalations.ModelAsks+w.aiActors.waitEscalations.ModelUnavailable != 0 {
			t.Fatal("the model rung starts at its own threshold when an alternative exists")
		}
	})
}

func TestResidentWaitCapAsksTheModelOncePerEscalation(t *testing.T) {
	w, _, _ := setup(t)
	var model residentStallModel
	var e *entity
	w.Do(func() {
		var now *time.Time
		e, now, model = waitCapResident(t, w, true)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitModelAfter)
		r.waitCap.stage = residentWaitAlternative
		r.waitCap.remedies = []string{"改用低一档练级区", "回村治疗补给"}
		r.waitCap.alternatives = []string{"村外打猎补给"}
		r.waitCap.seen = now.Add(-time.Minute) // observed throughout
		w.stepResidentWaitCap(e)
		if !r.waitCap.modelAsked || r.waitCap.stage != residentWaitModel || w.aiActors.waitEscalations.ModelAsks != 1 {
			t.Fatalf("the model should be asked at the model threshold: %+v", r.waitCap)
		}
	})
	select {
	case request := <-model:
		for _, want := range []string{residentVillageWait, "已等 40 分钟", "回村治疗补给", "村外打猎补给", `"waitCap"`, `"remediesTried"`} {
			if !strings.Contains(request.input, want) {
				t.Fatalf("model input misses %q", want)
			}
		}
		if !strings.Contains(request.instructions, "waitCap") {
			t.Fatal("the stall instructions should explain waitCap")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the model did not receive the wait")
	}
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning && len(w.aiActors.brain.decisions) == 0 })
	w.Do(func() {
		r := e.aiActor.resident
		base := w.now()
		for i := range 6 {
			now := base.Add(time.Duration(i+1) * residentWaitModelRetry)
			w.now = func() time.Time { return now }
			e.aiActor.nextPlan = time.Time{}
			e.aiActor.modelCalls = [3]time.Time{}
			resetModelBudget(w.aiActors.brain)
			w.aiActors.brain.stallReviews = nil
			r.training.gateLayover = true
			w.stepResidentWaitCap(e)
		}
		if w.aiActors.waitEscalations.ModelAsks != 1 || len(model) != 0 {
			t.Fatal("the model must be asked at most once per escalation")
		}
	})
}

func TestResidentWaitCapAsksTheModelWhenNoAlternativeExists(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Level = 70 // past the backup-capture range
		w.stepResidentWaitCap(e)
		// A full bag and a defeat rule out gathering; there is nothing to sell or carry.
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[2517])
		}
		r.defeats = 1
		*now = now.Add(residentWaitAlternativeAfter)
		r.nextPetQuest = now.Add(time.Hour)
		r.waitCap.remedies = []string{"改用低一档练级区", "回村治疗补给", "练宠、换宠或找替补", "找队友带练", "共享辅助执行器"}
		if bids := w.residentWaitAlternatives(e); len(bids) != 0 {
			t.Skipf("the fixture still offers %v", bids)
		}
		w.stepResidentWaitCap(e)
		c := r.waitCap
		if !c.noAlternative || c.stage != residentWaitModel || !c.modelUnavailable ||
			w.aiActors.waitEscalations.NoAlternative != 1 || w.aiActors.waitEscalations.ModelUnavailable != 1 {
			t.Fatalf("with no alternative the model rung should start before its threshold: %+v %+v", c, w.aiActors.waitEscalations)
		}
		*now = now.Add(time.Hour / 4)
		w.stepResidentWaitCap(e)
		if w.aiActors.waitEscalations.NoAlternative != 1 || w.aiActors.waitEscalations.ModelUnavailable != 1 {
			t.Fatal("repeated checks must not repeat the markers")
		}
	})
}

func TestResidentWaitCapResetsOnNewReasonOrProgress(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		start := r.waitCap.since
		// The gate's default reason and its stall describe one wait.
		w.noteResidentStall(e, residentVillageWait, residentStallAttempt{Direction: "从主村步行前往练级洞窟", Result: "没有符合当前状态的步行练级路线"})
		*now = now.Add(residentWaitRemedyAfter)
		w.stepResidentWaitCap(e)
		if !r.waitCap.since.Equal(start) || r.waitCap.stage != residentWaitRemedy {
			t.Fatalf("aliases of one wait must share the episode: %+v", r.waitCap)
		}

		// A different reason starts over.
		r.training.gateLayover = false
		w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "就近找练级点", Result: "85 步内没有适级遇敌区"})
		*now = now.Add(time.Minute)
		w.stepResidentWaitCap(e)
		if r.waitCap.reason != residentTrainingRouteStall || !r.waitCap.since.Equal(*now) ||
			r.waitCap.stage != residentWaitRetry || len(r.waitCap.remedies) != 0 || w.aiActors.waitEscalations.Resolved != 1 {
			t.Fatalf("a new reason should start a new episode: %+v", r.waitCap)
		}
		if last := waitEvents(e)[len(waitEvents(e))-1]; !strings.Contains(last.Text, "结束") || last.Wait.Reason != residentVillageWait {
			t.Fatalf("the closed escalation should be recorded: %+v", last)
		}

		// A few points of experience are not progress; 1% of the level is.
		*now = now.Add(time.Minute)
		e.char.Exp++
		w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "就近找练级点", Result: "85 步内没有适级遇敌区"})
		w.stepResidentWaitCap(e)
		if r.waitCap.since.Equal(*now) {
			t.Fatal("one experience point must not reset the wait")
		}
		e.char.Exp += w.game.Battle.NextLevelExp(e.char.Level) / 100
		*now = now.Add(time.Minute)
		w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "就近找练级点", Result: "85 步内没有适级遇敌区"})
		w.stepResidentWaitCap(e)
		if !r.waitCap.since.Equal(*now) || r.waitCap.exp != e.char.Exp {
			t.Fatalf("experience progress should start a new episode: %+v", r.waitCap)
		}
	})
}

func TestResidentWaitCapLowerTierRemedyUsesTheCampaignRule(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		var area *data.EncountArea
	search:
		for level := 30; level <= 80; level++ {
			e.char.Level = level
			for _, areas := range w.aiActors.training {
				for i := range areas {
					if !w.residentTrainingAreaFitsStandard(e, &areas[i]) && w.residentTrainingAreaFitsWithin(e, &areas[i], 20, 1) &&
						w.residentBattlePetFitsArea(e, &areas[i]) {
						area = &areas[i]
						break search
					}
				}
			}
		}
		if area == nil {
			t.Skip("no lower-tier encounter area in the test data")
		}
		if w.residentTrainingAreaFits(e, area) {
			t.Fatal("the lower-tier area should not fit before the remedy")
		}
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		w.stepResidentWaitCap(e)
		if !w.residentTrainingAreaFits(e, area) {
			t.Fatal("the lower-tier remedy should accept any positive XP within 20 levels")
		}
		*now = now.Add(residentWaitLowerTierHold)
		e.aiActor.resident.training.gateLayover = false
		if w.residentTrainingAreaFits(e, area) {
			t.Fatal("the lower-tier rule should expire")
		}
	})
}

func TestResidentWaitReasonKeyFoldsGateAliases(t *testing.T) {
	if residentWaitReasonKey("回村后从实际出口复查练级路线") != residentVillageWait ||
		residentWaitReasonKey(residentTrainingRouteStall+" · 地图 300") != residentTrainingRouteStall {
		t.Fatal("wait reasons should be normalized")
	}
}

func TestResidentWaitCapStartsFreshAfterALongBusyOrAssistGap(t *testing.T) {
	for _, gap := range []string{"busy", "assist"} {
		t.Run(gap, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				w.stepResidentWaitCap(e)
				*now = now.Add(residentWaitModelAfter)
				r.waitCap.stage = residentWaitModel
				r.waitCap.modelAsked, r.waitCap.modelUnavailable = true, true
				r.waitCap.remedies = []string{"回村治疗补给"}
				r.waitCap.alternatives = []string{"村外打猎补给"}
				r.waitCap.seen = *now
				// The ladder does not observe while the resident is busy or on
				// an assist task; a gap past the lapse ends the old episode.
				switch gap {
				case "busy":
					e.trade = &trade{}
				case "assist":
					e.assistTask = &playerAssistTask{residentUntil: now.Add(time.Hour)}
				}
				_, _, lapse := w.aiActors.waitCap.thresholds()
				for range 3 {
					*now = now.Add(lapse / 2)
					if w.stepResidentWaitCap(e) {
						t.Fatal("the ladder must not act while the resident is occupied")
					}
				}
				e.trade, e.assistTask = nil, nil
				w.stepResidentWaitCap(e)
				c := r.waitCap
				if c.reason != residentVillageWait || !c.since.Equal(*now) || c.stage != residentWaitRetry ||
					c.modelAsked || c.modelUnavailable || len(c.remedies) != 0 || len(c.alternatives) != 0 {
					t.Fatalf("the same reason after a long %s gap should start fresh: %+v", gap, c)
				}
				if w.aiActors.waitEscalations.Resolved != 1 {
					t.Fatal("the old escalation should be closed")
				}
			})
		})
	}
}

func TestResidentWaitCapKeepsTheEpisodeAcrossAShortBusyGap(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		start := r.waitCap.since
		e.trade = &trade{}
		*now = now.Add(5 * time.Minute)
		w.stepResidentWaitCap(e)
		e.trade = nil
		*now = now.Add(time.Minute)
		w.stepResidentWaitCap(e)
		if !r.waitCap.since.Equal(start) {
			t.Fatal("a short occupied gap should not restart the wait")
		}
	})
}

// TestResidentGateLayoverWidensToTheLowerTierAtOnce: when the village recheck
// finds no level-appropriate spot, the resident widens to the lower tier
// right away instead of after the wait cap's first threshold (#633).
func TestResidentGateLayoverWidensToTheLowerTierAtOnce(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		// Native and walking routes are on their failure cooldown.
		r.retryTrainingRoute = now.Add(time.Hour)
		if w.residentLowYieldTrainingAllowed(e) {
			t.Fatal("scenario: the lower tier should start closed")
		}
		for range 3 {
			w.stepResidentGateLayover(e)
			if w.residentLowYieldTrainingAllowed(e) {
				break
			}
		}
		if !w.residentLowYieldTrainingAllowed(e) || !r.training.gateLayover && !r.returning && r.training.replacementFloor == 0 {
			t.Fatalf("the layover should open the lower tier: allowed=%v layover=%v returning=%v goal=%q hist=%v", w.residentLowYieldTrainingAllowed(e), r.training.gateLayover, r.returning, e.aiActor.goal, e.aiActor.history)
		}
		found := false
		for _, h := range e.aiActor.history {
			found = found || strings.Contains(h.Text, "低一档练级区")
		}
		if !found {
			t.Error("the widening should leave a history record")
		}
	})
}

func TestResidentWaitModelOutcome(t *testing.T) {
	for _, mode := range []string{"progress", "lapsed", "old callback", "rejected", "no progress", "prior xp", "alternative"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			model := make(pendingDialogueModel, 1)
			var e *entity
			var now *time.Time
			w.Do(func() {
				e, now, _ = waitCapResident(t, w, false)
				w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
				w.stepResidentWaitCap(e)
				*now = now.Add(residentWaitModelAfter)
				c := &e.aiActor.resident.waitCap
				c.stage = residentWaitAlternative
				if mode != "alternative" {
					c.nextAlternative = now.Add(time.Minute)
				}
				if mode == "prior xp" {
					e.char.Exp += max(1, w.game.Battle.NextLevelExp(e.char.Level)/100) - 1
				}
				c.seen = now.Add(-time.Minute)
				w.stepResidentWaitCap(e)
			})
			select {
			case call := <-model:
				if mode == "old callback" {
					w.Do(func() {
						c := &e.aiActor.resident.waitCap
						w.endResidentWait(e, c, *now, "等待原因改变")
						w.observeResidentWait(e, *now)
					})
				}
				if mode == "rejected" {
					call.reply <- `{"goal":"","diagnosis":"没有建议"}`
				} else {
					call.reply <- `{"goal":"explore","diagnosis":"尝试另一条路线"}`
				}
			case <-time.After(3 * time.Second):
				t.Fatal("model did not receive request")
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				var accepted, progress uint64
				if mode != "old callback" && mode != "rejected" && mode != "alternative" {
					accepted = 1
				}
				if mode == "progress" {
					progress = 1
				}
				if mode == "lapsed" {
					*now = now.Add(24 * time.Hour)
				}
				if mode == "alternative" && len(e.aiActor.resident.waitCap.alternatives) == 0 {
					t.Fatal("expected existing alternative")
				}
				if mode == "prior xp" {
					e.char.Exp++
				} else if mode != "no progress" {
					e.char.Level++
				}
				w.observeResidentWait(e, *now)
				w.observeResidentWait(e, *now)
				got := w.residentWaitEscalations()
				if got.ModelAsks != 1 || got.ModelAccepted != accepted || got.ProgressAfterModel != progress {
					t.Fatalf("outcomes: %+v", got)
				}
			})
		})
	}
}

func TestResidentWaitCapGateRoundTrip(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		start := *now
		*now = now.Add(residentWaitRemedyAfter)
		w.stepResidentWaitCap(e)
		c := &r.waitCap
		if len(c.remedies) == 0 {
			t.Fatal("missing first remedy")
		}
		first := c.remedies[0]
		c.modelAsked = true
		c.receipt = &residentWaitReceipt{}
		r.decision.pending = &residentDecisionPending{}
		r.decision.done = true
		cross := func(floor, x, y int, reason string) {
			*now = now.Add(time.Minute)
			if !w.warpForAny(e, floor, x, y, false) {
				t.Fatal("warp")
			}
			r.training.gateLayover = floor == fishingVillage
			w.noteResidentStall(e, reason, residentStallAttempt{Direction: "复查路线", Result: "无路"})
			if _, ok := w.observeResidentWait(e, *now); !ok || c.reason != reason || !c.since.Equal(start) || c.stage != residentWaitRemedy || len(c.remedies) == 0 || c.remedies[0] != first || !c.modelAsked || w.aiActors.waitEscalations.Resolved != 0 {
				t.Fatalf("gate crossing restarted training wait: %+v", c)
			}
		}
		cross(fishingOutskirts, 114, 663, residentTrainingRouteStall)
		if r.decision.pending != nil || r.decision.done || c.receipt != nil {
			t.Fatal("retained obsolete question or exhausted destination")
		}
		accepted := &residentWaitReceipt{accepted: true, level: e.char.Level, trans: e.char.Trans, exp: e.char.Exp}
		c.receipt = accepted
		cross(fishingVillage, 91, 90, residentVillageWait)
		if c.receipt != accepted {
			t.Fatal("lost accepted advice")
		}
		*now = now.Add(time.Minute)
		e.char.Level++
		w.observeResidentWait(e, *now)
		if !c.since.Equal(*now) || w.aiActors.waitEscalations.Resolved != 1 || w.aiActors.waitEscalations.ProgressAfterModel != 1 {
			t.Fatal("expected one real progress event")
		}
	})
}
