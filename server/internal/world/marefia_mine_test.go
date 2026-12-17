package world

import (
	"maps"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestMarefiaMineChallenge(t *testing.T) {
	checkSceneryChallenge(t, mineSceneryID, "sb_hag.arg", 5000, 45, 51, 31201, 23, 40, 0, false)
}
func TestMarefiaKatanChallenge(t *testing.T) {
	checkSceneryChallenge(t, katanSceneryID, "sb_ganzo.arg", 1000, 93, 101, 1400, 72, 107, 0, false)
}
func checkSceneryChallenge(t *testing.T, idRoute, arg string, from, x, y, to, dx, dy, enemy int, chain bool) {
	t.Helper()
	gate := sceneryBattleFor(idRoute)
	level := kinzoCrossing(idRoute)
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, db, _ := setup(t)
	n := findNPC(t, w, "NPCEnemy", arg)
	c := newChar(t, db, idRoute, from, x, y)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	var task *playerAssistTask
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.noenemy = 1 << 30
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		if level != 0 {
			e.char.Level = 80
			e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
			e.char.Charm = 100
			e.char.HP, e.char.MP = w.maxHPMP(e)
			v := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[1], 80, 10), e.char.ID)
			v.HP, v.VariableAI = w.petMaxHP(v), 10000
			e.pets.Pets[2], e.pets.Battle = v, 2
			if enemy == 2547 {
				e.setEventDone(180)
			}
			m := w.petFromEnemy(w.game.Battle.Enemies[enemy])
			m.bindMarefiaOwner(e.char.ID)
			m.Level, m.LimitLevel = level, level
			m.HP = w.petMaxHP(m)
			e.pets.Pets[0] = m
			e.setEventDone(70)
			w.addItem(e.inv, w.newItem(w.game.Items[19624]))
			if step, hint := w.marefiaJourney(e); step != idRoute {
				t.Error("Jaja departure", step, hint)
				return
			}
		}
		if idRoute == katanSceneryID || chain {
			var result assistTaskResult
			parts := []string{idRoute}
			if chain {
				parts = []string{"s2-6c710877dbd0", idRoute}
			}
			task, result = w.startAssistScriptPlan(e, parts, true, nil, 0)
			if task == nil {
				t.Errorf("chain: %+v", result)
			}
		} else {
			task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: idRoute})
		}
	})
	if task == nil {
		t.Fatal("missing scenery route")
	}
	tick := func() {
		w.Do(func() {
			e := w.players[id]
			for i := 0; i < 1800 && task.state == "running"; i++ {
				now = now.Add(200 * time.Millisecond)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
		})
	}
	for range 2 {
		tick()
		w.Do(func() {
			e := w.players[id]
			if task.state != "paused" || task.detail != gate.prompt || e.fight != nil || e.floor != gate.floor || e.x != gate.approach[0] || e.y != gate.approach[1] {
				t.Errorf("blocked route at %d (%d,%d): %+v", e.floor, e.x, e.y, task.result())
			}
			if level != 0 {
				if step, hint := w.marefiaJourney(e); step != idRoute {
					t.Error("north bank", step, hint)
				}
			}
			w.face(e, n)
		})
		if t.Failed() {
			return
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	}
	tick()
	cl.take()
	talkYes(t, w, id, cl, n)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	if level == 0 {
		npcEnemyWin(t, w, id, cl)
	} else {
		for turn := 0; turn < 60; turn++ {
			target, skill := -1, -1
			w.Do(func() {
				if e := w.players[id]; e.fight != nil {
					target, skill = trainingAim(e)
				}
			})
			if target < 0 {
				break
			}
			w.BattleCommand(id, "attack", target, -1)
			w.BattlePetCommand(id, skill, target)
			cl.take()
		}
		if !n.hidden() {
			t.Fatal("Kinzo still guarding")
		}
	}
	w.Do(func() {
		if task.state != "paused" {
			t.Error("mid-battle resume bypassed manual handoff")
		}
	})
	if enemy == 2547 {
		w.Do(func() { w.players[id].stepTokens = StepBurst })
		w.Move(id, 479, 506, 7)
		w.Move(id, 479, 507, 7)
		w.Do(func() {
			now = now.Add(w.npcEnemyRevivalTime(n) + time.Second)
			w.npcEnemyLoop(n)
			if e := w.players[id]; e.y != 508 || n.hidden() {
				t.Error("south bank", e.x, e.y)
			}
		})
		if t.Failed() {
			return
		}
	}
	if enemy == 2547 && level == 40 {
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		cl = &fakeClient{}
		w.Enter(saved, cl)
		if offer := waitAssistCheckpointOffer(t, w, cl); offer == nil || offer.ID != task.start.ID {
			t.Fatal("missing south checkpoint", offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		w.Do(func() { e := w.players[id]; e.noenemy = 1 << 30; task = e.assistTask })
		if task == nil {
			t.Fatal("cannot resume south checkpoint")
		}
	} else {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	}
	tick()
	w.Do(func() {
		e := w.players[id]
		if task.state != "done" || e.floor != to || e.x != dx || e.y != dy {
			t.Errorf("after victory %d (%d,%d): %+v", e.floor, e.x, e.y, task.result())
		}
	})
	if level == 0 || t.Failed() {
		return
	}
	var spirit *Pet
	var dir int
	w.Do(func() {
		e := w.players[id]
		spirit = e.pets.Pets[0]
		var ok bool
		dir, ok = walkableStep(w.game, w.game.Floors[to], dx, dy)
		e.dir = dir
		if !ok || spirit.LimitLevel != level {
			t.Error("arrival must not raise the cap by itself")
		}
	})
	if t.Failed() {
		return
	}
	talkAtGrowthStation(t, w, cl, id, spirit, level, to, dx, dy, dir)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if m := e.pets.Pets[0]; e.floor != to || e.pets.Battle != 2 || m == nil || m.EnemyID != enemy || m.Owner != c.ID || m.Level != level || m.LimitLevel != level+5 || !w.hasItem(e, 19624) {
			t.Error("lost Kinzo arrival", level)
		}
	})
}

func TestMarefiaMineUnprepared(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 31204, 45, 27)
		prepareSharedAssistResident(w, e)
		n := mineBattle.guard(w, e, activities.Point{44, 27})
		if n == nil {
			t.Error("guard missing")
			return
		}
		tried := false
		if mineBattle.challenge(w, e, n, &tried) || tried || e.fight != nil || n.hidden() {
			t.Error("should not challenge without a battle pet")
		}
	})
}

