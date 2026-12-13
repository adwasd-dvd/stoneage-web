package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// runGoalTask starts a goal script from the panel and ticks the shared
// executor until it reaches the goal spot, ends or pauses.
func runGoalTask(t *testing.T, w *World, client *fakeClient, id int, script string) *playerAssistTask {
	t.Helper()
	w.Do(func() {
		loadStitchedPilot(t, w)
		w.players[id].noenemy = 1 << 30
	})
	client.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: script, Action: "start"})
	var task *playerAssistTask
	w.Do(func() {
		player := w.players[id]
		task = player.assistTask
		if task == nil {
			status, _ := find[*proto.AssistTaskStatus](client.take())
			t.Fatalf("%s did not start: %+v", script, status)
		}
		if task.training == nil || task.training.goal == nil {
			t.Fatalf("%s did not start as a goal segment", script)
		}
		tick, restore := assistReplayClock(w, player)
		defer restore()
		for range 4000 {
			if player.assistTask != task || task.state != "running" || task.training.area != 0 {
				break
			}
			player.stepTokens = StepBurst
			tick()
		}
		if task.training.area == 0 {
			t.Fatalf("%s did not reach its goal spot: %+v at %d(%d,%d)", script, task.result(), player.floor, player.x, player.y)
		}
	})
	return task
}

func TestGoalScriptsOpenToThePanelAsEncounterSegments(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		loadStitchedPilot(t, w)
		for _, id := range []string{"goal-fishing-turtle-lv80", "goal-fishing-turtle-pet", "goal-eden-yanggesi", "stitch-water-city-yanggesi"} {
			d, ok := w.importedAssistRoutes[id]
			if !ok || d.program.Goal == nil || d.script.Destination.Encounter == 0 {
				t.Errorf("%s must open to the panel as a goal segment at an encounter area", id)
			}
		}
	})
}

// A level goal trains at the spot until the level is reached, then returns
// to the record point. Its time limit pauses for a decision; continuing
// starts another round.
func TestGoalSegmentTrainsToLevelAndReturns(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "goal-level", 2000, 61, 59)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() { w.players[id].char.Level = 70 })
	task := runGoalTask(t, w, client, id, "goal-fishing-turtle-lv80")
	w.Do(func() {
		player := w.players[id]
		now, clock := task.training.goal.startedAt, w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.tickPlayerAssistTasks()
		if !strings.Contains(task.detail, "人物 70/80 级") {
			t.Errorf("progress must show the goal, got %q", task.detail)
		}
		now = now.Add(241 * time.Minute)
		w.tickPlayerAssistTasks()
		if got := task.result(); got.State != assistTaskPaused || got.Reason != assistReasonGoalLimit || task.resume.auto() {
			t.Fatalf("time limit must pause for a decision: %+v", got)
		}
		w.resumePlayerAssistTask(player, task, "再来一轮")
		w.tickPlayerAssistTasks()
		if got := task.result(); got.State != assistTaskRunning {
			t.Fatalf("continuing must start another round: %+v", got)
		}
		player.char.Level = 80
		floor := player.floor
		w.tickPlayerAssistTasks()
		if got := task.result(); got.State != assistTaskCompleted || player.assistTask != nil ||
			!strings.Contains(task.detail, "目标达成") {
			t.Errorf("reached level must finish: %+v", got)
		}
		if player.floor == floor && !strings.Contains(task.detail, "未能回记录点") {
			t.Errorf("finish must return to the record point or say why: %q", task.detail)
		}
	})
}

