package world

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Use the loaded label table and compiled route from the same library. Start
// at the equipment check so unrelated village travel is not part of the test.
func TestScriptBridgeLibraryBranches(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, _, id, _, now := gapPlayer(t, "bridge-batch")
	guard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
	completed := false
	pending := libraryBridgeBranches()
	var wish, kinzo int
	w.Do(func() {
		resident := arrivalHunter(t, w, arrivalTarget{floor: 200, x: 479, y: 506})
		if resident == nil {
			t.Error("resident missing")
			return
		}
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.adaptiveTraining = true
		w.EnableResidentLedgerModel()
		resident.noenemy = 1 << 30
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		if guard.floor != 200 || guard.x != 479 || guard.y != 507 || guard.hidden() {
			t.Error("missing Kinzo at crossing")
			return
		}
		player := w.players[id]
		player.char.Level = 100
		for _, p := range w.assistPrograms {
			want, known := pending[p.ID]
			if !known {
				continue
			}
			for pc, line := range p.Code {
				if len(line) != 5 || line[0] != "ifitem" || line[1] != "104-105" || line[3] != "*太阳神*" {
					continue
				}
				d := w.importedAssistRoutes[p.ID]
				if d.script == nil || d.program != p {
					t.Errorf("not imported %s", p.ID)
					continue
				}
				for index, step := range d.script.Steps {
					if step.SkipPauseIfEquipped == nil || step.SkipPauseIfEquipped.Name != "*太阳神*" {
						continue
					}
					if pc != want[0] || pending[p.ID] != want || index == 0 || index+1 >= len(d.script.Steps) {
						t.Errorf("%s unexpected branch", p.ID)
						continue
					}
					delete(pending, p.ID)
					switch step.Floor {
					case 100:
						wish++
					case 200:
						kinzo++
					default:
						t.Errorf("%s unknown bridge floor %d", p.ID, step.Floor)
						continue
					}
					checkLibraryBridge(t, w, player, resident, now, d, pc, index, want)
				}
			}
		}
		if guard.hidden() {
			t.Error("guard unexpectedly removed")
		}
		completed = true
	})
	if len(pending) != 0 {
		t.Errorf("missing branches %v", pending)
	}
	if !completed || wish != 15 || kinzo != 19 {
		t.Errorf("checked %d and %d branches", wish, kinzo)
	}
}

