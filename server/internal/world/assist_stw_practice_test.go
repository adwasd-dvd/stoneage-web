package world

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentScriptSTWPractice(t *testing.T) {
	game := *testWorldGame(t)
	game.Items = maps.Clone(game.Items)
	potion := *game.Items[1234]
	potion.Argument = "体100000"
	game.Items[potion.ID] = &potion
	w, _, _ := setupWithGame(t, &game)
	path := filepath.Join(t.TempDir(), "practice.json")
	program := `{"version":2,"programs":[{"id":"stw-practice","steps":[
 ["policy.set","自动恢复","1","65","70","25","1","1","40","80","60","*","*","*","stwField=1","stwMP=30","stwTune=1"],
 ["flow.wait_time","1000"]]}]}`
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	programs, err := activities.LoadScripts(path)
	if err != nil || len(programs) != 1 {
		t.Fatal("load", err)
	}
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		p := programs[0]
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
		e.pets.Battle, e.pets.Ride = -1, -1
		e.char.ProfessionBaseMP = 150
		e.assist.healHP = 43
		r := e.aiActor.resident
		original := e.aiActor.key
		defer func() { e.aiActor.key = original }()
		start := func(author, mode string, want int) *residentScriptRun {
			*now = now.Add(4 * time.Second)
			// Distinct synthetic resident keys with identical stats and supplies.
			e.aiActor.key = author
			e.inv = &inventory{}
			e.inv[9] = w.newItem(game.Items[1234])
			e.inv[9].Pile = 2
			e.inv[0] = w.newItem(game.Items[2997])
			e.inv[0].Magic = &[2]int{10, 8}
			e.char.HP = -1
			if want > 65 {
				e.char.HP, _ = w.maxHPMP(e)
			}
			e.char.MP = 100
			w.startResidentScript(e, p)
			run := r.script
			w.stepResidentScript(e)
			if r.script != run || run.stwTrial == nil || run.recovery == nil || run.recovery.healHP != want || run.stwTrial.mode != mode ||
				run.recovery.stwMP != 30 || run.recovery.petHP != 70 || run.recovery.rideHP != 60 || run.recovery.pauseBelow != 40 || e.assist.healHP != 43 {
				t.Errorf("unexpected overlay for %s (%s): %+v", author, mode, run.recovery)
				return nil
			}
			return run
		}
		complete := func(author, mode string, line, xp int) bool {
			run := start(author, mode, line)
			if run == nil {
				return false
			}
			hp, _ := w.maxHPMP(e)
			e.char.HP = hp * 68 / 100
			if line == 65 {
				if w.tickFieldRecovery(e) {
					t.Error("baseline healed above threshold")
				}
				e.char.HP = 1
			}
			if !w.tickFieldRecovery(e) || run.stwTrial.result.items != 1 || e.inv[9].Pile != 1 || run.stwTrial.earlyHeal != (line > 65) {
				t.Errorf("expected one native debit and accurate early recovery for %s", mode)
				return false
			}
			if e.char.HP != -1 {
				t.Error("native recovery did not store full HP")
				return false
			}
			w.tickFieldRecovery(e)
			if run.stwTrial == nil || run.encounterRecovery.paused {
				t.Error("full HP cancelled comparison or kept pause")
				return false
			}
			// Synthetic battle outcome counters. Recovery itself runs natively.
			run.battlesCompleted, run.earnedXP = 2, xp
			*now = now.Add(2 * time.Second)
			w.stepResidentScript(e)
			if r.script != nil || run.stwTrial != nil || run.recovery != nil || e.assist.healHP != 43 {
				t.Error("temporary policy retained")
				return false
			}
			return true
		}
		if !complete("one", "基线", 65, 20) || !complete("one", "本人试调", 70, 20) || !complete("one", "本人复用", 70, 22) ||
			!complete("bad", "基线", 65, 20) || !complete("bad", "本人试调", 70, 19) || !complete("bad", "冷却", 65, 21) ||
			!complete("two", "基线", 65, 20) || !complete("two", "本人试调", 70, 20) || !complete("three", "同伴复验", 70, 20) {
			return
		}
		if len(w.aiActors.stwReports) != 4 || w.aiActors.stwReports[3].verified || w.aiActors.stwReports[1].verified {
			t.Error("borrower, regression or repeat counted as another vote")
		}
		if !complete("three", "冷却", 65, 20) {
			return
		}
		// Replacing the loaded program under the same ID cannot reuse votes.
		originalProgram := p
		revised := *p
		p = &revised
		w.aiActors.scripts[p.ID] = p
		if start("revision", "基线", 65) == nil {
			return
		}
		w.finishResidentScript(e, "版本变化", false)
		p = originalProgram
		w.aiActors.scripts[p.ID] = p
		// The trial must revert before recovery selects a replacement's action.
		run := start("four", "同伴复验", 70)
		if run == nil {
			return
		}
		e.pets.Pets[0] = w.petFromEnemy(game.Battle.Enemies[1481])
		e.pets.Battle = 0
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp * 68 / 100
		w.tickFieldRecovery(e)
		if run.stwTrial != nil || run.recovery.healHP != 65 || e.char.HP != hp*68/100 {
			t.Error("pet change retained adapted HP")
		}
		w.finishResidentScript(e, "测试换宠", false)
		e.pets.Battle = -1
		*now = now.Add(31 * time.Minute)
		run = start("five", "基线", 65)
		if run == nil {
			return
		}
		e.char.HP = 1
		e.toxicated = true
		w.tickFieldRecovery(e)
		if run.stwTrial.result.items != 0 {
			t.Error("rejected medicine charged")
		}
		*now = now.Add(3 * time.Second)
		e.inv[9] = nil
		e.toxicated = false
		w.tickFieldRecovery(e)
		if run.stwTrial.result.mp != 8 || e.char.MP != 92 {
			t.Error("spirit MP not debited correctly")
		}
		run.battlesCompleted, run.earnedXP = 2, 20
		w.finishResidentScript(e, "测试暂停", false)
		if len(w.aiActors.stwReports) != 5 {
			t.Error("paused sample recorded")
		}
		if p.Code[0][3] != "65" {
			t.Error("shared instruction edited")
		}
	})
}

