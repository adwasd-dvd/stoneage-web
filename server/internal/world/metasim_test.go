package world

import (
	"os"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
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

// The #577 second sweep used these enemy IDs for the 39 whitelist templates
// and the wild benchmark whose default skills also changed in #583.
// Raising a pet from level one must preserve its full, ordered skill bar.
func TestMetaSimRegradePetDefaults(t *testing.T) {
	for _, dir := range []string{"../../../gamedata/battle", "../../../gamedata/map"} {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			t.Skipf("missing repository data: %s", dir)
		}
	}
	bd, err := data.LoadBattle("../../../gamedata")
	if err != nil {
		t.Fatal(err)
	}
	sim := NewMetaSim(&data.Game{Battle: bd}, Rules{}, 577)
	for _, tc := range []struct{ template, enemy int }{
		{38, 2248}, // Wild reference for the grade thresholds and mount comparisons.
		{4, 12}, {15, 1422}, {123, 2407}, {124, 2408}, {918, 1845},
		{985, 1979}, {986, 1980}, {1047, 2057}, {1048, 2058},
		{1180, 2561}, {1181, 2562}, {1189, 2574},
		{1190, 2575}, {1191, 2576}, {1192, 2577}, {1193, 2578}, {1194, 2579},
		{1195, 2580}, {1196, 2581}, {1197, 2582}, {1198, 2583}, {1199, 2584},
		{1200, 2585}, {1201, 2586}, {1202, 2587}, {1203, 2588}, {1204, 2589},
		{1205, 2590}, {1206, 2591}, {1207, 2592}, {1208, 2593}, {1209, 2594},
		{1221, 2606}, {1222, 2607}, {1227, 2612}, {1228, 2613},
		{1229, 2614}, {1230, 2615}, {3002, 3002},
	} {
		want := bd.Temps[tc.template]
		if want == nil {
			t.Fatalf("missing template %d", tc.template)
		}
		if tc.template == 38 && !slices.Contains(want.Skills[:], 828) {
			t.Errorf("wild reference missing poison: %v", want.Skills)
		}
		if !slices.Contains(want.Skills[:], 1) || !slices.Contains(want.Skills[:], 2) {
			t.Errorf("template %d missing attack or guard: %v", tc.template, want.Skills)
		}
		for _, level := range []int{30, 60, 90, 120} {
			p, err := sim.Pet(tc.enemy, 1, level)
			if err != nil {
				t.Fatal(err)
			}
			if p.TempNo != tc.template || p.Level != level || p.Slot != want.Slot || p.Skills != want.Skills {
				t.Errorf("enemy %d: got template %d level %d slots %d skills %v, want %d level %d slots %d skills %v",
					tc.enemy, p.TempNo, p.Level, p.Slot, p.Skills, tc.template, level, want.Slot, want.Skills)
			}
		}
	}
}