// A capture goal names its target to the battle and finishes once a new
// Lv.1 of the template is in the pet bag. It refuses to start without a
// free pet slot.
func TestGoalSegmentCapturesTemplate(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "goal-catch", 7203, 10, 15)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() { w.players[id].char.Level = 90 })
	task := runGoalTask(t, w, client, id, "stitch-water-city-yanggesi")
	w.Do(func() {
		player := w.players[id]
		ft := &fight{room: &battleRoom{practiceArea: w.game.Battle.AreaAt(player.floor, player.x, player.y)}}
		ft.room.members = []*entity{player}
		if name, temp := task.assistCaptureTarget(ft); name != "杨格斯" || temp != 755 {
			t.Errorf("battle must be told the goal target: %q %d", name, temp)
		}
		var lv1 *Pet
		for _, en := range game.Battle.Enemies {
			if en != nil && en.TempNo == 755 && en.LvMin == 1 {
				lv1 = w.petFromEnemy(en)
				break
			}
		}
		if lv1 == nil {
			t.Fatal("no Lv.1 杨格斯 in the data")
		}
		lv1.Level = 1
		w.addPet(player, lv1)
		player.fight = ft
		w.recordAssistGoalCapture(player, &battle.Fighter{Level: 1, Seed: &battle.PetSeed{TempNo: 755}})
		player.fight = nil
		w.tickPlayerAssistTasks()
		if got := task.result(); got.State != assistTaskCompleted {
			t.Errorf("caught target must finish the goal: %+v", got)
		}
		for i := range player.pets.Pets {
			if player.pets.Pets[i] == nil {
				player.pets.Pets[i] = w.petFromEnemy(game.Battle.Enemies[1481])
			}
		}
		player.floor, player.x, player.y = 7203, 10, 15
	})
	client.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "stitch-water-city-yanggesi", Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok || status.State != "stopped" || !strings.Contains(status.Detail, "宠物栏") {
		t.Errorf("full pet slots must refuse a capture goal: %+v", status)
	}
}

// A pet goal needs a battle pet and ends when it reaches the character's
// level minus the gap.
func TestGoalSegmentRaisesBattlePet(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "goal-pet", 2000, 61, 59)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		loadStitchedPilot(t, w)
		w.players[id].char.Level = 40
		w.players[id].pets.Battle = -1
	})
	client.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "goal-fishing-turtle-pet", Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok || status.State != "stopped" || !strings.Contains(status.Detail, "出战") {
		t.Errorf("a pet goal without a battle pet must not start: %+v", status)
	}
	w.Do(func() {
		player := w.players[id]
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.Level = 20
		player.pets.Battle = w.addPet(player, pet)
	})
	task := runGoalTask(t, w, client, id, "goal-fishing-turtle-pet")
	w.Do(func() {
		player := w.players[id]
		w.tickPlayerAssistTasks()
		if !strings.Contains(task.detail, "出战宠物 20/35 级") {
			t.Errorf("progress must show the pet target, got %q", task.detail)
		}
		w.petAt(player, player.pets.Battle).Level = 35
		w.tickPlayerAssistTasks()
		if got := task.result(); got.State != assistTaskCompleted {
			t.Errorf("pet at the target must finish the goal: %+v", got)
		}
	})
}

// The goal's limits: time and gold count from arrival at the encounter area,
// the time limit pauses exactly at its deadline and past it, the gold limit
// allows exactly its amount, and a pause for anything but the limit itself
// is left out of the round. Before arrival the time limit still bounds the
// route.
func TestGoalSegmentLimitBoundariesAndPauses(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "goal-limits", 2000, 61, 59)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.players[id].char.Level = 70
		w.players[id].char.Gold = 5000
	})
	task := runGoalTask(t, w, client, id, "goal-fishing-turtle-lv80")
	w.Do(func() {
		player := w.players[id]
		g := task.training.goal
		if !g.armed || g.spent != 0 {
			t.Fatalf("arrival must start the limits: %+v", g)
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		g.startedAt = now
		limit := 240 * time.Minute
		paused := func() bool {
			w.tickPlayerAssistTasks()
			return task.state == "paused"
		}
		now = g.startedAt.Add(limit - time.Second)
		if paused() {
			t.Fatalf("a second before the deadline must still run: %+v", task.result())
		}
		now = g.startedAt.Add(limit)
		if !paused() || task.reason != assistReasonGoalLimit {
			t.Fatalf("exactly at the deadline must pause: %+v", task.result())
		}
		now = now.Add(time.Hour)
		w.resumePlayerAssistTask(player, task, "再来一轮")
		if g.startedAt != now {
			t.Fatalf("continuing after the limit starts a new round at %v, got %v", now, g.startedAt)
		}

		// A player pause in the middle is not counted.
		round := now
		now = round.Add(100 * time.Minute)
		w.pausePlayerAssist(player, assistPause{kind: assistReasonUser, reason: "已暂停"})
		now = now.Add(10 * time.Hour)
		w.resumePlayerAssistTask(player, task, "继续")
		now = now.Add(limit - 100*time.Minute - time.Second)
		if paused() {
			t.Fatalf("time paused must not count against the limit: %+v", task.result())
		}
		now = now.Add(time.Second)
		if !paused() || task.reason != assistReasonGoalLimit {
			t.Fatalf("the round must end exactly at its deadline after the pause: %+v", task.result())
		}
		now = now.Add(time.Minute)
		w.resumePlayerAssistTask(player, task, "再来一轮")

		// Gold is charged by event: exactly the limit is allowed, a charge
		// past it pauses, and income in between does not offset spending.
		g.cond.Gold = 100
		w.chargeAssistGoal(player, 60)
		player.char.Gold += 1000 // income: a sale or battle gold
		w.chargeAssistGoal(player, 40)
		if paused() || g.spent != 100 {
			t.Fatalf("spending exactly the gold limit must still run: spent %d %+v", g.spent, task.result())
		}
		w.chargeAssistGoal(player, 1)
		if !paused() || task.reason != assistReasonGoalLimit || !strings.Contains(task.detail, "101") {
			t.Fatalf("spending past the gold limit must pause: %+v", task.result())
		}
		w.resumePlayerAssistTask(player, task, "再来一轮")
		if g.spent != 0 {
			t.Error("continuing after the gold limit counts spending from now")
		}
		// Over the limit and the goal reached on the same step: the limit
		// wins and asks for a decision.
		w.chargeAssistGoal(player, 101)
		player.char.Level = 80
		if !paused() || task.reason != assistReasonGoalLimit {
			t.Fatalf("an over-limit round must pause even when the goal holds: %+v", task.result())
		}
	})
}

