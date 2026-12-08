package world

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestResidentFinishesLearnedAdultRiteAfterWorldReload(t *testing.T) {
	w, db, game := setup(t)
	var checkpoint assistRoutePoint
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.Rules.EncounterRate = 0
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 100, 509, 592)
		e.char.Level = 30
		e.inv = &inventory{}
		clock, now := w.now, w.now()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 1800 {
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "adult-rite")
			if e.eventNow(4) && len(profile.resident.assistWorkflow.legs) == 1 {
				checkpoint = assistRoutePoint{e.floor, e.x, e.y}
				return
			}
		}
		t.Error("the resident did not accept the original adult rite and witness its first step")
	})
	if t.Failed() {
		return
	}
	flushSaves(w)
	reloaded := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		reloaded.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	reloaded.Do(func() {
		if err := reloaded.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		reloaded.LoadAssistJourneys(1)
		reloaded.EnableAIResidentExpeditions()
		reloaded.aiActors.nextTick = reloaded.now().Add(time.Hour)
		reloaded.Rules.EncounterRate = 0
		profile := reloaded.aiActors.profiles[aiCompanionProfiles]
		e := reloaded.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
		if e == nil || !e.eventNow(4) || (assistRoutePoint{e.floor, e.x, e.y}) != checkpoint {
			t.Error("the reloaded resident did not keep the accepted quest and its original position")
			return
		}
		if len(profile.resident.assistWorkflow.legs) != 1 {
			t.Error("the original task state survived, but its first witnessed action was lost")
		}
		clock, now := reloaded.now, reloaded.now()
		reloaded.now = func() time.Time { return now }
		defer func() { reloaded.now = clock }()
		for range 1800 {
			if e.eventDone(4) {
				break
			}
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			reloaded.pursueResidentActivity(e, "adult-rite")
		}
		if !e.eventDone(4) || reloaded.exBagEntries(e, 2418) != 1 {
			t.Error("the reloaded resident did not earn the original reward")
		}
		for _, journey := range reloaded.learnedJourneys {
			if len(journey.Workflow) == 3 && journey.Workflow[0].Action.Plan == "adult-rite" &&
				len(journey.Approach) == 4 && journey.Approach[0].start() == (assistRoutePoint{100, 509, 592}) {
				return
			}
		}
		t.Error("the finished quest did not publish the original three-step route and four entrances")
	})
}
