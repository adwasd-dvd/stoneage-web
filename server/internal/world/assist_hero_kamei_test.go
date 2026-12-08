package world

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestHeroKameiPoleIsSharedAndUsesTheNativeDaytimeMaker(t *testing.T) {
	w, _, _ := setup(t)
	var humanPlan activities.Plan
	var residentReady bool
	var residentLongFlowReady bool
	var makerFound bool
	w.Do(func() {
		var ok bool
		humanPlan, ok = playerAssistPlan("quest:hero-kamei-pole")
		if !ok {
			return
		}
		if err := w.LoadAIActors(t.Context(), 1, 0); err != nil {
			t.Error(err)
			return
		}
		library := filepath.Join(t.TempDir(), "scripts.json")
		if err := os.WriteFile(library, []byte(`{"Version":1,"Programs":[]}`), 0o600); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
			return
		}
		program := w.aiActors.activityScripts[humanPlan.ID]
		residentReady = program != nil
		residentLongFlowReady = w.aiActors.activityScripts["hero-wind-stone"] != nil
		makerFound = w.residentActivityNPC(activities.Route{
			Floor: 2000, At: activities.Point{77, 109}, Action: "exchange", NPC: "sainasu/event/nevent01_2",
		}) != nil
	})
	if humanPlan.ID == "" || !residentReady || !residentLongFlowReady || !makerFound {
		t.Fatalf("the same native micro-script and composed long flow must be available to humans and AI residents and resolve its native maker: plan=%q resident=%v longFlow=%v maker=%v", humanPlan.ID, residentReady, residentLongFlowReady, makerFound)
	}

	state := activities.State{
		Floor: 2000, At: activities.Point{77, 109}, FreeBag: 1,
		TimeSection: 0, HasItem: func(id int) bool { return id == 2569 || id == 2572 },
	}
	step, ok := humanPlan.Next(state)
	if !ok || step.Blocked != "原生制作只在白天开放，请等到白天后继续" {
		t.Fatalf("night-time should preserve the recipe and explain the native restriction: %+v, ok=%v", step, ok)
	}
	state.TimeSection = 2
	step, ok = humanPlan.Next(state)
	if !ok || step.Blocked != "" || step.Target.NPC != "sainasu/event/nevent01_2" {
		t.Fatalf("daytime should enable the original recipe interaction: %+v, ok=%v", step, ok)
	}
}

func TestHeroWindStoneRoutesUseVerifiedNativeWarps(t *testing.T) {
	w, _, game := setup(t)
	plan, ok := playerAssistPlan("quest:hero-wind-stone")
	if !ok {
		t.Fatal("the composed Kamei task should be listed for human players")
	}
	display := playerAssistPlanDisplaySteps(plan)
	if !slices.Contains(display, "制作交付所需的仙人钓竿") || !slices.Contains(display, "  ↳ 白天向钓竿专家提交曼模竿和超级姆依，制作仙人钓竿") {
		t.Fatalf("the human-facing long flow should expand its reusable micro-script in sequence: %v", display)
	}
	for _, want := range []struct {
		floor, x, y, to int
	}{{5533, 29, 11, 500}, {5533, 20, 33, 5535},
		{5535, 6, 11, 5533}, {100, 191, 365, 10001}, {10001, 40, 3, 100},
		{100, 666, 235, 31401}, {31401, 12, 2, 100}} {
		warp, found := game.WarpAt(want.floor, want.x, want.y)
		if !found || warp.ToFloor != want.to {
			t.Fatalf("the shared route must match the native warp %d (%d,%d) -> %d; got %+v, found=%v", want.floor, want.x, want.y, want.to, warp, found)
		}
	}
	step, available := plan.Next(activities.State{
		Floor: 500, At: activities.Point{224, 429},
		HasItem:       func(id int) bool { return id == 18555 },
		EventActive:   func(id int) bool { return id == 64 },
		EventFinished: func(id int) bool { return id == 55 },
	})
	if !available || step.Target.Floor != 500 || step.Target.At != (activities.Point{225, 430}) || step.Target.Action != "gate" || step.Target.To != 5533 {
		t.Fatalf("the human long flow should route to the native Island Army entrance: %+v, available=%v", step, available)
	}
	w.Do(func() {
		n := w.residentActivityNPC(step.Target)
		if n == nil {
			t.Error("missing island guard")
			return
		}
		if cond, _ := data.ArgField(n.npc.Arg, "FREE"); cond != "ITEM=18555" {
			t.Errorf("guard admission condition = %q", cond)
		}
	})

}

