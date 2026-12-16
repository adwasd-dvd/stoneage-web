package world

import (
	"testing"

	"sa/server/internal/battle"
)

func TestResidentScriptTravelCommands(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		w.placeOnFloor(e, fishingOutskirts, 119, 660, e.dir)
		e.char.Str, e.char.Dex, e.char.Vital = 200, 200, 200
		e.char.HP, e.char.MP = w.maxHPMP(e)
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("no encounter area")
			return
		}
		p.Code = [][]string{{"walkpos", "120", "660"}, {"waitbattle"}, {"end"}}
		w.startResidentScript(e, p)
		r := e.aiActor.resident
		run := r.script
		foe := enemyFighter(w, petByTemp(t, g, 193), 1, battle.EnemySlot(0))
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		ft := e.fight
		if ft == nil || ft.pet < 0 {
			t.Error("expected resident and pet in battle")
			return
		}
		check := func(name string, escape bool) {
			ft.cmd, ft.petCmd = nil, nil
			w.aiBattleCommands(e)
			if ft.cmd == nil || (ft.cmd.Kind == battle.Escape) != escape || escape && (ft.petCmd == nil || ft.petCmd.Kind != battle.Guard) {
				t.Errorf("%s escape=%t player=%+v pet=%+v", name, escape, ft.cmd, ft.petCmd)
			}
		}
		check("walk", true)
		e.party = &party{}
		if w.residentEscapesWildEncounter(e, ft) {
			t.Error("would leave the party")
		}
		e.party = nil
		w.residentScriptSetting(e, run, []string{"自动逃跑", "0"})
		check("explicit off", false)
		w.residentScriptSetting(e, run, []string{"自动逃跑", "1"})
		run.pc = 1
		check("waitbattle", false)
		run.pc = 0
		run.patrolEncounter = area
		check("patrol", false)
		run.patrolEncounter = nil
		run.catch, run.catchNames, run.catchLevel = true, foe.Name, foe.Level
		check("target on the way", false)
		run.catchNames = "elsewhere"
		check("other species", true)
		run.catch = false
		r.script = nil
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{destination: residentTrainingDestination{floor: e.floor}}}
		e.assistTask = task
		r.sharedAssist = &residentSharedAssist{task: task, entity: e}
		check("shared approach", true)
		task.state = "paused"
		if w.residentEscapesWildEncounter(e, ft) {
			t.Error("paused task controlled travel")
		}
		task.state = "running"
		task.training.area = area.Index
		check("shared destination", false)
		task.training.area = 0
		ft.room.npc = &entity{}
		check("event", false)
		ft.room.npc = nil
		ft.room.pvp = true
		check("pvp", false)
		ft.room.pvp = false
		w.Rules.NoEscapeFloors = []int{e.floor}
		check("no escape", false)
	})
}
