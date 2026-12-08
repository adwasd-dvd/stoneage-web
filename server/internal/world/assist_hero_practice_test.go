package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestHeroDioTrainsTheRecruitedPetAndDeliversThePermit(t *testing.T) {
	t.Run("player", func(t *testing.T) { replayHeroDio(t, false, "") })
	var book string
	t.Run("resident", func(t *testing.T) { book = replayHeroDio(t, true, "") })
	if book != "" {
		t.Run("player-reuses-resident-practice", func(t *testing.T) { replayHeroDio(t, false, book) })
	}
}

func replayHeroDio(t *testing.T, resident bool, book string) string {
	t.Helper()
	w, db, game := setup(t)
	if book != "" {
		if err := db.PutKV(t.Context(), learnedJourneyKey(1), book); err != nil {
			t.Fatal(err)
		}
	}
	// Resume immediately after handing Ruu to Titan, before using the native exit.
	const titanFloor, titanX, titanY = 5532, 31, 14
	c := newChar(t, db, "assist-hero-dio", titanFloor, titanX, titanY)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	plan, _ := playerAssistPlan("quest:hero-water-stone")
	var e *entity
	var decoy *Pet
	var originalSlot, approvedGold int
	w.Do(func() {
		e = w.players[id]
		w.Rules.ShareExp = true
		// Keep random training loot from taking the bag space required for
		// the later permit exchanges. A zero multiplier uses the native rate.
		w.Rules.DropRate = 0.000001
		if book != "" {
			w.LoadAssistJourneys(1)
		}
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			w.RecordAIHistory = true
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], titanFloor, titanX, titanY)
		}
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 80, 500, 240, 350, 240
		// Use a prepared hero. Luck 5 is the native maximum and avoids
		// opening ambushes that can knock out a newly recruited pet.
		e.char.Luck = 5
		e.char.HP, _ = w.maxHPMP(e)
		e.assist.medicine, e.assist.healHP, e.assist.petHP = true, 65, 65
		for range 5 {
			w.addItem(e.inv, w.newItem(game.Items[12531]))
		}
		e.setEventNow(64)
		e.setEventDone(55)
		for _, item := range []int{2414, 18554} {
			w.addItem(e.inv, w.newItem(game.Items[item]))
		}
		for _, floor := range []int{3300, 3000, 1000} {
			for _, item := range game.Items {
				if playerFeatherFits(e, item, floor) {
					w.addItem(e.inv, w.newItem(item))
					break
				}
			}
		}
		decoy = w.petFromEnemy(game.Battle.Enemies[9])
		originalSlot = w.addPet(e, decoy)
		e.pets.Battle = originalSlot
		if !resident {
			e.char.Gold = 70000
			approvedGold = w.heroPracticeCharmQuote(e)
			if approvedGold <= 0 || approvedGold > e.char.Gold {
				t.Error("expected a payable native treatment quote for the low-charm character")
			}
		}
	})
	if t.Failed() {
		return ""
	}
	if !resident {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:hero-water-stone", ConfirmItems: []int{2474}, ConfirmPet: true, ConfirmTicket: true, ConfirmGold: true, GoldLimit: approvedGold})
	}
	w.Do(func() {
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		if resident {
			program := &residentHeroWaterStoneScript
			if !w.startResidentActivityScript(e, program, plan.ID) {
				t.Error("resident could not start the Dio task")
				return
			}
		}
		var dio *Pet
		var battles, bridgeWins int
		reused := false
		history := make([]string, 0, 16)
		for tick := range 40000 {
			now = now.Add(time.Second)
			if tick%1200 == 0 {
				step, _ := w.nativeActivityStep(e, plan)
				if len(history) == cap(history) {
					history = append(history[:0], history[1:]...)
				}
				history = append(history, fmt.Sprintf("%d %d(%d,%d) %s fight=%v", tick, e.floor, e.x, e.y, step.Task, e.fight != nil))
			}
			if e.fight != nil {
				room := e.fight.room
				area := room.practiceArea
				bridge := room.npc != nil && room.npc.name == "坏心眼的愿藏"
				if !bridge && (area == nil || dio == nil || dio.Level >= 30 || area.Index != 65 && area.Index != 26 && area.Index != 44 && area.Index != 54) {
					w.abandonBattle(e)
					continue
				}
				ft := e.fight
				if !bridge && w.petAt(e, ft.pet) != dio {
					// The first step over an encounter boundary can roll a
					// fight before the script gets its next turn to select Dio.
					w.abandonBattle(e)
					continue
				}
				for _, enemy := range room.b.F[battle.SideOffset:] {
					if enemy.Alive() {
						ft.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
						ft.petCmd = &battle.Command{Kind: battle.Guard}
						w.tryResolve(room)
						break
					}
				}
				if e.fight == nil {
					if bridge {
						bridgeWins++
					} else {
						battles++
					}
				}
				continue
			}
			if resident {
				if e.aiActor.resident.script == nil {
					break
				}
				if !now.Before(e.aiActor.nextStep) {
					w.stepResidentScript(e)
				}
			} else {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				w.tickPlayerAssistTasks()
				if e.assistTask != nil {
					reused = reused || strings.HasPrefix(e.assistTask.detail, "沿居民练宠路线")
				}
			}
			if dio == nil {
				_, dio = activityPracticePet(e, heroDioEnemy)
				if dio != nil && (dio.Level != 1 || dio.LimitLevel != 30) {
					t.Errorf("expected the stock level-one Dio with level cap 30, got %d/%d", dio.Level, dio.LimitLevel)
					return
				}
			}
		}
		if dio == nil || dio.Level != 30 || battles == 0 || bridgeWins == 0 || !w.hasItem(e, 18557) || w.hasItem(e, 2478) ||
			!w.hasItem(e, 18554) || !e.eventDone(56) || w.petAt(e, originalSlot) != decoy || activityPracticePetLevel(e, heroDioEnemy) != 0 ||
			!resident && (e.pets.Battle != originalSlot || e.char.Charm <= 0 || e.char.Gold < 70000-approvedGold || e.char.Gold >= 70000) {
			var detail string
			if resident {
				history := e.aiActor.history
				if len(history) > 0 {
					detail = history[len(history)-1].Text
				}
			} else if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			level := 0
			if dio != nil {
				level = dio.Level
			}
			step, _ := w.nativeActivityStep(e, plan)
			t.Logf("route trace=%v playerHP=%d inFight=%v", history, e.char.HP, e.fight != nil)
			t.Errorf("hero task ended on %d (%d,%d), Dio Lv.%d, battles %d, bridge wins %d, active %q completed %q, step %q: %s",
				e.floor, e.x, e.y, level, battles, bridgeWins, e.char.NowEvents, e.char.EndEvents, step.Task, detail)
		}
		if resident {
			levels := make(map[int]bool)
			permit := false
			for _, route := range w.learnedJourneys {
				if len(route.Workflow) == 6 && route.Workflow[0].Action.Plan == "forestry-permit" {
					permit = true
				}
				if route.Practice != nil && route.Practice.Plan == heroWaterStonePlan {
					levels[route.Practice.Level] = true
				}
			}
			if !permit {
				t.Error("the resident hero task did not learn the permit as a reusable subplan")
			}
			if !levels[4] || !levels[8] || !levels[16] || !levels[30] {
				t.Errorf("learned Dio practice stages = %v, want 4, 8, 16 and 30", levels)
			}
		} else if book != "" && !reused {
			t.Error("the player did not reuse any persisted resident practice route")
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

func TestHeroPlayerHandInUsesOnlyTheRecruitedDio(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "hero-hand-in", 5537, 4, 6)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	plan, _ := playerAssistPlan("quest:hero-water-stone")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 80
		e.setEventNow(64)
		e.setEventNow(56)
		w.addItem(e.inv, w.newItem(game.Items[18554]))
		w.addItem(e.inv, w.newItem(game.Items[2478]))
		dio := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
		dio.Level = 30
		w.addPet(e, dio)
		another := *dio
		another.EnemyID = 0
		slot := w.addPet(e, &another)
		if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked == "" {
			t.Error("handoff must stop when native matching could take the wrong Dio")
		}
		e.pets.Pets[slot] = nil
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:hero-water-stone", ConfirmItems: []int{2474}})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || !w.hasItem(e, 2478) || e.eventDone(56) {
			t.Error("the player must expressly confirm handing in Dio")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:hero-water-stone", ConfirmItems: []int{2474}, ConfirmPet: true})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if !e.eventDone(56) || !w.hasItem(e, 18557) || w.hasItem(e, 2478) ||
			!w.hasItem(e, 18554) || activityPracticePetLevel(e, heroDioEnemy) != 0 {
			t.Error("native exchange must consume Dio and the permit, preserve the pass and grant the water stone")
		}
	})
}

