package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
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
	seen := make(map[string]bool)
	var wish, kinzo int
	w.Do(func() {
		resident := arrivalHunter(t, w, arrivalTarget{floor: 200, x: 479, y: 506})
		if resident == nil {
			t.Error("resident missing")
			return
		}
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
					if seen[p.ID] || index == 0 || index+1 >= len(d.script.Steps) {
						t.Errorf("%s unexpected branch", p.ID)
						continue
					}
					seen[p.ID] = true
					switch step.Floor {
					case 100:
						wish++
					case 200:
						kinzo++
					default:
						t.Errorf("%s unknown bridge floor %d", p.ID, step.Floor)
						continue
					}
					checkLibraryBridge(t, w, player, resident, now, d, pc, index)
				}
			}
		}
		if guard.hidden() {
			t.Error("guard unexpectedly removed")
		}
		completed = true
	})
	if !completed || wish < 15 || kinzo < 19 {
		t.Errorf("checked %d and %d branches", wish, kinzo)
	}
}

func checkLibraryBridge(t *testing.T, w *World, player, resident *entity, now *time.Time, d residentTrainingDestination, pc, index int) {
	p := d.program
	line := p.Code[pc]
	step := d.script.Steps[index]
	at := d.script.Steps[index-1].At
	to := d.script.Steps[index+1].At
	// One material route repeats its current position before crossing.
	if to == at && index+2 < len(d.script.Steps) {
		to = d.script.Steps[index+2].At
	}
	for _, slot := range []int{data.EquipSlots, data.SlotDeco1, data.SlotDeco2} {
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
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{strictOrder: true, destination: d, step: index}}
		player.assistTask = task
		w.stepPlayerAssistTraining(player, task)
		if step.Floor == 100 || slot == data.EquipSlots {
			want := index
			if step.Floor == 200 {
				want++
			}
			if task.state != "paused" || task.reason != assistReasonUser || task.training.step != want || player.fight != nil || player.inv[slot] == nil {
				t.Errorf("%s slot %d expected manual pause at %d, got %s at %d", p.ID, slot, want, task.state, task.training.step)
			}
			player.assistTask = nil
			continue
		}
		// Map 200 has a walkable tile beside the guard. Neither executor should
		// open a challenge, hide the guard, or consume the accessory to pass.
		for _, e := range []*entity{player, resident} {
			item := e.inv[slot]
			if e == resident {
				// Vacate the destination before testing a separate run.
				w.placeOnFloor(player, fishingVillage, 91, 90, 0)
				w.startResidentScript(e, p)
				e.aiActor.resident.script.pc = pc
			}
			for range 40 {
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
				}
				if (activities.Point{e.x, e.y}) == to || e.fight != nil || e.window != nil {
					break
				}
			}
			if e.floor != 200 || (activities.Point{e.x, e.y}) != to || e.fight != nil || e.window != nil || e.inv[slot] != item {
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
