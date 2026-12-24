package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestNorthKnowledge(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "northguide", 1200, 96, 75)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	check := func(key, phase, next string) {
		t.Helper()
		a := gapEntry(t, w, cl, id, key)
		if !strings.Contains(a.Purpose, next) {
			t.Fatalf("catalog: %s", a.Purpose)
		}
		exChar(w, id, func(e *entity) {
			k := w.questKnowledgeFor(e, key)
			task := &playerAssistTask{plan: activities.Plan{ID: strings.TrimPrefix(key, playerQuestPrefix)}}
			live := w.assistQuestKnowledge(e, task)
			if k == nil || live == nil || k.Phase != phase || !strings.Contains(k.Next, next) || live.Next != k.Next {
				t.Errorf("guide %+v live %+v", k, live)
			}
		})
	}
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		e.setEventNow(9)
		e.setEventNow(10)
		e.setEventDone(11)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[2419]))
	})
	check(mengID, "partial", "霍特尔、柯尔克")
	exChar(w, id, func(e *entity) {
		e.inv = &inventory{}
		e.clearEventNow(10)
		e.clearEvent(11)
		e.setEventDone(12)
		e.setEventDone(10)
		e.setEventNow(9)
		e.setEventNow(11)
		w.addItem(e.inv, w.newItem(g.Items[2420]))
	})
	check(mengID, "partial", "卡坦、柯尔克")
	exChar(w, id, func(e *entity) {
		e.inv = &inventory{}
		e.clearEventNow(9)
		e.clearEventNow(11)
		e.setEventDone(9)
		e.setEventDone(11)
		w.addItem(e.inv, w.newItem(g.Items[2474]))
	})
	check(mengID, "done", "柯奥单人羽毛")
	exChar(w, id, func(e *entity) {
		w.addItem(e.inv, w.newItem(g.Items[1528]))
		if _, block := w.checkReturnHome(e); block != returnHomeCargo {
			t.Error("missing cargo guard")
		} else {
			if k := w.questKnowledgeFor(e, mengID); !strings.Contains(k.Next, block.message()) {
				t.Error(k)
			}
		}
	})
	exChar(w, id, func(e *entity) {
		e.inv = &inventory{}
		e.setEventDone(38)
		w.addItem(e.inv, w.newItem(g.Items[2415]))
	})
	check(mengID, "done", "回萨村寄放")
	exChar(w, id, func(e *entity) {
		w.placeOnFloor(e, 1100, 48, 91, 0)
	})
	check(sadonID, "accept", sadonSteps[sadonBegin])
	exChar(w, id, func(e *entity) { e.setEventNow(13) })
	check(sadonID, "continue", sadonSteps[sadonReplace])
	for i, p := range []sadonPhase{sadonOne, sadonTwo, sadonThree, sadonReturn} {
		exChar(w, id, func(e *entity) { w.addItem(e.inv, w.newItem(g.Items[[]int{2431, 2428, 2429, 2430}[i]])) })
		phase := "continue"
		if p == sadonReturn {
			phase = "submit"
		}
		check(sadonID, phase, sadonSteps[p])
	}
	exChar(w, id, func(e *entity) {
		w.addItem(e.inv, w.newItem(g.Items[2428]))
		if k := w.questKnowledgeFor(e, sadonID); k.Phase != "unconfirmed" || !strings.Contains(k.Next, "多余") {
			t.Error(k)
		}
	})
}

