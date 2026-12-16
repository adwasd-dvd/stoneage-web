package world

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestGoayaMail(t *testing.T) {
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprint(ai), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "mail", 20401, 12, 14)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 20401, 12, 14)
				}
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Gold = 95, 50000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				if !ai {
					if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:goaya", ConfirmItems: []int{2414}}); task == nil {
						t.Errorf("shell %+v", out)
						return
					}
				}
				for range 3000 {
					if e.eventDone(6) {
						break
					}
					now = now.Add(3 * time.Second)
					e.stepTokens = 2
					if ai {
						w.pursueResidentActivity(e, "goaya")
					} else {
						w.tickPlayerAssistTasks()
					}
				}
				now = now.Add(4 * time.Minute)
				if !ai {
					w.tickPlayerAssistTasks()
				}
				a, p := w.goayaMailEntry(e)
				if !e.eventDone(6) || p != mailStart || a.Reason != "" {
					t.Errorf("shell %v entry %+v at %d %d %d task %+v", e.eventDone(6), a, e.floor, e.x, e.y, e.assistTask)
					return
				}

				if ai {
					runMailBid(t, w, e, mailReply)
					return
				}
				if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
					t.Errorf("start %+v", out)
					return
				}
				for range 2500 {
					if e.assistTask == nil {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.tickPlayerAssistTasks()
				}
				checkMailReward(t, w, e)
			})
			if !ai || t.Failed() {
				return
			}
			for _, phase := range []mailPhase{mailReply, 0} {
				if !w.Flush(8*time.Second) || w.Panics() != 0 {
					t.Fatal("world failed")
				}
				next := New(g, db, slog.Default(), 1)
				defer close(next.saves)
				defer next.Flush(8 * time.Second)
				if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				next.EnableAIResidentExpeditions()
				next.Rules.EncounterRate = 0
				profile := next.aiActors.profiles[aiCompanionProfiles]
				next.startAIResident(profile)
				e := profile.entity
				if e == nil {
					t.Fatal("resident missing")
				}
				if phase == 0 {
					checkMailReward(t, next, e)
					if _, v := next.residentGoayaMail(e); v != 0 {
						t.Error("repeated mail bid")
					}
					return
				}
				if a, p := next.goayaMailEntry(e); p != phase || a.Reason != "" || !sameIntSet(a.MaterialIDs, []int{2426}) {
					t.Fatalf("lost reply phase %v %+v", p, a)
				}
				runMailBid(t, next, e, 0)
				w = next
			}
		})
	}
}

func runMailBid(t *testing.T, w *World, e *entity, until mailPhase) {
	t.Helper()
	w.chooseResidentIntent(e)
	bid := residentSelectedBid(e.aiActor.resident.intent)
	if bid.Quest != goayaMailID || !w.runResidentScoredAction(e, bid) {
		t.Errorf("selected %s %s", bid.Goal, bid.Quest)
		return
	}
	task := e.assistTask
	now, clock := w.now(), w.now
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	gold := e.char.Gold
	for range 2500 {
		if task.state != "running" || task.mail == until {
			break
		}
		now = now.Add(time.Second)
		e.stepTokens = 2
		w.advanceAssistTask(e, task)
		w.stepResidentSharedAssist(e)
	}
	if e.char.Gold != gold || until == 0 && task.state != "done" || until != 0 && task.mail != until {
		t.Errorf("phase %v result %+v gold %d", task.mail, task.result(), e.char.Gold)
	}
	w.saveAIActor(e)
}

func TestGoayaMailLogin(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mail-login", 20401, 12, 14)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 0
		e.char.Level = 95
		w.addItem(e.inv, w.newItem(g.Items[2414]))
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}})
	for _, phase := range []mailPhase{mailFlower, mailDeliver, mailReply, mailReturn, 0} {
		exChar(w, id, func(e *entity) {
			now, clock := w.now(), w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			for range 1500 {
				task := e.assistTask
				if task == nil || task.state != "running" {
					break
				}
				if task.mail == phase {
					return
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.tickPlayerAssistTasks()
			}
			if phase != 0 || !e.eventDone(8) {
				t.Errorf("missed phase %v at %d %d %d", phase, e.floor, e.x, e.y)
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
		cl = &fakeClient{}
		w.Enter(saved, cl)
		if phase == 0 {
			exChar(w, id, func(e *entity) { checkMailReward(t, w, e) })
			return
		}
		offer := waitAssistCheckpointOffer(t, w, cl)
		if offer == nil || offer.ID != goayaMailID || offer.Step != int(phase) {
			t.Fatalf("phase %v offer %+v", phase, offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			if task := e.assistTask; task == nil || task.resumed == nil || task.mail != phase || phase >= mailReply && !sameIntSet(task.start.ConfirmItems, []int{2426}) {
				t.Errorf("resume phase %v", phase)
			}
		})
	}
}

func checkMailReward(t *testing.T, w *World, e *entity) {
	t.Helper()
	if !e.eventDone(7) || !e.eventDone(8) || e.eventNow(7) || e.eventNow(8) || w.countItem(e, 2414) != 1 || w.countItem(e, 1206) != 1 || w.hasItem(e, 2424) || w.hasItem(e, 2425) || w.hasItem(e, 2426) {
		t.Error("wrong mail settlement")
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2426}}); task != nil || w.countItem(e, 1206) != 1 {
		t.Error("duplicate mail accepted")
	}
}

func TestGoayaMailReject(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mail-guard", 20401, 13, 10)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		cmd := proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}}
		reject := func(why string) {
			if task, _ := w.startAssistTask(e, cmd); task != nil || e.eventNow(7) || w.hasItem(e, 2425) {
				t.Errorf("unsafe start %s", why)
			}
		}
		reject("no shell")
		w.addItem(e.inv, w.newItem(g.Items[2414]))
		cmd.ConfirmItems = []int{2426}
		reject("partial consent")
		cmd.ConfirmItems = []int{2425, 2424, 2426}
		e.party = &party{slots: [partyMax]*entity{e, {}}}
		reject("party leader")
		e.party = nil
		n := w.mailNPC(2)
		arg := n.npc.Arg
		n.npc.Arg += " "
		reject("changed NPC")
		n.npc.Arg = arg
		task, out := w.startAssistTask(e, cmd)
		if task == nil {
			t.Errorf("solo start %+v", out)
			return
		}
		e.party = &party{slots: [partyMax]*entity{e, {}}}
		w.stepGoayaMail(e, task)
		e.party = nil
		if task.state != "stopped" || e.assistTask != nil || e.eventNow(7) || w.hasItem(e, 2425) {
			t.Error("party formed before exchange")
		}
		e.setEventNow(7)
		if phase, _ := w.mailProgress(e); phase != 0 {
			t.Error("missing letter accepted")
		}
		e.clearEventNow(7)
		for w.freeBagSlots(e) > 0 {
			w.addItem(e.inv, w.newItem(g.Items[1206]))
		}
		reject("full bag")
	})
}

func TestGoayaMailShellBeforeTravel(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mail-prep", 4000, 71, 96)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		check := func(want string) {
			t.Helper()
			a, p := w.goayaMailEntry(e)
			if p != 0 || !strings.Contains(a.Reason, want) || !sameIntSet(a.MaterialIDs, []int{2425, 2424, 2426}) {
				t.Fatalf("want %s, got %+v", want, a)
			}
		}
		check("无需先领宠")
		e.setEventDone(6)
		check("免费补领")
		w.addItem(e.inv, w.newItem(g.Items[2414]))
		check("请先到哥亚山")
		e.setEventDone(8)
		check("已经交付")
	})
}
