package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestHeroKnowledgeShared(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "hero-help", 2000, 48, 47)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 80
		for _, id := range []string{"hero-shell", "hero-island-entry", heroIslandRescuePlan, heroWaterStonePlan, heroKameiPolePlan, heroWindStonePlan, heroFireStonePlan, heroFourStonesPlan} {
			p, ok := playerAssistPlan(playerQuestPrefix + id)
			if !ok {
				t.Error(id)
				continue
			}
			k := w.assistQuestKnowledge(e, &playerAssistTask{plan: p})
			run := w.newResidentScriptRun(e, &activities.Script{ID: "native-" + id, Code: [][]string{{"activity", id}}}, time.Hour)
			h, ok := w.interpreterPlan(e, run)
			if !ok || k == nil || h.QuestKnowledge == nil || *k != *h.QuestKnowledge || k.Quest != p.Title || k.Next == "" || !slices.Equal(h.Options, []string{"keep", "check"}) {
				t.Errorf("%s: %+v resident %+v", id, k, h.QuestKnowledge)
			}
			run.activityID = "hero-unknown"
			if _, ok := w.interpreterPlan(e, run); ok {
				t.Error("wrong stage", id)
			}
		}
		e.setEventDone(63)
		e.setEventNow(64)
		e.setEventDone(55)
		e.setEventDone(56)
		p, ok := w.nextHeroCampaignPlan(e)
		if !ok || p.ID != "hero-campaign-reclaim-18556" {
			t.Error(p.ID)
			return
		}
		task := &playerAssistTask{plan: p, heroCampaign: true}
		if k := w.assistQuestKnowledge(e, task); k == nil || !strings.Contains(k.Quest, "岩之圣石") {
			t.Error(k)
		}
		if k := w.questKnowledgeFor(e, heroFourStonesPlan); k == nil || !strings.Contains(k.Next, "缺岩之圣石、涛之圣石、炎之圣石、岚之圣石") {
			t.Error(k)
		}
		e.setEventDone(64)
		if w.assistQuestKnowledge(e, task) != nil {
			t.Error("stale campaign")
		}
		if _, ok := w.interpreterPlan(e, w.newResidentScriptRun(e, &residentHeroFourStonesScript, time.Hour)); ok {
			t.Error("completed")
		}
	})
}

func TestHeroKnowledgeDuplicates(t *testing.T) {
	for _, item := range []int{2432, 18561, 18562} {
		w, db, g := setup(t)
		c := newChar(t, db, "hero-duplicate", 2000, 48, 47)
		w.Enter(c, &fakeClient{})
		w.Do(func() {
			e := w.players[int(c.ID)]
			e.char.Level = 80
			e.setEventDone(63)
			e.setEventNow(64)
			id, want := heroFireStonePlan, "钥匙"
			if item == 2432 {
				id, want = heroWindStonePlan, "仙人钓竿"
				w.placeOnFloor(e, 5535, 5, 7, e.dir)
				e.setEventNow(57)
				e.setEventDone(55)
				e.setEventDone(68)
				pet := w.petFromEnemy(g.Battle.Enemies[1482])
				pet.Level = 33
				w.addPet(e, pet)
			} else {
				w.placeOnFloor(e, 5541, 44, 8, e.dir)
			}
			w.addItem(e.inv, w.newItem(g.Items[item]))
			if k := w.questKnowledgeFor(e, id); k == nil || k.Phase == "unconfirmed" || !strings.Contains(k.Next, want) {
				t.Errorf("one %d %+v", item, k)
			}
			w.addItem(e.inv, w.newItem(g.Items[item]))
			if k := w.questKnowledgeFor(e, id); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "只携带") || w.countItem(e, item) != 2 {
				t.Errorf("two %d %+v", item, k)
			}
		})
	}
}

func TestHeroGuideQueries(t *testing.T) {
	b := &AIActorBrain{}
	for q, want := range map[string]string{"岚之圣石怎么拿": "33级", "炎之圣石去哪领": "考古家", "仙人钓竿": "白天", "英雄岛入岛": "黑乌力", "不可思议的贝壳": "弥生", "四圣石交付": "萨姆吉尔"} {
		if h := b.QueryGuide(q); len(h) != 1 || !strings.Contains(h[0].Excerpt, want) {
			t.Error(q, h)
		}
	}
}

func TestHeroHelpMultipleStages(t *testing.T) {
	b := &AIActorBrain{}
	for _, q := range []string{"已有岚之圣石，炎之圣石怎么拿", "已有炎之圣石，岚之圣石怎么拿", "有仙人钓竿，涛之圣石怎么领", "涛之圣石怎么拿，四圣石委托怎么接", "四圣石委托怎么接，涛之圣石怎么拿"} {
		hits := b.QueryGuide(q)
		if len(hits) != 2 || hits[0].Section == hits[1].Section {
			t.Error(q, hits)
		}
	}
}

func TestHeroFireKeyApprovalChanged(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "changed-key", 5541, 44, 8)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		w.placeOnFloor(e, 5541, 44, 8, e.dir)
		e.char.Level = 80
		e.setEventDone(63)
		e.setEventNow(64)
		w.addItem(e.inv, w.newItem(g.Items[18562]))
		p, _ := playerAssistPlan(playerQuestPrefix + heroFireStonePlan)
		step, ok := w.nativeActivityStep(e, p)
		if !ok || step.Target.NPC != "poru/mary12" || step.Blocked != "" {
			t.Error(step)
			return
		}
		task := &playerAssistTask{state: "running", plan: p}
		task.start.ID = playerQuestPrefix + p.ID
		task.start.ConfirmItems = []int{18561}
		e.assistTask = task
		w.answerPlayerAssistNPC(e, task, step, w.residentActivityNPC(step.Target))
		if task.state != "paused" || task.reason != assistReasonConfirmation || !w.hasItem(e, 18562) || w.hasItem(e, 18558) {
			t.Error("new key must require fresh approval")
		}
	})
}
