package world

import (
	"log/slog"
	"path/filepath"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"strings"
	"testing"
	"time"
)

func equipCedarTraveller(t *testing.T, w *World, e *entity) {
	equipGemTraveller(t, w, e)
	for i, it := range e.inv {
		if it != nil && (it.ID == 13065 || it.ID == 13064 || it.ID == 13062 || it.ID == 1507 && w.countItem(e, 1507) > 5) {
			e.inv[i] = nil
		}
	}
}

func prepareCedar(t *testing.T, w *World, e *entity) {
	equipCedarTraveller(t, w, e)
	for _, id := range []int{2478, 2484} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
}
func cedarEnd(t *testing.T, w *World, e *entity) {
	if e.floor != 3000 || w.countItem(e, 2481) != 1 || e.char.Gold != 70000 || w.hasItem(e, 2468) || w.hasItem(e, 2478) || !w.hasItem(e, 2484) {
		t.Errorf("end %d bracelet %d gold %d wood %d permit %d", e.floor, w.countItem(e, 2481), e.char.Gold, w.countItem(e, 2468), w.countItem(e, 2478))
	}
	if w.cedarEntry(e).Reason == "" {
		t.Error("repeat")
	}
}
func cedarStart(t *testing.T, w *World, e *entity) bool {
	a := w.cedarEntry(e)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != cedarID || !w.runResidentScoredAction(e, bid) {
			t.Errorf("bid %+v", bid)
			return false
		}
	} else {
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: []int{2478}}); task != nil {
			t.Error("partial confirmation")
			return false
		}
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
			t.Error(out)
			return false
		}
	}
	return true
}

