package world

import (
	"os"

	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestManorWalks(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("set script library")
	}
	w, db := setupQuestChains(t)
	c := newChar(t, db, "manor", 2000, 65, 58)
	client := &fakeClient{}
	w.Enter(c, client)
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
		w.RecordAIHistory = true
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2000, 65, 58)
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		count, manual, old := 0, 0, 0
		titles := map[string]bool{}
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
			if routeNeedsPlayer(d.script) {
				manual++
			}
			if strings.Contains(p.Title, "传送大师") {
				old++
			}
			entry := w.playerTrainingEntry(w.players[int(c.ID)], d)
			if entry.ID != p.ID || !strings.Contains(entry.Purpose, "经地图出口") || strings.Contains(entry.Title, "传送大师") || titles[entry.Title] || strings.Contains(entry.Title, "风成") || strings.Contains(entry.Purpose, "训兽戒指") != routeNeedsPlayer(d.script) {
				t.Errorf("%s invalid label %s %s", p.ID, entry.Title, entry.Purpose)
			}
			titles[entry.Title] = true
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
					client.take()
					var res assistTaskResult
					task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
					if task == nil {
						t.Errorf("start %s %+v", p.ID, res)
						continue
					}
				}
				if !ai {
					if id, title := task.identity(); id != entry.ID || title != entry.Title {
						t.Errorf("start: %s %s", id, title)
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
							if task.detail == "" || !strings.Contains(task.detail, "训兽戒指") {
								t.Errorf("missing pause instructions %s", task.detail)
							}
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
				if !ai {
					if msg := lastAssistStatus(client); msg == nil || msg.State != "done" || msg.Title != entry.Title || msg.ID != entry.ID {
						t.Errorf("completion %s %+v", p.ID, msg)
					}
				}
				if !ai && paused != routeNeedsPlayer(d.script) {
					t.Error("manual pause missing")
				}
				if ai && (e.aiActor.resident.script != nil || !historyHas(e, "脚本结束", p.Title)) {
					t.Errorf("%s resident did not complete", p.ID)
				}
				if e.floor != d.floor || e.x != d.anchor.x || e.y != d.anchor.y {
					t.Errorf("%s ai=%v stopped %d (%d,%d)", p.ID, ai, e.floor, e.x, e.y)
				}
			}
		}
		if manual != 1 || old != 8 {
			t.Errorf("unexpected stops %d or historic names %d", manual, old)
		}
		if count != 21 {
			t.Errorf("count %d", count)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
