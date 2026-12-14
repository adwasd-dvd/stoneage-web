package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestScriptLumberjackOfficeEntry(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p := &activities.Script{ID: "s2-office-entry", Floor: 7000, Anchor: activities.Point{27, 160}, Code: [][]string{{"chmap", "27", "161"}, {"waitmap", "7024", "3"}, {"end"}}}
		route, err := w.compileScript2Route(p, nil)
		if err != nil {
			t.Errorf("office entry: %v", err)
			return
		}
		if route.Destination.Floor != 7024 || route.Destination.At != (activities.Point{18, 19}) {
			t.Errorf("unexpected office landing: %+v", route.Destination)
		}
		p.Code[1][1] = "7015"
		if _, err = w.compileScript2Route(p, nil); err == nil {
			t.Error("fallback branch must not compile as the quest entrance")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func TestScriptOfficeBothActors(t *testing.T) {
	for _, kind := range []string{"player", "resident", "interpreter", "missing", "low-level", "join", "remove", "clear"} {
		t.Run(kind, func(t *testing.T) {
			w, _, id, p, now := gapPlayer(t, "office")
			var e *entity
			w.Do(func() {
				e = w.players[id]
				if kind == "resident" || kind == "interpreter" {
					e = contractTestResident(t, w, 7000, 27, 160)
					w.EnableAIResidentExpeditions()
				} else {
					w.placeOnFloor(e, 7000, 27, 160, 0)
				}
				p.Floor, p.Anchor = e.floor, activities.Point{e.x, e.y}
				p.Entries = []activities.ScriptEntry{{Floor: e.floor, Anchor: p.Anchor}}
				p.Contract.Requires.At = &activities.ContractPlace{Floor: e.floor, Anchor: p.Anchor}
				p.Contract.Produces.At = &activities.ContractPlace{Floor: 7024, Anchor: activities.Point{18, 19}}
				p.Code = [][]string{{"chmap", "27", "161"}, {"waitmap", "7024", "3"}, {"end"}}
				delete(w.importedAssistRoutes, p.ID)
				w.loadScript2AssistRoutes(w.assistPrograms)
				e.char.Level = 100
				for _, ev := range []int{4, 81, 112, 113, 114} {
					e.setEventDone(ev)
				}
				e.setEventNow(115)
				if kind != "missing" {
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[20214])
				}
				if kind == "low-level" {
					e.char.Level = 89
				}
			})
			if kind == "interpreter" {
				w.Do(func() {
					w.startResidentScript(e, p)
					for range 6 {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						if e.aiActor.resident.script == nil {
							break
						}
						w.stepResidentScript(e)
					}
					if e.floor != 7024 || e.x != 18 || e.y != 19 {
						t.Errorf("interpreter landed at %d (%d,%d)", e.floor, e.x, e.y)
					}
				})
				if w.Panics() != 0 {
					t.Error("world panic")
				}
				return
			}
			if kind != "resident" {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: p.ID})
			}
			w.Do(func() {
				if kind == "resident" && !w.startResidentSharedAssist(e, p.ID, p.Title) {
					t.Error("resident could not start")
					return
				}
				if kind == "join" || kind == "remove" || kind == "clear" {
					e.lastStep = *now
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					if _, ok := w.assistWalks[e]; !ok {
						t.Error("expected queued step")
						return
					}
					switch kind {
					case "join":
						e.party = &party{}
						defer func() { e.party = nil }()
					case "remove":
						e.inv[data.EquipSlots] = nil
					case "clear":
						e.clearEventNow(115)
					}
					*now = now.Add(3 * time.Second)
					w.tickAssistWalks()
					if e.floor != 7000 || kind == "join" && e.party == nil {
						t.Error("stale step crossed or disbanded party")
					}
					if kind != "join" && (e.assistTask == nil || e.assistTask.state != "paused") {
						t.Error("expected a pause after prerequisite changed")
					}
					return
				}
				for range 6 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if kind == "resident" {
						if e.aiActor.resident.sharedAssist != nil {
							w.tickPlayerAssistTasks()
							w.stepResidentSharedAssist(e)
						}
					} else {
						w.tickPlayerAssistTasks()
					}
				}
				if kind == "low-level" || kind == "missing" {
					if e.floor != 7000 || e.assistTask == nil || e.assistTask.state != "paused" {
						t.Errorf("expected pause before stepping on fallback, floor=%d task=%v", e.floor, e.assistTask != nil)
					}
				} else if e.floor != 7024 || e.x != 18 || e.y != 19 {
					t.Errorf("expected 7024 (18,19), got %d (%d,%d)", e.floor, e.x, e.y)
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
