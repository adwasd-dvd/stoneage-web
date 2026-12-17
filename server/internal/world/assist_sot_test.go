package world

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSOTStages(t *testing.T) {
	for b := range 2 {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sot", 1000, 35, 56)
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				if b == 0 {
					e.setEventDone(17)
				}
				e.char.Level = 90
				before := e.pets.freeCount()
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				var previous proto.AssistTaskControl
				for next, s := range sotStops[b] {
					if next > 0 {
						if task, _ := w.startAssistTask(e, previous); task != nil {
							t.Error("stale entry accepted")
							return
						}
						w.warpTo(e, s.floor, s.x+1, s.y)
						if next == 1 && b == 1 {
							w.warpTo(e, s.floor, s.x, s.y)
							for i := data.EquipSlots; i < data.ItemSlots; i++ {
								if e.inv[i] == nil {
									e.inv[i] = w.newItem(g.Items[13063])
								}
							}
							w.itemsChanged(e)
						}
						if b == 1 && w.freeBagSlots(e) != 0 {
							t.Error("expected full bag through D line")
							return
						}
					}
					a := w.sotEntry(e)
					if a.Reason != "" {
						t.Errorf("%s %s", s.key, a.Reason)
						return
					}
					cmd := proto.AssistTaskControl{ID: a.ID}
					if next != 0 {
						if task, _ := w.startAssistTask(e, cmd); task != nil {
							t.Error("missing stone confirmation")
							return
						}
						cmd.ConfirmItems = []int{2574 + next}
					}
					previous = cmd
					task, res := w.startAssistTask(e, cmd)
					if task == nil {
						t.Errorf("%s %+v", s.key, res)
						return
					}
					if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase == "unconfirmed" || !strings.Contains(k.Next, s.area) || s.answer != "" && strings.Contains(k.Next, s.answer) {
						t.Errorf("stage %d guide %+v", next, k)
					}
					for i := 0; i < 500 && task.state == "running"; i++ {
						now = now.Add(200 * time.Millisecond)
						e.stepTokens = 2
						w.advanceAssistTask(e, task)
					}
					if next == 1 && b == 1 && e.x == s.x && e.y == s.y {
						t.Error("did not step aside")
					}
					branch, after := sotProgress(e)
					if task.state != "done" || branch != b || after != (next+1)%14 {
						t.Errorf("%s %d %d %+v", s.key, branch, after, task.result())
						return
					}
				}
				if e.pets.freeCount() != before-1 {
					t.Error("no pet reward")
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func TestSOTWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "sotwalk", 1000, 35, 56)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[int(c.ID)]
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		e.char.Level = 90
		for key, s := range map[string]sotStop{
			"s2-3bb8e4bc7e27":       sotStops[0][2],
			"s2-3bb8e4bc7e27-p230":  sotStops[0][3],
			"s2-3bb8e4bc7e27-p570":  sotStops[0][5],
			"s2-a9c9f7b8e829":       sotStops[0][5],
			"s2-a9c9f7b8e829-p2342": sotStops[0][12],
			"s2-d920df65e05f-p771":  sotStops[1][5],
			"s2-43788513dec5":       sotStops[1][6],
			"s2-d920df65e05f-p1048": sotStops[1][8],
			"s2-43788513dec5-p1015": sotStops[1][9],
			"s2-43788513dec5-p1437": sotStops[1][10],
		} {
			p := w.importedAssistRoutes[key].program
			if p == nil {
				t.Errorf("missing %s", key)
				continue
			}
			w.warpTo(e, p.Floor, p.Anchor[0], p.Anchor[1])
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: key})
			if task == nil {
				t.Errorf("%s %+v", key, res)
				continue
			}
			for i := 0; i < 10000 && task.state == "running"; i++ {
				now = now.Add(200 * time.Millisecond)
				e.stepTokens = 2
				w.advanceAssistTask(e, task)
			}
			if task.state != "done" || e.floor != s.floor || max(abs(e.x-s.x), abs(e.y-s.y)) > 1 {
				t.Errorf("%s %d %d %d %+v", key, e.floor, e.x, e.y, task.result())
				w.cancelAssistTask(e, task)
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestSOTResidentContinuesHeldStone(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 35, 56)
		e.char.Level = 95
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(17)
		if _, v := w.residentSOT(e); v != 0 {
			t.Error("enrolled without stone")
		}
		w.addItem(e.inv, w.newItem(g.Items[2575]))
		w.itemsChanged(e)
		if _, v := w.residentSOT(e); v != 0 {
			t.Error("walk across island")
		}
		w.warpTo(e, 1000, 125, 99)
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != sotPrefix+"C-1" || !w.runResidentScoredAction(e, bid) {
			t.Errorf("choice %+v", bid)
			return
		}
		if k := w.currentQuestKnowledge(e); k == nil || k.Phase != "station" || !strings.Contains(k.Next, "C 线第 1/12 站") {
			t.Errorf("resident guide %+v", k)
		}
		task := e.assistTask
		w.advanceAssistTask(e, task)
		w.stepResidentSharedAssist(e)
		if task.state != "done" || countItem(e, 2576) != 1 || countItem(e, 2575) != 0 {
			t.Errorf("no handoff %+v", task.result())
		}
		if w.runResidentScoredAction(e, bid) {
			t.Error("stale bid")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestSOTChangedStoneCannotWithdraw(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "sotchange", 1000, 34, 56)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		a := w.sotEntry(e)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID})
		if task == nil {
			t.Errorf("registration %+v", res)
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[2575]))
		w.itemsChanged(e)
		w.advanceAssistTask(e, task)
		if task.state != "stopped" || countItem(e, 2575) != 1 || e.window != nil {
			t.Error("unexpected withdrawal")
		}
		w.addItem(e.inv, w.newItem(g.Items[2576]))
		w.itemsChanged(e)
		if _, n := sotProgress(e); n != -1 || w.sotEntry(e).Reason == "" {
			t.Error("ambiguous stone accepted")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
