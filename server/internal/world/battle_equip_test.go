package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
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
			return
		}
		// A subsequent hit must wear only the newly equipped weapon.
		oldDur := e.inv[last].Dur
		e.fight.b.OnHit(f, e.fight.b.F[battle.EnemySlot(0)], 100)
		if e.inv[data.SlotArm].Dur >= 50000 || e.inv[last].Dur != oldDur {
			t.Error("hit wore the wrong weapon")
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

func TestBattleEquipDuel(t *testing.T) {
	w, db, g := setup(t)
	a, ac := petOwner(t, w, db, "gear-angel", 80, 80)
	h, hc := petOwner(t, w, db, "gear-hero", 80, 80)
	now := w.now().Unix()
	m, err := db.OfferAngelMission(t.Context(), store.AngelMission{AngelID: a.ID, HeroID: h.ID, Mission: 1, Deadline: now + 3600}, [2]store.AngelMissionEvents{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(t.Context(), m.ID, store.AngelMissionActor{ID: a.ID}, now, now+3600, "[]"); err != nil {
		t.Fatal(err)
	}
	id, peer := int(a.ID), int(h.ID)
	var slot int
	w.Do(func() {
		e := w.players[id]
		e.inv[23] = w.newItem(g.Items[angelTokenID])
		e.inv[23].AngelMissionID = m.ID
		e.inv[24] = w.newItem(g.Items[400])
		if !w.startDuel(w.players[peer], e) {
			t.Error("no duel")
			return
		}
		slot = e.fight.slot
	})
	if t.Failed() {
		return
	}
	for i, from := range []int{24, 23, 23} {
		ac.take()
		hc.take()
		w.BattleCommand(id, "item", slot, from)
		w.Do(func() {
			e := w.players[id]
			if e.inv[from] == nil {
				t.Error("premature swap")
				return
			}
			if i == 1 {
				e.inv[from] = w.newItem(g.Items[400])
			}
		})
		w.BattleCommand(peer, "guard", 0, 0)
		for _, msgs := range [][]proto.Message{ac.take(), hc.take()} {
			turn, ok := find[*proto.BattleTurn](msgs)
			if !ok {
				t.Fatal("duel did not resolve")
			}
			got := false
			for _, ev := range turn.Events {
				if ev.Kind == "equip" && ev.Actor == slot {
					got = true
				}
			}
			if got != (i == 2) {
				t.Errorf("turn %d equip=%v", i, got)
			}
		}
		w.Do(func() {
			e := w.players[id]
			if e.inv[data.SlotArm] != nil || e.inv[24] == nil {
				t.Error("extended or replaced item accepted")
			}
			if i == 1 {
				e.inv[23] = w.newItem(g.Items[angelTokenID])
				e.inv[23].AngelMissionID = m.ID
			}
			if i == 2 {
				if e.inv[23] != nil || e.inv[data.SlotDeco1] == nil || e.inv[data.SlotDeco1].AngelMissionID != m.ID {
					t.Error("lost mission binding")
				}
				w.endBattle(e.fight.room, -1)
			}
		})
	}
}
