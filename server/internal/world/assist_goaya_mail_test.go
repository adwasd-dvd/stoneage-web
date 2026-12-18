package world

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestGoayaMail(t *testing.T) {
	for _, name := range []string{"player", "resident", "resident-with-flower-request"} {
		t.Run(name, func(t *testing.T) {
			ai := name != "player"
			flower := name == "resident-with-flower-request"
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
				if flower {
					// An expedition-ready resident below the island training threshold
					// already has Yayoi's shell and has completed the pet quest.
					e.char.Level, e.char.SavePoints = 65, 3
					e.setEventDone(6)
					e.setEventNow(2)
					w.addItem(e.inv, w.newItem(g.Items[2414]))
					if why := w.shellFlowerBlock(e); why != "" {
						t.Errorf("flower blocked before starting the letter: %s", why)
					}
				}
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
					// setup's first world keeps ticking after Do. Leave it before
					// another tick can collect the reply and overwrite this save.
					e.aiActor.suspended = true
					w.removeAIActor(e.aiActor)
					w.tickPlayerAssistTasks()
					if e.aiActor.entity != nil || w.players[e.id] != nil {
						t.Error("old world retained the mail carrier")
					}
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
			phases := []mailPhase{mailReply, 0}
			if flower {
				phases = []mailPhase{mailReply, mailReturn, 0}
			}
			for i, phase := range phases {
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
				if flower {
					why := next.shellFlowerBlock(e)
					if !e.eventNow(2) || (why == "") != (phase == 0) {
						t.Errorf("mail phase %d, flower request %v, shell guard %q", phase, e.eventNow(2), why)
					}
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
				runMailBid(t, next, e, phases[i+1])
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
	if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Quest != "哥亚山送信" || k.Phase == "unconfirmed" {
		t.Errorf("missing resident guide %+v", k)
	}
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
	w, db, _ := setup(t)
	c := newChar(t, db, "mail-login", 4000, 72, 97)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 0
		e.char.Level = 95
		e.setEventDone(6)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}})
	for _, phase := range []mailPhase{mailStart, mailFlower, mailDeliver, mailReply, mailReturn, 0} {
		exChar(w, id, func(e *entity) {
			now, clock := w.now(), w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			for range 1500 {
				task := e.assistTask
				if task == nil || task.state != "running" {
					break
				}
				if task.mail == phase && (phase != mailStart || e.floor == 200) {
					k := w.assistHelpPlan(e, task).QuestKnowledge
					if k == nil || k.Phase != [...]string{"", "accept", "flower", "deliver", "reply", "return"}[phase] || k.NeedFree != [...]int{0, 2, 1, 0, 1, 1}[phase] {
						t.Errorf("phase %d guide %+v", phase, k)
					}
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
	// Residents can equip the ruby bracelet between the payout and the
	// reload. Count it across equipment and bag, exactly once in total.
	if !e.eventDone(7) || !e.eventDone(8) || e.eventNow(7) || e.eventNow(8) || w.countItem(e, 2414) != 1 || countItem(e, 1206) != 1 || w.hasItem(e, 2424) || w.hasItem(e, 2425) || w.hasItem(e, 2426) {
		t.Errorf("mail settlement: done=%t/%t active=%t/%t shell=%d bracelet=%d", e.eventDone(7), e.eventDone(8), e.eventNow(7), e.eventNow(8), w.countItem(e, 2414), countItem(e, 1206))
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2426}}); task != nil {
		t.Error("duplicate mail accepted")
	}
	if got := countItem(e, 1206); got != 1 {
		t.Errorf("bracelet count after retry = %d", got)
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
		a, p := w.goayaMailEntry(e)
		if p != mailStart || a.Reason != "" || !strings.Contains(a.Purpose, "免费领取 1 枚") {
			t.Errorf("pickup %+v", a)
			return
		}
		n := w.mailContact(mailMerchant)
		arg := n.npc.Arg
		n.npc.Arg += "|"
		check("对话已变化")
		n.npc.Arg = arg
		w.addItem(e.inv, w.newItem(g.Items[2414]))
		if a, p := w.goayaMailEntry(e); p != mailStart || a.Reason != "" || !strings.Contains(a.Purpose, "随身贝壳") {
			t.Errorf("held %+v", a)
		}
		e.setEventDone(8)
		check("已经交付")
	})
}

func TestGoayaMailVillage(t *testing.T) {
	for _, kind := range []string{"held", "active", "done", "space"} {
		t.Run(kind, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "mail-village", 4000, 72, 97)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				w.Rules.EncounterRate = 0
				e.char.Level = 95
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				want := 1
				switch kind {
				case "held":
					w.addItem(e.inv, w.newItem(g.Items[2414]))
				case "done":
					e.setEventDone(6)
				default:
					e.setEventNow(6)
					want = 2
				}
				if kind == "space" {
					for w.freeBagSlots(e) > 3 {
						w.addItem(e.inv, w.newItem(g.Items[1206]))
					}
					if a, p := w.goayaMailEntry(e); p != 0 || !strings.Contains(a.Reason, "4 格") {
						t.Errorf("space %+v", a)
					}
					return
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2414}}); task != nil {
					t.Error("accepted shell spending")
					return
				}
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}})
				if task == nil {
					t.Errorf("start %+v", out)
					return
				}
				for range 3000 {
					if e.assistTask == nil || task.state != "running" {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.tickPlayerAssistTasks()
				}
				if !e.eventDone(8) || w.countItem(e, 1206) != 1 || w.countItem(e, 2414) != want || e.eventDone(6) != (kind == "done") || e.eventNow(6) != (kind == "active") {
					t.Errorf("floor %d (%d,%d) shell %d now %v done %v state %s detail %s", e.floor, e.x, e.y, w.countItem(e, 2414), e.eventNow(6), e.eventDone(6), task.state, task.detail)
				}
			})
		})
	}
}