func TestCedarLogin(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "cedar", 3000, 113, 69)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		prepareCedar(t, w, e)
		if cedarStart(t, w, e) {
			runCedarUntil(t, w, e, 6)
		}
	})
	if w.Panics() != 0 || t.Failed() {
		t.Fatal("start")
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
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != cedarID || cp.State != "checkpoint" {
		t.Fatalf("checkpoint %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 2468) != 6 {
			t.Error("resume")
			return
		}
		runGemTest(t, w, e, 0)
		cedarEnd(t, w, e)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestCedarResident(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "cedar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, until := range []int{7, 14, 0, 0} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			prepareCedar(t, w, w.placeAIActor(p, 3000, 113, 69))
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing resident")
		}
		if i == 3 {
			cedarEnd(t, w, e)
			return
		}
		if i == 0 {
			if _, v := w.residentCedar(e); v <= 0 {
				t.Fatal("permit not usable")
			}
			for _, event := range []int{56, 64, 67} {
				e.setEventNow(event)
				if k := w.questKnowledgeFor(e, cedarID); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "留证") {
					t.Fatalf("hero protection %+v", k)
				}
				if _, v := w.residentCedar(e); v > 0 {
					t.Fatal("spent hero permit", event)
				}
				e.clearEventNow(event)
			}
		}
		if !cedarStart(t, w, e) {
			return
		}
		if k := w.currentQuestKnowledge(e); k == nil || k.NeedFree != 14-w.countItem(e, 2468) || (k.Phase == "submit") != (i == 2) {
			t.Fatalf("resident stage %d: %+v", i, k)
		}
		if until > 0 {
			runCedarUntil(t, w, e, until)
		} else {
			runGemTest(t, w, e, 0)
		}
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && cedarReserved(it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatal("unprotected material")
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}
func TestCedarGuards(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "cedar-guard", 3000, 113, 69)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		prepareCedar(t, w, e)
		for _, id := range []int{2467, 2478} {
			slot := -1
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				if e.inv[i] == nil {
					slot = i
					break
				}
			}
			e.inv[slot] = w.newItem(g.Items[id])
			if w.cedarEntry(e).Reason == "" {
				t.Error("extras", id)
			}
			if id == 2467 {
				if k := w.questKnowledgeFor(e, cedarID); k == nil || !strings.Contains(k.Next, "介绍信") {
					t.Errorf("unsafe letter %+v", k)
				}
			}
			e.inv[slot] = nil
		}
		e.char.Gold = maxGold(e.char.Trans) - cedarPay
		if w.cedarEntry(e).Reason == "" {
			t.Error("gold")
		}
		e.char.Gold = 50000
		for range 7 {
			w.addItem(e.inv, w.newItem(g.Items[2468]))
		}
		probe, bag := *e, *e.inv
		probe.inv = &bag
		for n := w.freeBagSlots(&probe) - 5; n > 0; n-- {
			w.addItem(probe.inv, w.newItem(g.Items[1206]))
		}
		if a := w.cedarEntry(&probe); !strings.Contains(a.Reason, "还差 2 格") || !strings.Contains(a.Steps[0], "7/14") {
			t.Errorf("space %+v", a)
		}
		before := w.questKnowledgeFor(e, cedarID)
		if before == nil || before.NeedFree != 7 || before.Phase != "collect" {
			t.Errorf("collect %+v", before)
		}
		for range 7 {
			w.addItem(e.inv, w.newItem(g.Items[2468]))
		}
		if !cedarStart(t, w, e) {
			return
		}
		task := e.assistTask
		ready := w.assistHelpPlan(e, task)
		if k := ready.QuestKnowledge; k == nil || k.Phase != "submit" || !strings.Contains(k.Next, "许可证") {
			t.Errorf("exchange %+v", k)
		}
		w.addItem(e.inv, w.newItem(g.Items[2468]))
		if ready.matches(w.assistHelpPlan(e, task)) {
			t.Error("stale exchange")
		}
		w.stepCedar(e, task)
		if task.state != "stopped" || w.countItem(e, 2468) != 15 || !w.hasItem(e, 2478) {
			t.Error("excess wood")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// Do not let the automatic reply select the native 13-piece payout if
// wood disappears or the bag fills while travelling back to the merchant.
func TestCedarSettlement(t *testing.T) {
	for _, mode := range []string{"full", "short", "storage", "letter", "gold", "party"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "cedar-delivery", 3000, 113, 69)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				prepareCedar(t, w, e)
				for range 14 {
					w.addItem(e.inv, w.newItem(g.Items[2468]))
				}
				fill := func() {
					for i := data.EquipSlots; i < data.ItemSlots; i++ {
						if e.inv[i] == nil {
							e.inv[i] = w.newItem(g.Items[1507])
						}
					}
				}
				if mode == "full" {
					fill()
				}
				if !cedarStart(t, w, e) {
					return
				}
				task := e.assistTask
				switch mode {
				case "full":
					runGemTest(t, w, e, 0)
					cedarEnd(t, w, e)
					return
				case "short", "storage":
					for i, it := range e.inv {
						if it != nil && it.ID == 2468 {
							e.inv[i] = nil
							break
						}
					}
					if mode == "storage" {
						fill()
					}
				case "letter":
					w.addItem(e.inv, w.newItem(g.Items[2467]))
				case "gold":
					e.char.Gold = maxGold(e.char.Trans) - cedarPay
				case "party":
					e.party = &party{}
				}
				gold, n := e.char.Gold, w.countItem(e, 2468)
				w.stepCedar(e, task)
				if task.state != "stopped" || gold != e.char.Gold || !w.hasItem(e, 2478) || n != w.countItem(e, 2468) || w.hasItem(e, 2481) || mode == "letter" && !w.hasItem(e, 2467) {
					t.Errorf("unexpected hand-in %+v", task.result())
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

// The short route must leave a real permit for a separate, confirmed choice.
func TestCedarAfterForestryPermit(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "cedar-permit", 3300, 60, 74)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipCedarTraveller(t, w, e)
		for _, def := range w.game.Items {
			if playerFeatherFits(e, def, 3000) {
				w.addItem(e.inv, w.newItem(def))
				break
			}
		}
		if w.hasItem(e, 2478) || w.hasItem(e, 2468) {
			t.Error("unexpected starting materials")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:forestry-permit", ConfirmTicket: true})
	exChar(w, id, func(e *entity) {
		if k := w.questKnowledgeFor(e, "quest:forestry-permit"); k == nil || !strings.Contains(k.Next, "巴尔") {
			t.Errorf("accept %+v", k)
		}
		rate, clock, now := w.Rules.EncounterRate, w.now, w.now()
		defer func() { w.Rules.EncounterRate, w.now = rate, clock }()
		w.Rules.EncounterRate = 0
		w.now = func() time.Time { return now }
		for i := 0; i < 6000 && e.assistTask != nil && e.assistTask.state == "running"; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if k := w.questKnowledgeFor(e, "forestry-permit"); k == nil || k.Phase != "done" || !strings.Contains(k.Next, "涛之圣石") {
			t.Errorf("permit %+v", k)
		}
		if e.floor != 3000 || w.countItem(e, 2478) != 1 || w.hasItem(e, 2467) || w.hasItem(e, 2468) || !e.eventDone(18) || !e.eventDone(19) || e.assistTask != nil {
			t.Errorf("permit stop floor=%d permit=%d task=%v", e.floor, w.countItem(e, 2478), e.assistTask != nil)
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("permit")
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(row, cl)
	a := gapEntry(t, w, cl, id, cedarID)
	if a.Reason != "" {
		t.Fatal(a.Reason)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: cedarID, Action: "start"})
	exChar(w, id, func(e *entity) {
		if e.assistTask != nil || w.countItem(e, 2478) != 1 {
			t.Error("unconfirmed hand-in")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: cedarID, Action: "start", ConfirmItems: a.MaterialIDs})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil {
			t.Error("confirmed task not started")
			return
		}
		gold := e.char.Gold
		runGemTest(t, w, e, 0)
		if e.floor != 3000 || w.countItem(e, 2481) != 1 || w.hasItem(e, 2478) || w.hasItem(e, 2468) || e.char.Gold != gold+20000 {
			t.Errorf("hand-in floor=%d permit=%d wood=%d bracelet=%d gold delta=%d", e.floor, w.countItem(e, 2478), w.countItem(e, 2468), w.countItem(e, 2481), e.char.Gold-gold)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
