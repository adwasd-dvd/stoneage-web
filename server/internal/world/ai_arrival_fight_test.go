package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"testing"
)

func TestResidentArrivalCombat(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level, profile.char.Charm, profile.char.Dex = 100, 100, 100
		e := w.placeAIActor(profile, 300, 511, 93)
		e.char.HP = -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Dex, pet.VariableAI = 80, 18000, 26000, 20000, 10000
		pet.HP = w.petMaxHP(pet)
		w.startResidentScript(e, &activities.Script{ID: "arrival", Code: [][]string{{"delay", "10000"}}})
		run := profile.resident.script
		run.arrival = &arrivalJob{}
		baby := enemyFighter(w, game.Battle.Enemies[983], 1, battle.EnemySlot(0))
		baby.HP = 1
		run.arrival.pet = baby.Name
		other := enemyFighter(w, game.Battle.Enemies[983], 2, battle.EnemySlot(1))
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing wild area")
			return
		}
		run.patrolEncounter, run.catch = area, true
		w.startBattleEncounter(e, []*battle.Fighter{baby, other}, nil, nil, area)
		ft := e.fight
		if run.huntBattles != 1 || run.huntSightings != 1 {
			t.Errorf("battle/sighting %d/%d", run.huntBattles, run.huntSightings)
		}
		check := func(want battle.Kind) {
			ft.cmd, ft.petCmd = nil, nil
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != want {
				t.Errorf("expected %v got %+v", want, ft.cmd)
			}
			if run.arrival.pet != "" && (ft.petCmd == nil || ft.petCmd.Kind != battle.Guard) {
				t.Errorf("pet did not guard: %+v", ft.petCmd)
			}
		}
		check(battle.Attack)
		if ft.cmd.Target != other.Slot {
			t.Error("attacked the baby")
		}
		baby.Escaped = true
		check(battle.Escape)
		baby.Escaped, other.Escaped = false, true
		run.arrival.pet = "different"
		check(battle.Escape)
		run.arrival.pet, run.arrival.item, run.escapeEncounters = "", 42, true
		check(battle.Attack)
		run.arrival.pet, run.arrival.item = baby.Name, 0
		ft.babyCaptureAttempts = 4
		check(battle.Escape)
		ft.babyCaptureAttempts = 0
		run.patrolEncounter = nil
		check(battle.Escape)
		run.patrolEncounter = area
		before := e.pets.freeCount()
		check(battle.Capture)
		for i := 0; i < 4 && e.fight != nil; i++ {
			w.tryResolve(ft.room)
			if e.fight != nil {
				w.aiBattleCommands(e)
			}
		}
		if !run.huntCaught || run.huntAttempts == 0 || e.pets.freeCount() != before-1 {
			t.Errorf("capture result %+v attempts %d, pet slots %d", run.huntCaught, run.huntAttempts, e.pets.freeCount())
		}
	})
}
