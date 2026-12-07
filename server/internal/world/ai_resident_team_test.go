package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/store"
)

func TestResidentCareerEvaluatesAtFinalCap(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := &entity{aiActor: p}
		time0 := time.Unix(1000, 0)
		before := store.Character{Level: 80}
		after := store.Character{Level: 1, Trans: 1}
		p.resident.progress.tick(time0, before)
		p.resident.progress.tick(time0.Add(2*time.Second), before)
		p.resident.progress.tick(time0.Add(time.Hour), before)
		w.observeResidentCareer(e, before, after)
		progress := &p.resident.progress
		if progress.Result != nil || progress.Seconds != 2 || len(progress.RebirthLevels) != 1 {
			t.Errorf("early rebirth should record the level without a final score: %+v", progress)
		}
		before = store.Character{Trans: 6, Level: 139}
		after = store.Character{Trans: 6, Level: 140, Vital: 30, Str: 100, Tgh: 98, Dex: 100, Points: 2}
		w.observeResidentCareer(e, before, after)
		if progress.Result == nil || progress.Result.BasePoints != 328 || progress.Result.Unspent != 2 ||
			progress.Result.RebirthLevels[0] != 80 {
			t.Errorf("sixth rebirth at level cap did not record both costs and ability: %+v", progress.Result)
		}
	})
}

func TestResidentTeamScoringUsesActualContribution(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		ally := &entity{name: "队友", fight: &fight{slot: 1}}
		e := &entity{aiActor: p, fight: &fight{slot: 0}}
		room := &battleRoom{members: []*entity{e, ally}}
		w.observeResidentTeamRound(room, []battle.Event{
			{Actor: 5, Target: 10, Kind: battle.Attack, Damage: 1, Guardian: -1},
			{Actor: 0, Target: 1, Kind: battle.UseItem, Result: battle.MagicHeal, Damage: 8, Guardian: -1},
		})
		got := e.fight.contribution
		if got.hits != 1 || got.support != 1 || got.points(true, true, false) != 5 {
			t.Errorf("weak combatants should be rewarded for their real contribution: %+v", got)
		}
		idle := residentBattleContribution{team: true, rounds: 3}
		if idle.points(true, false, false) != -2 || (residentBattleContribution{team: true, rounds: 3, attempts: 3}).points(true, false, false) != 0 {
			t.Error("idling should cost points while making real attempts and missing should not")
		}
	})
}

func TestResidentAnswersNearbyTrainingCall(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "trainingcaller", fishingElderHouse, 21, 16)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var helper *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.players[id].fs |= fsParty
		helper = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingElderHouse, 20, 16)
	})
	if helper == nil {
		t.Fatal("could not place the resident near the caller")
	}
	w.Chat(id, "near", "求组一起练级", 0, 3)
	w.Do(func() {
		caller := w.players[id]
		if !w.answerResidentTeamCall(helper) || caller.party == nil || helper.party != caller.party {
			t.Error("the public training request should form a native party")
		}
		if helper.aiActor.resident.helpPoints != 0 {
			t.Error("forming a party alone should not earn contribution points")
		}
	})
}