func checkLibraryBridge(t *testing.T, w *World, player, resident *entity, now *time.Time, d residentTrainingDestination, pc, index int, want [5]int) {
	p := d.program
	line := p.Code[pc]
	step := d.script.Steps[index]
	at := d.script.Steps[index-1].At
	to := d.script.Steps[index+1].At
	// One material route repeats its current position before crossing.
	if to == at && index+2 < len(d.script.Steps) {
		to = d.script.Steps[index+2].At
	}
	if at != (activities.Point{want[1], want[2]}) || to != (activities.Point{want[3], want[4]}) {
		t.Errorf("%s unexpected crossing %v to %v", p.ID, at, to)
		return
	}
	guardAtBridge := func() *entity {
		if step.Floor == 200 {
			return kinzoBattle.guard(w, player, kinzoBattle.point)
		}
		return w.blockingBridgeGuard(100, 472, 297)
	}
	prompt := bridgePrompt
	if step.Floor == 200 {
		prompt = kinzoBridgePrompt
	}
	w.placeOnFloor(player, step.Floor, at[0], at[1], 0)
	guard := guardAtBridge()
	if guard == nil {
		t.Errorf("%s missing bridge guard", p.ID)
		return
	}
	sprite := guard.sprite
	defer func() { guard.sprite = sprite }()
	for _, slot := range []int{data.EquipSlots, data.SlotDeco1, data.SlotDeco2} {
		guard.sprite = sprite
		w.placeOnFloor(player, step.Floor, at[0], at[1], 0)
		w.placeOnFloor(resident, step.Floor, at[0], at[1], 0)
		for _, e := range []*entity{player, resident} {
			e.inv = &inventory{}
			e.inv[slot] = w.newItem(w.game.Items[18546])
		}
		matches, target, ok := w.residentScriptCondition(resident, &residentScriptRun{script: p, pc: pc}, line[0], line[1:])
		if !ok || matches != (slot != data.EquipSlots) || target != line[4] {
			t.Errorf("%s resident interpreter slot %d", p.ID, slot)
		}
		playerItem := player.inv[slot]
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{strictOrder: true, destination: d, step: index}}
		player.assistTask = task
		w.stepPlayerAssistTraining(player, task)
		if task.state != "paused" || task.reason != assistReasonUser || task.resume.auto() || task.training.step != index || player.fight != nil || player.inv[slot] != playerItem || player.window != nil || player.floor != step.Floor || (activities.Point{player.x, player.y}) != at {
			t.Errorf("%s slot %d expected manual pause at %d, got %s at %d", p.ID, slot, index, task.state, task.training.step)
		}
		player.assistTask = nil
		if task.detail != prompt || guard.sprite != sprite || guardAtBridge() != guard {
			t.Errorf("%s slot %d lost closed guard or prompt: %q", p.ID, slot, task.detail)
		}
		if step.Floor == 200 && len(w.aiResidentPath(resident, aiWaypoint{x: to[0], y: to[1]})) != 0 {
			t.Errorf("%s slot %d resident found a bypass around Kinzo", p.ID, slot)
		}
		// Model a bridge already open after another party's victory.
		// Keep the closed-bridge check above separate from item gating.
		guard.sprite = timeManHidden
		task = &playerAssistTask{state: "running", training: &playerAssistTraining{strictOrder: true, destination: d, step: index}}
		player.assistTask = task
		w.stepPlayerAssistTraining(player, task)
		if slot == data.EquipSlots {
			if task.state != "paused" || task.reason != assistReasonUser || task.resume.auto() || task.training.step != index+1 || player.fight != nil || player.window != nil || player.floor != step.Floor || player.inv[slot] != playerItem || (activities.Point{player.x, player.y}) != at {
				t.Errorf("%s unequipped player did not stop at equipment gate", p.ID)
			}
			player.assistTask = nil
			w.placeOnFloor(player, fishingVillage, 91, 90, 0)
			for _, equip := range []bool{false, true} {
				w.placeOnFloor(resident, step.Floor, at[0], at[1], 0)
				checkBridgePause(t, w, resident, now, d, pc, index, equip, to)
			}
			continue
		}
		if task.state != "running" || task.training.step != index+1 || player.inv[slot] != playerItem || player.fight != nil || player.window != nil {
			t.Errorf("%s slot %d equipped player failed to bypass pause", p.ID, slot)
		}
		// Neither bridge has a legal bypass around the occupied guard.
		for _, e := range []*entity{player, resident} {
			item := e.inv[slot]
			if e == resident {
				// Vacate the destination before testing a separate run.
				w.placeOnFloor(player, fishingVillage, 91, 90, 0)
				w.startResidentScript(e, p)
				e.aiActor.resident.script.pc = pc
				// The approach walk already happened. Falling through to pause
				// must fail rather than silently skipping the manual handoff.
				e.aiActor.resident.script.acted = true
			}
			for tick := range 40 {
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				if e == player {
					if task.state != "running" {
						break
					}
					w.stepPlayerAssistTraining(e, task)
				} else {
					if e.aiActor.resident.script == nil {
						break
					}
					w.stepResidentScript(e)
					if run := e.aiActor.resident.script; tick == 0 && (run == nil || run.pc <= pc+1 || run.retries != 0 || run.retry.After(*now)) {
						t.Errorf("%s slot %d equipped resident failed to bypass pause", p.ID, slot)
					}
				}
				if (activities.Point{e.x, e.y}) == to || e.fight != nil || e.window != nil {
					break
				}
			}
			if e.floor != step.Floor || (activities.Point{e.x, e.y}) != to || e.fight != nil || e.window != nil || e.inv[slot] != item {
				t.Errorf("%s slot %d resident=%t at (%d,%d), want %v", p.ID, slot, e == resident, e.x, e.y, to)
			}
			if e == player {
				e.assistTask = nil
			} else if e.aiActor.resident.script != nil {
				w.finishResidentScript(e, "test end", false)
			}
		}
	}
}

