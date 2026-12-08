package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSharedReturnHomeWithQuestItems(t *testing.T) {
	const (
		answerSheet      = 2507
		seaPass          = 2422
		protectedMessage = "携带的物品使你无法回纪录点！"
	)

	for _, actor := range []string{"player_training", "resident_script"} {
		for _, tc := range []struct {
			name       string
			paperCount int
			block      returnHomeBlock
		}{
			{"both_items", 1, returnHomeProtectedItem},
			{"pass_only", 0, returnHomeAllowed},
		} {
			t.Run(actor+"/"+tc.name, func(t *testing.T) {
				w, db, game := trainingCampaignTestWorld(t)
				paper, pass := game.Items[answerSheet], game.Items[seaPass]
				if paper == nil || pass == nil || !paper.DropAtLogout || pass.DropAtLogout {
					t.Fatal("original answer sheet and sea pass must have different recall flags")
				}

				client := &fakeClient{}
				var e *entity
				if actor == "player_training" {
					c := newChar(t, db, "recall check", 100, 459, 490)
					c.Hometown, c.Elder, c.Level = 1, -1, 8
					w.Enter(c, client)
					w.Do(func() { e = w.players[int(c.ID)] })
				} else {
					w.Do(func() {
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return
						}
						e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 100, 459, 490)
						if e != nil {
							e.client = client
							e.char.Hometown, e.char.Elder = 1, -1
						}
					})
				}
				if e == nil {
					t.Fatal("could not place actor")
				}

				w.Do(func() {
					e.inv = &inventory{}
					e.inv[data.EquipSlots+1] = w.newItem(pass)
					e.setEventNow(28)
				})
				if actor == "player_training" {
					w.AssistTaskControl(e.id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
				}

				w.Do(func() {
					client.take()
					from := data.Hometown{Floor: e.floor, X: e.x, Y: e.y}
					gold, active, done := e.char.Gold, e.char.NowEvents, e.char.EndEvents
					record := data.Hometowns[1]

					// In the blocked case the inventory changes after an initially clear preflight.
					if dest, block := w.checkReturnHome(e); dest != record || block != returnHomeAllowed {
						t.Errorf("pass-only check returned destination %+v, reason %q", dest, block)
					}
					if tc.paperCount > 0 {
						e.inv[data.EquipSlots] = w.newItem(paper)
					}
					if dest, block := w.checkReturnHome(e); dest != record || block != tc.block {
						t.Errorf("preflight returned destination %+v, reason %q, want %q", dest, block, tc.block)
					}
					current := data.Hometown{Floor: e.floor, X: e.x, Y: e.y}
					if current != from || len(client.take()) != 0 ||
						w.countItem(e, answerSheet) != tc.paperCount || w.countItem(e, seaPass) != 1 {
						t.Error("read-only check moved the actor, sent a message, or changed the inventory")
					}

					if actor == "player_training" {
						w.tickPlayerAssistTasks()
					} else {
						w.startResidentScript(e, &activities.Script{ID: "recall-check", Code: [][]string{
							{"log", "1"}, {"delay", "60000"},
						}})
						w.stepResidentScript(e)
					}

					if w.countItem(e, seaPass) != 1 || w.countItem(e, answerSheet) != tc.paperCount ||
						e.char.Gold != gold || e.char.NowEvents != active || e.char.EndEvents != done {
						t.Error("native recall changed items, stone balance, or quest flags")
					}
					messages := client.take()
					nativeBlocked := false
					for _, msg := range messages {
						if chat, ok := msg.(*proto.ChatMsg); ok && chat.Text == protectedMessage {
							nativeBlocked = true
						}
					}
					current = data.Hometown{Floor: e.floor, X: e.x, Y: e.y}
					if tc.block == returnHomeAllowed {
						if nativeBlocked || current != record {
							t.Errorf("pass alone must allow recall to %+v, got %+v", record, current)
						}
						return
					}
					if !nativeBlocked || current != from {
						t.Errorf("answer sheet must retain the original block and location, got %+v", current)
					}
					if actor == "player_training" {
						task := e.assistTask
						if task == nil || task.state != "paused" || task.detail != protectedMessage {
							t.Errorf("training task must pause with the native reason, got %+v", task)
						}
					} else {
						run := e.aiActor.resident.script
						if run == nil || run.returnedHome || run.retryReason != protectedMessage {
							t.Errorf("script must report the native reason without completing recall, got %+v", run)
						}
					}
				})
			})
		}
	}
}

func TestResidentReturnHomeButtonClearsPriorNPCContext(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		name := "same_floor_success"
		if blocked {
			name = "protected_item"
		}
		t.Run(name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				profile := w.aiActors.profiles[aiCompanionProfiles]
				record := data.Hometowns[1]
				e := w.placeAIActor(profile, record.Floor, record.X, record.Y)
				if e == nil {
					t.Error("could not place resident on its record floor")
					return
				}
				e.char.Hometown, e.char.Elder = 1, -1
				e.inv = &inventory{}
				if blocked {
					e.inv[data.EquipSlots] = w.newItem(game.Items[2507])
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.startResidentScript(e, &activities.Script{ID: "recall-dialog", Code: [][]string{
					{"button", "记录点"}, {"waitdlg", "新的对话", "1", "1"},
				}})
				run := profile.resident.script
				run.lastNPC = residentNPCResult{npc: "上一位 NPC", text: "旧窗口", refused: "上一条拒绝"}
				e.residentNPC = &residentNPCResult{text: "旧捕获"}
				w.stepResidentScript(e)
				if run.lastNPC != (residentNPCResult{}) || e.residentNPC != nil {
					t.Errorf("recall button retained old NPC context: last=%+v capture=%+v", run.lastNPC, e.residentNPC)
				}
				if blocked {
					if run.pc != 0 || run.retryReason != "携带的物品使你无法回纪录点！" {
						t.Errorf("blocked button must report native reason, pc=%d reason=%q", run.pc, run.retryReason)
					}
					return
				}
				w.stepResidentScript(e)
				now = now.Add(2 * time.Second)
				w.stepResidentScript(e)
				if run.pc != 1 || run.retryReason != "NPC 回应与脚本预期不符" {
					t.Errorf("waitdlg must time out without prior NPC text, pc=%d reason=%q", run.pc, run.retryReason)
				}
			})
		})
	}
}
