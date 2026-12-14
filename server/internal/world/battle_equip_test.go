package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestBattleEquipAndRelog(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "battle-gear", 80, 80)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	const last = data.ItemSlots - 1
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < len(e.inv); i++ {
			e.inv[i] = w.newItem(g.Items[1221])
		}
		e.inv[data.SlotArm] = w.newItem(g.Items[100])
		e.inv[last] = w.newItem(g.Items[400])
		e.inv[last].Dur = 50000
		e.inv[last-1] = w.newItem(g.Items[angelTokenID])
		e.inv[last-2] = w.newItem(g.Items[2995])
		e.inv[last-3] = w.newItem(g.Items[1231])
		e.inv[data.SlotDeco1] = w.newItem(g.Items[1300])
		e.inv[data.SlotDeco2] = w.newItem(g.Items[1231])
		w.updateSprite(e)
		en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		f := e.fight.b.F[0]
		f.HP, f.MP = 35, 20
	})
	cl.take()
	w.BattleCommand(id, "item", 0, last)
	msgs := cl.take()
	turn, ok := find[*proto.BattleTurn](msgs)
	if !ok {
		t.Fatal("no turn")
	}
	changed := false
	for _, ev := range turn.Events {
		if ev.Actor == 0 && ev.Kind == "equip" && ev.Equipment != nil && ev.Equipment.Ranged && ev.Sprite == 100004 && ev.HP == 35 && ev.ActorMp == 20 {
			changed = true
		}
	}
	_, invOK := find[*proto.Inventory](msgs)
	status, statusOK := find[*proto.Status](msgs)
	if !changed || !invOK || !statusOK || status.HP != 35 || status.Mp != 20 {
		t.Fatal("missing equipment, inventory or status update")
	}
	w.Do(func() {
		e := w.players[id]
		f := e.fight.b.F[0]
		if e.inv[data.SlotArm].ID != 400 || e.inv[last].ID != 100 || f.Weapon != data.ItemBow || f.FixAtk != w.stats(e).Atk || e.inv[data.SlotArm].Dur != 50000 {
			t.Error("incorrect full-bag swap")
		}
	})
	w.BattleCommand(id, "item", 0, last-1)
	if !chatHas(cl.take(), "无法装备") {
		t.Error("unassigned angel token accepted")
	}
	w.BattleCommand(id, "item", 0, last-2)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotBelt] == nil || e.inv[last-2] != nil || e.fight.b.F[0].MaxHP != w.stats(e).MaxHP {
			t.Error("extended slot or HP not updated")
		}
		e.inv[last-3].Dur = 12345
	})
	w.BattleCommand(id, "item", 0, last-3)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotDeco2].Dur != 12345 || e.inv[data.SlotDeco1].ID != 1300 || e.inv[last-3] == nil || e.inv[last-1].ID != angelTokenID {
			t.Error("wrong decoration or binding")
		}
		w.endBattle(e.fight.room, 0)
	})
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotArm].ID != 400 || e.inv[last].ID != 100 || e.inv[data.SlotDeco2].Dur != 12345 || e.sprite != 100004 {
			t.Error("gear did not survive relog")
		}
	})
}