// A changed loadout can satisfy the original condition during the wait.
func checkBridgePause(t *testing.T, w *World, resident *entity, now *time.Time, d residentTrainingDestination, pc, index int, equip bool, to activities.Point) {
	p, step, at := d.program, d.script.Steps[index], d.script.Steps[index-1].At
	r := resident.aiActor.resident
	r.workLedger = &residentWorkLedger{Life: resident.char.ID}
	slot := data.EquipSlots
	item := resident.inv[slot]
	before := w.aiActors.scriptHelp

	w.startResidentScript(resident, p)
	run := resident.aiActor.resident.script
	run.pc, run.acted = pc, true
	// Check both edges of each wait before the fifth failure reaches the help check.
	stillPaused := func(attempt int, deadline time.Time) bool {
		return resident.aiActor.resident.script == run && run.pc == pc+1 &&
			run.retryReason == "脚本要求在中途暂停并等待额外准备" &&
			run.retries == attempt && run.retry.Equal(deadline) &&
			resident.fight == nil && resident.window == nil && resident.floor == step.Floor &&
			resident.inv[slot] == item && (activities.Point{resident.x, resident.y}) == at
	}
	for attempt := 1; attempt <= 4; attempt++ {
		deadline := now.Add(time.Duration(attempt) * time.Second)
		w.stepResidentScript(resident)
		if !stillPaused(attempt, deadline) {
			t.Errorf("%s expected pause %d at pc %d until %v, got pc=%d retry=%d until=%v reason=%q", p.ID, attempt, pc+1, deadline, run.pc, run.retries, run.retry, run.retryReason)
			return
		}
		*now = deadline.Add(-time.Nanosecond)
		if attempt == 4 && equip {
			// Simulate a loadout change after ifitem has already fallen through.
			slot = data.SlotDeco1
			resident.inv[data.EquipSlots], resident.inv[slot] = nil, item
		}
		w.stepResidentScript(resident)
		if !stillPaused(attempt, deadline) {
			t.Errorf("%s pause %d changed before deadline: pc=%d retry=%d", p.ID, attempt, run.pc, run.retries)
			return
		}
		*now = deadline
	}
	w.stepResidentScript(resident)
	if equip {
		for range 40 {
			if r.script != run || resident.fight != nil || resident.window != nil || (activities.Point{resident.x, resident.y}) == to {
				break
			}
			*now = now.Add(time.Second)
			resident.stepTokens = StepBurst
			w.stepResidentScript(resident)
		}
		after := w.aiActors.scriptHelp
		if r.script != run || resident.floor != step.Floor || (activities.Point{resident.x, resident.y}) != to || resident.inv[slot] != item || resident.fight != nil || resident.window != nil || after.Routing.InterpreterChecks != before.Routing.InterpreterChecks || after.Resident.Requested != before.Resident.Requested {
			t.Errorf("%s late equipment: pc=%d at (%d,%d), want %v", p.ID, run.pc, resident.x, resident.y, to)
		}
		if r.script != nil {
			w.finishResidentScript(resident, "test end", false)
		}
		return
	}
	after := w.aiActors.scriptHelp
	if r.script != nil || run.retries != 5 || run.pc != pc+1 || run.help != nil || resident.inv[slot] != item ||
		after.Routing.InterpreterRetries != before.Routing.InterpreterRetries+4 ||
		after.Routing.InterpreterChecks != before.Routing.InterpreterChecks+1 ||
		after.Skips.Unsupported != before.Skips.Unsupported+1 ||
		after.Resident.Requested != before.Resident.Requested {
		t.Errorf("%s late equip=%t: expected terminal pause without request, active=%t pc=%d retries=%d checks=%d unsupported=%d requested=%d", p.ID, equip, r.script != nil, run.pc, run.retries, after.Routing.InterpreterChecks-before.Routing.InterpreterChecks, after.Skips.Unsupported-before.Skips.Unsupported, after.Resident.Requested-before.Resident.Requested)
	}
}