// Before arrival the route's fares are not goal spending, and a route that
// never reaches the encounter area still pauses at the time limit.
func TestGoalSegmentBeforeArrival(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "goal-route", 2000, 61, 59)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		loadStitchedPilot(t, w)
		w.players[id].char.Level = 70
		w.players[id].char.Gold = 5000
	})
	client.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "goal-fishing-turtle-lv80", Action: "start"})
	w.Do(func() {
		player := w.players[id]
		task := player.assistTask
		if task == nil || task.training == nil || task.training.goal == nil {
			t.Fatal("goal task did not start")
		}
		g := task.training.goal
		g.cond.Gold = 10
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		g.startedAt = now
		player.stepTokens = 0
		player.char.Gold -= 500 // a fare on the way
		w.chargeAssistGoal(player, 500)
		if w.stepAssistGoal(player, task) {
			t.Fatalf("route spending before arrival must not hit the goal's gold limit: %+v", task.result())
		}
		now = now.Add(240 * time.Minute)
		if !w.stepAssistGoal(player, task) || task.reason != assistReasonGoalLimit || !strings.Contains(task.detail, "仍未到达") {
			t.Fatalf("a route that never arrives must pause at the time limit: %+v", task.result())
		}
		w.resumePlayerAssistTask(player, task, "再来一轮")
		w.armAssistGoal(player, g)
		if !g.armed || g.startedAt != now || g.spent != 0 {
			t.Fatalf("arrival starts the limits afresh: %+v", g)
		}
	})
}

// The panel shows the goal as the chain's last step, checked with the same
// running count as the parts: a full pet bag is missing for a capture goal.
func TestGoalSegmentIsTheLastChainStep(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "goal-chain", 7203, 10, 15)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		loadStitchedPilot(t, w)
		player := w.players[id]
		player.char.Level = 90
		for i := range player.pets.Pets {
			if player.pets.Pets[i] == nil {
				player.pets.Pets[i] = w.petFromEnemy(game.Battle.Enemies[1481])
			}
		}
	})
	client.take()
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("no catalog")
	}
	i := slices.IndexFunc(catalog.Scripts, func(s proto.AssistScript) bool { return s.ID == "stitch-water-city-yanggesi" })
	if i < 0 {
		t.Fatal("goal script missing from the catalog")
	}
	chain := catalog.Scripts[i].Chain
	if len(chain) != 3 || chain[2].ID != "goal" || !strings.Contains(chain[2].Title, "杨格斯") ||
		chain[2].State != chainMissing || !strings.Contains(chain[2].Detail, "宠物栏") {
		t.Errorf("goal step: %+v", chain)
	}
	if !slices.ContainsFunc(catalog.Scripts[i].Produces, func(s string) bool { return strings.HasPrefix(s, "目标：") }) {
		t.Errorf("produces must name the goal: %v", catalog.Scripts[i].Produces)
	}
}

