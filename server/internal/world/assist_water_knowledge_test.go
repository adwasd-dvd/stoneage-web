package world

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScriptHelpNativeWater(t *testing.T) {
	w, _, game := setup(t)
	var m scriptHelpModel
	var e *entity
	var run *residentScriptRun
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e = w.placeAIActor(p, 5532, 31, 14)
		e.char.Level = 80
		e.setEventNow(55)
		e.setEventNow(64)
		e.setEventDone(63)
		ruu := w.petFromEnemy(game.Battle.Enemies[1483])
		ruu.Level = 30
		w.addPet(e, ruu)
		for range 2 {
			w.addItem(e.inv, w.newItem(game.Items[2474]))
		}
		w.aiActors.workLedger = residentLedgerOn
		w.EnableResidentLedgerModel()
		p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
		m = useTestScriptHelp(w, t.Context())
		run = w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
		p.resident.script = run
		if plan, ok := w.interpreterPlan(e, run); !ok || plan.QuestKnowledge == nil {
			t.Error("no gate diagnosis for duplicate certificates")
			return
		}
		for range residentScriptRetries {
			w.executeResidentScriptLine(e, run, "activity", []string{heroWaterStonePlan})
		}
	})
	if t.Failed() {
		return
	}
	facts := nextScriptHelpFacts(t, m)
	if facts.QuestKnowledge == nil || !strings.Contains(facts.QuestKnowledge.Next, "只携带一份采石鉴定书") || !slices.Equal(facts.Options, []string{"keep", "check"}) {
		t.Fatalf("%+v %+v", facts, facts.QuestKnowledge)
	}
	m.reply <- `{"goal":"check"}`
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		w.stepResidentScript(e)
		stats := w.aiActors.scriptHelp.Resident
		if stats.Handback != 1 || stats.Executed != 0 || run.pc != 0 || w.countItem(e, 2474) != 2 || e.eventDone(55) {
			t.Errorf("unsafe handback %+v", stats)
		}
	})
}

func TestScriptHelpWaterPlayer(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "water-help", 5537, 4, 6)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 80
		e.setEventNow(64)
		e.setEventNow(56)
		w.addItem(e.inv, w.newItem(game.Items[18554]))
		w.addItem(e.inv, w.newItem(game.Items[2478]))
		dio := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
		dio.Level = 30
		w.addPet(e, dio)
		plan, _ := playerAssistPlan("quest:hero-water-stone")
		task := &playerAssistTask{plan: plan}
		guide := func() *questKnowledge { return w.assistQuestKnowledge(e, task) }
		if k := guide(); k == nil || k.Phase != "submit" || !strings.Contains(k.Next, "迪欧") || !strings.Contains(k.Next, "米兰达") {
			t.Errorf("hand in %+v", k)
		}
		other := *dio
		other.EnemyID = 0
		w.addPet(e, &other)
		if k := guide(); k == nil || !strings.Contains(k.Next, "只携带一只") {
			t.Errorf("duplicate %+v", k)
		}
		if e.eventDone(56) || w.countItem(e, 2478) != 1 {
			t.Error("diagnosis consumed a permit")
		}
		e.setEventDone(56)
		if k := guide(); k == nil || k.Phase != "done" || !strings.Contains(k.Next, "补领") {
			t.Errorf("reclaim %+v", k)
		}
		w.addItem(e.inv, w.newItem(game.Items[18557]))
		if k := guide(); k == nil || strings.Contains(k.Next, "补领") {
			t.Errorf("already held %+v", k)
		}
	})
}

func TestResidentGuideWaterStone(t *testing.T) {
	b := new(AIActorBrain)
	for _, q := range []string{"办完采伐许可证后，涛之圣石怎么领", "涛之圣石怎么拿"} {
		hits := b.QueryGuide(q)
		if len(hits) != 1 || hits[0].Excerpt != waterStoneGuide {
			t.Error(hits)
		}
	}
	if hits := b.QueryGuide("涛之圣石要的采伐许可证怎么领"); len(hits) != 1 || hits[0].Excerpt != permitGuide {
		t.Error(hits)
	}
}

func TestScriptHelpWaterPermit(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "water-permit", 3000, 114, 70)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 80
		e.setEventNow(64)
		e.setEventNow(56)
		w.addItem(e.inv, w.newItem(game.Items[18554]))
		w.addItem(e.inv, w.newItem(game.Items[2467]))
		dio := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
		dio.Level = 30
		w.addPet(e, dio)
		if k := w.questKnowledgeFor(e, heroWaterStonePlan); k == nil || !strings.Contains(k.Next, "赛尚") || !strings.Contains(k.Next, "米兰达") || strings.Contains(k.Next, "交出任务宠") {
			t.Errorf("permit %+v", k)
		}
	})
}
