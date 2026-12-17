package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestJanFamily(t *testing.T) {
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprint(ai), func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "jan", 3400, 63, 48)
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3400, 63, 48)
				}
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Gold = 95, 50000
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				a, _ := w.janEntry(e)
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != janID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %s %s", bid.Goal, bid.Quest)
						return
					}
				} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: 2000}); task == nil {
					t.Errorf("start %+v", out)
					return
				}
				task := e.assistTask
				var last janPhase
				fights := 0
				for range 4000 {
					if task.state != "running" {
						break
					}
					if phase := task.jan.phase; phase != last {
						k := w.assistHelpPlan(e, task).QuestKnowledge
						if ai {
							k = w.currentQuestKnowledge(e)
						}
						if k == nil || k.Phase == "unconfirmed" || phase != last+1 || !strings.Contains(k.Next, janSteps[phase]) || strings.Contains(k.Next, "2000") != (phase == janFlower) {
							t.Errorf("stage %d after %d: %+v", phase, last, k)
							return
						}
						last = phase
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.advanceAssistTask(e, task)
					if e.fight != nil {
						fights++
						resolveSOTFight(w, e, ai)
					}
					if ai {
						w.stepResidentSharedAssist(e)
					}
				}
				if k := w.questKnowledgeFor(e, janID); k == nil || k.Phase != "done" || last != janFinish {
					t.Errorf("finished %+v at %d", k, last)
				}
				if task.state != "done" || !e.eventDone(21) || w.janPrizes(e) != 1 || w.countItem(e, 2489) != 1 || fights != 1 || e.char.Gold != 48000 {
					t.Errorf("state %+v detail %s at %d %d,%d phase %+v goal %+v fights %d gold %d", task.result(), task.detail, e.floor, e.x, e.y, task.jan, task.goal, fights, e.char.Gold)
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func janEndCheck(t *testing.T, w *World, e *entity, gold int) {
	t.Helper()
	janCheckTickets(t, w, e, gold, 0)
}

func janCheckTickets(t *testing.T, w *World, e *entity, gold, spare int) {
	t.Helper()
	if !e.eventDone(20) || !e.eventDone(21) || !e.eventDone(22) || e.eventNow(20) || e.eventNow(21) || w.janPrizes(e) != 1 || countItem(e, 2489) != 1 || e.char.Gold != gold || w.hasItem(e, 13066) || w.countItem(e, 13046) != spare || w.hasItem(e, 2486) || w.hasItem(e, 2487) || w.hasItem(e, 2488) {
		t.Errorf("settlement gold=%d prize=%d flute=%d", e.char.Gold, w.janPrizes(e), countItem(e, 2489))
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: janID, ConfirmItems: []int{2488}}); task != nil {
		t.Error("duplicate delivery")
	}
	if got := countItem(e, 2489); got != 1 {
		t.Errorf("flute count after retry = %d", got)
	}
}

func janAdvance(t *testing.T, w *World, e *entity, until janPhase, floor int) time.Time {
	t.Helper()
	task := e.assistTask
	now, clock := w.now(), w.now
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	for range 3000 {
		if task.state != "running" {
			break
		}
		if task.jan.phase == until && (floor == 0 || floor == e.floor) {
			return now
		}
		now = now.Add(time.Second)
		e.stepTokens = 2
		if isResident(e) {
			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
		} else {
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil {
			resolveSOTFight(w, e, isResident(e))
		}
	}
	if until != 0 || task.state != "done" {
		t.Errorf("expected %v %d at %d %d,%d %+v %+v", until, floor, e.floor, e.x, e.y, task.jan, task.result())
	}
	return now
}

func TestJanFamilyPlayerLogin(t *testing.T) {
	for _, ticket := range []int{13066, 13046} {
		t.Run(fmt.Sprint(ticket), func(t *testing.T) { janPlayerLogin(t, ticket) })
	}
}

func janPlayerLogin(t *testing.T, ticket int) {
	w, db, g := setup(t)
	c := newChar(t, db, "jan-login", 3400, 63, 48)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 95, 5000
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.addItem(e.inv, w.newItem(g.Items[ticket]))
		for w.freeBagSlots(e) > 2 {
			w.addItem(e.inv, w.newItem(g.Items[1206]))
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: janID, ConfirmItems: []int{2486, 2487, ticket, 2488}})
	for _, cp := range []struct {
		p     janPhase
		floor int
	}{{janAccept, 0}, {janOrnament, 0}, {janClimb, 20605}, {janDaughter, 0}, {janReward, 0}, {janLetter, 0}, {janHome, 0}, {janFinish, 0}, {0, 0}} {
		exChar(w, id, func(e *entity) {
			if e.assistTask == nil {
				t.Error("lost run")
				return
			}
			janAdvance(t, w, e, cp.p, cp.floor)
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
		if cp.p == 0 {
			exChar(w, id, func(e *entity) { janEndCheck(t, w, e, 5000) })
			return
		}
		offer := waitAssistCheckpointOffer(t, w, cl)
		if offer == nil || offer.ID != janID || offer.Step != int(cp.p) {
			t.Fatalf("offer %v %+v", cp, offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			a, _ := w.janEntry(e)
			if task := e.assistTask; task == nil || task.resumed == nil || task.jan.phase != cp.p || task.goldRemaining != 0 || !sameIntSet(task.start.ConfirmItems, a.MaterialIDs) {
				t.Errorf("resume phase %v", cp)
			}
		})
	}
}

func TestJanFamilyResidentReload(t *testing.T) {
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%t", group), func(t *testing.T) { janResidentReload(t, group) })
	}
}

func janResidentReload(t *testing.T, group bool) {
	gold := 48000
	if group {
		gold = 50000
	}
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "jan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for k, cp := range []struct {
		p     janPhase
		floor int
	}{{janClimb, 20604}, {janLetter, 0}, {janFinish, 0}, {0, 0}, {0, 0}} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		w.rnd = rand.New(rand.NewPCG(1527, 1))
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		if k == 0 {
			e := w.placeAIActor(profile, 3400, 63, 48)
			pet := w.petAt(e, e.pets.Battle)
			if pet == nil {
				t.Fatal("starter")
			}
			for e.char.Level < 90 {
				if w.gainExp(e, g.Battle.NextLevelExp(e.char.Level)) != 1 {
					t.Fatal("level")
				}
			}
			for pet.Level < 90 {
				if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
					t.Fatal("pet level")
				}
			}
			pet.HP = w.petMaxHP(pet)
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.char.Gold = 50000
			if group {
				w.addItem(e.inv, w.newItem(g.Items[13046]))
			}
			// Supplies travel through the same inventory and SQLite save as the letter.
			for range 3 {
				w.addItem(e.inv, w.newItem(g.Items[1507]))
			}
		} else {
			w.startAIResident(profile)
		}
		e := profile.entity
		if e == nil {
			t.Fatal("resident missing")
		}
		if k == 4 {
			janEndCheck(t, w, e, gold)
			if _, v := w.residentJan(e); v != 0 {
				t.Error("completed quest reconsidered")
			}
			return
		}
		// stepAIResident prepares the actor before selecting a new action.
		for i := 0; i < 3 && w.belowEncounterHP(e, 65); i++ {
			if !w.prepareAIResident(e) {
				break
			}
		}
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != janID || !w.runResidentScoredAction(e, bid) {
			a, v := w.residentJan(e)
			hp, _ := w.maxHPMP(e)
			r := e.aiActor.resident
			t.Logf("ready=%v hp=%d/%d reason=%s last=%q busy=%v returning=%v intentCurrent=%v", w.residentIslandQuestReady(e), e.char.HP, hp, w.encounterHPReason(e, 65), r.lastScript, e.busy(), r.returning, r.intent.Until.After(w.now()))
			if pet := w.petAt(e, e.pets.Battle); pet != nil {
				t.Logf("pet=%d/%d", pet.HP, w.petMaxHP(pet))
			}
			t.Fatalf("stage %d selected %s %s at %d %d,%d jan %v %s", k, bid.Goal, bid.Quest, e.floor, e.x, e.y, v, a.Reason)
		}
		janAdvance(t, w, e, cp.p, cp.floor)
		if t.Failed() {
			return
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestJanFamilyGuards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "jan-guards", 3400, 63, 47)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 2000
		a, _ := w.janEntry(e)
		cmd := proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: janFare}
		reject := func(in proto.AssistTaskControl) {
			if task, _ := w.startAssistTask(e, in); task != nil || e.char.Gold != 2000 || w.hasItem(e, 13066) || w.hasItem(e, 13046) || w.hasItem(e, 2486) {
				t.Errorf("unsafe start %+v", in)
			}
		}
		for _, id := range []int{1528, 2704} {
			slot := w.addItem(e.inv, w.newItem(g.Items[id]))
			reject(cmd)
			e.inv[slot] = nil
		}
		bad := cmd
		bad.ConfirmItems = []int{2488}
		reject(bad)
		bad = cmd
		bad.GoldLimit--
		reject(bad)
		bad = cmd
		bad.ConfirmTicket = false
		reject(bad)
		e.party = &party{slots: [partyMax]*entity{e, {}}}
		reject(cmd)
		e.party = nil
		for w.freeBagSlots(e) > 0 {
			w.addItem(e.inv, w.newItem(g.Items[1206]))
		}
		reject(cmd)
	})
}

