package world

import (
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

func TestResidentScriptDistinguishesTransitFromDeliberateEncounters(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 119, 660)
		e.char.HP, e.char.Str, e.char.Dex = -1, 200, 200
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("native encounter area missing")
			return
		}
		program := &activities.Script{ID: "field-transit-and-encounter", Title: "赶路与原地遇敌", Code: [][]string{
			{"set", "自动逃跑", "1"}, {"set", "原地遇敌", "1"}, {"encounter", "1"}, {"set", "原地遇敌", "0"}, {"delay", "1000"},
		}}
		w.startResidentScript(e, program)
		run := p.resident.script
		w.residentScriptSetting(e, run, []string{"自动逃跑", "1"})
		incidental := &fight{room: &battleRoom{practiceArea: area}}
		if !w.residentEscapesWildEncounter(e, incidental) {
			t.Error("script should avoid incidental encounters while travelling")
		}
		w.stepResidentScript(e)
		if !run.isPatrolEncounter(area) || w.residentEscapesWildEncounter(e, incidental) {
			t.Error("script should fight deliberately scheduled native encounters")
			return
		}
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 10, HP: 1, MaxHP: 1}
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		if e.fight == nil {
			t.Error("expected a native battle")
			return
		}
		e.fight.b.F[e.fight.slot].Escaped = true
		w.endBattle(e.fight.room, 1)
		if e.fight != nil || run.battlesCompleted != 0 {
			t.Error("escaping a deliberate encounter must not complete the scripted fight")
			return
		}
		w.stepResidentScript(e)
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		if e.fight == nil {
			t.Error("expected another native battle after withdrawal")
			return
		}
		room := e.fight.room
		w.aiBattleCommands(e)
		if e.fight.cmd == nil || e.fight.cmd.Kind != battle.Attack {
			t.Errorf("scheduled encounter should attack, got %+v", e.fight.cmd)
			return
		}
		w.tryResolve(room)
		if e.fight != nil || run.battlesCompleted != 1 {
			t.Errorf("battle completion requires actual native settlement, saw %d", run.battlesCompleted)
			return
		}
		w.stepResidentScript(e)
		if run.isPatrolEncounter(area) || !w.residentEscapesWildEncounter(e, incidental) {
			t.Error("leaving the encounter stage should restore transit escape")
		}
		p.resident.script = nil
		practice := &residentFordePractice{door: aiWaypoint{exitFloor: e.floor}, encounter: area.Index}
		p.resident.training.fordePractice = practice
		if w.residentEscapesWildEncounter(e, incidental) {
			t.Error("the short practice should accept wild encounters in its approved area")
		}
		practice.encounter++
		if !w.residentEscapesWildEncounter(e, incidental) {
			t.Error("the short practice should flee incidental encounters along the approach")
		}
		practice.encounter, practice.walkingBack = area.Index, true
		if !w.residentEscapesWildEncounter(e, incidental) {
			t.Error("the short practice should flee even its target encounters on the return")
		}
	})
}
