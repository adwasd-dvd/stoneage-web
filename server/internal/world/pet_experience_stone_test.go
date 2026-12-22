package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPetExperienceStoneUsesNativeDataAndPersists(t *testing.T) {
	w, db, g := setup(t)
	const lowStone, level30Stone = 19298, 19299
	if d := g.Items[lowStone]; d == nil || d.UseFunc != "ITEM_useRecovery" || d.Field != 2 || d.Argument != "GETEXP|1163|1|1000" {
		t.Fatalf("missing native lower gold-scale stone: %+v", d)
	}
	if d := g.Items[level30Stone]; d == nil || d.Argument != "GETEXP|1163|30|400" {
		t.Fatalf("missing native level-30 stone: %+v", d)
	}
	c, _ := petOwner(t, w, db, "stone owner", 40, 100)
	id := int(c.ID)
	spirit := giveStoneExperiencePet(t, w, g, id, 20)
	ordinary := givePet(t, w, id, petEnemy(t, g, 1), 20)
	for _, item := range []int{lowStone, level30Stone, lowStone, lowStone, lowStone} {
		giveItem(w, id, item)
	}
	bag := data.EquipSlots
	w.ItemUse(id, bag, 0)
	w.ItemUse(id, bag+1, spirit+1)
	w.ItemUse(id, bag+2, ordinary+1)
	w.Do(func() {
		e := w.players[id]
		if e.inv[bag] == nil || e.inv[bag+1] != nil || e.inv[bag+2] != nil ||
			e.pets.Pets[spirit].Exp != 0 || e.pets.Pets[ordinary].Exp != 0 {
			t.Error("human target should preserve the stone; an underlevel or wrong pet consumes it without experience")
		}
		p := e.pets.Pets[spirit]
		p.Exp = g.Battle.NextLevelExp(p.Level) - 1
	})
	w.ItemUse(id, bag, spirit+1)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[spirit]
		if e.inv[bag] != nil || p.Level != 21 || p.Exp != 999 {
			t.Errorf("valid use: level=%d exp=%d item=%v", p.Level, p.Exp, e.inv[bag])
		}
		p.LimitLevel = p.Level
	})
	w.ItemUse(id, bag+3, spirit+1)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[spirit]
		if e.inv[bag+3] != nil || p.Level != 21 || p.Exp != 1999 {
			t.Errorf("personal level cap: level=%d exp=%d item=%v", p.Level, p.Exp, e.inv[bag+3])
		}
		p.Level = MaxLevel
		p.LimitLevel = MaxLevel
	})
	w.ItemUse(id, bag+4, spirit+1)
	if !w.Flush(3 * time.Second) {
		t.Fatal("failed to flush stone use")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := parsePets(saved.Pets).Pets[spirit]
	if p == nil || p.Exp != 1999 || p.Level != MaxLevel || parseInventory(saved.Items)[bag+4] != nil {
		t.Fatalf("maxed pet should consume stone without gaining experience, saved pet=%+v", p)
	}
}

func TestPetExperienceStonePetDoesNotEarnBattleExperience(t *testing.T) {
	w, db, g := setup(t)
	c, client := petOwner(t, w, db, "stone fighter", 40, 100)
	id := int(c.ID)
	spirit := giveStoneExperiencePet(t, w, g, id, 25)
	ordinary := givePet(t, w, id, petEnemy(t, g, 1), 25)
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[spirit].VariableAI = 10000
		e.pets.Pets[ordinary].VariableAI = 10000
		e.pets.Battle = spirit
		e.pets.Standby = 1 << ordinary
		e.addExp = addExp{power: 50, secs: 60}
		e.inv[data.SlotDeco1] = &Item{ID: 2849}
		w.Rules.EquipmentExpRate = 1
		en := enemyFighter(w, petEnemy(t, g, 1), 25, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		e.fight.b.F[5].SharedExp = 101
	})
	w.BattleCommand(id, "pet", -1, ordinary)
	w.BattlePetCommand(id, -1, -1)
	w.Do(func() {
		e := w.players[id]
		ft := e.fight
		if ft == nil || ft.pet != ordinary || ft.recalledPetExp[spirit] != 101 {
			t.Error("native swap did not record the recalled spirit's raw award")
			return
		}
		ft.b.F[5].SharedExp = 101
		w.endBattle(ft.room, 0)
	})
	end, ok := find[*proto.BattleEnd](client.take())
	if !ok || len(end.Pets) != 2 || end.Pets[0].Slot != spirit || end.Pets[0].Exp != 0 ||
		end.Pets[1].Slot != ordinary || end.Pets[1].Exp != 201 {
		t.Fatalf("shared battle award: %+v", end)
	}

	w.Do(func() {
		w.Rules.ShareExp = false
		e := w.players[id]
		e.pets.Battle = spirit
		en := enemyFighter(w, petEnemy(t, g, 1), 25, battle.EnemySlot(0))
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		en.HP, en.KilledBy, en.Exp = 0, 5, 101
		w.endBattle(e.fight.room, 0)
		if e.pets.Pets[spirit].Exp != 0 {
			t.Error("personal kills must not award experience to the spirit")
		}
	})
	end, ok = find[*proto.BattleEnd](client.take())
	if !ok || len(end.Pets) != 1 || end.Pets[0].Exp != 0 {
		t.Fatalf("personal battle award: %+v", end)
	}
}

func giveStoneExperiencePet(t *testing.T, w *World, g *data.Game, id, level int) int {
	t.Helper()
	enemy := g.Battle.Enemies[2514]
	if enemy == nil || enemy.TempNo != stoneExperiencePet {
		t.Fatalf("missing native refining spirit: %+v", enemy)
	}
	return givePet(t, w, id, enemy, level)
}