func TestHeroPracticeCharmHonorsApprovedGold(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "hero-charm-budget", 1005, 25, 16)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var price int
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold = 80, 70000
		e.setEventNow(64)
		e.setEventNow(56)
		w.addItem(e.inv, w.newItem(game.Items[18554]))
		w.addPet(e, w.petFromEnemy(game.Battle.Enemies[heroDioEnemy]))
		stylist := w.residentActivityNPC(activities.Route{Floor: 1005, At: activities.Point{25, 15}, Action: "charm-pet"})
		if stylist == nil {
			t.Error("missing native stylist")
			return
		}
		goal := charmNPCGoal(stylist)
		w.placeOnFloor(e, stylist.floor, goal.x, goal.y, 0)
		price = charmCost(&e.char)
	})
	if t.Failed() {
		return
	}
	start := proto.AssistTaskControl{Action: "start", ID: "quest:hero-water-stone", ConfirmItems: []int{2474}, ConfirmPet: true}
	w.AssistTaskControl(id, start)
	w.Do(func() {
		w.tickPlayerAssistTasks()
		e := w.players[id]
		if e.char.Gold != 70000 || e.char.Charm != 0 || e.assistTask == nil || e.assistTask.state != "paused" {
			t.Error("unapproved gold must pause at the stylist without completing a purchase")
		}
	})

	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	start.ConfirmGold, start.GoldLimit = true, price
	w.AssistTaskControl(id, start)
	w.Do(func() {
		w.tickPlayerAssistTasks()
		w.tickPlayerAssistTasks()
		e := w.players[id]
		if e.char.Gold != 70000-price || e.char.Charm != 5 || e.assistTask == nil || e.assistTask.state != "paused" {
			t.Errorf("one approved treatment must use the native price and then pause, got %d gold and %d charm", e.char.Gold, e.char.Charm)
		}
	})
}
