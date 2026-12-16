package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentRefresh(t *testing.T) {
	w, db, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 709, y: 488})
		m := g.Items[32778]
		if m == nil || !residentRefreshSkill(w.cannedSkill(m)) {
			t.Error("missing refresh manual")
			return
		}
		wrong := *g.Battle.Skills[592]
		wrong.TrainingCode = "restricted"
		if residentRefreshSkill(&wrong) {
			t.Error("restricted variant")
		}
		pet := w.petAt(e, e.pets.Battle)
		// Only the active pet has room for this lesson in this fixture.
		for i, p := range e.pets.Pets {
			if p != nil && p != pet {
				e.pets.Standby |= 1 << i
			}
		}
		pet.Slot = 3
		pet.Skills = [7]int{1, 2, 3, -1, -1, -1, -1}
		w.addItem(e.inv, w.newItem(m))
		check := func() { e.aiActor.resident.nextPetResourceCheck = time.Time{}; w.stepResidentUsefulItems(e) }
		check()
		if countItem(e, 32778) != 1 || pet.Skills[1] != 2 {
			t.Error("overwrote full pet")
			return
		}
		pet.Skills[1] = -1
		check()
		if countItem(e, 32778) != 0 || pet.Skills[1] != 592 || pet.Skills[0] != 1 || pet.Skills[2] != 3 {
			t.Errorf("failed lesson %+v", pet.Skills)
			return
		}
		w.addItem(e.inv, w.newItem(m))
		pet.Skills[2] = -1
		check()
		if countItem(e, 32778) != 1 || pet.Skills[2] != -1 {
			t.Error("duplicate lesson")
		}
		w.saveAIActor(e)
	})
	if w.Panics() != 0 || t.Failed() {
		t.Fatal("lesson failed")
	}
	flushSaves(w)
	next := New(g, db, w.log, 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	a := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if p := next.petAt(e, e.pets.Battle); p == nil || p.Skills[1] != 592 || countItem(e, 32778) != 1 {
		t.Fatal("lost lesson or spare can")
	}
	next.rnd = rand.New(rand.NewPCG(1459, 1))
	enemy := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 50000, MaxHP: 50000, Level: 100, Atk: 1, Def: 500, Tactics: "gu:1"}
	next.startBattleWith(e, []*battle.Fighter{enemy}, nil, nil)
	ft := e.fight
	if ft == nil || ft.pet < 0 {
		t.Fatal("no fight")
	}
	owner, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
	if residentRefreshCommand(ft, pet) != nil {
		t.Fatal("healthy team")
	}
	poisonForRefresh(t, ft, enemy, owner, "毒", battle.StPoison)
	original := pet.Loyalty
	pet.Loyalty = 79
	if residentRefreshCommand(ft, pet) != nil {
		t.Fatal("disloyal caster")
	}
	pet.Loyalty = 80
	peer := &entity{fight: &fight{room: ft.room, b: ft.b, slot: 1, petCmd: &battle.Command{Kind: battle.Attack, Target: owner.Slot, Skill: g.Battle.Skills[592]}}}
	members := ft.room.members
	ft.room.members = append(members, peer)
	backup := &battle.Fighter{Slot: 6, HP: 800, MaxHP: 800, Def: 500, Pet: true, Loyalty: 79}
	backup.Skills[0] = g.Battle.Skills[592]
	ft.b.Add(backup)
	if residentRefreshCommand(ft, pet) == nil {
		t.Error("relied on disobedient backup")
	}
	backup.Loyalty = 80
	if residentRefreshCommand(ft, pet) != nil {
		t.Error("duplicate cure queued")
	}
	poisonForRefresh(t, ft, enemy, backup, "剧", battle.StDeepPoison)
	if residentRefreshCommand(ft, pet) == nil {
		t.Error("relied on deep-poisoned backup")
	}
	backup.HP = 0
	if residentRefreshCommand(ft, pet) == nil {
		t.Error("relied on defeated backup")
	}
	ft.b.F[6] = nil
	pet.Loyalty = original
	ft.room.members = members
	// A team heal takes precedence even when a cure is also available.
	hp, previous := owner.HP, pet.Skills[0]
	owner.HP = owner.MaxHP / 2
	pet.Skills[0] = g.Battle.Skills[712]
	ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
	next.aiBattleCommands(e)
	if ft.petCmd == nil || ft.petCmd.Skill == nil || ft.petCmd.Skill.ID != 712 {
		t.Error("lost urgent heal")
	}
	owner.HP, pet.Skills[0], ft.petCmd = hp, previous, nil
	for _, kind := range []battle.Kind{battle.Capture, battle.Escape, battle.PetSwap} {
		ft.cmd = &battle.Command{Kind: kind, Target: enemy.Slot}
		next.aiBattleCommands(e)
		if ft.petCmd != nil && residentRefreshSkill(ft.petCmd.Skill) {
			t.Error("interfered with protected order")
		}
		ft.petCmd = nil
	}
	ft.cmd = nil
	next.aiBattleCommands(e)
	if ft.petCmd == nil || !residentRefreshSkill(ft.petCmd.Skill) || ft.petCmd.Target != owner.Slot {
		t.Fatalf("missing cure %+v owner=%+v loyalty=%d", ft.petCmd, ft.cmd, pet.Loyalty)
	}
	next.tryResolve(ft.room)
	if owner.Status() != battle.StNone || residentRefreshCommand(ft, pet) != nil {
		t.Error("poison not cured or repeated")
	}
}

// Apply a multi-turn status via the native battle engine. The opposing
// fighter is commandable only during setup, then resumes normal tactics.
func poisonForRefresh(t *testing.T, ft *fight, enemy, target *battle.Fighter, option string, want int) {
	t.Helper()
	// A lone pet would end the encounter under EndWithoutPlayers.
	enemy.Player = true
	defer func() { enemy.Player = false }()
	poison := &data.Magic{Name: option, Func: "MAGIC_StatusChange", Option: option + " turn 8 成 100", Target: data.MagicTargetOther}
	for i := 0; i < 20 && target.Status() == battle.StNone; i++ {
		ft.b.Resolve(map[int]battle.Command{enemy.Slot: {Kind: battle.Magic, Magic: poison, Target: target.Slot}})
	}
	if target.Status() != want {
		t.Error("poison setup failed")
	}
}

func TestPlayerRefreshTurn(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "refresh", 90, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, petEnemy(t, g, 1), 50)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(1459, 2))
		e := w.players[id]
		e.pets.Battle = slot
		p := e.pets.Pets[slot]
		p.VariableAI = 10000
		p.Skills[0] = 592
		enemy := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 50000, MaxHP: 50000, Level: 100, Atk: 1, Def: 500, Tactics: "gu:1"}
		w.startBattleWith(e, []*battle.Fighter{enemy}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet < 0 {
			t.Error("no battle pet")
			return
		}
		poisonForRefresh(t, ft, enemy, ft.b.F[ft.slot], "毒", battle.StPoison)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("fight setup")
	}
	cl.take()
	w.BattleCommand(id, string(battle.Guard), -1, 0)
	w.BattlePetCommand(id, 0, 5) // target own pet, also cure the owner
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok {
		t.Fatal("no client turn")
	}
	for _, ev := range turn.Events {
		if ev.Actor == 5 && ev.Target == 0 && ev.Result == string(battle.MagicCure) && ev.Skill == "净化" && ev.Status == battle.StNone {
			return
		}
	}
	t.Errorf("missing team cure %+v", turn.Events)
}
