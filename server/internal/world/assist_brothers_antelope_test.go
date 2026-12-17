package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func claimBeforeAntelope(t *testing.T, w *World, e *entity) fiveBrothersReward {
	t.Helper()
	plan, _ := playerAssistPlan("quest:five-brothers")
	e.setEventDone(28)
	e.setEventNow(31)
	w.addItem(e.inv, w.newItem(w.game.Items[2517]))
	if a, _ := w.antelopePlan(e); a.Reason == "" {
		t.Error("unclaimed crystal")
	}
	chosen := fiveBrothersRewards[2]
	if isResident(e) {
		chosen = w.residentFiveBrothersReward(e)
		// A pre-exchange decision normally outlives the NPC interaction.
		r := e.aiActor.resident
		r.nextIntent = w.now().Add(30 * time.Second)
		r.intent.Until = r.nextIntent
		for range 40 {
			if e.eventDone(31) {
				break
			}
			step, ok := w.residentActivityStep(e, plan)
			e.stepTokens = StepBurst
			if !ok || step.Blocked != "" || !w.executeResidentActivity(e, plan, step) {
				t.Errorf("claim %+v", step)
				return chosen
			}
		}
	} else {
		task := &playerAssistTask{plan: plan, state: "running"}
		e.assistTask = task
		w.stepPlayerAssistTask(e, task)
		w.npcWindowReply(int(e.char.ID), 0, fiveBrothersRewardSeq, 0, "3")
		w.npcWindowReply(int(e.char.ID), 0, fiveBrothersConfirmSeq, BtnYes, "")
		w.stepPlayerAssistTask(e, task)
		w.stepPlayerAssistTask(e, task)
	}
	t.Logf("reward %s %d", chosen.pet, chosen.item)
	checkBrothersPrize(t, w, e, chosen)
	if e.floor != 31706 {
		t.Errorf("reward floor %d", e.floor)
	}
	return chosen
}
func checkBrothersPrize(t *testing.T, w *World, e *entity, reward fiveBrothersReward) {
	t.Helper()
	got, ok := residentBrothersProof(e)
	if !ok || got != reward || !e.eventDone(31) || w.hasItem(e, 2517) || !slices.ContainsFunc(e.pets.Pets[:], func(p *Pet) bool { return p != nil && p.TempNo == reward.petTemplate }) {
		t.Errorf("lost prize %s got %s %v %v", reward.pet, got.pet, e.eventDone(31), e.eventNow(31))
	}
}

func TestAntelopeBrothersGuards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "brothers-gate", 31706, 20, 5)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		e.setEventDone(31)
		if a, _ := w.antelopePlan(e); a.Reason == "" {
			t.Error("no Danna feather")
		}
		w.addItem(e.inv, w.newItem(g.Items[13047]))
		a, m := w.antelopePlan(e)
		if m == nil || a.GoldBudget != 2000 || !slices.Equal(a.MaterialIDs, []int{13047, 13065, 13067, 2548, 13065, 2547}) {
			t.Errorf("offer %s %v %d", a.Reason, a.MaterialIDs, a.GoldBudget)
			return
		}
		cmd := proto.AssistTaskControl{ID: antelopeID, ConfirmGold: true, GoldLimit: 2000, ConfirmItems: a.MaterialIDs[1:]}
		if task, _ := w.startAssistTask(e, cmd); task != nil {
			t.Error("missing consent")
			return
		}
		cmd.ConfirmItems = a.MaterialIDs
		task, out := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(out)
			return
		}
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("saved departure")
		}
		w.addItem(e.inv, w.newItem(g.Items[2609]))
		w.stepAntelope(e, task)
		if e.floor != 31706 || !w.hasItem(e, 13047) || e.char.Gold != 50000 || task.state != "stopped" {
			t.Error("flew with cargo")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// Let the native NPC cooldown and the normal resident scheduler run.
func startAfterBrothers(t *testing.T, w *World, e *entity) bool {
	clock := w.now
	now := clock()
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	for range 15 {
		now = now.Add(800 * time.Millisecond)
		e.stepTokens = 2
		w.stepAIResident(e)
		if e.assistTask != nil && e.assistTask.start.ID == antelopeID && residentSelectedBid(e.aiActor.resident.intent).Quest == antelopeID {
			return true
		}
	}
	t.Errorf("resident floor=%d goal=%s selected=%s", e.floor, e.aiActor.goal, residentSelectedBid(e.aiActor.resident.intent).Quest)
	return false
}

func TestAntelopeBrothersLanding(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "brothers-land", 31706, 20, 5)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var prize fiveBrothersReward
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		prize = claimBeforeAntelope(t, w, e)
		w.addItem(e.inv, w.newItem(g.Items[13047]))
		if t.Failed() || !antelopeStart(t, w, e) {
			return
		}
		w.stepAntelope(e, e.assistTask)
		if e.floor != 5106 || e.x != 20 || e.y != 36 || w.hasItem(e, 13047) || w.assistTaskCheckpoint(e, e.assistTask) == nil {
			t.Errorf("landing %d %d %d", e.floor, e.x, e.y)
		}
	})
	if w.Panics() != 0 || t.Failed() {
		t.Fatal("flight")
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
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != antelopeID {
		t.Fatalf("offer %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if task := e.assistTask; task == nil || task.resumed == nil || task.goldRemaining != 2000 || !slices.Equal(task.start.ConfirmItems, []int{13065, 13067, 2548, 13065, 2547}) {
			t.Error("stale authorization")
			return
		}
		runGemTest(t, w, e, 0)
		antelopeEndGold(t, w, e, 48000)
		checkBrothersPrize(t, w, e, prize)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
