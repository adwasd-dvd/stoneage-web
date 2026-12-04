package world

import (
	"context"
	"testing"
	"time"
)

func TestAIResidentsWalkFishingVillageCircuitWithoutPlayers(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1); err != nil {
			t.Error(err)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0 // Movement test; native encounters are exercised separately.
		w.tickAIActors()
		type trace struct {
			actor                *entity
			visitedShop, trained bool
			returned             bool
		}
		var traces []trace
		for _, profile := range w.aiActors.profiles {
			if profile.resident == nil {
				if profile.entity != nil {
					t.Error("a reserve companion spawned without being requested")
				}
				continue
			}
			if profile.entity == nil || profile.entity.floor != fishingElderHouse {
				t.Error("resident did not start in the fishing village elder's house")
				return
			}
			traces = append(traces, trace{actor: profile.entity})
		}
		if len(traces) != 2 {
			t.Errorf("expected two residents, got %d", len(traces))
			return
		}
		for range 450 {
			now = now.Add(2 * time.Second)
			w.tickAIActors()
			for i := range traces {
				tr := &traces[i]
				e := tr.actor
				p := e.aiActor
				if p.entity != e || w.players[e.id] != e {
					t.Error("resident disappeared without players nearby")
					return
				}
				tr.visitedShop = tr.visitedShop || (e.floor == fishingVillage && fishingCounter.reached(e.x, e.y))
				if e.floor == fishingOutskirts && p.goal == "train" {
					area := game.Battle.AreaAt(e.floor, e.x, e.y)
					tr.trained = tr.trained || (area != nil && area.ProbMax > 0)
				}
				tr.returned = tr.returned || (tr.trained && e.floor == fishingElderHouse)
			}
			if traces[0].returned && traces[1].returned && traces[0].visitedShop && traces[1].visitedShop {
				return
			}
		}
		for _, tr := range traces {
			e := tr.actor
			t.Errorf("%s did not finish circuit (shop %t, training %t, returned %t): floor=%d position=(%d,%d), destination=%+v",
				e.name, tr.visitedShop, tr.trained, tr.returned, e.floor, e.x, e.y, e.aiActor.resident.destination)
		}
	})
}