func TestJanFamilyPasswords(t *testing.T) {
	for i, word := range []string{"红色月亮的光芒", "蓝色山脉即力量", "白色之风即速度"} {
		t.Run(word, func(t *testing.T) {
			w, db, _ := setup(t)
			var n *entity
			w.Do(func() { n = w.janNPC(janRedGate + i) })
			if n == nil {
				t.Fatal("missing gate")
			}
			c, cl := besideNPC(t, w, db, "gate", n)
			id := int(c.ID)
			exChar(w, id, func(e *entity) { w.face(e, n) })
			w.Chat(id, "near", "错误口令", 0, 3)
			if _, ok := find[*proto.EnterFloor](cl.take()); ok {
				t.Error("wrong password accepted")
			}
			exChar(w, id, func(e *entity) { e.party = &party{slots: [partyMax]*entity{e}} })
			w.Chat(id, "near", word, 0, 3)
			if _, ok := find[*proto.EnterFloor](cl.take()); ok {
				t.Error("party accepted")
			}
			exChar(w, id, func(e *entity) {
				e.party = nil
				if e.window != nil {
					w.dismissWindow(e)
				}
				w.face(e, n)
			})
			w.Chat(id, "near", word, 0, 3)
			if ef, ok := find[*proto.EnterFloor](cl.take()); !ok || ef.Floor != 20605+i {
				t.Error("password rejected")
			}
		})
	}
}

