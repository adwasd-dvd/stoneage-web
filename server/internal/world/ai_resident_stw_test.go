package world

import (
	"encoding/json"
	"os"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentSTWTraining(t *testing.T) {
	raw, err := os.ReadFile("testdata/stw_training.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name                                   string
		HP, Pet, Ride, MP, First, Slot, Target int
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatal("invalid STW cases", err)
	}
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.inv = &inventory{}
		area := &data.EncountArea{Floor: e.floor, Index: 72}
		tr := &playerAssistTraining{area: area.Index, destination: residentTrainingDestination{campaign: true, floor: area.Floor}}
		e.assistTask = &playerAssistTask{state: "running", training: tr}
		run := &residentSharedAssist{entity: e, task: e.assistTask}
		p.resident.sharedAssist = run
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 9999, MaxHP: 9999, Atk: 1, Def: 20, Tactics: "gu:1", Level: 10}
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		ft := e.fight
		me, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		if !pet.Alive() || !w.residentSTWTraining(e) {
			t.Error("missing campaign or deployed pet")
			return
		}
		pair := w.selectedTrainingPair(e)
		me.MaxHP, pet.MaxHP, me.MaxMP = 1000, 1000, 100
		for _, tc := range cases {
			me.HP, pet.HP, me.MP = tc.HP, tc.Pet, tc.MP
			me.Ride = &battle.Mount{HP: tc.Ride, MaxHP: 1000}
			e.inv = &inventory{}
			for i, id := range []int{1500, 1501, 1512} {
				e.inv[tc.First+i] = w.newItem(g.Items[id])
			}
			cmd := w.residentTurnRecovery(e, me, true)
			slot, target := -1, -1
			if cmd != nil && cmd.Kind == battle.UseItem {
				slot, target = cmd.ItemSlot, cmd.Target
			}
			if slot != tc.Slot || target != tc.Target {
				t.Errorf("%s: got slot %d target %d, want %d/%d", tc.Name, slot, target, tc.Slot, tc.Target)
			}
		}
		me.Ride = nil
		me.HP, pet.HP, me.MP = 900, 699, 50
		e.inv = &inventory{9: {ID: 1501, QuestReward: true}, 10: {ID: 2401}, 11: {ID: 2456}, 12: {ID: 1501, Merged: true}, 13: {ID: 1500}, 14: {ID: 1501}}
		e.assistTask.state = "paused"
		if w.residentSTWTraining(e) {
			t.Error("paused task")
		}
		e.assistTask.state = "running"
		run.closed = true
		if w.residentSTWTraining(e) {
			t.Error("closed run")
		}
		run.closed = false
		ft.room.pvp = true
		if w.residentSTWTraining(e) {
			t.Error("PvP")
		}
		ft.room.pvp = false
		ft.room.npc = &entity{}
		if w.residentSTWTraining(e) {
			t.Error("NPC")
		}
		ft.room.npc = nil
		tr.destination.petPair = true
		tr.pair = trainingPair{battle: &Pet{}}
		if w.residentSTWTraining(e) {
			t.Error("substitute pet")
		}
		tr.destination.petPair = false
		if w.residentSTWTraining(&entity{assistTask: e.assistTask}) {
			t.Error("human")
		}
		tr.area++
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
			t.Error("travel escape superseded", ft.cmd)
		}
		tr.area--
		ft.cmd, ft.petCmd = nil, nil
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.UseItem || ft.cmd.ItemSlot != 13 || ft.cmd.Target != pet.Slot || ft.petCmd == nil {
			t.Error("expected first ordinary medicine for the original pet", ft.cmd)
			return
		}
		w.aiBattleCommands(e)
		if e.inv[13] == nil || pet.HP != 699 {
			t.Error("command selection consumed a dose")
		}
		ft.b.Surprised = -1
		w.resolveTurn(ft.room)
		if pet.HP <= 699 || e.inv[13] != nil || e.inv[14] == nil || e.inv[9] == nil || w.selectedTrainingPair(e) != pair {
			t.Error("native recovery must consume only the selected dose and keep the lineup", pet.HP)
		}
	})
}
