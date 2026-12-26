package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// These fixtures separate an injected retry boundary from the single-slot
// save conflict. They do not claim that the baseline already schedules a
// recovery child, or that serializing a save is a SQLite/roster reload.
func runResidentRecoveryCheckpointRed2703(t *testing.T) {
	t.Run("retry_limit_keeps_original_frame", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now, _ := decisionResident(t, w, "")
			r := e.aiActor.resident
			parent := checkpointScript(w)
			parent.Code[2] = []string{"walkpos", itoa(e.x + 1), itoa(e.y)}
			w.startResidentScript(e, parent)
			run := r.script
			run.pc = 2
			gold := e.char.Gold
			for range residentScriptRetries {
				// Inject the native walk's blocked result, not a broken
				// command, missing item or model-selected branch.
				w.retryResidentScript(e, "原生寻路无法到达坐标", "")
				*now = now.Add(5 * time.Second)
				if r.script != run {
					break
				}
			}
			if e.char.Gold != gold || run.pc != 2 {
				t.Fatal("retry paid or advanced the original instruction")
			}
			cp := r.scriptCheckpoint
			if r.script == run || cp == nil || cp.Program != parent.ID || cp.Resident == nil ||
				len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].Script != parent.ID || cp.Resident.Frames[0].PC != 2 {
				t.Fatalf("retry limit did not park the original program at pc=2: parentStillRunning=%v hasCheckpoint=%v", r.script == run, cp != nil)
			}
		})
	})

	t.Run("save_during_child_keeps_parent_stack", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, _, _ := decisionResident(t, w, "")
			r := e.aiActor.resident
			parent := checkpointScript(w)
			frame := &activities.Script{ID: "recovery-2703-parent-frame", Title: "原任务子帧", Code: [][]string{{"delay", "1"}, {"delay", "1"}, {"end"}}}
			helper := &activities.Script{ID: "recovery-2703-helper", Title: "一次性补救", Code: [][]string{{"delay", "1"}, {"end"}}}
			w.aiActors.scripts[frame.ID], w.aiActors.scripts[helper.ID] = frame, helper
			w.startResidentScript(e, parent)
			r.script.pc = 2
			if !r.script.call(frame, 1) || !w.suspendResidentScript(e, "合成补救前暂停") {
				t.Fatal("cannot set up a normally paused parent with a nested frame")
			}
			parked := r.scriptCheckpoint
			if parked == nil || parked.Resident == nil || len(parked.Resident.Frames) != 2 || r.script != nil {
				t.Fatal("fixture did not park the original frames")
			}
			gold := e.char.Gold
			w.startResidentScript(e, helper)
			if r.script == nil || r.script.entryID != helper.ID || r.scriptCheckpoint != parked {
				t.Fatal("fixture must have one active helper and the parked parent")
			}
			raw, err := json.Marshal(w.aiActorSnapshot(e, e.char))
			if err != nil {
				t.Fatal(err)
			}
			var readback aiActorSave
			if err := json.Unmarshal(raw, &readback); err != nil {
				t.Fatal(err)
			}
			got := readback.ScriptCheckpoint
			if got == nil || got.Program != parent.ID || got.Resident == nil || len(got.Resident.Frames) != 2 ||
				got.Resident.Frames[0] != parked.Resident.Frames[0] || got.Resident.Frames[1] != parked.Resident.Frames[1] ||
				got.Floor != parked.Floor || got.X != parked.X || got.Y != parked.Y || !got.SavedAt.Equal(parked.SavedAt) || e.char.Gold != gold {
				saved := "none"
				if got != nil {
					saved = got.Program
				}
				t.Fatalf("save selected %q; need the unchanged parent location and both frames", saved)
			}
		})
	})
}

func TestResidentRecoveryCheckpoint2703(t *testing.T) {
	t.Run("ordinary_pause_can_advance_original_instruction", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, _, _ := decisionResident(t, w, "")
			r := e.aiActor.resident
			parent := checkpointScript(w)
			// The original waypoint is already reached. The next delay
			// leaves the interpreter on the next instruction for inspection.
			parent.Code[2] = []string{"walkpos", itoa(e.x), itoa(e.y)}
			parent.Code[3] = []string{"delay", "30000"}
			if _, warp := w.game.WarpAt(e.floor, e.x, e.y); warp {
				t.Fatal("fixture needs an ordinary tile, not a warp")
			}
			w.startResidentScript(e, parent)
			r.script.pc = 2
			gold, starts := e.char.Gold, len(historyKinds(e, "脚本开始"))
			if !w.suspendResidentScript(e, "普通暂停对照") || !w.resumeResidentScript(e) || r.script == nil || r.script.pc != 2 {
				t.Fatal("ordinary pause did not resume the original instruction")
			}
			w.stepResidentScript(e)
			if r.script == nil || r.script.entryID != parent.ID || r.script.pc != 3 || e.char.Gold != gold || len(historyKinds(e, "脚本开始")) != starts {
				t.Fatal("original script did not cross pc=2 in place without a new start or charge")
			}
		})
	})
}