func TestMarefiaMineMissingExit(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	scripts, err := activities.LoadScripts(path)
	if err != nil {
		t.Fatal(err)
	}
	g := *testWorldGame(t)
	g.Warps = maps.Clone(g.Warps)
	g.Warps[31203] = maps.Clone(g.Warps[31203])
	delete(g.Warps[31203], [2]int{44, 43})
	w := &World{game: &g}
	if len(w.withMineScenery(scripts)) != len(scripts) {
		t.Error("advertised route with missing staircase")
	}
	g.Warps[300] = maps.Clone(g.Warps[300])
	in := g.Warps[300][[2]int{444, 494}]
	in.ToFloor, in.ToX, in.ToY = 31201, 23, 49
	g.Warps[300][[2]int{444, 494}] = in
	full := w.withMineScenery(scripts)
	if len(full) != len(scripts)+1 || len(w.withMineScenery(full)) != len(full) {
		t.Error("direct entry or idempotence")
	}
}

func TestMarefiaMineCachedPath(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "mine-cache")
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 31204, 45, 27, 1)
		guard := mineBattle.guard(w, e, activities.Point{44, 27})
		if guard == nil {
			t.Error("missing guard")
			return
		}
		w.npcEnemyHide(guard)
		goal := aiWaypoint{x: 44, y: 27}
		task := &playerAssistTask{state: "running", goal: goal, pathFloor: e.floor, pathX: e.x, pathY: e.y, path: w.aiResidentPath(e, goal), training: &playerAssistTraining{destination: residentTrainingDestination{program: &activities.Script{ID: mineSceneryID}}}}
		e.assistTask = task
		if len(task.path) != 1 {
			t.Error("expected crossing")
			return
		}
		*now = now.Add(w.npcEnemyRevivalTime(guard) + time.Second)
		w.npcEnemyLoop(guard)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor}, goal)
		if task.state != "paused" || len(task.path) != 0 || e.window != nil || e.fight != nil || e.x != 45 || e.y != 27 {
			t.Error("cached move missed guard revival")
		}
	})
}

func TestMarefiaKinzoChallenge(t *testing.T) {
	for _, enemy := range []int{1479, 2547} {
		checkSceneryChallenge(t, kinzoTrips[0].fullID(), "sb_kinzo.arg", 3000, 94, 97, 20301, 281, 126, enemy, false)
		checkSceneryChallenge(t, kinzoTrips[1].fullID(), "sb_kinzo.arg", 3000, 94, 97, 3300, 45, 67, enemy, false)
	}
	checkSceneryChallenge(t, kinzoTrips[0].fullID(), "sb_kinzo.arg", 3000, 63, 97, 20301, 281, 126, 2547, true)
	checkSceneryChallenge(t, kinzoTrips[1].fullID(), "sb_kinzo.arg", 3000, 63, 97, 3300, 45, 67, 2547, true)
}