// A late item must not bypass a guard, an unconditional prompt, or jump to
// a second definition of the label beyond another operation.
func TestScriptBridgeLateEquip(t *testing.T) {
	for _, mode := range []string{"guard", "direct-pause", "duplicate", "bag", "removed"} {
		t.Run(mode, func(t *testing.T) {
			code := bridgeInstructions(activities.Point{472, 291})
			switch mode {
			case "duplicate":
				code = append(code, []string{"label", "pass"})
			case "bag":
				code[0][1] = "1-2"
			}
			payload, err := json.Marshal(map[string]any{"Version": 1, "Programs": []activities.Script{{ID: "late-guard", Category: "交通", Code: code}}})
			if err != nil {
				t.Fatal(err)
			}
			path := t.TempDir() + "/scripts.json"
			if err := os.WriteFile(path, payload, 0600); err != nil {
				t.Fatal(err)
			}
			scripts, err := activities.LoadScripts(path)
			if err != nil {
				t.Fatal(err)
			}
			w, _, _ := setup(t)
			w.Do(func() {
				e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 472, y: 298})
				if e == nil {
					t.Error("missing traveler")
					return
				}
				e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				now := w.now()
				w.now = func() time.Time { return now }
				r := e.aiActor.resident
				w.startResidentScript(e, scripts[0])
				run := r.script
				run.acted = true
				if mode == "direct-pause" {
					run.pc = 1
				}
				w.stepResidentScript(e)
				if r.script != run || run.pc != 1 || run.retries != 1 || !run.retry.After(now) {
					t.Error("expected first wait")
					return
				}
				item := w.newItem(w.game.Items[18546])
				slot := data.SlotDeco2
				if mode == "bag" {
					slot = data.EquipSlots
				}
				e.inv[slot] = item
				if mode == "removed" {
					now = run.retry.Add(-time.Nanosecond)
					w.stepResidentScript(e)
					e.inv[slot] = nil
				}
				now = run.retry
				w.stepResidentScript(e)
				if mode == "guard" {
					if e.fight == nil || e.fight.room.npc == nil || !residentBridgeGuard(e.fight.room.npc) || r.script != run || !run.bridgeAttempted || run.pc != 3 {
						t.Error("late equipment bypassed guard or failed to commit challenge")
					}
				} else if e.fight != nil || r.script != run || run.pc != 1 || run.retries != 2 || e.x != 472 || e.y != 298 {
					t.Errorf("unexpected resume pc=%d retries=%d", run.pc, run.retries)
				}
			})
		})
	}
}

