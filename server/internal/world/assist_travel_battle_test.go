package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestTravelBattleStart(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "travel-battle", 100, 568, 403)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing encounter area")
			return
		}
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{destination: residentTrainingDestination{floor: e.floor}}}
		e.assistTask = task
		cl.take()
		foe := enemyFighter(w, petByTemp(t, g, 193), 1, battle.EnemySlot(0))
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		check := func(travel, blocked bool) {
			msg, ok := find[*proto.BattleStart](cl.take())
			if !ok || !msg.Wild || !msg.AssistTraining || msg.AssistTravel != travel || msg.NoEscape != blocked || msg.AssistEscape {
				t.Errorf("travel=%t blocked=%t: %+v", travel, blocked, msg)
			}
		}
		check(true, false)
		task.training.area = area.Index
		w.sendBattleStart(e, 0, 0, 0)
		check(false, false)
		task.training.area = 0
		w.Rules.NoEscapeFloors = []int{e.floor}
		w.sendBattleStart(e, 0, 0, 0)
		check(true, true)
	})
}

func TestTravelBattleRequiredEncounter(t *testing.T) {
	a := &data.EncountArea{Floor: 100, Index: 18}
	task := &playerAssistTask{state: "running"}
	if task.travelEncounter(a, true) || !task.travelEncounter(a, false) {
		t.Error("required fight and transit must differ")
	}
	task.capture = &playerAssistCapture{spot: babyHuntSpot{floor: 100, area: 18}}
	if task.travelEncounter(a, false) {
		t.Error("capture spot is not transit")
	}
	a.Index++
	if !task.travelEncounter(a, false) {
		t.Error("approach to capture spot")
	}
	task.state = "paused"
	if task.travelEncounter(a, false) {
		t.Error("paused task")
	}
}
