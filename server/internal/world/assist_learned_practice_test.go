package world

import "testing"

func TestLearnedDioPracticeRequiresTheSamePetAndASoloWin(t *testing.T) {
	w, _, game := setup(t)
	plan, ok := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
	if !ok {
		t.Fatal("missing the original Dio quest")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		var ref learnedAssistPractice
		for _, stage := range plan.Stage {
			if reviewed, ok := w.nativeLearnedPractice(plan, stage); ok && reviewed.Level == 4 {
				ref = reviewed
				break
			}
		}
		if ref.Level != 4 {
			t.Error("missing the first native training stage")
			return
		}
		var trace []assistRouteMove
		for _, delta := range MOVE {
			from := assistRoutePoint{ref.At.Floor, ref.At.X - delta[0], ref.At.Y - delta[1]}
			walk := []assistRouteMove{{From: from, Through: ref.At, To: ref.At}}
			if w.validLearnedPracticeTrace(ref, walk) {
				trace = walk
				break
			}
		}
		if len(trace) == 0 {
			t.Error("no verified original tile approaches the training spot")
			return
		}
		wrong := ref
		wrong.Level++
		if w.validLearnedPracticeTrace(wrong, trace) {
			t.Error("a saved route cannot redefine the original training threshold")
		}

		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, ref.At.Floor, ref.At.X, ref.At.Y)
		pet := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
		slot := w.addPet(e, pet)
		e.pets.Battle = slot
		profile.resident.assistTravel = residentAssistTravel{source: ref.source(), trace: trace}

		for _, scenario := range []struct {
			name, result  string
			level         int
			replace, solo bool
		}{
			{"before reaching the target", "win", 3, false, true},
			{"after a loss", "lose", 4, false, true},
			{"after a rescue", "win", 4, false, false},
			{"with a replacement pet", "win", 4, true, true},
		} {
			pet.Level = 2
			room := &battleRoom{members: []*entity{e}, practiceArea: game.Battle.AreaAt(e.floor, e.x, e.y)}
			e.fight = &fight{room: room, pet: slot}
			w.observeResidentLearnedPractice(e, ref)
			e.fight = nil
			if room.onEnd == nil {
				t.Errorf("%s: the valid battle entry did not register a result observer", scenario.name)
				continue
			}
			pet.Level = scenario.level
			if scenario.replace {
				replacement := *pet
				e.pets.Pets[slot] = &replacement
			}
			members := room.members
			if !scenario.solo {
				members = append(members, &entity{})
			}
			room.onEnd(scenario.result, members)
			e.pets.Pets[slot] = pet
			if len(w.learnedJourneys) != 0 {
				t.Errorf("%s: invalid outcome generated a route", scenario.name)
			}
		}
	})
}
