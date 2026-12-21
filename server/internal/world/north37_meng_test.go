package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestNorth37Meng(t *testing.T) {
	for _, tc := range []struct {
		name               string
		ai, prepared, keep bool
	}{{"walk", false, false, false}, {"flight", false, true, false}, {"resident", true, false, false}, {"keep-shell", true, true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "sameng", 1000, 92, 99)
			id := int(c.ID)
			w.Enter(c, &fakeClient{})
			exChar(w, id, func(e *entity) {
				if tc.ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					gemLibrary(t, w)
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 92, 99)
				}
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				e.setEventDone(38)
				e.char.SavePoints = 3
				gift := 2415
				if tc.keep {
					gift = 2414
					e.setEventNow(2)
				} else {
					e.setEventDone(2)
				}
				for _, i := range []int{gift, 2697, 2689, 2474} {
					w.addItem(e.inv, w.newItem(w.game.Items[i]))
				}
				if tc.prepared {
					for _, i := range []int{13072, 13070} {
						w.addItem(e.inv, w.newItem(w.game.Items[i]))
					}
				}
				a := w.mengEntry(e)
				if a.Reason != "" || a.GoldBudget != 6000 {
					t.Errorf("quote %d %d,%d %s %d", e.floor, e.x, e.y, a.Reason, a.GoldBudget)
					return
				}
				if !mengStart(t, w, e) {
					return
				}
				guards := runGemTest(t, w, e, 0)
				if guards != 2-boolInt(tc.prepared) {
					t.Error("guards", guards)
				}
				mengEndGold(t, w, e, 44000)
				if e.floor != 1200 || !w.hasItem(e, gift) || !w.hasItem(e, 2697) || !w.hasItem(e, 2689) || w.hasItem(e, 13061) || w.hasItem(e, 13072) || e.char.SavePoints != 3 {
					t.Errorf("finish %d %v", e.floor, residentScriptItemCounts(e))
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestNorth37MengDefeat(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "sa-loss", 11107, 22, 42)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(4)
		for i := 9; i <= 11; i++ {
			e.setEventNow(i)
		}
		for _, id := range []int{13061, 13070, 13072, 2415} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if !mengStart(t, w, e) {
			return
		}
		task := e.assistTask
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 500 {
			if task.state != "running" {
				break
			}
			now = now.Add(11 * time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				rexBattle(w, e)
			}
		}
		if task.state != "paused" || task.reason != assistReasonBattleLost || w.hasItem(e, 2419) || w.hasItem(e, 2420) || !e.eventNow(9) || !w.hasItem(e, 2415) || !w.hasItem(e, 13061) {
			t.Errorf("defeat %+v floor %d", task.result(), e.floor)
		}
	})
}

func TestNorth37MengConsent(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "sa-consent", 1000, 92, 99)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		a := w.mengEntry(e)
		if a.Reason != "" || a.GoldBudget != 6000 {
			t.Error(a.Reason, a.GoldBudget)
			return
		}
		cmd := proto.AssistTaskControl{ID: mengID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 5999}
		if task, _ := w.startAssistTask(e, cmd); task != nil {
			t.Error("under budget")
			return
		}
		cmd.GoldLimit = 6000
		cmd.ConfirmItems = cmd.ConfirmItems[:len(cmd.ConfirmItems)-1]
		if task, _ := w.startAssistTask(e, cmd); task != nil {
			t.Error("missing fare consent")
			return
		}
		e.party = &party{}
		if w.mengEntry(e).Reason == "" {
			t.Error("party")
		}
		e.party = nil
		e.char.Gold = 5999
		if w.mengEntry(e).Reason == "" {
			t.Error("gold")
		}
		e.char.Gold = 6000
		bag := *e.inv
		for w.freeBagSlots(e) > 1 {
			if w.addItem(e.inv, w.newItem(g.Items[13066])) < 0 {
				t.Error("fill")
				return
			}
		}
		if w.mengEntry(e).Reason == "" {
			t.Error("room")
		}
		*e.inv = bag
		w.placeOnFloor(e, 1200, 96, 75, 0)
		if w.mengEntry(e).Reason == "" {
			t.Error("missing return ticket")
		}
		w.placeOnFloor(e, 1300, 64, 65, 0)
		e.setEventNow(9)
		e.setEventNow(10)
		w.addItem(e.inv, w.newItem(g.Items[13061]))
		if w.mengEntry(e).Reason == "" {
			t.Error("missing Hottar fare after acceptance")
		}
	})
}

func checkNorth37MengEnd(t *testing.T, w *World, e *entity) {
	t.Helper()
	for i := 9; i <= 12; i++ {
		if !e.eventDone(i) || e.eventNow(i) {
			t.Errorf("missing event %d", i)
		}
	}
	for _, id := range []int{2415, 2697, 1052, 1357, 2421, 13041} {
		if w.countItem(e, id) != 1 {
			t.Errorf("missing item %d", id)
		}
	}
	group := 13042
	if isResident(e) {
		group = 13052
	}
	if e.floor != 1200 || e.char.Gold != 40000 || w.countItem(e, group) != 1 || w.hasItem(e, 2419) || w.hasItem(e, 2420) || w.hasItem(e, 13061) || w.hasItem(e, 13070) || w.hasItem(e, 13072) || w.countItem(e, 2688)+w.countItem(e, 2689)+w.countItem(e, 2690) != 1 {
		t.Errorf("end %d gold %d bag %v", e.floor, e.char.Gold, residentScriptItemCounts(e))
	}
}