func TestJanFamilyRetry(t *testing.T) {
	for _, reason := range []string{"defeat", "logout"} {
		t.Run(reason, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "jan-retry", 3400, 63, 48)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			exChar(w, id, func(e *entity) {
				w.Rules.EncounterRate = 0
				e.char.Gold = 5000
				// The source starts from the Chikaka save point. A weak
				// character may be thrown all the way back there.
				e.char.Elder = 14
				a, _ := w.janEntry(e)
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: 2000})
				if task == nil {
					t.Error(out)
					return
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				for range 2500 {
					if task.state != "running" || e.fight != nil {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.tickPlayerAssistTasks()
				}
				if e.fight == nil {
					t.Errorf("no battle %+v", task.result())
					return
				}
				if reason == "defeat" {
					resolveSOTFight(w, e, false)
					if e.fight != nil || task.state != "paused" || task.reason != assistReasonBattleLost {
						t.Errorf("lost battle %+v", task.result())
					}
				}
			})
			if t.Failed() {
				return
			}
			action := "resume"
			if reason == "logout" {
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
				offer := waitAssistCheckpointOffer(t, w, cl)
				if offer == nil || offer.ID != janID || offer.Step != int(janClimb) {
					t.Fatalf("offer %+v", offer)
				}
				action = "resume_checkpoint"
			}
			exChar(w, id, func(e *entity) {
				if e.fight != nil || !e.eventNow(20) || e.eventDone(20) || w.janPrizes(e) != 0 || !w.hasItem(e, 2487) || !w.hasItem(e, 13066) {
					t.Errorf("interrupted at %d 20=%v/%v hair=%d feather=%d", e.floor, e.eventNow(20), e.eventDone(20), w.countItem(e, 2487), w.countItem(e, 13066))
				}
				e.char.Level = 95
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: action, ID: janID})
			exChar(w, id, func(e *entity) {
				if e.assistTask == nil || e.assistTask.state != "running" {
					t.Error("no resumed task")
					return
				}
				janAdvance(t, w, e, 0, 0)
				janEndCheck(t, w, e, 3000)
			})
		})
	}
}

