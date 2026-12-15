package world

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestVillageCrossings(t *testing.T) {
	path := os.Getenv("STONEAGE_CROSSING_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_CROSSING_LIBRARY to the nine reviewed routes")
	}
	programs, err := activities.LoadScripts(path)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*activities.Script{}
	for _, p := range programs {
		byID[p.ID] = p
	}
	for id, cross := range villageCrossings {
		p := byID[id]
		if p == nil {
			t.Fatalf("missing %s", id)
		}
		for _, role := range []string{"player", "resident", "resume", "before"} {
			t.Run(id+"/"+role, func(t *testing.T) {
				w, _, player, _, now := gapPlayer(t, "cross")
				verified := false
				w.Do(func() {
					e := w.players[player]
					resident := role == "resident"
					if resident {
						_, e, _ = sharedAssistResidentFixture(t, w)
						w.now = func() time.Time { return *now }
					} else {
						prepareSharedAssistResident(w, e)
					}
					w.placeOnFloor(e, p.Floor, p.Anchor[0], p.Anchor[1], 0)
					e.char.Gold = 5000
					changed := *p
					changed.Code = append([][]string{{"delay", "1"}}, p.Code...)
					w.loadImportedAssistRoutes([]*activities.Script{&changed})
					w.loadScript2AssistRoutes([]*activities.Script{&changed})
					if _, exists := w.importedAssistRoutes[id]; exists {
						t.Error("unreviewed crossing registered")
						return
					}
					w.loadImportedAssistRoutes([]*activities.Script{p})
					d := w.importedAssistRoutes[id]
					if d.program != p || !w.residentSharedAssistProgram(p) {
						t.Error("not registered")
						return
					}
					if resident {
						w.aiActors.scripts = map[string]*activities.Script{id: p}
						w.EnableAIResidentExpeditions()
						e.char.Gold = w.residentCashReserve(e) + 299
						if w.residentScriptTripReady(e, p) {
							t.Error("reserve ignored")
							return
						}
						e.char.Gold += 1001
						w.assignResidentScript(e, id)
					} else {
						if entry := w.playerTrainingEntry(e, d); entry.GoldBudget != 300 || entry.Category != "交通" {
							t.Errorf("quote %d %s", entry.GoldBudget, entry.Category)
							return
						}
						for _, cmd := range []proto.AssistTaskControl{{ID: id, StartAnyway: true}, {ID: id, ConfirmGold: true, GoldLimit: 299}} {
							if task, _ := w.startAssistTask(e, cmd); task != nil || e.char.Gold != 5000 {
								t.Error("missing authorization")
								return
							}
						}
						w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmGold: true, GoldLimit: 300})
					}
					task := e.assistTask
					if task == nil {
						t.Error("not started")
						return
					}
					if role == "resume" {
						e.char.Gold = 300
					}
					if role == "before" {
						cp := w.assistTaskCheckpoint(e, task)
						if cp == nil || cp.Assist.Command.GoldLimit != 300 {
							t.Error("missing unpaid checkpoint")
							return
						}
						e.assistTask = nil
						e.assistOffer = cp
						w.resumeAssistCheckpoint(e)
						task = e.assistTask
						if task == nil || task.training.budget != 300 {
							t.Error("lost original confirmation")
							return
						}
					}
					gold := e.char.Gold
					resumed := false
					for range 4000 {
						*now = now.Add(500 * time.Millisecond)
						e.stepTokens = StepBurst
						w.tickPlayerAssistTasks()
						if role == "resume" && !resumed && e.floor == seaPasses[cross.pass].floor {
							cp := w.assistTaskCheckpoint(e, task)
							if cp == nil || cp.Assist.Command.GoldLimit != 0 || e.char.Gold != 0 {
								t.Error("paid checkpoint missing")
								return
							}
							e.assistTask = nil
							raw, err := json.Marshal(cp)
							var loaded scriptCheckpoint
							if err != nil || json.Unmarshal(raw, &loaded) != nil || loaded.Assist == nil {
								t.Error("checkpoint round trip")
								return
							}
							loaded.Assist.Command.GoldLimit = 300
							if bad, _ := w.restartVillageCrossing(e, &loaded); bad != nil {
								t.Error("paid checkpoint replenished")
								return
							}
							loaded.Assist.Command.GoldLimit = 0
							hash := loaded.Assist.RouteHash
							loaded.Assist.RouteHash = "changed"
							if bad, _ := w.restartVillageCrossing(e, &loaded); bad != nil {
								t.Error("changed route accepted")
								return
							}
							loaded.Assist.RouteHash = hash
							e.assistOffer = &loaded
							w.resumeAssistCheckpoint(e)
							task = e.assistTask
							if task == nil || task.training.budget != 0 {
								t.Error("resume required another fare")
								return
							}
							resumed = true
						}
						if resident {
							w.stepResidentSharedAssist(e)
						}
						if task.state != "running" || e.assistTask != task {
							break
						}
					}
					if role == "resume" && !resumed {
						t.Error("no crossing checkpoint")
						return
					}
					dest := p.Contract.Produces.At
					if task.state != "done" || e.floor != dest.Floor || e.x != dest.Anchor[0] || e.y != dest.Anchor[1] || gold-e.char.Gold != 300 {
						t.Errorf("%s %s at %d (%d,%d) cost %d", task.state, task.detail, e.floor, e.x, e.y, gold-e.char.Gold)
						return
					}
					if resident && w.canPaySeaPass(e, cross.pass) {
						t.Error("physical pass cooldown lost")
						return
					}
					verified = true
				})
				if !verified || w.Panics() != 0 {
					t.Error("crossing not verified")
				}
			})
		}
	}
}
