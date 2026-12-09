package world

import (
	"strings"
	"testing"
	"time"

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
		for range 4000 {
			if player.assistTask != task || task.state != "running" || task.training.area != 0 {
				break
			}
			player.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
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
		now, clock := w.now(), w.now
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
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok || status.State != "stopped" || !strings.Contains(status.Detail, "出战宠物") {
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