// Exercise the actual confirmation window and death handler separately from
// the open-bridge matrix. The battle outcome is controlled by npcEnemyWin.
func TestScriptBridgeKinzoVictoryResume(t *testing.T) {
	for _, y := range []int{506, 508} {
		t.Run(itoa(y), func(t *testing.T) {
			w, cl, id, p, now := gapPlayer(t, "kinzo-resume")
			guard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
			to := activities.Point{479, 508}
			if y == 508 {
				to[1] = 501
			}
			var task *playerAssistTask
			var item *Item
			w.Do(func() {
				e := w.players[id]
				w.placeOnFloor(e, 200, 479, y, 0)
				p.Floor, p.Anchor = 200, activities.Point{479, y}
				p.Entries = []activities.ScriptEntry{{Floor: 200, Anchor: p.Anchor}}
				p.Contract.Requires.At = &activities.ContractPlace{Floor: 200, Anchor: p.Anchor}
				p.Contract.Produces.At = &activities.ContractPlace{Floor: 200, Anchor: to}
				p.Code = bridgeInstructions(to)
				delete(w.importedAssistRoutes, p.ID)
				w.loadScript2AssistRoutes(w.assistPrograms)
				item = w.newItem(w.game.Items[18546])
				e.inv[data.SlotDeco1] = item
				task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
				w.tickPlayerAssistTasks()
				if task == nil || task.state != "paused" || task.training.step != 0 || task.detail != kinzoBridgePrompt || e.fight != nil || e.window != nil {
					t.Error("must wait for player at Kinzo")
					return
				}
				w.face(e, guard)
			})
			if t.Failed() {
				return
			}
			cl.take()
			talkYes(t, w, id, cl, guard)
			npcEnemyWin(t, w, id, cl)
			w.Do(func() {
				if !guard.hidden() || task.state != "paused" || task.training.step != 0 {
					t.Error("victory should clear guard and retain cursor")
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
			w.Do(func() {
				e := w.players[id]
				for range 40 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
				}
				if task.state != "done" || e.floor != 200 || (activities.Point{e.x, e.y}) != to || e.inv[data.SlotDeco1] != item || e.fight != nil || e.window != nil {
					t.Errorf("expected resumed crossing to %v, got %s (%d,%d) %s", to, task.state, e.x, e.y, task.detail)
				}
			})
		})
	}
}

func libraryBridgeBranches() map[string][5]int {
	// ID and instruction cursor, then the two banks from library 697f9e99.
	return map[string][5]int{
		"s2-8ba8929edf3b": {52, 472, 296, 470, 303},
		"s2-0a2204756c0b": {52, 472, 296, 470, 303},
		"s2-f76956c6d7dc": {52, 472, 296, 470, 303},
		"s2-5cf6e5eadf82": {52, 472, 296, 474, 303},
		"s2-820548787a96": {92, 472, 298, 472, 291},
		"s2-94ef3d5b6ca6": {92, 472, 298, 472, 291},
		"s2-d787f1b9a4a5": {115, 472, 298, 472, 291},
		"s2-071c51053ff9": {115, 472, 298, 472, 291},
		"s2-92b97ba9c239": {114, 472, 298, 472, 291},
		"s2-e35a02f7d30b": {115, 472, 298, 472, 291},
		"s2-ac3536ba0409": {63, 472, 298, 472, 291},
		"s2-6cee9cb58348": {63, 472, 298, 472, 291},
		"s2-985d631686cc": {47, 472, 296, 470, 303},
		"s2-51f8a8d9c19b": {47, 472, 296, 470, 303},
		"s2-6a843af81948": {47, 472, 296, 474, 303},
		"s2-d82259d9e6eb": {54, 479, 508, 479, 501},
		"s2-20f3414c373b": {54, 479, 508, 479, 502},
		"s2-e893b5b73f7b": {54, 479, 508, 479, 501},
		"s2-a50575e417ae": {47, 479, 506, 479, 508},
		"s2-c1848f490dd8": {54, 479, 506, 481, 513},
		"s2-31cd8e525b69": {54, 479, 506, 481, 513},
		"s2-69f8743e254d": {104, 479, 506, 481, 513},
		"s2-a9eee603aa23": {104, 479, 506, 481, 513},
		"s2-17e5cd57e7db": {104, 479, 506, 481, 513},
		"s2-8134ff2c802f": {129, 479, 506, 481, 513},
		"s2-b3f52c8fbc2c": {108, 479, 506, 481, 513},
		"s2-0252eaa038c8": {108, 479, 506, 481, 513},
		"s2-a54c55c649f8": {20, 479, 508, 479, 501},
		"s2-c8f59ed054de": {20, 479, 508, 479, 501},
		"s2-462b569ed9ca": {20, 479, 508, 479, 501},
		"s2-87bdae5381c4": {138, 479, 508, 479, 501},
		"s2-9195f0716a1a": {138, 479, 508, 479, 502},
		"s2-1a5d0d1f9d3c": {138, 479, 508, 479, 501},
		"s2-9b86703149ba": {56, 479, 506, 479, 508},
	}
}

// Exercise each actual imported ifitem at its bank, including the repeated
// walkpos in the material script. Keep the real guard, battle and walk.
func TestScriptBridgeResidentKinzo(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	programs, err := activities.LoadScripts(path)
	if err != nil {
		t.Fatal(err)
	}
	cases := libraryBridgeBranches()
	count := 0
	for _, p := range programs {
		want, ok := cases[p.ID]
		if !ok || want[1] != 479 {
			continue
		}
		count++
		modes := []string{"win"}
		if p.ID == "s2-d82259d9e6eb" {
			modes = append(modes, "weak", "loss", "casualty", "attempted", "reload", "revived", "nearby")
		}
		for _, mode := range modes {
			t.Run(p.ID+"/"+mode, func(t *testing.T) {
				w, _, _ := setup(t)
				w.Do(func() {
					e := arrivalHunter(t, w, arrivalTarget{floor: 200, x: 479, y: want[2]})
					if e == nil {
						t.Error("missing resident")
						return
					}
					w.aiActors.adaptiveTraining = true
					now := w.now()
					w.now = func() time.Time { return now }
					e.noenemy = 1 << 30
					e.char.Str, e.char.Tgh, e.char.Vital = 600, 600, 600
					e.char.HP, e.char.MP = w.maxHPMP(e)
					slot := data.SlotDeco1
					if want[2] == 508 {
						slot = data.SlotDeco2
					}
					item := w.newItem(w.game.Items[18546])
					e.inv[slot] = item
					guard := kinzoBattle.guard(w, e, kinzoBattle.point)
					if guard == nil {
						t.Error("missing guard")
						return
					}
					r := e.aiActor.resident
					w.startResidentScript(e, p)
					run := r.script
					run.pc, run.acted, run.escapeEncounters = want[0], true, true
					switch mode {
					case "weak":
						e.char.HP = 1
					case "attempted":
						run.bridgeAttempted = true
					case "casualty":
						run.casualtyCost = 1
					case "nearby":
						w.placeOnFloor(e, 200, 478, 508, 0)
					}
					w.stepResidentScript(e)
					if mode != "win" && mode != "loss" && mode != "reload" && mode != "revived" {
						if e.fight != nil || e.window != nil || guard.hidden() || e.y != want[2] {
							t.Error("unqualified challenge")
						}
						return
					}
					if e.fight == nil || e.fight.room.npc != guard || r.script != run || !run.bridgeAttempted || run.pc != want[0]+3 {
						t.Errorf("expected guard challenge at %d, got pc=%d active=%t retry=%s", want[0]+3, run.pc, r.script == run, run.retryReason)
						return
					}
					if !run.escapeEncounters || w.residentEscapesWildEncounter(e, e.fight) {
						t.Error("wild-escape setting must stay enabled and exclude the guard")
						return
					}
					room := e.fight.room
					if mode == "loss" {
						// A living companion would still be waiting for its command.
						e.fight.b.F[e.fight.slot].HP = 0
						e.fight.b.F[e.fight.slot+5].HP = 0
						w.tryResolve(room)
						w.stepResidentScript(e)
						if e.fight != nil || guard.hidden() || r.script != nil || e.floor == 200 && e.y < 507 {
							t.Errorf("loss continued: fighting=%t hidden=%t running=%t deaths=%d floor=%d y=%d", e.fight != nil, guard.hidden(), r.script != nil, run.deaths, e.floor, e.y)
						}
						return
					}
					for turn := 0; turn < 80 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						if e.fight != nil {
							w.tryResolve(room)
						}
					}
					if e.fight != nil || !guard.hidden() {
						t.Error("native battle did not open bridge")
						return
					}
					if mode == "reload" || mode == "revived" {
						w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
						if !w.suspendResidentScript(e, "test") {
							t.Error("cannot suspend after victory")
							return
						}
						raw, err := json.Marshal(r.scriptCheckpoint)
						if err != nil {
							t.Error(err)
							return
						}
						r.scriptCheckpoint = nil
						if mode == "revived" {
							now = now.Add(w.npcEnemyRevivalTime(guard) + time.Second)
							w.npcEnemyLoop(guard)
						}
						if err := json.Unmarshal(raw, &r.scriptCheckpoint); err != nil || !w.resumeResidentScript(e) || r.script.pc != want[0]+3 {
							t.Errorf("cannot reload pending walk: %v", err)
							return
						}
						run = r.script
						if mode == "revived" {
							w.stepResidentScript(e)
							if guard.hidden() || e.fight != nil || e.window != nil || r.script != nil || e.y != want[2] {
								t.Error("repeated challenge or crossed after guard revived")
							}
							return
						}
					}
					for range 40 {
						if e.fight != nil || r.script != run || e.x == want[3] && e.y == want[4] {
							break
						}
						now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.stepResidentScript(e)
					}
					if !run.escapeEncounters || e.fight != nil || e.floor != 200 || e.x != want[3] || e.y != want[4] || e.inv[slot] != item {
						t.Errorf("after victory pc=%d at %d,%d, want %d,%d", run.pc, e.x, e.y, want[3], want[4])
					}
				})
				if w.Panics() != 0 {
					t.Fatal("world panic")
				}
			})
		}
	}
	if count != 19 {
		t.Errorf("found %d Kinzo branches", count)
	}
}
