package world

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMarefiaFlight(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	for _, tc := range []struct {
		mode string
		item int
		id   string
	}{
		{"player", 19696, mmReferral}, {"player", 19697, mmReferral}, {"player", 19698, mmRescue}, {"player", 81, mmRescue}, {"player", 0, mmReferral},
		{"offer", 19696, mmReferral}, {"offer", 19698, mmRescue}, {"shared", 19696, mmReferral}, {"direct", 19697, mmReferral}, {"shared", 19698, mmRescue}, {"direct", 81, mmRescue},
	} {
		t.Run(fmt.Sprint(tc.mode, tc.item), func(t *testing.T) {
			w, db, _ := setup(t)
			var player int
			if tc.mode == "player" {
				c := newChar(t, db, "mmflight", 5543, 34, 25)
				player = int(c.ID)
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				e := w.players[player]
				if tc.mode != "player" {
					e = contractTestResident(t, w, 5543, 34, 25)
					prepareSharedAssistResident(w, e)
					w.aiActors.adaptiveTraining = true
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				d := w.importedAssistRoutes[tc.id]
				if d.program == nil {
					t.Errorf("missing %s gate %t", tc.id, w.mmFlightGate() != nil)
					return
				}
				e.noenemy = 1 << 30
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petFromEnemy(w.game.Battle.Enemies[1479])
				pet.Owner, pet.Level, pet.LimitLevel = e.char.ID, 25, 25
				pet.HP = w.petMaxHP(pet)
				e.pets.Pets[2] = pet
				if code, _ := w.script2StartBlock(e, d, true); code == "" {
					t.Error("no pass")
				}
				switch tc.item {
				case 81:
					e.setEventDone(81)
					w.addItem(e.inv, w.newItem(w.game.Items[19696]))
				case 0:
					e.setEventNow(81)
				default:
					w.addItem(e.inv, w.newItem(w.game.Items[tc.item]))
				}
				if k := w.sceneryKnowledge(e, tc.id); k == nil || k.Phase != "other-map" {
					t.Errorf("first generation %+v", k)
				}
				if step, hint := w.marefiaJourney(e); step != "s2-2716f66b1dc2" {
					t.Error("first flight", step, hint)
				}
				pet.TempNo = 401
				if step, hint := w.marefiaJourney(e); step != tc.id {
					t.Error("second flight", step, hint)
				}
				other := mmRescue
				if tc.id == other {
					other = mmReferral
				}
				if k := w.sceneryKnowledge(e, other); k == nil || k.Phase != "gate" || !strings.Contains(k.Next, fmt.Sprint(d.floor)) {
					t.Errorf("wrong gate guide %+v", k)
				}
				if k := w.sceneryKnowledge(e, "s2-2716f66b1dc2"); k == nil || !strings.Contains(k.Next, fmt.Sprintf("米兰达→飞龙场 %d", d.floor)) {
					t.Errorf("legacy guidance %+v", k)
				}
				if w.mmFlightBlock(e, other) == "" {
					t.Error("conflicting gate allowed")
				}
				if code, msg := w.script2StartBlock(e, d, false); code != "" {
					t.Error(msg)
					return
				}
				gold, items := e.char.Gold, e.inv.String()
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				var task *playerAssistTask
				if tc.mode == "player" {
					var result any
					task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: tc.id})
					if task == nil {
						t.Errorf("start %+v", result)
						return
					}
				} else if tc.mode == "direct" {
					if msg := w.assignResidentScript(e, tc.id); e.aiActor.resident.script == nil {
						t.Error(msg)
						return
					}
				} else {
					if tc.mode == "offer" {
						offer, _ := w.residentScriptOffer(e, w.residentDecisionState(e))
						if offer == nil || offer.ID != tc.id {
							t.Errorf("wrong offer %v", offer)
							return
						}
						if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: offer.ID}) || e.aiActor.resident.sharedAssist == nil {
							t.Error("offer not dispatched")
							return
						}
					} else if !w.residentScriptReady(e, d.program) || !w.startResidentSharedAssist(e, tc.id, d.program.Title) {
						t.Error("shared not ready")
						return
					}
				}
				for i := 0; i < 1800; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					if task != nil {
						if task.state != "running" {
							break
						}
						w.tickPlayerAssistTasks()
						continue
					}
					r := e.aiActor.resident
					if r.sharedAssist != nil {
						w.tickPlayerAssistTasks()
						w.stepResidentSharedAssist(e)
					} else if r.script != nil {
						w.stepResidentScript(e)
					} else {
						break
					}
				}
				if task != nil && (task.state != "done" || pet.LimitLevel != 25 || !strings.Contains(task.result().Detail, "30")) {
					t.Errorf("player %+v", task.result())
				}
				if task == nil {
					if e.aiActor.resident.sharedAssist != nil || e.aiActor.resident.script != nil {
						t.Error("resident still running")
					}
					t.Logf("resident floor=%d cap=%d", e.floor, pet.LimitLevel)
				}
				if task == nil && pet.LimitLevel != 30 && !(e.floor == 5578 && strings.Contains(fmt.Sprint(e.aiActor.history), "再次对话")) {
					t.Errorf("cap %d history %+v", pet.LimitLevel, e.aiActor.history)
				}
				if e.floor != mmFlightFloor(tc.id) || e.x != 17 || e.y != 24 || gold != e.char.Gold || items != e.inv.String() || e.pets.Pets[2] != pet || e.window != nil {
					t.Errorf("end %d %d %d", e.floor, e.x, e.y)
				}
			})
		})
	}
}