func TestJanFamilyReturnCare(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 20607, 69, 5)
		e.char.Level = 90
		e.setEventDone(20)
		e.setEventNow(21)
		e.setEventDone(22)
		w.addItem(e.inv, w.newItem(g.Items[13066]))
		hp, mp := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp*6/10, mp
		if _, v := w.residentJan(e); v != 0 {
			t.Error("low HP must block launch")
		}
		if p, why := w.janProgress(e); p != janLetter || why != "" {
			t.Error("wrong return stage", p, why)
			return
		}
		if w.recoverWithAssist(e, basicResidentFieldRecovery()) {
			t.Error("recovered without a supply")
		}
		w.addItem(e.inv, w.newItem(g.Items[1507]))
		if !w.prepareAIResident(e) || w.belowEncounterHP(e, 65) || w.hasItem(e, 1507) || !w.hasItem(e, 13066) {
			t.Error("expected field care with the feather intact")
		}
		if a, v := w.residentJan(e); v <= 0 || a.GoldBudget != 0 || !sameIntSet(a.MaterialIDs, []int{13066, 2488}) {
			t.Error("wrong return offer", v, a)
		}
	})
}

func TestJanFamilyTicketChange(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "jan-ticket", 3400, 63, 48)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 95
		e.char.Gold = 0
		w.addItem(e.inv, w.newItem(g.Items[13046]))
		a, _ := w.janEntry(e)
		if a.GoldBudget != 0 || a.Ticket != "" || !sameIntSet(a.MaterialIDs, []int{2486, 2487, 13046, 2488}) {
			t.Errorf("group %+v", a)
			return
		}
		cmd := proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs}
		task, out := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(out)
			return
		}
		cp := w.assistTaskCheckpoint(e, task)
		if cp == nil {
			t.Error("no initial checkpoint")
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[13066]))
		a, _ = w.janEntry(e)
		if !sameIntSet(a.MaterialIDs, []int{2486, 2487, 13066, 2488}) {
			t.Errorf("single not preferred %+v", a)
		}
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("new ticket saved under old consent")
		}
		w.stepJan(e, task)
		if e.assistTask != nil {
			t.Error("continued despite change")
			return
		}
		e.assistOffer, e.assistCheckpointStored = cp, true
		w.resumeAssistCheckpoint(e)
		if e.assistOffer != nil || e.assistCheckpointStored {
			t.Error("obsolete ticket offer retained")
		}
		if e.assistTask != nil || !w.hasItem(e, 13066) || !w.hasItem(e, 13046) || e.eventNow(20) {
			t.Error("old offer accepted or items changed")
		}
	})
}

