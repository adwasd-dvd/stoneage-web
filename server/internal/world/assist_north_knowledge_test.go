package world

import (
	"sa/server/internal/activities"
	"strings"
	"testing"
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
		e.assistTask = &playerAssistTask{plan: activities.Plan{ID: "sadon"}}
		if k := w.currentQuestKnowledge(e); k == nil || k.Phase != "accept" || k.NeedFree != 4 {
			t.Error(k)
		}
		e.setEventNow(13)
		if k := w.currentQuestKnowledge(e); k == nil || k.Next != sadonSteps[sadonReplace] {
			t.Error(k)
		}
	})
}
