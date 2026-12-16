package world

import (
	"os"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestSOTNinthOptions(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, tc := range []struct {
		name          string
		ticket, floor int
		route, buy    string
	}{
		{"katan", 13070, 1400, sotCKatan, sotCKatanBuy},
		{"decline", 13070, 1400, sotCKatan, ""},
		{"sa", 13061, 1000, sotCSa, sotCSaBuy},
		{"hotel", 13072, 1300, "", sotCHotelBuy},
		{"skip", 13072, 1300, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "ninth", 1200, 85, 96)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			reload := func() {
				<-w.Leave(id, cl)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, cl)
				flushSaves(w)
			}
			const exchange = sotPrefix + "C-9"
			interrupted := false
			run := func(e *entity, cmd proto.AssistTaskControl) bool {
				var task *playerAssistTask
				if interrupted && cmd.ID == tc.route {
					cp := e.assistOffer
					if cp == nil || cp.Assist == nil || cp.Assist.RouteHash == "" || cp.Program != tc.route || e.floor != 100 {
						t.Error("missing outdoor checkpoint")
						return false
					}
					for _, badHash := range []bool{false, true} {
						bad := *cp
						cursor := *cp.Assist
						bad.Assist = &cursor
						if badHash {
							cursor.RouteHash = "changed"
						} else {
							bad.X++
						}
						e.assistOffer = &bad
						w.resumeAssistCheckpoint(e)
						if e.assistTask != nil || e.assistOffer != nil {
							t.Error("resumed stale detour")
							return false
						}
					}
					e.assistOffer = cp
					w.resumeAssistCheckpoint(e)
					task = e.assistTask
					if task == nil {
						t.Error("resume")
						return false
					}
				} else {
					var res any
					task, res = w.startAssistTask(e, cmd)
					if task == nil {
						t.Errorf("start %s %+v", cmd.ID, res)
						return false
					}
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for i := 0; i < 2500 && task.state == "running"; i++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
					if cmd.ID == tc.route && !interrupted && e.floor == 100 && task.state == "running" {
						interrupted = true
						return true
					}
					if cmd.ID == sotCSa && task.state == "paused" && task.detail == katanBattle.prompt {
						guard := w.blockingBridgeGuard(100, 472, 297)
						if guard == nil {
							t.Error("guard")
							return false
						}
						w.face(e, guard)
						w.npcEnemyTalk(e, guard)
						if e.window == nil || e.window.seq != seqNpcEnemyStart {
							t.Error("window")
							return false
						}
						w.npcWindowReply(e.id, guard.id, e.window.seq, BtnYes, "")
						if !sotBridgeWin(t, w, e, false) {
							return false
						}
						w.resumePlayerAssistTask(e, task, "继续")
					}
				}
				if task.state != "done" {
					t.Errorf("at %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
					return false
				}
				return true
			}
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				w.Rules.EncounterRate = 0
				e := w.players[id]
				e.char.Level = 90
				e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 600, 600, 600, 600
				e.char.Gold = 5000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(17)
				for _, i := range []int{2583, tc.ticket} {
					w.addItem(e.inv, w.newItem(g.Items[i]))
				}
				w.itemsChanged(e)
				leg := exchange
				if tc.floor == 1300 {
					leg = sotCHotelOnly
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: leg, ConfirmItems: []int{2583}}); task != nil {
					t.Error("flight without consent")
					return
				}
				if !run(e, proto.AssistTaskControl{ID: leg, ConfirmItems: []int{2583, tc.ticket}}) || e.floor != tc.floor {
					t.Error("landing")
				}
			})
			if t.Failed() {
				return
			}
			reload()
			buy := gapEntry(t, w, cl, id, sotPurchaseID(9, tc.floor))
			if len(buy.Products) != 1 || buy.Products[0].ID != tc.ticket || buy.Products[0].Name != g.Items[tc.ticket].Name ||
				len(buy.MaterialIDs) != 0 || len(buy.FillItems) != 0 || buy.GoldBudget != 2000 {
				t.Fatalf("return ticket catalog: %+v", buy)
			}
			w.Do(func() {
				e := w.players[id]
				if !sotCHolds(e, 9) || e.floor != tc.floor || countItem(e, tc.ticket) != 0 || e.char.Gold != 5000 {
					t.Error("landing reload")
					return
				}
				a := w.sotReturnEntry(e)
				if a.ID == "" || a.GoldBudget != 2000 {
					t.Errorf("missing purchase at %d", e.floor)
					return
				}
				cmd := proto.AssistTaskControl{ID: a.ID, GoldLimit: 2000}
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("unconfirmed charge")
					return
				}
				cmd.ConfirmGold = true
				if tc.buy != "" {
					if a.ID != tc.buy || !run(e, cmd) || countItem(e, tc.ticket) != 1 || e.char.Gold != 3000 || !sotCHolds(e, 9) {
						t.Error("purchase")
						return
					}
					if task, _ := w.startAssistTask(e, cmd); task != nil {
						t.Error("duplicate charge")
						return
					}
				}
			})
			if t.Failed() {
				return
			}
			reload()
			w.Do(func() {
				e := w.players[id]
				if tc.route != "" && !run(e, proto.AssistTaskControl{ID: tc.route}) {
					return
				}
			})
			if t.Failed() {
				return
			}
			if tc.route != "" {
				if !interrupted {
					t.Fatal("did not interrupt")
				}
				reload()
			}
			w.Do(func() {
				e := w.players[id]
				if interrupted && !run(e, proto.AssistTaskControl{ID: tc.route}) {
					return
				}
				if !run(e, proto.AssistTaskControl{ID: exchange, ConfirmItems: []int{2583}}) {
					return
				}
			})
			if t.Failed() {
				return
			}
			reload()
			w.Do(func() {
				e := w.players[id]
				want := boolInt(tc.buy != "")
				if !sotCHolds(e, 10) || e.floor != 1300 || countItem(e, tc.ticket) != want || e.char.Gold != 5000-2000*want {
					t.Error("exchange reload")
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func TestSOTNinthPlan(t *testing.T) {
	for _, route := range []string{sotCKatan, sotCSa} {
		if gap := validateAssistPlanScript(route, nil, nil, 0); gap != "请单独启动萨岛 C 线第九站带路，到站答题换石后再选下一段" {
			t.Errorf("unguarded chain %s: %s", route, gap)
		}
	}
}
