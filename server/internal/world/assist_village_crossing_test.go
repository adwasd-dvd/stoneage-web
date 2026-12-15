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
		original := byID[id]
		if original == nil {
			t.Fatalf("missing %s", id)
		}
		roles := []string{"player", "resident", "resume", "before", "manual"}
		if id == "s2-d7e9a1734fec" {
			roles = append(roles, "busy")
		}
		for _, role := range roles {
			t.Run(id+"/"+role, func(t *testing.T) {
				p := original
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
						if _, err := w.LoadAIResidentScripts(path); err != nil {
							t.Error(err)
							return
						}
						p = w.aiActors.scripts[id]
						if p == nil {
							t.Error("missing candidate")
							return
						}
						w.EnableAIResidentExpeditions()
						e.char.Gold = w.residentCashReserve(e) + 299
						if w.residentScriptTripReady(e, p) {
							t.Error("reserve ignored")
							return
						}
						e.char.Gold += 1001
						if _, ok := w.residentScriptStart(e, p); !ok {
							t.Error("not an autonomous candidate")
							return
						}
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
					if role == "resume" || role == "manual" {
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
					retried := false
					finalWalk, finalResume := false, false
					if !w.Flush(5 * time.Second) {
						t.Error("setup saves pending")
						return
					}
					for range 4000 {
						*now = now.Add(500 * time.Millisecond)
						e.stepTokens = StepBurst
						if role == "manual" && !resumed && e.floor == 40 {
							spec := seaPasses[cross.pass]
							gate := w.residentActivityNPC(activities.Route{Floor: 40, Action: "gate", At: spec.gate, To: spec.floor})
							if gate != nil && chebyshev(e, gate) == 1 {
								w.pausePlayerAssistTaskFor(e, assistReasonNPC, "手动通行")
								task.training.step = -1
								w.face(e, gate)
								w.talkNPC(e, gate)
								// The original window remains usable one step from its opener.
								e.x += e.x - gate.x
								e.y += e.y - gate.y
								leaveWindowBehind(e, e.window)
								if chebyshev(e, gate) != 2 || w.seaPassGate(e, gate, id) {
									t.Error("automatic gate range changed")
									return
								}
								w.npcWindowReply(e.id, gate.id, seqWarpMan, BtnYes, "")
							}
						}
						if role == "busy" && !retried && e.floor == 40 {
							spec := seaPasses[cross.pass]
							gate := w.residentActivityNPC(activities.Route{Floor: 40, Action: "gate", At: spec.gate, To: spec.floor})
							if gate != nil && chebyshev(e, gate) == 1 {
								release := make(chan struct{})
								w.saves <- func() { <-release }
								watchdog := time.AfterFunc(3*time.Second, func() { close(release) })
								for range 20 {
									*now = now.Add(500 * time.Millisecond)
									e.stepTokens = StepBurst
									w.tickPlayerAssistTasks()
									if task.state != "running" {
										break
									}
								}
								if !watchdog.Stop() {
									t.Error("blocked on writer")
									return
								}
								close(release)
								if !w.Flush(3*time.Second) || task.state != "paused" || e.floor != 40 || e.char.Gold != gold || task.training.budget != 300 {
									t.Error("busy save lost fare or cursor")
									return
								}
								w.resumePlayerAssistTask(e, task, "继续")
								retried = true
								continue
							}
						}
						if role == "resume" && retried && !finalWalk && e.floor == d.floor && !d.anchor.reached(e.x, e.y) {
							task.training.step = len(d.script.Steps)
							finalWalk = true
						}
						w.tickPlayerAssistTasks()
						if finalWalk && !finalResume && e.floor == d.floor && d.anchor.reached(e.x, e.y) {
							cp := w.assistTaskCheckpoint(e, task)
							if cp == nil || cp.Assist.TrainingStep != len(d.script.Steps) {
								t.Error("terminal walk lost paid cursor before commit")
								return
							}
							e.assistTask, e.assistOffer = nil, cp
							w.resumeAssistCheckpoint(e)
							task = e.assistTask
							if task == nil || task.training.budget != 0 {
								t.Error("terminal resume failed")
								return
							}
							finalResume = true
						}
						if (role == "resume" || role == "manual") && !resumed && e.floor == seaPasses[cross.pass].floor {
							cp := w.assistTaskCheckpoint(e, task)
							if cp == nil || cp.Assist.Command.GoldLimit != 0 || e.char.Gold != 0 {
								t.Error("paid checkpoint missing")
								return
							}
							e.assistTask = nil
							stored, err := w.db.GetKV(t.Context(), assistCheckpointKey(e.id))
							var committed scriptCheckpoint
							if err != nil || json.Unmarshal([]byte(stored), &committed) != nil || committed.Assist == nil || committed.Assist.Command.GoldLimit != 0 || committed.Floor != e.floor || committed.Assist.TrainingStep != cp.Assist.TrainingStep {
								t.Error("missing durable paid checkpoint")
								return
							}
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
							if role == "resume" {
								floor, x, y := e.floor, e.x, e.y
								w.placeOnFloor(e, p.Floor, p.Anchor[0], p.Anchor[1], 0)
								w.stepPlayerAssistTraining(e, task)
								again := w.assistTaskCheckpoint(e, task)
								if task.state != "paused" || again == nil || again.Assist.TrainingStep != loaded.Assist.TrainingStep || again.Assist.Command.GoldLimit != 0 {
									t.Error("bind point rewound paid crossing")
									return
								}
								e.assistTask = nil
								e.assistOffer = again
								w.resumeAssistCheckpoint(e)
								task = e.assistTask
								if task == nil || task.training.budget != 0 {
									t.Error("lost paid checkpoint after returning to bind point")
									return
								}
								w.placeOnFloor(e, floor, x, y, 0)
							}
							resumed = true
						}
						if role == "resume" && resumed && !retried && e.floor != seaPasses[cross.pass].floor {
							// Simulate interruption after a newer position save but before
							// another logout. Only the original paid checkpoint is durable.
							if !w.Flush(5 * time.Second) {
								t.Error("pending save")
								return
							}
							raw, err := w.db.GetKV(t.Context(), assistCheckpointKey(e.id))
							var old scriptCheckpoint
							if err != nil || json.Unmarshal([]byte(raw), &old) != nil || old.Floor == e.floor {
								t.Error("paid cursor was cleared")
								return
							}
							e.assistTask = nil
							e.assistOffer = &old
							w.resumeAssistCheckpoint(e)
							task = e.assistTask
							if task == nil || task.training.budget != 0 {
								t.Error("second resume failed")
								return
							}
							retried = true
						}
						if resident {
							w.stepResidentSharedAssist(e)
						}
						if task.state != "running" || e.assistTask != task {
							break
						}
					}
					if (role == "resume" || role == "manual") && !resumed {
						t.Error("no crossing checkpoint")
						return
					}
					if role == "resume" && !finalResume {
						t.Error("missing final resume")
						return
					}
					if (role == "busy" || role == "resume") && !retried {
						t.Error("no retry")
						return
					}
					dest := p.Contract.Produces.At
					if task.state != "done" || e.floor != dest.Floor || e.x != dest.Anchor[0] || e.y != dest.Anchor[1] || gold-e.char.Gold != 300 {
						t.Errorf("%s %s at %d (%d,%d) cost %d", task.state, task.detail, e.floor, e.x, e.y, gold-e.char.Gold)
						return
					}
					if !resident {
						row, err := w.db.GetCharacter(t.Context(), e.char.AccountID, e.char.ID)
						if err != nil || row.Floor != e.floor || row.X != e.x || row.Y != e.y || row.Gold != e.char.Gold {
							t.Error("arrival not persisted")
							return
						}
						if raw, err := w.db.GetKV(t.Context(), assistCheckpointKey(e.id)); err != nil || raw != "" {
							t.Error("paid checkpoint left after arrival")
							return
						}
					}
					if resident && !w.transportArrived(e, p) {
						t.Error("arrival not visible to planner")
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
