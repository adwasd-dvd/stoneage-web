package world

import (
	"os"
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestManorWalks(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "manor", 2000, 65, 58)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2000, 65, 58)
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		count := 0
		for _, p := range w.assistPrograms {
			if !strings.HasPrefix(p.Folder, "庄园交通 › ") {
				continue
			}
			count++
			d, ok := w.importedAssistRoutes[p.ID]
			if !ok {
				t.Errorf("uncompiled %s", p.ID)
				continue
			}
			t.Logf("%s %s %d -> %d (%d,%d)", p.ID, p.Title, p.Floor, d.floor, d.anchor.x, d.anchor.y)
			for _, ai := range []bool{false, true} {
				if ai && routeNeedsPlayer(d.script) {
					continue
				}
				e := w.players[int(c.ID)]
				if ai {
					e = resident
				}
				other := resident
				if ai {
					other = w.players[int(c.ID)]
				}
				w.warpTo(other, 3006, 20, 17)
				w.warpTo(e, p.Floor, p.Anchor[0], p.Anchor[1])
				e.char.Level = 140
				e.char.HP, e.char.MP = w.maxHPMP(e)
				paused := false
				var task *playerAssistTask
				if ai {
					w.startResidentScript(e, p)
				} else {
					var res assistTaskResult
					task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
					if task == nil {
						t.Errorf("start %s %+v", p.ID, res)
						continue
					}
				}
				for i := 0; i < 12000; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = 2
					if ai {
						if e.aiActor.resident.script == nil {
							break
						}
						e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
						w.stepResidentScript(e)
					} else {
						if task.state == "paused" && task.reason == assistReasonUser && !paused && routeNeedsPlayer(d.script) {
							paused = true
							w.resumePlayerAssistTask(e, task, "继续")
						}
						if task.state != "running" {
							break
						}
						w.advanceAssistTask(e, task)
					}
				}
				if !ai && task.state != "done" {
					t.Errorf("%s %+v", p.ID, task.result())
					w.cancelAssistTask(e, task)
				}
				if !ai && paused != routeNeedsPlayer(d.script) {
					t.Error("manual pause missing")
				}
				if ai && e.aiActor.resident.script != nil {
					t.Errorf("%s resident still running", p.ID)
				}
				if e.floor != d.floor || e.x != d.anchor.x || e.y != d.anchor.y {
					t.Errorf("%s ai=%v stopped %d (%d,%d)", p.ID, ai, e.floor, e.x, e.y)
				}
			}
		}
		if count != 21 {
			t.Errorf("count %d", count)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