func TestGoayaMailResidentVillage(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 4000, 72, 97)
		e.char.Level = 95
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if _, v := w.residentGoayaMail(e); v != 0 {
			t.Error("took over before pet quest")
		}
		e.setEventDone(6)
		r := e.aiActor.resident
		r.returning = true
		if _, v := w.residentGoayaMail(e); v != 0 {
			t.Error("interrupted return")
		}
		r.returning = false
		probe, bag := *e, *e.inv
		probe.inv = &bag
		for w.freeBagSlots(&probe) > 2 {
			w.addItem(probe.inv, w.newItem(g.Items[1206]))
		}
		if _, v := w.residentGoayaMail(&probe); v != 0 {
			t.Error("not enough room for shell and mail")
		}
		if w.hasItem(e, 2414) || w.hasItem(e, 1206) {
			t.Error("unexpected starting supplies")
			return
		}
		runMailBid(t, w, e, 0)
		if t.Failed() {
			return
		}
		checkMailReward(t, w, e)
		if !e.eventDone(6) || e.floor != 20401 {
			t.Error("lost pet quest or wrong destination")
		}
	})
}

func TestScriptHelpGoaya(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "help-mail", 4000, 72, 97)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 95
		e.setEventDone(6)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}})
		if task == nil {
			t.Errorf("start %+v", res)
			return
		}
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "private dialogue")
		before := w.assistHelpPlan(e, task)
		if k := before.QuestKnowledge; k == nil || k.NeedFree != 3 || !strings.Contains(k.Next, "免费领取 1 枚") || strings.Contains(k.Next, "private dialogue") {
			t.Errorf("pickup %+v", k)
		}
		for w.freeBagSlots(e) > 2 {
			w.addItem(e.inv, w.newItem(g.Items[1206]))
		}
		blocked := w.assistHelpPlan(e, task)
		if k := blocked.QuestKnowledge; k == nil || !strings.Contains(k.summary(), "还差 1 格") || before.matches(blocked) {
			t.Errorf("space %+v", k)
		}
		q := &assistHelpRequest{plan: blocked, deadline: w.now().Add(time.Second)}
		task.help.request = q
		w.settleAssistHelp(e, task, q, "check", false)
		found := false
		for _, m := range cl.take() {
			if msg, ok := m.(*proto.AssistHelpStatus); ok && msg.State == "kept" {
				found = strings.Contains(msg.Detail, "还差 1 格") && strings.Contains(msg.Detail, "71,97") && !strings.Contains(msg.Detail, "private dialogue")
			}
		}
		if !found || task.state != "paused" || q.previewID != "" {
			t.Error("missing guide or unexpected resume")
		}
		w.addItem(e.inv, w.newItem(g.Items[2414]))
		held := w.assistHelpPlan(e, task)
		if k := held.QuestKnowledge; k == nil || k.NeedFree != 2 || strings.Contains(k.Next, "免费领取") || blocked.matches(held) {
			t.Errorf("held %+v", k)
		}
		e.setEventNow(7)
		invalid := w.assistHelpPlan(e, task)
		if k := invalid.QuestKnowledge; k == nil || k.Phase != "unconfirmed" || held.matches(invalid) || !strings.Contains(k.summary(), "核对") {
			t.Errorf("invalid %+v", k)
		}
		e.setEventDone(8)
		if k := w.questKnowledgeFor(e, goayaMailID); k == nil || k.Phase != "done" {
			t.Errorf("done %+v", k)
		}
	})
}
