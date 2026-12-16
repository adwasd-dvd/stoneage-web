package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestWellRoute(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, role := range []string{"player", "resident", "changed"} {
		t.Run(role, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "well", 1400, 74, 102)
			if role != "resident" {
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if role == "resident" {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1400, 74, 102)
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				d := w.importedAssistRoutes[wellRouteID]
				if d.program == nil || d.script.WildBattles != activities.RouteEscapeWild || !residentScriptIsTransport(d.program) || !w.residentSharedAssistProgram(d.program) {
					t.Error("missing shared walk")
					return
				}
				a, b := w.importedAssistRoutes[wellEntrance].program, w.importedAssistRoutes[wellInside].program
				if a == nil || b == nil {
					t.Error("original walks missing")
					return
				}
				changed := *a
				changed.Code = append([][]string{{"pause", "test"}}, a.Code...)
				if len(w.withWellRoute([]*activities.Script{&changed, b})) != 2 {
					t.Error("changed walk accepted")
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				e.char.Level = 15
				e.char.HP, e.char.MP = w.maxHPMP(e)
				gold, free := e.char.Gold, w.freeBagSlots(e)
				if role == "resident" {
					if _, ok := w.residentScriptStart(e, d.program); !ok {
						t.Error("not a candidate")
						return
					}
					if msg := w.assignResidentScript(e, wellRouteID); e.assistTask == nil {
						t.Error(msg)
						return
					}
				} else {
					if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: wellRouteID}); task == nil {
						t.Errorf("start %+v", res)
						return
					}
				}
				task := e.assistTask
				if task == nil {
					t.Error("no shared task")
					return
				}
				if role == "changed" {
					for _, n := range w.floors[1400] {
						if n.npc != nil && n.x == 100 && n.y == 97 {
							old := n.npc
							changed := *old
							changed.Arg += "|DelItem:2575"
							n.npc = &changed
							defer func() { n.npc = old }()
						}
					}
				}
				sawLanding := false
				for i := 0; i < 3000 && task.state == "running"; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = 2
					w.advanceAssistTask(e, task)
					if role == "resident" {
						w.stepResidentSharedAssist(e)
					}
					if e.floor == 10402 && e.x == 25 && e.y == 19 {
						sawLanding = true
					}
				}
				if e.char.Gold != gold || w.freeBagSlots(e) != free || e.window != nil {
					t.Error("unexpected spending or dialogue")
				}
				if role == "changed" {
					if e.floor != 1400 || task.state != "paused" || task.reason != assistReasonNPC {
						t.Errorf("unsafe gate %+v", task.result())
					}
				} else if !sawLanding || task.state != "done" || e.floor != 10408 || e.x != 28 || e.y != 25 {
					t.Errorf("landing %v at %d %d,%d %+v", sawLanding, e.floor, e.x, e.y, task.result())
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
