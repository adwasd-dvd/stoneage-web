package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestResidentPetCaveDefeat(t *testing.T) {
	for _, start := range []petCaveStart{{32010, 54, 31}, {32020, 20, 10}, {32001, 29, 3}} {
		w, _, g := setup(t)
		loadSealLibrary(t, w, true)
		w.Do(func() {
			w.Rules.EncounterRate = 1
			w.rnd = rand.New(rand.NewPCG(2079, 1))
			p := w.aiActors.profiles[aiCompanionProfiles]
			for _, o := range w.aiActors.profiles {
				o.suspended = true
			}
			p.suspended = false
			e := w.placeAIActor(p, start.floor, start.x, start.y)
			e.char.Level, e.char.Points, e.char.Charm = 140, 0, 100
			e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 120, 170, 90, 50
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.inv = &inventory{}
			e.pets = parsePets("")
			pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 140, 10), e.char.ID)
			m := w.petFromEnemy(g.Battle.Enemies[1479])
			pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
			m.Owner, m.Level, m.LimitLevel = e.char.ID, 79, 79
			e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
			w.publishPets(e)
			for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
				e.setEventDone(f)
			}
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			upper := start.floor == 32020
			boss := start.floor != 32001
			id := residentDarkCaveMazeScript.ID
			if upper {
				id = residentDarkCaveUpperScript.ID
			}
			hint := w.petCaveAdvice(e)
			if !strings.Contains(hint, "10 名敌人，最高 120 级") || strings.Contains(hint, "5 名敌人，最高 110 级") == upper {
				t.Error("wrong preparation advice", hint)
			}
			fights := 0
			for i := 0; i < 4000 && e.floor >= 32001 && e.floor <= 32020; i++ {
				if e.fight != nil {
					room := e.fight.room
					fights++
					if (room.npc != nil) != boss {
						t.Error("unexpected encounter", e.floor)
						return
					}
					if boss {
						count, highest := 0, 0
						for slot, f := range e.fight.b.F {
							if slot >= 10 && f != nil && f.Alive() {
								count++
								highest = max(highest, f.Level)
							}
						}
						if upper && (count != 10 || highest != 120) || !upper && (count != 5 || highest != 110) {
							t.Error("formation changed", count, highest)
							return
						}
					}
					for turn := 0; turn < 80 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						if e.fight != nil {
							w.tryResolve(room)
						}
					}
					if e.fight != nil {
						t.Error("battle stalled")
						return
					}
				}
				e.stepTokens = StepBurst
				now = now.Add(aiTickGap)
				w.stepAIActors(now, true, false, false)
			}
			outcome := p.resident.scriptExperience[id]
			if fights == 0 || e.floor != 2006 || outcome.Deaths != 1 || !w.petCaveRetryHeld(e, "dark-cave-entry") || e.eventNow(71) || e.pets.Pets[1] != m || e.pets.Pets[2] != pet || pet.Trans != 0 {
				t.Error("expected retreat with both pets and a hold", start, fights, e.floor, outcome.Deaths, p.goal)
				return
			}
			for range 120 {
				now = now.Add(aiTickGap)
				w.stepAIActors(now, true, false, false)
			}
			if pet.HP != w.petMaxHP(pet) || e.char.HP == 1 || e.eventNow(71) || e.pets.Pets[1] != m || e.pets.Pets[2] != pet || !w.petCaveRetryHeld(e, "dark-cave-entry") {
				t.Error("failed to recover safely", e.floor, e.char.HP, pet.HP, p.goal)
			}
			t.Log(start, fights, e.floor, p.goal)
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}
