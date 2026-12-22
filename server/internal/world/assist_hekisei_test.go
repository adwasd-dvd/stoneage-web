package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestHekiseiUsesNativeEntrancesAndDrop(t *testing.T) {
	w, _, game := setup(t)
	plan, ok := playerAssistPlan("quest:hekisei-cave")
	if !ok {
		t.Fatal("missing Hekisei task")
	}
	w.Do(func() {
		for _, route := range plan.Travel {
			switch route.Action {
			case "walk":
				warp, ok := game.WarpAt(route.Floor, route.At[0], route.At[1])
				if !ok || warp.ToFloor != route.To {
					t.Errorf("no native warp from %d %v to %d: %+v", route.Floor, route.At, route.To, warp)
				}
			case "battle", "gate":
				if npc := w.residentActivityNPC(route); npc == nil {
					t.Errorf("route has no original gate or guard: %+v", route)
				}
			}
		}
		area := game.Battle.AreaAt(30305, 54, 52)
		if area == nil || area.Index != 570 {
			t.Errorf("expected original encounter area 570, got %+v", area)
			return
		}
		found := slices.ContainsFunc(area.Groups, func(id int) bool {
			group := game.Battle.Groups[id]
			return group != nil && slices.Contains(group.Enemies, 1324)
		})
		if !found {
			t.Error("the native encounter must include the original enemy that drops the stone")
		}
	})
}

func TestHekiseiResumesNativeExchangesForPlayerAndResident(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-hekisei", 3400, 63, 73)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		plan, _ := playerAssistPlan("quest:hekisei-cave")
		human := w.players[int(c.ID)]
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3400, 63, 73)
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for _, e := range []*entity{human, resident} {
			e.char.Level = 80
			e.setEventDone(4)
			if _, ok := w.nativeActivityStep(e, plan); ok {
				t.Error("adult rite alone must not qualify for Hekisei")
				return
			}
			e.setEventDone(42)
			for _, floor := range plan.EntryFeathers {
				for _, def := range game.Items {
					if playerFeatherFits(e, def, floor) {
						w.addItem(e.inv, w.newItem(def))
						break
					}
				}
				if _, item := w.playerHeldFeather(e, floor); item == nil {
					t.Errorf("missing original feather to %d", floor)
					return
				}
			}
			steps := []struct {
				floor, x, y int
				before      func(*entity)
				after       func(*entity) bool
			}{
				{3400, 63, 73, nil, func(e *entity) bool { return e.eventNow(46) }},
				{31302, 26, 31, nil, func(e *entity) bool { return w.hasItem(e, 2768) }},
				{30305, 54, 52, nil, func(e *entity) bool { return e.fight != nil }},
				{21308, 20, 4, func(e *entity) { w.addItem(e.inv, w.newItem(game.Items[2767])) },
					func(e *entity) bool { return w.hasItem(e, 2769) && !w.hasItem(e, 2767) && !w.hasItem(e, 2768) }},
				{21215, 25, 31, nil, func(e *entity) bool { return e.eventDone(46) && !w.hasItem(e, 2769) && w.hasItem(e, 2770) }},
			}
			for _, sample := range steps {
				w.placeOnFloor(e, sample.floor, sample.x, sample.y, 0)
				if sample.before != nil {
					sample.before(e)
				}
				if e == human {
					e.assistTask = &playerAssistTask{plan: plan, state: "running"}
				}
				var last activities.Step
				for range 200 {
					now = now.Add(time.Second)
					step, ok := w.nativeActivityStep(e, plan)
					if !ok || step.Blocked != "" || e == human && e.assistTask != nil && e.assistTask.state != "running" {
						break
					}
					last = step
					if e == resident {
						w.executeResidentActivity(e, plan, step)
					} else {
						w.stepPlayerAssistTask(e, e.assistTask)
					}
					if sample.after(e) {
						break
					}
				}
				if !sample.after(e) {
					t.Errorf("native step %d did not finish for %s: %+v at (%d,%d), task=%+v", sample.floor, e.name, last, e.x, e.y, e.assistTask)
					return
				}
				if e.fight != nil {
					if e.fight.room.practiceArea.Index != 570 {
						t.Error("native battle did not use the deep blue stone's original encounter area")
					}
					w.abandonBattle(e)
				}
				if e == human {
					e.assistTask = nil
				}
			}
		}
	})
}