// A purchase that would exceed the goal's remaining gold is refused before
// anything is charged; one that fits is charged to the goal.
func TestGoalSegmentBudgetRefusesPurchaseBeforeCharge(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "goal-budget", 2000, 61, 59)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.players[id].char.Level = 70
		w.players[id].char.Gold = 5000
	})
	task := runGoalTask(t, w, client, id, "goal-fishing-turtle-lv80")
	w.Do(func() {
		player := w.players[id]
		g := task.training.goal
		g.cond.Gold = 100
		var def *data.ItemDef
		for _, d := range game.Items {
			if d != nil && isBattleRecovery(d) && (def == nil || d.ID < def.ID) {
				def = d
			}
		}
		if def == nil {
			t.Fatal("no item")
		}
		shop := &entity{name: "店"}
		gold := player.char.Gold
		if w.shopBuyUnits(player, shop, shopGood{def: def, price: 70, fame: -1}, 2, 70, false) {
			t.Fatal("a purchase over the remaining goal gold must be refused")
		}
		if player.char.Gold != gold || g.spent != 0 {
			t.Fatalf("a refused purchase must charge nothing: gold %d→%d spent %d", gold, player.char.Gold, g.spent)
		}
		if !w.shopBuyUnits(player, shop, shopGood{def: def, price: 70, fame: -1}, 1, 70, false) || g.spent != 70 {
			t.Fatalf("a purchase that fits is charged to the goal: spent %d", g.spent)
		}
		if w.shopBuyUnits(player, shop, shopGood{def: def, price: 70, fame: -1}, 1, 70, false) || g.spent != 70 {
			t.Fatal("the remaining 30 gold does not cover another 70")
		}
	})
}

// Capture progress counts captures of the goal's Lv.1 target in its
// encounter area as they succeed: a traded or withdrawn Lv.1 pet does not
// count, and a captured pet levelling up keeps its progress.
func TestGoalSegmentCountsCaptureEvents(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "goal-catch-ev", 7203, 10, 15)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() { w.players[id].char.Level = 90 })
	task := runGoalTask(t, w, client, id, "stitch-water-city-yanggesi")
	w.Do(func() {
		player := w.players[id]
		g := task.training.goal
		g.cond.Catch.Count = 2
		var lv1 *Pet
		for _, en := range game.Battle.Enemies {
			if en != nil && en.TempNo == 755 && en.LvMin == 1 {
				lv1 = w.petFromEnemy(en)
				break
			}
		}
		if lv1 == nil {
			t.Fatal("no Lv.1 杨格斯 in the data")
		}
		// Traded or withdrawn: a Lv.1 杨格斯 appears in the bag.
		lv1.Level = 1
		w.addPet(player, lv1)
		w.tickPlayerAssistTasks()
		if g.caught != 0 || task.state != "running" {
			t.Fatalf("a pet that was not captured must not count: caught %d %+v", g.caught, task.result())
		}
		area := w.game.Battle.AreaAt(player.floor, player.x, player.y)
		player.fight = &fight{room: &battleRoom{practiceArea: area, members: []*entity{player}}}
		target := &battle.Fighter{Level: 1, Seed: &battle.PetSeed{TempNo: 755}}
		w.recordAssistGoalCapture(player, target)
		w.recordAssistGoalCapture(player, &battle.Fighter{Level: 3, Seed: &battle.PetSeed{TempNo: 755}})
		w.recordAssistGoalCapture(player, &battle.Fighter{Level: 1, Seed: &battle.PetSeed{TempNo: 754}})
		player.fight = nil
		if g.caught != 1 {
			t.Fatalf("only the Lv.1 target counts: caught %d", g.caught)
		}
		// The captured pet levels up; progress stays.
		lv1.Level = 4
		w.tickPlayerAssistTasks()
		if g.caught != 1 || task.state != "running" || !strings.Contains(task.detail, "1/2") {
			t.Fatalf("levelling up must keep capture progress: %d %q", g.caught, task.detail)
		}
		player.fight = &fight{room: &battleRoom{practiceArea: area, members: []*entity{player}}}
		w.recordAssistGoalCapture(player, target)
		player.fight = nil
		w.tickPlayerAssistTasks()
		if got := task.result(); got.State != assistTaskCompleted {
			t.Fatalf("two captures finish the goal: %+v", got)
		}
	})
}
