package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestWildEncounterRecoveryUsesEachActorsPolicy(t *testing.T) {
	for _, mode := range []string{"human_gem", "human_walk", "resident_gem", "resident_stationary"} {
		t.Run(mode, func(t *testing.T) {
			w, db, game := setup(t)
			const floor, x, y = 10006, 25, 50
			const pause, resume = 40, 80
			resident := mode == "resident_gem" || mode == "resident_stationary"
			client := &fakeClient{}
			var id int
			if !resident {
				char := newChar(t, db, "field recovery", floor, x, y)
				w.Enter(char, client)
				id = int(char.ID)
				w.ConfigureAssist(id, proto.AssistConfig{
					RegularEncounters: true, Spirits: true, PauseEncounterHP: pause, ResumeEncounterHP: resume,
				})
			}
			w.Do(func() {
				e := w.players[id]
				var run *residentScriptRun
				if resident {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					profile := w.aiActors.profiles[aiCompanionProfiles]
					e = w.placeAIActor(profile, floor, x, y)
					if e == nil {
						t.Error("could not place resident")
						return
					}
					encounter := "快速遇敌"
					if mode == "resident_stationary" {
						encounter = "原地遇敌"
					}
					w.startResidentScript(e, &activities.Script{ID: "assist-recovery", Code: [][]string{
						{"set", "自动恢复", "1", "0", "0", "0", "0", "1", "40", "80"},
						{"set", encounter, "1"},
						{"delay", "60000"},
					}})
					w.stepResidentScript(e)
					run = profile.resident.script
					if run == nil || run.recovery == nil || !run.fast || e.assist.fieldRecovery != (fieldRecovery{}) {
						t.Error("expected only the resident script to provide recovery settings")
						return
					}
					run.patrolFloor, run.patrolPoint = floor, activities.Point{x, y}
				}

				e.inv = &inventory{}
				e.eqRand, e.char.HP, e.char.MP = 0, -1, 100
				pet := w.petFromEnemy(game.Battle.Enemies[1481])
				pet.Level, pet.HP = 30, 1
				e.pets.Battle, e.pets.Ride = 0, -1
				e.pets.Pets[0] = pet
				goal := (w.petMaxHP(pet)*resume + 99) / 100

				if mode == "human_gem" || mode == "resident_gem" {
					gem := game.Items[20129]
					slot := data.EquipSlots
					e.inv[slot] = w.newItem(gem)
					w.deathCounter(e, slot, gem)
					if !e.stay {
						t.Error("native gem did not start")
						return
					}
				}
				w.Rules.EncounterRate = 1000 // Guarantee a walking roll on this native encounter tile.
				attempt := func() {
					switch mode {
					case "human_gem":
						e.stayAt = w.now()
						w.tickHumanStayEncounters()
					case "human_walk":
						w.rollEncounter(e)
					case "resident_gem":
						w.tickPlayers()
					case "resident_stationary":
						run.assistNext = w.now().Add(-time.Second)
						w.residentScriptPatrol(e, run)
					}
				}
				_, hold := e.fieldRecoveryPolicy()
				attempt()
				if e.fight != nil || !hold.paused || hold.reason != "no_recovery" {
					t.Errorf("shortage must keep the selected mode on hold, got %+v", hold)
					return
				}
				if !resident {
					if status, ok := find[*proto.AssistEncounterRecovery](client.take()); !ok || !status.Paused || status.Reason != "no_recovery" {
						t.Error("client did not receive the shortage reason")
					}
				}
				pet.HP = goal - 1
				attempt()
				if e.fight != nil || !hold.paused {
					t.Error("encounter resumed before the recovery goal")
					return
				}
				spirit := fieldAssistTestSpirit(game)
				if spirit == nil {
					t.Error("no legal native healing spirit")
					return
				}
				e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
				attempt()
				if e.fight != nil || pet.HP < goal || e.char.MP != 100-spirit.MagicMP {
					t.Errorf("expected healing of the original pet at native cost before battle, HP=%d MP=%d", pet.HP, e.char.MP)
					return
				}
				if !resident {
					if status, ok := find[*proto.AssistEncounterRecovery](client.take()); !ok || !status.Paused || status.Reason != "recovering" {
						t.Error("client did not receive the recovery update")
					}
				}
				e.inv[data.EquipSlot(spirit.Type)] = nil
				pet.HP = goal
				attempt()
				if e.fight == nil || hold.paused {
					t.Errorf("selected mode did not resume at its recovery goal, HP=%d state=%+v", pet.HP, hold)
				}
				if !resident {
					if status, ok := find[*proto.AssistEncounterRecovery](client.take()); !ok || status.Paused || status.Reason != "" {
						t.Error("client did not receive the cleared hold")
					}
				}
			})
		})
	}
}
