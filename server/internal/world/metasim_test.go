package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// The offline harness must settle a win exactly as a live battle does,
// including expRate and the level-gap rule (#577).
func TestMetaSimExperienceMatchesBattleSettlement(t *testing.T) {
	w, db, g := setup(t)
	const level, enemyLevel = 40, 30 // ten levels above the enemy: KillExp keeps 10/15
	petE, foe := petEnemy(t, g, 1), petEnemy(t, g, 2)
	c, client := petOwner(t, w, db, "metasim-xp", level, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, petE, level)
	enemyExp := 0
	w.Do(func() {
		w.Rules.ExpRate, w.Rules.ShareExp = 3, true
		e := w.players[id]
		e.char.HP = -1
		e.pets.Battle = slot
		e.pets.Pets[slot].VariableAI = battle.MaxVariableAI
		en := enemyFighter(w, foe, enemyLevel, battle.EnemySlot(0))
		en.HP, en.Tactics = 1, "gu:1"
		enemyExp = en.Exp
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	var end *proto.BattleEnd
	for round := 0; round < 20 && end == nil; round++ {
		w.BattleCommand(id, "attack", battle.EnemySlot(0), -1)
		w.BattlePetCommand(id, 0, battle.EnemySlot(0))
		if got, ok := find[*proto.BattleEnd](client.take()); ok {
			end = got
		}
	}
	if end == nil || end.Result != "win" {
		t.Fatalf("live battle did not end in a win: %+v", end)
	}
	want := battle.KillExp(enemyExp, level, enemyLevel) * 3
	if want >= enemyExp*3 || end.Exp != want {
		t.Fatalf("live award %d, want %d with the level-gap rule", end.Exp, want)
	}
	var livePet int
	for _, p := range end.Pets {
		if p.Slot == slot {
			livePet = p.Exp
		}
	}

	ms := NewMetaSim(g, w.Rules, 1)
	b := ms.NewBattle()
	m, err := ms.Join(b, MetaSimBuild{Level: level, Vital: 20, Str: 20, Tgh: 10, Dex: 10, Earth: 10, Charm: 100,
		Pet: &MetaSimPet{EnemyID: petE.ID, Level: level}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	en := battle.NewEnemy(battle.EnemySpec{Enemy: foe, Temp: g.Battle.Temps[foe.TempNo], Level: enemyLevel}, battle.EnemySlot(0), g.Battle.Skills, ms.Rand())
	en.HP, en.Tactics = 1, "gu:1"
	b.Add(en)
	win := -1
	for round := 0; round < 20 && win < 0; round++ {
		b.Resolve(map[int]battle.Command{
			0: {Kind: battle.Attack, Target: battle.EnemySlot(0)},
			5: {Kind: battle.Attack, Target: battle.EnemySlot(0), Skill: m.BattlePet().Skills[0]},
		})
		if over, side := b.Over(); over {
			win = side
		}
	}
	xp := m.Experience(win)
	if win != 0 || xp.Char != end.Exp || xp.Pet != livePet || xp.RawChar != battle.KillExp(enemyExp, level, enemyLevel) {
		t.Fatalf("harness settled %+v (win %d), live settled character %d pet %d", xp, win, end.Exp, livePet)
	}
}