func TestNorthKnowledgeSadonPreparation(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "sadonprep", 1100, 48, 91)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		check := func(phase, next string, level, free, need int) {
			t.Helper()
			a, _ := w.sadonEntry(e)
			if (a.Reason != "") != (phase == "unconfirmed") || a.Reason != "" && a.Reason != next {
				t.Errorf("unexpected script gate for %s: %q", next, a.Reason)
			}
			k := w.questKnowledgeFor(e, sadonID)
			if k == nil || k.Phase != phase || k.Next != next || k.RequiredLevel != level || k.FreeBag != free || k.NeedFree != need {
				t.Errorf("want %s %s level=%d free=%d need=%d, got %+v", phase, next, level, free, need, k)
			}
		}
		fillDispositionBag(e, 3)
		e.char.Level = 15
		check("unconfirmed", "请达到 16 级", 16, 3, 4)
		e.char.Level = 16
		check("unconfirmed", "请至少留 4 格背包", 16, 3, 4)
		fillDispositionBag(e, 4)
		check("accept", sadonSteps[sadonBegin], 16, 4, 4)

		e.setEventNow(13)
		fillDispositionBag(e, 3)
		w.addItem(e.inv, w.newItem(g.Items[2428]))
		check("unconfirmed", "请至少留 3 格背包", 0, 2, 3)
		fillDispositionBag(e, 4)
		w.addItem(e.inv, w.newItem(g.Items[2428]))
		check("continue", sadonSteps[sadonReplace], 0, 3, 3)
		w.addItem(e.inv, w.newItem(g.Items[2431]))
		check("continue", sadonSteps[sadonTwo], 0, 2, 2)
		w.addItem(e.inv, w.newItem(g.Items[2429]))
		check("continue", sadonSteps[sadonThree], 0, 1, 1)
		w.addItem(e.inv, w.newItem(g.Items[2430]))
		check("submit", sadonSteps[sadonReturn], 0, 0, 0)
		e.clearEventNow(13)
		e.setEventDone(13)
		fillDispositionBag(e, 0)
		if k := w.questKnowledgeFor(e, sadonID); k == nil || k.Phase != "done" || k.RequiredLevel != 0 || k.NeedFree != 0 {
			t.Error(k)
		}
	})
}

func TestNorthKnowledgeResident(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "residentguide", 1100, 48, 91)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(_ *entity) {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1100, 48, 91)
		e.char.Level = 70
		r := e.aiActor.resident
		w.placeOnFloor(e, 1200, 96, 75, 0)
		for _, event := range []int{9, 10, 11, 12, 38} {
			e.setEventDone(event)
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2415]))
		r.lastScript, r.lastScriptUntil = mengID, w.now().Add(time.Minute)
		if k := w.currentQuestKnowledge(e); k == nil || !strings.Contains(k.Next, "回萨村寄放") {
			t.Error(k)
		}
		r.lastScriptUntil = w.now()
		if k := w.currentQuestKnowledge(e); k != nil {
			t.Error("old advice", k)
		}
		w.placeOnFloor(e, 1100, 48, 91, 0)
		e.assistTask = &playerAssistTask{plan: activities.Plan{ID: "sadon"}}
		if k := w.currentQuestKnowledge(e); k == nil || k.Phase != "accept" || k.NeedFree != 4 {
			t.Error(k)
		}
		e.setEventNow(13)
		if k := w.currentQuestKnowledge(e); k == nil || k.Next != sadonSteps[sadonReplace] || k.NeedFree != 4 || k.RequiredLevel != 0 {
			t.Error(k)
		}
		fillDispositionBag(e, 3)
		if k := w.currentQuestKnowledge(e); k == nil || k.Phase != "unconfirmed" || k.NeedFree != 4 || k.FreeBag != 3 {
			t.Error(k)
		}
	})
}

func TestNorthKnowledgeLiveLeg(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "kguide", 1400, 71, 77)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		for _, event := range []int{9, 10, 11} {
			e.setEventNow(event)
		}
		for _, id := range []int{2419, 2420, 13052, 13062, 13070} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		a := w.mengEntry(e)
		task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: mengID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: a.GoldBudget})
		if task == nil {
			t.Error(a.Reason)
			return
		}
		w.stepMeng(e, task)
		if k := w.assistQuestKnowledge(e, task); k == nil || k.Next != "归还卡坦保护石" {
			t.Error(k)
		}
		e.inv[residentFreightFeatherItemSlot(e, 2419)] = nil
		if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "unconfirmed" {
			t.Error(k)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