func TestHekiseiWalksFromMessengerToGoddess(t *testing.T) {
	t.Run("player", func(t *testing.T) { testHekiseiWalk(t, false) })
	t.Run("resident", func(t *testing.T) { testHekiseiWalk(t, true) })
}

func testHekiseiWalk(t *testing.T, resident bool) {
	t.Helper()
	w, db, game := setup(t)
	c := newChar(t, db, "assist-hekisei-walk", 3400, 63, 73)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			w.RecordAIHistory = true
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3400, 62, 73)
		}
		// A surprise turn resolves before the client can issue any command.
		// Distribute the rest of the level-80 build into defense.
		e.char.Level, e.char.Vital, e.char.Str = 80, 100, 150
		if !resident {
			e.char.Tgh = 85
			for _, id := range []int{1691, 1692} {
				it := w.newItem(game.Items[id])
				slot := data.EquipSlot(game.Items[id].Type)
				if err := w.canEquip(e, it, slot); err != nil {
					t.Error(err)
					return
				}
				e.inv[slot] = it
			}
			rexSupplies(w, e)
		}
		e.char.HP, _ = w.maxHPMP(e)
		w.Rules.DropRate = 2
		e.setEventDone(4)
		e.setEventDone(39)
		plan, _ := playerAssistPlan("quest:hekisei-cave")
		for _, floor := range plan.EntryFeathers {
			for _, def := range game.Items {
				if playerFeatherFits(e, def, floor) {
					w.addItem(e.inv, w.newItem(def))
					break
				}
			}
		}
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		task := &playerAssistTask{plan: plan, state: "running", confirmTravelTicket: true}
		if resident {
			if !w.startResidentActivityScript(e, &residentHekiseiScript, plan.ID) {
				t.Error("native resident script could not start")
				return
			}
		} else {
			e.assistTask = task
		}
		guards := map[int]bool{}
		for range 16000 {
			now = now.Add(time.Second)
			if resident {
				if e.aiActor.resident.script == nil {
					break
				}
				if !now.Before(e.aiActor.nextStep) {
					w.stepResidentScript(e)
				}
			} else {
				if e.assistTask == nil || task.state != "running" {
					break
				}
				w.stepPlayerAssistTask(e, task)
			}
			if e.fight == nil {
				continue
			}
			room := e.fight.room
			if room.npc != nil {
				guards[e.floor] = true
				w.endBattle(room, 0)
			} else if room.practiceArea != nil && room.practiceArea.Index == 570 && !w.hasItem(e, 2767) {
				for _, enemy := range room.b.F[battle.SideOffset:] {
					if enemy != nil {
						enemy.HP = 0
						enemy.KilledBy = e.fight.slot
					}
				}
				// Complete settlement to credit the defeated enemies' original drops.
				w.resolveTurn(room)
			} else {
				w.abandonBattle(e)
			}
		}
		if !e.eventDone(46) || !w.hasItem(e, 2770) || !guards[21208] || !guards[21214] {
			if resident {
				history := e.aiActor.history
				t.Logf("resident task goal=%q active=%s completed=%s last move=%+v history=%+v", e.aiActor.goal,
					e.char.NowEvents, e.char.EndEvents, e.aiActor.resident.destination, history[max(0, len(history)-6):])
			}
			t.Errorf("cave route ended on %d (%d,%d) with guards %v, water=%v stone=%v: %s %s",
				e.floor, e.x, e.y, guards, w.hasItem(e, 2768), w.hasItem(e, 2767), task.state, task.detail)
		}
	})
}