func TestResidentScriptSTWComparison(t *testing.T) {
	base := stwResult{battles: 2, xp: 50, pauses: 1, items: 1, mp: 8, elapsed: time.Minute}
	better := base
	better.pauses = 0
	if !better.improves(base) {
		t.Error("strict improvement rejected")
	}
	for i := range 6 {
		s := better
		switch i {
		case 0:
			s.battles++
		case 1:
			s.xp--
		case 2:
			s.pauses++
		case 3:
			s.items++
		case 4:
			s.mp++
		case 5:
			s.elapsed++
		}
		if s.improves(base) {
			t.Errorf("regression %d promoted", i)
		}
	}
	for _, args := range [][]string{
		{"自动恢复", "1", "stwField=1", "stwMP=30", "stwTune=1"},
		{"自动恢复", "1", "65", "70", "25", "1", "1", "40", "80", "stwField=0", "stwMP=30", "stwTune=1"},
		{"自动恢复", "1", "91", "70", "25", "1", "1", "40", "80", "stwField=1", "stwMP=30", "stwTune=1"},
		{"自动恢复", "1", "0", "70", "25", "1", "1", "40", "80", "stwField=1", "stwMP=30", "stwTune=1"},
		{"自动恢复", "1", "65", "70", "25", "1", "1", "40", "80", "stwField=1", "stwMP=30", "stwTune=2"},
	} {
		before := &fieldRecovery{healHP: 53}
		run := &residentScriptRun{recovery: before}
		if !new(World).residentScriptSetting(&entity{}, run, args) || run.recovery != before {
			t.Errorf("invalid opt-in changed recovery: %v", args)
		}
	}
}

func TestResidentScriptSTWPetPractice(t *testing.T) {
	for _, tt := range []struct {
		tag  string
		role stwRole
	}{
		{"stwTune=pet", stwBattlePet}, {"stwTune=ride", stwRidePet},
	} {
		t.Run(tt.tag, func(t *testing.T) {
			game := *testWorldGame(t)
			game.Items = maps.Clone(game.Items)
			potion := *game.Items[1234]
			potion.Argument = "体100000"
			game.Items[1234] = &potion
			w, _, _ := setupWithGame(t, &game)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				program := &activities.Script{ID: "stw-role"}
				e.pets.Battle, e.pets.Ride = 1, 0
				for i := range 2 {
					e.pets.Pets[i] = w.petFromEnemy(game.Battle.Enemies[1481])
				}
				start := func() *residentScriptRun {
					*now = now.Add(4 * time.Second)
					for i := range 2 {
						setPetHP(w, e.pets.Pets[i], 100)
					}
					e.char.HP, e.char.MP = -1, 0
					e.inv = &inventory{}
					e.inv[9] = w.newItem(game.Items[1234])
					run := &residentScriptRun{script: program, entryID: program.ID}
					e.aiActor.resident.script = run
					args := []string{"自动恢复", "1", "60", "70", "25", "1", "0", "40", "80", "70", "stwField=1", "stwMP=0", tt.tag}
					if w.residentScriptSetting(e, run, args) || run.stwTrial == nil {
						t.Error("missing role trial")
						return nil
					}
					return run
				}
				first := start()
				if first == nil {
					return
				}
				low := first.stwTrial.subject()
				setPetHP(w, low, 20)
				if !w.tickFieldRecovery(e) || first.stwTrial.result.pauses != 1 || first.stwTrial.result.items != 1 {
					t.Error("missing baseline recovery")
					return
				}
				w.tickFieldRecovery(e)
				first.battlesCompleted, first.earnedXP = 1, 20
				*now = now.Add(time.Second)
				w.finishSTWTrial(e, first, true)
				second := start()
				if second == nil {
					return
				}
				tuned := second.recovery
				if *tt.role.threshold(tuned) != 75 || tuned.petHP+tuned.rideHP != 145 || tuned.healHP != 60 || second.stwTrial.subject() != low {
					t.Error("wrong slider or trial subject")
					return
				}
				setPetHP(w, low, 74)
				if !w.tickFieldRecovery(e) || !second.stwTrial.earlyHeal || second.stwTrial.result.pauses != 0 {
					t.Error("real early heal not observed")
				}
				e.pets.Pets[0] = w.petFromEnemy(game.Battle.Enemies[1481])
				w.checkSTWTrial(e)
				if second.stwTrial != nil || tuned.petHP != 70 || tuned.rideHP != 70 {
					t.Error("replacement kept the trial")
				}
			})
		})
	}
}