// Lines 91, 1955, 2022 and 2136 leave four local tickets in the bag.
// Keep the spare Marina fare even when the Samugir ticket has to be bought.
func TestNorth37MengMixed(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3} {
		t.Run([]string{"buy-sa", "original", "two-each", "marina"}[n], func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			floor, x, y := 1000, 92, 99
			if n == 3 {
				floor, x, y = 2000, 64, 58
			}
			c := newChar(t, db, "mixed", floor, x, y)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			before := 50000
			budget := []int{6000, 4000, 0, 0}[n]
			exChar(w, id, func(e *entity) {
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				for _, i := range []int{13062, 2415, 2697, 2690} {
					w.addItem(e.inv, w.newItem(g.Items[i]))
				}
				e.setEventDone(2)
				e.setEventDone(38)
				if n > 0 {
					w.addItem(e.inv, w.newItem(g.Items[13061]))
				}
				for range 1 + boolInt(n == 2) {
					for _, i := range []int{13070, 13072} {
						w.addItem(e.inv, w.newItem(g.Items[i]))
					}
				}
				if n == 0 {
					for w.freeBagSlots(e) > 3 {
						if w.addItem(e.inv, w.newItem(g.Items[13066])) < 0 {
							t.Error("fill")
							return
						}
					}
					bag := *e.inv
					w.addItem(e.inv, w.newItem(g.Items[13066]))
					if w.mengEntry(e).Reason == "" {
						t.Error("two slots cannot hold return fare plus both stones")
					}
					*e.inv = bag
				}
				a := w.mengEntry(e)
				want := []int{13072, 13070, 13070, 2420, 13072, 2419, 13061}
				if n == 3 {
					want = []int{13070, 2420, 13072, 2419, 13062}
				}
				if a.GoldBudget != budget || !slices.Equal(a.MaterialIDs, want) {
					t.Error(a.Reason, a.GoldBudget, a.MaterialIDs)
					return
				}
				if !mengStart(t, w, e) {
					return
				}
				runGemTest(t, w, e, 1400)
				if e.char.Gold != before-max(0, budget-2000) || w.countItem(e, 13072) != 1 || w.countItem(e, 13062) != 1 {
					t.Error("first flights", e.char.Gold)
				}
			})
			if t.Failed() {
				return
			}
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			waitActorCondition(t, w, func() bool { return w.players[id] != nil && w.players[id].assistOffer != nil })
			exChar(w, id, func(e *entity) {
				cp := e.assistOffer.Assist
				if n == 3 && cp.RouteHash != "meng:truetruefalsefalsefalsefalsefalsefalse/0/0/1/0/1/1" {
					t.Errorf("changed legacy Marina signature %s", cp.RouteHash)
				}
				if n != 3 && !strings.HasSuffix(cp.RouteHash, "/sa1") {
					t.Errorf("unbound Samugir return %s", cp.RouteHash)
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			exChar(w, id, func(e *entity) {
				if e.assistTask == nil || e.assistTask.meng == nil || e.assistTask.goldRemaining != min(budget, 2000) {
					t.Error("checkpoint")
					return
				}
				if runGemTest(t, w, e, 0) != 1 || !e.eventDone(9) || e.char.Gold != before-budget || w.countItem(e, 13062) != boolInt(n != 3) || w.countItem(e, 13061) != boolInt(n == 3) || w.hasItem(e, 13070) || w.hasItem(e, 13072) {
					t.Error("mixed return", e.char.Gold, residentScriptItemCounts(e))
				}
			})
		})
	}
}

// Before North 37 a player could already rejoin from Samugir after the
// chief gave both stones. That checkpoint explicitly promised a Marina return.
func TestNorth37MengLegacyStones(t *testing.T) {
	for _, spare := range []bool{false, true} {
		w, db, g := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "oldstones", 1000, 92, 99)
		w.Enter(c, &fakeClient{})
		exChar(w, int(c.ID), func(e *entity) {
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			for i := 9; i <= 11; i++ {
				e.setEventNow(i)
			}
			items := []int{13070, 2420, 13072, 2419, 13062}
			for _, id := range items {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			if spare {
				w.addItem(e.inv, w.newItem(g.Items[13061]))
			}
			cp := w.newScriptCheckpoint(e, mengID, "梦德洞窟", 1)
			cp.Assist = &assistTaskResume{Command: proto.AssistTaskControl{Action: "start", ID: mengID, ConfirmItems: items}, TrainingStep: -1, RouteHash: "meng:truetruetruefalsefalsefalsefalsefalse/1/1/1/0/1/1"}
			e.assistOffer = cp
			w.resumeAssistCheckpoint(e)
			if e.assistTask == nil || e.assistTask.meng == nil || !slices.Equal(e.assistTask.meng.remainingItems(), items) {
				t.Error("lost legacy return", spare)
				return
			}
			runGemTest(t, w, e, 0)
			mengEndGold(t, w, e, 50000)
			if w.countItem(e, 13061) != boolInt(spare) {
				t.Error("spent unused Samugir fare")
			}
		})
	}
}