func TestJanGoayaTickets(t *testing.T) {
	for _, kind := range []string{"two", "mixed", "lost", "blocked", "budget"} {
		t.Run(kind, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "jan-goaya", 20401, 14, 11)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				e.char.Gold = 5000
				add := func(id int) int { return w.addItem(e.inv, w.newItem(g.Items[id])) }
				add(13066)
				if a, _ := w.janEntry(e); a.Reason == "" {
					t.Error("accepted before reply")
				}
				e.setEventDone(8)
				second := -1
				switch kind {
				case "two", "lost":
					second = add(13066)
				case "mixed":
					second = add(13046)
				}
				a, _ := w.janEntry(e)
				cmd := proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: janFare}
				if k := w.questKnowledgeFor(e, janID); k == nil || k.Phase != "flight" || !strings.Contains(k.Next, "去程") || !strings.Contains(k.Next, "返程") || strings.Contains(k.Next, "2000") != (second < 0) {
					t.Errorf("quote %+v", k)
				}
				if kind == "budget" {
					cmd.GoldLimit--
					if task, _ := w.startAssistTask(e, cmd); task != nil || !w.hasItem(e, 13066) || e.char.Gold != 5000 {
						t.Error("underfunded flight")
					}
					return
				}
				bad := cmd
				bad.ConfirmItems = a.MaterialIDs[1:]
				if task, _ := w.startAssistTask(e, bad); task != nil {
					t.Error("accepted one flight instead of two")
					return
				}
				task, out := w.startAssistTask(e, cmd)
				if task == nil || w.assistTaskCheckpoint(e, task) != nil {
					t.Errorf("unexpected start %+v", out)
					return
				}
				before := w.assistHelpPlan(e, task)
				if kind == "lost" {
					e.inv[second] = nil
				}
				if kind == "blocked" {
					add(2704)
				}
				if kind == "lost" || kind == "blocked" {
					after := w.assistHelpPlan(e, task)
					if k := after.QuestKnowledge; k == nil || k.Phase != "unconfirmed" || before.matches(after) {
						t.Errorf("unsafe departure %+v", k)
					}
				}
				w.stepJan(e, task)
				if kind == "lost" || kind == "blocked" {
					if task.state == "running" || e.floor != 20401 || !w.hasItem(e, 13066) || e.char.Gold != 5000 {
						t.Error("stale departure")
					}
					return
				}
				if e.floor != 3400 || janFeather(e) != second || e.char.Gold != 5000 || task.goldRemaining != 0 {
					t.Error("expected one remaining feather and no purchase")
				}
				if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || k.Phase != "flower" || strings.Contains(k.Next, "去程") {
					t.Errorf("arrival %+v", k)
				}
				cp := w.assistTaskCheckpoint(e, task)
				entry, _ := w.janEntry(e)
				if cp == nil || !sameIntSet(cp.Assist.Command.ConfirmItems, entry.MaterialIDs) {
					t.Error("return checkpoint includes outbound ticket")
				}
			})
		})
	}
}

func TestJanRanchDeparture(t *testing.T) {
	for _, change := range []string{"other-source", "single", "five", "ten", "twenty", "cargo", "lost-introduction"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "jan-ranch", 201, 17, 24)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				e.char.Gold = janFare
				e.setEventDone(8)
				add := func(id int) int { return w.addItem(e.inv, w.newItem(g.Items[id])) }
				add(13066)
				if a, _ := w.janEntry(e); a.Reason == "" {
					t.Error("accepted without introduction")
				}
				letter := add(2593)
				a, _ := w.janEntry(e)
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: janFare})
				if task == nil || w.assistTaskCheckpoint(e, task) != nil {
					t.Errorf("unexpected start %+v", out)
					return
				}
				switch change {
				case "other-source":
					e.floor = 20401
				case "single", "five", "ten", "twenty":
					add(map[string]int{"single": 2589, "five": 2590, "ten": 2591, "twenty": 2592}[change])
				case "cargo":
					add(2704)
				case "lost-introduction":
					e.inv[letter] = nil
				}
				if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || k.Phase != "unconfirmed" {
					t.Errorf("stale advice %+v", k)
				}
				w.stepJan(e, task)
				if task.state == "running" || e.floor == 3400 || !w.hasItem(e, 13066) || e.char.Gold != janFare {
					t.Error("stale departure")
				}
			})
		})
	}
}
