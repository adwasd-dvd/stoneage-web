package world

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestResidentScriptSTWOptions(t *testing.T) {
	for _, args := range [][]string{
		{"1"}, {"1", "65", "70", "25", "1", "1"},
		{"1", "65", "70", "25", "1", "1", "40", "80"},
		{"1", "65", "70", "25", "1", "1", "40", "80", "0"},
	} {
		base, ok := residentScriptRecovery(args)
		if !ok || base.stwField || base.stwMP != 0 {
			t.Fatalf("legacy arguments changed: %v", args)
		}
		withSTW, ok := residentScriptRecovery(append(slices.Clone(args), "stwField=1", "stwMP=100"))
		base.stwField, base.stwMP = true, 100
		if !ok || withSTW != base {
			t.Fatalf("STW options reinterpreted the positional values: %v", args)
		}
	}
	for _, args := range [][]string{
		{"0", "stwField=1", "stwMP=30"},
		{"1", "stwField=1"}, {"1", "stwMP=30"},
		{"1", "stwMP=30", "stwField=1"}, {"1", "stwField=2", "stwMP=30"},
		{"1", "stwField=1", "stwMP=-1"}, {"1", "stwField=1", "stwMP=101"},
		{"1", "stwField=1", "stwMP=1.5"}, {"1", "stwField=1", "stwMP=+1"},
		{"1", "stwField=1", "stwMP=30%"}, {"1", "stwField=1", "stwMP=30", "stwMP=10"},
		{"1", "96", "70", "25", "1", "1", "stwField=1", "stwMP=0"},
		{"1", "65", "70", "25", "1", "1", "45", "45", "stwField=1", "stwMP=0"},
	} {
		if _, ok := residentScriptRecovery(args); ok {
			t.Errorf("accepted invalid setting %v", args)
		}
	}
	if r, ok := residentScriptRecovery([]string{"1", "stwField=0", "stwMP=0"}); !ok || r != basicResidentFieldRecovery() {
		t.Error("explicit opt-out did not restore the legacy defaults")
	}
}

func TestResidentScriptSTWRecovery(t *testing.T) {
	for _, end := range []string{"finish", "manual_pause", "suspend"} {
		t.Run(end, func(t *testing.T) {
			w, db, game := setup(t)
			path := filepath.Join(t.TempDir(), "stw.json")
			body := `{"version":2,"programs":[{"id":"stw-test","steps":[
				["policy.set","自动恢复","1","65","70","25","1","1","40","80","60","*","*","*","stwField=1","stwMP=50"],
				["flow.wait_time","1000"]`
			if end == "manual_pause" {
				body += `,["pet.select","0","战宠"],["flow.pause"]`
			}
			if err := os.WriteFile(path, []byte(body+`]}]}`), 0600); err != nil {
				t.Fatal(err)
			}
			programs, err := activities.LoadScripts(path)
			if err != nil || len(programs) != 1 {
				t.Fatal("cannot load test script", err)
			}
			program := programs[0]
			first := slices.Clone(program.Code[0])
			c, _ := petOwner(t, w, db, "stw-player", 30, 100)
			w.ConfigureAssist(int(c.ID), proto.AssistConfig{
				HealHP: 65, PetHP: 70, KeepMP: 25, Medicine: true, Spirits: true,
				PauseEncounterHP: 40, ResumeEncounterHP: 80, SeparateRideHP: true, RideHP: 60,
				StwField: true, StwMP: 50,
			})
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				player := w.players[int(c.ID)]
				r := e.aiActor.resident
				if w.aiActors.scripts == nil {
					w.aiActors.scripts = make(map[string]*activities.Script)
				}
				w.aiActors.scripts[program.ID] = program
				e.assist.fieldRecovery = fieldRecovery{healHP: 30, pauseBelow: 20, resumeAt: 40}
				e.assist.encounterRecovery = encounterRecoveryState{paused: true, reason: "busy"}
				w.startResidentScript(e, program)
				run := r.script
				w.stepResidentScript(e)
				if r.script != run || run.pc != 1 || run.recovery == nil || *run.recovery != player.assist.fieldRecovery ||
					!slices.Equal(first, program.Code[0]) {
					t.Error("script did not bind the same policy as the player without editing the program")
					return
				}
				for _, actor := range []*entity{player, e} {
					actor.inv = &inventory{}
					actor.inv[9], actor.inv[10] = w.newItem(game.Items[1234]), w.newItem(game.Items[1510])
					actor.char.HP, actor.char.MP, actor.char.ProfessionBaseMP = 1, 49, 150
				}
				w.tickConfiguredFieldRecovery()
				for _, actor := range []*entity{player, e} {
					if actor.char.HP != 1 || actor.char.MP <= 49 || actor.inv[9] == nil || actor.inv[10] != nil {
						t.Error("expected one MP item before any HP recovery")
						return
					}
					actor.char.MP = 50
				}
				w.tickConfiguredFieldRecovery()
				if e.char.HP <= 1 || player.char.HP <= 1 || e.inv[9] != nil || player.inv[9] != nil ||
					!run.encounterRecovery.paused || !e.assist.encounterRecovery.paused || e.assist.encounterRecovery.reason != "busy" {
					t.Error("HP recovery or separation of the two pause states failed")
					return
				}
				saved := run.recovery
				bad := slices.Clone(first[1:])
				bad[10] = "missing-choice"
				if !w.residentScriptSetting(e, run, bad) || run.recovery != saved || !run.encounterRecovery.paused {
					t.Error("invalid supply selector partially replaced an active policy")
					return
				}
				// A later preference change must survive the release of the overlay.
				e.assist.healHP = 35
				*now = now.Add(2 * time.Second)
				switch end {
				case "finish":
					w.stepResidentScript(e)
					if r.script != nil || run.recovery != nil {
						t.Error("completed script retained temporary settings")
					}
				case "manual_pause":
					w.stepResidentScript(e) // native pet selection
					w.stepResidentScript(e) // hold on flow.pause
					if r.script != run || run.retries == 0 || run.recovery != nil || run.encounterRecovery.paused {
						t.Error("manual handoff retained temporary settings")
					}
				case "suspend":
					if !w.suspendResidentScript(e, "测试暂停") || !w.resumeResidentScript(e) ||
						r.script == nil || r.script.pc != 1 || r.script.recovery != nil {
						t.Error("checkpoint replayed an earlier policy.set")
					}
				}
				policy, state := e.fieldRecoveryPolicy()
				if policy != e.assist.fieldRecovery || policy.healHP != 35 || policy.stwField ||
					state != &e.assist.encounterRecovery || !state.paused || state.reason != "busy" {
					t.Error("failed to return to the latest role settings and original pause")
				}
			})
		})
	}
}
