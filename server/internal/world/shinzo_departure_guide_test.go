package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestShinzoElderHouseDepartureGuide(t *testing.T) {
	for _, stage := range []struct {
		phase, goal string
		free        int
	}{
		{"amulet", "领护身符", 1},
		{"gate", "确认进洞会交出一枚护身符", 0},
	} {
		for _, fare := range []struct {
			name, advice string
			out, back    int
		}{
			{"none", "还缺渔村、福村羽毛", 0, 0},
			{"outbound", "还缺渔村羽毛", 1, 0},
			{"return", "还缺福村羽毛", 0, 1},
			{"both", "往返羽毛已备齐", 1, 1},
		} {
			t.Run(stage.phase+"/"+fare.name, func(t *testing.T) {
				w, db, g := setup(t)
				loadSealLibrary(t, w, true)
				c := newChar(t, db, "shinzo-depart", fishingElderHouse, 20, 16)
				w.Enter(c, &fakeClient{})
				w.Do(func() {
					now := w.now()
					w.now = func() time.Time { return now }
					w.aiActors.nextTick = now.Add(time.Hour)
					player := w.players[int(c.ID)]
					resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingElderHouse, 21, 16)
					if resident == nil {
						t.Error("missing resident")
						return
					}
					check := func(e *entity, inside bool) {
						k := w.questKnowledgeFor(e, shinzoQuest)
						if k == nil || k.Phase != stage.phase || k.NeedFree != stage.free || !strings.Contains(k.Next, stage.goal) {
							t.Error("lost the native step or inventory requirement")
							return
						}
						if inside {
							if !strings.Contains(k.Next, "步行出门") || !strings.Contains(k.Next, "去福村和回渔村") ||
								strings.Contains(k.Next, "补齐需") || strings.Contains(k.Next, "已备齐") {
								t.Error("must walk out before quoting tickets")
							}
						} else if strings.Contains(k.Next, "步行出门") || !strings.Contains(k.Next, fare.advice) ||
							strings.Contains(k.Next, "补齐需") != (fare.out+fare.back < 2) {
							t.Errorf("incorrect village fare advice for resident=%t", isResident(e))
						}
						if e == player {
							id, hint := w.shinzoHandoff(e)
							if id != "" || !strings.Contains(hint, k.Next) {
								t.Error("unexpected handoff or missing advice")
							}
							entries := w.mmGoalEntries(e)
							if len(entries) != 1 || entries[0].ID != mmClaim || !strings.Contains(entries[0].Purpose, k.Next) {
								t.Error("MM catalogue and guide disagree")
							}
						}
						if e.char.Gold != 30000 || w.countItem(e, 13065) != fare.out || w.countItem(e, 13062) != fare.back ||
							w.hasItem(e, 19621) != (stage.phase == "gate") || !e.eventNow(69) || e.eventDone(69) {
							t.Error("unexpected spending or quest change")
						}
					}
					for _, e := range []*entity{player, resident} {
						e.char.Level, e.char.Gold, e.char.HP = 70, 30000, -1
						e.setEventDone(4)
						e.setEventNow(69)
						e.inv = &inventory{}
						if stage.phase == "gate" {
							w.addItem(e.inv, w.newItem(g.Items[19621]))
						}
						if fare.out == 1 {
							w.addItem(e.inv, w.newItem(g.Items[13065]))
						}
						if fare.back == 1 {
							w.addItem(e.inv, w.newItem(g.Items[13062]))
						}
						check(e, true)
					}
					// Sample resident knowledge at both locations. Only the player
					// runs the actual claim walker, stopping before any consent.
					w.placeOnFloor(resident, fishingVillage, 64, 58, 0)
					check(resident, false)
					task, _ := w.startAssistTask(player, proto.AssistTaskControl{ID: mmClaim})
					if task == nil {
						t.Error("claim failed to start")
						return
					}
					for i := 0; i < 100 && task.state == "running"; i++ {
						now = now.Add(300 * time.Millisecond)
						player.stepTokens = StepBurst
						w.advanceAssistTask(player, task)
					}
					if player.floor != fishingVillage || task.state != "paused" || (task.ticketPrompt != "") != (fare.out == 1) {
						t.Errorf("unexpected exit or confirmation: floor=%d state=%s prompt=%t", player.floor, task.state, task.ticketPrompt != "")
					}
					check(player, false)
				})
			})
		}
	}
}
