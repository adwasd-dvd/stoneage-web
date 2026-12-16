package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestHeroMiningReservesTheLastSlotForAnOutstandingOre(t *testing.T) {
	for _, mode := range []string{"player-assist", "resident-assist", "certificate", "manual"} {
		t.Run(mode, func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "hero-ore-slot-"+mode, 10603, 41, 24)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				if mode == "resident-assist" {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
					e.aiActor.resident.script = &residentScriptRun{activityID: heroWaterStonePlan}
				}
				if mode == "player-assist" {
					plan, _ := playerAssistPlan("quest:hero-water-stone")
					e.assistTask = &playerAssistTask{plan: plan, state: "running"}
				}
				if mode == "certificate" {
					e.assistTask = &playerAssistTask{state: "running", mine: &mineRun{book: true}}
				} else {
					e.setEventNow(64)
					e.setEventNow(55)
				}
				for range heroMiningOreTarget - 1 {
					w.addItem(e.inv, w.newItem(game.Items[heroMiningOre]))
				}
				const ordinary = 2469
				for w.freeBagSlots(e) > 1 {
					w.addItem(e.inv, w.newItem(game.Items[ordinary]))
				}
				ordinaryBefore := w.countItem(e, ordinary)
				want := heroMiningOre
				if mode == "manual" {
					want = ordinary
				}
				area := game.Battle.AreaAt(e.floor, e.x, e.y)
				if area == nil || area.Index != heroMiningEncounter {
					t.Error("fixture missed the native mining encounter")
					return
				}
				drops := w.giveDrops(e, []int{ordinary, heroMiningOre}, area)
				if !slices.Equal(drops, []string{game.Items[want].Name}) {
					t.Errorf("native final-slot loot = %v, want %s", drops, game.Items[want].Name)
				}
				if mode != "manual" && (w.countItem(e, ordinary) != ordinaryBefore || w.countItem(e, heroMiningOre) != heroMiningOreTarget) {
					t.Error("the helper did not preserve the existing items and receive the required ore")
				}
			})
		})
	}
}

func TestHeroWaterStoneUsesNativeMineEntranceAndLoot(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "water-stone-mine-route", 100, 411, 338)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.rnd = rand.New(rand.NewPCG(61, 13))
		w.Rules.EncounterRate = 0
		w.Rules.DropRate = 25
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 80, 300, 500, 300, 200
		e.char.HP, _ = w.maxHPMP(e)
		e.char.Gold = 10_000
		e.setEventNow(64)
		e.setEventNow(55)
		e.setEventDone(65)
		e.setEventDone(66)
		w.addPet(e, w.petFromEnemy(game.Battle.Enemies[1483]))
	})
	command := proto.AssistTaskControl{
		ID: "quest:hero-water-stone", Action: "start", ConfirmItems: []int{2471, 2474}, ConfirmPet: true,
	}
	w.AssistTaskControl(id, command)
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "paused" || w.hasItem(e, 2477) || e.char.Gold != 10_000 {
			t.Error("the player must authorize the mining right purchase before spending gold")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: command.ID, Action: "stop"})
	command.ConfirmGold, command.GoldLimit = true, 1000
	w.AssistTaskControl(id, command)
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		var visited []int
		battles, filler, oreBeforeExchange := 0, 0, 0
		for range 8000 {
			if len(visited) == 0 || visited[len(visited)-1] != e.floor {
				visited = append(visited, e.floor)
			}
			if w.hasItem(e, 2474) || e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.Rules.EncounterRate = 0
			if e.floor == 10603 && w.countItem(e, 2471) < 5 {
				w.Rules.EncounterRate = 3
			}
			if fight := e.fight; fight != nil {
				area := fight.room.practiceArea
				if area == nil || area.Index != 239 {
					t.Error("script entered a battle outside the native mining encounter")
					return
				}
				for _, enemy := range fight.b.F[battle.SideOffset:] {
					if enemy.Alive() {
						fight.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
						break
					}
				}
				w.tryResolve(fight.room)
				if e.fight == nil {
					battles++
					// Isolate the quest's true loot path from unrelated drops
					// during the accelerated encounter replay.
					for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
						if item := e.inv[slot]; item != nil && item.ID != 2471 && item.ID != 2477 {
							e.inv[slot] = nil
						}
					}
				}
				continue
			}
			if e.floor == 10605 && oreBeforeExchange == 0 {
				// The native appraisal can reuse a slot freed by the ore.
				oreBeforeExchange = w.countItem(e, 2471)
				for w.freeBagSlots(e) > 0 {
					if w.addItem(e.inv, w.newItem(game.Items[1930])) < 0 {
						t.Error("could not fill the fixture's remaining inventory slots")
						return
					}
					filler++
				}
			}
			w.tickPlayerAssistTasks()
		}
		want := []int{100, 10601, 10602, 10603, 10604, 10605}
		if !slices.Equal(visited, want) || battles == 0 || !e.eventNow(55) || w.countItem(e, 2474) != 1 ||
			!w.hasItem(e, 2477) || e.char.Gold != 9_000 || filler == 0 ||
			w.countItem(e, 1930) != filler || oreBeforeExchange-w.countItem(e, 2471) != 5 {
			var detail string
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("mine route failed at (%d,%d), floors=%v, battles=%d, ore=%d, certificate=%d, freeBag=%d, status=%s",
				e.x, e.y, visited, battles, w.countItem(e, 2471), w.countItem(e, 2474), w.freeBagSlots(e), detail)
		}
	})
	if w.Panics() != 0 {
		t.Fatalf("mine route triggered %d world panics", w.Panics())
	}
}

func TestResidentHeroWaterStoneBuysNativeMiningRight(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 411, 337)
		e.char.Level, e.char.Gold = 80, 10_000
		e.setEventNow(64)
		e.setEventNow(55)
		e.setEventDone(65)
		e.setEventDone(66)
		plan, ok := playerAssistPlan("quest:hero-water-stone")
		if !ok {
			t.Error("missing the water stone activity")
			return
		}
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Target.Action != "buy" || step.Target.Item != 2477 {
			t.Errorf("resident did not select the mining rights counter: %+v", step)
			return
		}
		if !w.executeResidentActivity(e, plan, step) || !w.hasItem(e, 2477) || e.char.Gold != 9_000 {
			t.Error("resident could not buy the same mining right at its native price")
			return
		}
		if next, ok := w.residentActivityStep(e, plan); !ok || next.Target.Action != "gate" || next.Target.To != 10601 {
			t.Errorf("resident did not continue to the mining gate after purchase: %+v", next)
		}
	})
	if w.Panics() != 0 {
		t.Fatalf("mining rights purchase triggered %d world panics", w.Panics())
	}
}
