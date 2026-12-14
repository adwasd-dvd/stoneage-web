package world

import (
	"os"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestCaptureLevelConfirmation(t *testing.T) {
	for _, tc := range []assistCaptureStart{
		{"capture:191", "贝鲁卡", 3300, 43, 66},
		{"capture:812", "斑尼迪克", 60054, 45, 26},
		{"capture:812", "渔村到金暴", fishingVillage, 65, 58},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, game := setup(t)
			flight := tc.floor == fishingVillage
			if flight {
				catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
				if catalog == "" {
					t.Skip("requires the reviewed ASSA import library")
				}
				w.Do(func() {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(catalog); err != nil {
						t.Error(err)
					}
				})
			}
			c := newChar(t, db, "advice", tc.floor, tc.x, tc.y)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			spot, _, ok := w.playerCaptureDestination(tc.id)
			if !ok {
				t.Fatal("missing spot")
			}
			items := captureNeeds[spot.temp]
			w.Do(func() {
				e := w.players[id]
				e.char.Level, e.char.HP = spot.minLevel-1, -1
				w.Rules.EncounterRate = 1
				if flight {
					w.addItem(e.inv, w.newItem(game.Items[20148]))
				}
			})
			if len(items) > 0 {
				entry := gapEntry(t, w, client, id, tc.id)
				if entry.StartAnyway || !strings.Contains(entry.Reason, "缺少原生捕捉道具") {
					t.Fatalf("material must take priority: %+v", entry)
				}
				w.Do(func() {
					for _, item := range items {
						w.addItem(w.players[id].inv, w.newItem(game.Items[item]))
					}
				})
			}
			entry := gapEntry(t, w, client, id, tc.id)
			if !entry.StartAnyway || len(entry.Gaps) != 1 || entry.Gaps[0].Need != spot.minLevel || entry.Gaps[0].Kind != "level_low" || entry.Gaps[0].Fatal {
				t.Fatalf("missing advisory: %+v", entry)
			}
			cmd := proto.AssistTaskControl{Action: "start", ID: tc.id, ConfirmItems: items}
			w.AssistTaskControl(id, cmd)
			w.Do(func() {
				if w.players[id].assistTask != nil {
					t.Error("started without level confirmation")
				}
			})
			cmd.StartAnyway = true
			if len(items) > 0 {
				withoutItems := cmd
				withoutItems.ConfirmItems = nil
				w.AssistTaskControl(id, withoutItems)
				w.Do(func() {
					if w.players[id].assistTask != nil {
						t.Error("level confirmation spent materials")
					}
				})
			}
			w.AssistTaskControl(id, cmd)
			w.Do(func() {
				e := w.players[id]
				w.tickPlayerAssistTasks()
				task := e.assistTask
				if task == nil || task.capture == nil {
					t.Error("no capture task")
					return
				}
				if flight {
					if task.state != "paused" || task.ticket == "" || w.countItem(e, 20148) != 1 || w.importedAssistRoutes[goldCaveAssistImportID].level != 120 {
						t.Errorf("flight must request separate consent: %s %s", task.state, task.detail)
					}
				} else if task.state != "running" {
					t.Errorf("unexpected pause: %s", task.detail)
				}
			})
		})
	}
}

func TestCaptureLevelConfirmationResident(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		spot := babyHuntSpots[0]
		_, e := goalSegmentResident(t, w, spot.floor, spot.x, spot.y)
		e.char.Level = spot.minLevel - 1
		if reason := w.playerCaptureBlock(e, spot); reason != "" {
			t.Fatalf("unexpected hard block: %s", reason)
		}
		if task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: spot.assistID(), Action: "start", StartAnyway: true}); task != nil || result.Reason != assistReasonUnavailable {
			t.Error("resident used human override")
		}
	})
}
