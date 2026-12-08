package world

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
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
		if w.countItem(e, 18559) != 1 || !w.nativeActivityComplete(e, plan) {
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

func TestPlayerResumesKameiPracticeAfterRestoringHealth(t *testing.T) {
	w, db, game := setup(t)
	const floor, x, y = 31401, 48, 31
	c := newChar(t, db, "wind-kamei-recovery", floor, x, y)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var pet *Pet
	var petSlot int
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Charm = 80, 100
		e.char.HP, _ = w.maxHPMP(e)
		e.setEventNow(64)
		e.setEventNow(57)
		e.setEventDone(55)
		e.setEventDone(68)
		pet = w.petFromEnemy(game.Battle.Enemies[1482])
		pet.Level, pet.HP = 32, 1
		petSlot = w.addPet(e, pet)
	})
	if petSlot < 0 {
		t.Fatal("no space for the Kamei fixture")
	}
	start := proto.AssistTaskControl{
		ID: "quest:hero-wind-stone", Action: "start", ConfirmPet: true,
		ConfirmItems: []int{2432, 2569, 2572}, ConfirmTicket: true,
	}
	w.AssistTaskControl(id, start)
	var medicineSlot int
	w.Do(func() {
		w.tickPlayerAssistTasks()
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.state != "paused" || !strings.Contains(task.detail, "体力不足") ||
			e.fight != nil || e.floor != floor || e.x != x || e.y != y ||
			!e.eventNow(57) || !slices.Contains(e.pets.Pets[:], pet) {
			t.Error("missing safe pause at the current practice point with the quest and pet intact")
			return
		}
		medicineSlot = w.addItem(e.inv, w.newItem(game.Items[12531]))
		if medicineSlot < 0 {
			t.Error("no space for the supplied recovery item")
		}
	})
	if t.Failed() {
		return
	}
	w.ItemUse(id, medicineSlot, petSlot+1)
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: start.ID, Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		if pet.HP*2 < w.petMaxHP(pet) || e.inv[medicineSlot] != nil {
			t.Error("the native recovery item did not heal the pet and leave the bag")
			return
		}
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 180 {
			if e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.fight == nil || e.fight.room.practiceArea == nil || e.fight.room.practiceArea.Index != 337 ||
			w.petAt(e, e.fight.pet) != pet {
			t.Error("the resumed assistant did not enter the native sea encounter with the same Kamei")
		}
	})
}

func TestPlayerTrainsRecruitedKameiAndReceivesWindStone(t *testing.T) {
	replayHeroKamei(t, false, "")
}

func TestResidentTrainsRecruitedKameiAndReceivesWindStone(t *testing.T) {
	book := replayHeroKamei(t, true, "")
	if !t.Failed() {
		t.Run("player-reuses-resident-practice", func(t *testing.T) {
			replayHeroKamei(t, false, book)
		})
	}
}

