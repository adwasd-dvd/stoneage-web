package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestNativeGuideCatalog(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "guide-catalog")
	w.Do(func() {
		player := w.players[id]
		resident := contractTestResident(t, w, 2000, 48, 48)
		for _, e := range []*entity{player, resident} {
			e.char.Level = 100
			for _, p := range residentActivities {
				k := w.assistQuestKnowledge(e, &playerAssistTask{plan: p})
				if k == nil || k.Phase == "" || k.summary() == "" {
					t.Errorf("missing %s resident=%t %+v", p.ID, isResident(e), k)
					continue
				}
				if !classicGuidePlan(p.ID) {
					continue
				}
				run := w.newResidentScriptRun(e, &activities.Script{ID: "native-" + p.ID, Code: [][]string{{"activity", p.ID}}}, time.Hour)
				h, ok := w.interpreterPlan(e, run)
				if !ok || h.QuestKnowledge == nil || *k != *h.QuestKnowledge || !slices.Equal(h.Options, []string{"keep", "check"}) {
					t.Errorf("unexpected options or knowledge for %s %+v %+v", p.ID, k, h.QuestKnowledge)
				}
				run.activityID = "goaya"
				if p.ID != "goaya" {
					if _, ok := w.interpreterPlan(e, run); ok {
						t.Error("accepted mismatched", p.ID)
					}
				}
			}
			if w.questKnowledgeFor(e, "dream-deliver-4") != nil {
				t.Error("unreviewed activity")
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestNativeGuideGaps(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "guide-gaps")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 100
		e.inv = &inventory{}
		check := func(id, phase, want string) {
			t.Helper()
			if k := w.questKnowledgeFor(e, id); k == nil || k.Phase != phase || !strings.Contains(k.summary(), want) {
				t.Errorf("%s want %s %s, got %+v", id, phase, want, k)
			}
		}
		w.placeOnFloor(e, 31603, 49, 25, 0)
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[19625])
		}
		check("compass-guardians", "unconfirmed", "空位")
		for i := range 4 {
			e.inv[data.EquipSlots+i] = w.newItem(w.game.Items[2528+i])
		}
		e.inv[data.ItemSlots-1] = w.newItem(w.game.Items[2528])
		check("compass-guardians", "unconfirmed", "只携带一枚")
		if w.countItem(e, 2528) != 2 {
			t.Error("consumed gems")
		}
		w.placeOnFloor(e, 31610, 10, 10, 0)
		check("compass-summit", "done", "十楼")
		e.inv = &inventory{}
		e.setEventDone(4)
		e.setEventNow(32)
		check("dream-deliver-1", "unconfirmed", "先见之光")
		e.setEventDone(2)
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		check(shellFlowerPlan, "done", "反向")
		w.placeOnFloor(e, 31706, 32, 5, 0)
		e.setEventDone(28)
		e.setEventNow(31)
		w.addItem(e.inv, w.newItem(w.game.Items[2517]))
		p, _ := playerAssistPlan("quest:five-brothers")
		e.assistTask = &playerAssistTask{plan: p}
		k := w.currentQuestKnowledge(e)
		if k == nil || !strings.Contains(k.Next, "菜单") {
			t.Error(k)
		}
		e.assistTask.fiveBrothersReward = 2
		if k := w.currentQuestKnowledge(e); k == nil || !strings.Contains(k.Next, fiveBrothersRewards[1].pet) {
			t.Error(k)
		}
		if !w.hasItem(e, 2517) {
			t.Error("consumed crystal")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestNativeGuideDreamOrder(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "guide-order")
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		w.placeOnFloor(e, 6000, 38, 79, 0)
		e.setEventDone(4)
		e.setEventNow(32)
		for _, name := range []string{"dream-light", "dream-deliver-1", "dream-deliver-2"} {
			if k := w.questKnowledgeFor(e, name); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "魅力") {
				t.Error(name, k)
			}
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2603]))
		p, _ := playerAssistPlan("quest:dream-deliver-2")
		k := w.questKnowledgeFor(e, p.ID)
		if k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "选择第1次送信") || k.Next != w.playerAssistUnavailable(e, p) {
			t.Error(k)
		}
		if k := w.questKnowledgeFor(e, "dream-light"); k == nil || k.Phase != "done" {
			t.Error(k)
		}
		if !e.eventNow(32) || w.countItem(e, 2603) != 1 {
			t.Error("changed order")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
