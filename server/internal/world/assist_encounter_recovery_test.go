package world

import (
	"bytes"
	"encoding/json"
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
				now := w.now()
				w.now = func() time.Time { return now }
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
						{"let", "@战斗数", "=", "1"},
						{"encounter", "@战斗数"},
					}})
					w.stepResidentScript(e)
					run = profile.resident.script
					policy, state := e.fieldRecoveryPolicy()
					if run == nil || run.recovery == nil || !run.fast || policy != *run.recovery || state != &run.encounterRecovery {
						t.Error("expected the resident script recovery settings to override the default")
						return
					}
					run.patrolFloor, run.patrolPoint = floor, activities.Point{x, y}
				}

				e.inv = &inventory{}
				spirit := fieldAssistTestSpirit(game)
				if spirit == nil {
					t.Error("no legal native healing spirit")
					return
				}
				heal := argNum(" "+game.Battle.Magics[spirit.MagicID].Option, " ", 0)
				e.eqRand, e.char.HP, e.char.MP = 0, -1, 1000
				pet := w.petFromEnemy(game.Battle.Enemies[1481])
				pet.Level, pet.HP = 30, 1
				pet.Vital = heal * 200
				e.pets.Battle, e.pets.Ride = 0, -1
				e.pets.Pets[0] = pet
				goal := (w.petMaxHP(pet)*resume + 99) / 100

				if mode == "human_gem" || mode == "resident_gem" {
					gem := game.Items[20129]
					slot := data.EquipSlots
					e.inv[slot] = w.newItem(gem)
					if resident {
						w.stepResidentScript(e)
					} else {
						w.deathCounter(e, slot, gem)
					}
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
				encounterMode := wildEncounterGem
				if mode == "resident_stationary" {
					encounterMode = wildEncounterStationary
				}
				if resident {
					// Resident scheduling can heal before a wild opportunity. The first
					// partial heal must leave the hold active until the upper goal.
					triggerHP := (w.petMaxHP(pet)*pause + 99) / 100
					pet.HP = triggerHP - 1
					e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
					if !w.prepareAIResident(e) || !hold.paused || pet.HP < triggerHP || pet.HP >= goal {
						t.Errorf("ordinary resident preparation must latch a hold before partially healing, HP=%d state=%+v", pet.HP, hold)
						return
					}
					e.inv[data.EquipSlot(spirit.Type)] = nil
					e.char.MP = 1000
				}
				attempt()
				if e.fight != nil || !hold.paused || hold.reason != "no_recovery" {
					t.Errorf("shortage must keep the selected mode on hold, got %+v", hold)
					return
				}
				if resident {
					status := e.residentEncounterRecoveryStatus()
					if status == nil || status.Source != "script" || status.PauseBelow != pause || status.ResumeAt != resume ||
						!status.Paused || status.Reason != "no_recovery" || status.PausedAtMS != now.UnixMilli() ||
						status.BlockedAttempts != 1 || status.NoRecoveryAttempts != 1 ||
						status.LastBlockedMode != encounterMode || status.FirstBattleAfterResume != nil {
						t.Errorf("resident status should distinguish the script shortage before battle, got %+v", status)
					}
					w.stepResidentScript(e)
					now = now.Add(6 * time.Minute)
					w.stepResidentScript(e)
					if e.aiActor.resident.script != run || run.pc != 3 || run.retries != 0 {
						t.Error("held encounter must retain the script frame and wait instead of timing out")
						return
					}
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
				pet.HP = goal - 2*heal
				e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
				attempt()
				if e.fight != nil || pet.HP <= goal-2*heal || pet.HP >= goal || e.char.MP != 1000-spirit.MagicMP {
					t.Errorf("first heal should leave the original pet below the target without opening battle, HP=%d MP=%d", pet.HP, e.char.MP)
					return
				}
				if !resident {
					if status, ok := find[*proto.AssistEncounterRecovery](client.take()); !ok || !status.Paused || status.Reason != "recovering" {
						t.Error("client did not receive the recovery update")
					}
				}
				for i := 0; pet.HP < goal && i < 5; i++ {
					hp, mp := pet.HP, e.char.MP
					attempt()
					if e.fight != nil || pet.HP <= hp || e.char.MP != mp-spirit.MagicMP {
						t.Errorf("recovery must continue at native cost before opening battle, HP=%d MP=%d", pet.HP, e.char.MP)
						return
					}
				}
				if pet.HP < goal {
					t.Error("native recovery did not reach the target")
					return
				}
				e.inv[data.EquipSlot(spirit.Type)] = nil
				pet.HP = goal
				attempt()
				if e.fight == nil || hold.paused {
					t.Errorf("selected mode did not resume at its recovery goal, HP=%d state=%+v", pet.HP, hold)
				}
				if resident {
					status := e.residentEncounterRecoveryStatus()
					if status == nil || status.Paused || status.Reason != "" || status.ResumedAtMS <= status.PausedAtMS ||
						status.BlockedAttempts < 2 || status.NoRecoveryAttempts < 2 || status.FirstBattleAfterResume == nil ||
						status.FirstBattleAfterResume.Mode != encounterMode ||
						status.FirstBattleAfterResume.AtMS != now.UnixMilli() ||
						e.fight == nil || status.FirstBattleAfterResume.ID != e.fight.room.no {
						t.Errorf("resident status should record the actual first battle after auto-resume, got %+v", status)
						return
					}
					w.stepResidentScript(e)
					if e.aiActor.resident.script != run || !now.Before(run.waitUntil) || !now.Before(run.expires) {
						t.Error("resuming the held encounter must restore the remaining wait")
					}
					now = now.Add(time.Second)
					pet.HP = 1
					w.tickFieldRecovery(e)
					next := e.residentEncounterRecoveryStatus()
					if next == nil || !next.Paused || next.Reason != "busy" || next.FirstBattleAfterResume != nil ||
						next.LastCompleted == nil || next.LastCompleted.FirstBattleAfterResume != status.FirstBattleAfterResume {
						t.Errorf("next hold must preserve the completed cycle between status polls, got %+v", next)
					}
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

func TestResidentEncounterRecoveryStatusOmittedWhenPolicyDisabled(t *testing.T) {
	var actor entity
	status := actor.residentEncounterRecoveryStatus()
	data, err := json.Marshal(ResidentStatus{EncounterRecovery: status})
	if err != nil {
		t.Fatal(err)
	}
	if status != nil || bytes.Contains(data, []byte("EncounterRecovery")) {
		t.Fatalf("disabled field policy should preserve the existing JSON shape: %s", data)
	}

	actor.assist.fieldRecovery.setEncounterThresholds(20, 65)
	if configured := actor.residentEncounterRecoveryStatus(); configured == nil ||
		configured.Source != "assist" || configured.PauseBelow != 20 || configured.ResumeAt != 65 {
		t.Errorf("default actor policy should be reported before the first encounter, got %+v", configured)
	}
}

func TestFieldRecoveryAllowsZeroCostSpiritBelowMPReserve(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingOutskirts)
	char := newChar(t, db, "free field spirit", fishingOutskirts, x, y)
	w.Enter(char, &fakeClient{})
	id := int(char.ID)
	w.ConfigureAssist(id, proto.AssistConfig{HealHP: 80, KeepMP: 60, Spirits: true})
	w.Do(func() {
		e := w.players[id]
		spirit := fieldAssistTestSpirit(game)
		if spirit == nil {
			t.Error("no native healing spell")
			return
		}
		e.char.Vital, e.char.HP, e.char.MP = 20, 1, 0
		item := w.newItem(spirit)
		item.Magic = &[2]int{spirit.MagicID, 0}
		e.inv[data.EquipSlot(spirit.Type)] = item
		if !w.tickAssistRecovery(e) || e.char.HP <= 1 || e.char.MP != 0 {
			t.Errorf("zero-cost equipped spirit should recover with no MP cost, HP=%d MP=%d", e.char.HP, e.char.MP)
		}
	})
}

func TestPlayerTrainingAutomaticallyContinuesAfterEncounterRecoveryHold(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	char := newChar(t, db, "training recovery", 100, 459, 490)
	char.Hometown, char.Elder, char.Level, char.Vital = 1, -1, 8, 20
	client := &fakeClient{}
	w.Enter(char, client)
	id := int(char.ID)
	w.ConfigureAssist(id, proto.AssistConfig{PauseEncounterHP: 10, ResumeEncounterHP: 25})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		e.char.HP = 1
		w.tickPlayerAssistTasks()
		if task := e.assistTask; task == nil || task.state != "running" || e.floor != 100 ||
			e.assist.encounterRecovery.reason != "no_recovery" {
			t.Error("training must retain its active mode while recovery is unavailable")
			return
		}
		full, _ := w.maxHPMP(e)
		e.char.HP = (full*25 + 99) / 100
		w.tickPlayerAssistTasks()
		if task := e.assistTask; task == nil || task.state != "running" ||
			e.floor != fishingElderHouse || e.assist.encounterRecovery.paused {
			t.Error("training did not automatically continue through the record point at the configured target")
		}
	})
}