func replayHeroKamei(t *testing.T, resident bool, book string) string {
	t.Helper()
	w, db, game := setup(t)
	if book != "" {
		if err := db.PutKV(t.Context(), learnedJourneyKey(1), book); err != nil {
			t.Fatal(err)
		}
		w.Do(func() { w.LoadAssistJourneys(1) })
	}
	var e *entity
	var id int
	if !resident {
		c := newChar(t, db, "hero-kamei-replay", 5535, 5, 7)
		w.Enter(c, &fakeClient{})
		id = int(c.ID)
	}
	w.Do(func() {
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			w.RecordAIHistory = true
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5535, 5, 7)
		} else {
			e = w.players[id]
		}
		w.Rules.ShareExp = true
		w.rnd = rand.New(rand.NewPCG(61, 13))
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 80, 160, 240, 240, 240
		e.char.Luck, e.char.Charm = 5, 100
		e.char.HP, _ = w.maxHPMP(e)
		e.assist.medicine, e.assist.healHP, e.assist.petHP = true, 65, 65
		e.setEventNow(64)
		e.setEventDone(55)
		for _, item := range []int{2414, 18555, 2569, 2572} {
			w.addItem(e.inv, w.newItem(game.Items[item]))
		}
		for range 35 {
			w.addItem(e.inv, w.newItem(game.Items[12531]))
		}
		for _, floor := range []int{1000, 2000} {
			for _, item := range game.Items {
				if playerFeatherFits(e, item, floor) {
					w.addItem(e.inv, w.newItem(item))
					break
				}
			}
		}
	})
	if t.Failed() {
		return ""
	}
	if !resident {
		w.AssistTaskControl(id, proto.AssistTaskControl{
			ID: "quest:hero-wind-stone", Action: "start", ConfirmItems: []int{2432, 2569, 2572}, ConfirmPet: true, ConfirmTicket: true,
		})
	}
	w.Do(func() {
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		if resident {
			library := filepath.Join(t.TempDir(), "scripts.json")
			if err := os.WriteFile(library, []byte(`{"Version":1,"Programs":[]}`), 0o600); err != nil {
				t.Error(err)
				return
			}
			if _, err := w.LoadAIResidentScripts(library); err != nil {
				t.Error(err)
				return
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != heroWindStonePlan || bid.Script != residentHeroWindStoneScript.ID || !w.stepResidentSelectedSkill(e) {
				t.Errorf("resident did not choose the Kamei quest: %+v", bid)
				return
			}
		}
		var kamei *Pet
		battles := map[int]int{}
		var detail string
		reused, seaSupplied := false, false
		for range 60000 {
			now = now.Add(time.Second)
			if resident {
				if e.aiActor.resident.script == nil {
					break
				}
			} else if e.assistTask == nil || e.assistTask.state != "running" {
				if e.assistTask != nil {
					detail = e.assistTask.detail
					reused = reused || strings.HasPrefix(detail, "沿居民练宠路线")
				}
				break
			}
			if kamei == nil {
				for _, p := range e.pets.Pets {
					if p != nil && p.EnemyID == 1482 {
						kamei = p
						break
					}
				}
			}
			if !seaSupplied && e.fight == nil && w.atActivityPractice(e, 337) && w.countItem(e, 12531) == 0 {
				// Use the sea-stage reserve after the earlier supplies run out.
				// Keep the initial bag free for recruitment and quest items.
				seaSupplied = true
				for range 12 {
					if w.addItem(e.inv, w.newItem(game.Items[12531])) < 0 {
						break
					}
				}
			}
			if fight := e.fight; fight != nil {
				area := fight.room.practiceArea
				if fight.room.npc == nil && (area == nil || (area.Index != 65 && area.Index != 72 && area.Index != 337) || w.petAt(e, fight.pet) != kamei) {
					w.abandonBattle(e)
					continue
				}
				if resident {
					w.aiBattleCommands(e)
					w.tryResolve(fight.room)
				} else {
					for _, enemy := range fight.b.F[battle.SideOffset:] {
						if enemy.Alive() {
							fight.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
							fight.petCmd = &battle.Command{Kind: battle.Guard}
							w.tryResolve(fight.room)
							break
						}
					}
				}
				if area != nil && e.fight == nil {
					battles[area.Index]++
				}
				continue
			}
			e.stepTokens = StepBurst
			if resident {
				if !now.Before(e.aiActor.nextStep) {
					w.stepResidentScript(e)
				}
				detail = e.aiActor.goal
			} else {
				w.tickPlayerAssistTasks()
				if e.assistTask != nil {
					detail = e.assistTask.detail
					reused = reused || strings.HasPrefix(detail, "沿居民练宠路线")
				}
			}
		}
		if kamei == nil || kamei.Level != 33 || !e.eventDone(57) || !w.hasItem(e, 18559) || battles[65] == 0 || battles[72] == 0 || battles[337] == 0 {
			level := 0
			if kamei != nil {
				level = kamei.Level
			}
			health := 0
			if kamei != nil {
				health = kamei.HP
			}
			t.Errorf("Kamei replay stopped at %d (%d,%d), level %d, pet HP %d, food %d, %v, %q", e.floor, e.x, e.y, level, health, w.countItem(e, 12531), battles, detail)
		}
		if e.assistTask != nil || w.hasItem(e, 2432) || w.hasItem(e, 2569) ||
			slices.Contains(e.pets.Pets[:], kamei) || !w.hasItem(e, 2414) {
			t.Errorf("hand-in state: active=%v rod=%v wood=%v line=%v Kamei=%v shell=%v", e.assistTask != nil, w.hasItem(e, 2432), w.hasItem(e, 2569), w.hasItem(e, 2572), slices.Contains(e.pets.Pets[:], kamei), w.hasItem(e, 2414))
		}

		if resident {
			levels := map[int]bool{}
			for _, route := range w.learnedJourneys {
				if route.Practice != nil && route.Practice.Plan == heroWindStonePlan {
					levels[route.Practice.Level] = true
				}
			}
			if !levels[13] || !levels[21] || !levels[33] {
				t.Errorf("learned Kamei practice stages = %v, want 13, 21 and 33", levels)
			}
		} else if book != "" && !reused {
			t.Error("the player did not reuse a persisted resident Kamei practice route")
		}

	})
	if !resident || t.Failed() {
		return ""
	}
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("resident practice routes were not saved")
	}
	stored, err := db.GetKV(t.Context(), learnedJourneyKey(1))
	if err != nil {
		t.Fatal(err)
	}
	return stored

}