func TestHeroWindStoneReissueUsesNativeReward(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "wind-stone-reissue", 5535, 5, 7)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		w.placeOnFloor(e, 5535, 5, 7, e.dir)
		e.setEventNow(64)
		e.setEventDone(57)
		plan, _ := playerAssistPlan("quest:hero-wind-stone")
		if playerAssistNeedsPetConfirmation(e, plan) || len(w.playerAssistSpendItems(e, plan)) != 0 {
			t.Error("replacement should require no pet or item payment")
			return
		}
		step, ok := w.nativeActivityStep(e, plan)
		if !ok || step.Blocked != "" || step.Target.NPC != "poru/team03" {
			t.Errorf("missing native replacement step: %+v", step)
			return
		}
		npc := w.residentActivityNPC(step.Target)
		if npc == nil {
			t.Error("missing native captain")
			return
		}
		w.answerPlayerAssistNPC(e, &playerAssistTask{plan: plan, state: "running"}, step, npc)
		if w.exItemCount(e, 18559) != 1 || !w.nativeActivityComplete(e, plan) {
			t.Error("captain did not replace the missing stone")
		}
	})
}

func TestHeroWindStoneHandInProtectsOtherKamei(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "wind-kamei-hand-in", 5535, 5, 7)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		w.placeOnFloor(e, 5535, 5, 7, e.dir)
		e.setEventNow(64)
		e.setEventNow(57)
		e.setEventDone(55)
		e.setEventDone(68)
		w.addItem(e.inv, w.newItem(game.Items[2432]))
		pet := w.petFromEnemy(game.Battle.Enemies[1482])
		pet.Level = 33
		w.addPet(e, pet)
		other := *pet
		slot := w.addPet(e, &other)
		plan, _ := playerAssistPlan("quest:hero-wind-stone")
		step, ok := w.nativeActivityStep(e, plan)
		if !ok || step.Blocked == "" {
			t.Errorf("ambiguous Kamei hand-in: %+v", step)
			return
		}
		e.pets.Pets[slot] = nil
		step, ok = w.nativeActivityStep(e, plan)
		npc := w.residentActivityNPC(step.Target)
		if !ok || step.Blocked != "" || npc == nil {
			t.Errorf("expected captain hand-in: %+v", step)
			return
		}
		w.answerPlayerAssistNPC(e, &playerAssistTask{plan: plan, state: "running"}, step, npc)
		if !e.eventDone(57) || w.hasItem(e, 2432) || !w.hasItem(e, 18559) || hasSingleHeroPetToHandIn(e, "PET=33-721", 1482) {
			t.Error("native captain did not settle the Kamei and rod exchange")
		}
	})
}

func TestHeroWindStoneRecruitmentStartsKameiTraining(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "wind-kamei-recruit", 5533, 38, 40)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		w.placeOnFloor(e, 5533, 38, 40, e.dir)
		e.setEventNow(64)
		e.setEventNow(68)
		e.setEventDone(55)
		plan, _ := playerAssistPlan("quest:hero-wind-stone")
		step, ok := w.nativeActivityStep(e, plan)
		npc := w.residentActivityNPC(step.Target)
		if !ok || npc == nil || step.Target.NPC != "poru/mary05" {
			t.Errorf("missing recruitment step: %+v", step)
			return
		}
		w.answerPlayerAssistNPC(e, &playerAssistTask{plan: plan, state: "running"}, step, npc)
		step, ok = w.nativeActivityStep(e, plan)
		if !e.eventDone(68) || e.eventNow(68) || !e.eventNow(57) || !ok || step.Blocked != "" || step.Task != "在萨伊那斯野外训练加美到 13 级" || step.Target.To != 500 {
			t.Errorf("recruitment did not advance to Kamei training: %+v", step)
		}
	})
}
