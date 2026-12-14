package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestPassengerItems(t *testing.T) {
	w, db := setupQuestChains(t)
	g := w.game
	spell, _ := magicItem(t, g, "MAGIC_Metamo")
	c, cl := petOwner(t, w, db, "traveller", 60, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 10)
	mirror := bagSlot(w, id, g.Items[19689])
	necklace := bagSlot(w, id, g.Items[19624])
	es := equipMagicItem(w, id, spell)
	for _, air := range []bool{false, true} {
		var vehicle *entity
		for _, n := range w.buses {
			if (air && n.bus.airplane && n.bus.routes[0].name == "玛丽娜丝～奇努伊") || (!air && !n.bus.airplane && n.bus.routes[0].name == "萨姆吉尔～玛丽那丝之间") {
				vehicle = n
				break
			}
		}
		if vehicle == nil {
			t.Fatalf("missing vehicle air=%v", air)
		}
		w.Do(func() {
			e := w.players[id]
			w.placeOnFloor(e, vehicle.floor, vehicle.x-1, vehicle.y, 5)
			e.char.Gold = 5000
			e.char.MP = 1000
			w.busBoard(e, vehicle)
			if !e.isPassenger() {
				t.Error("boarding failed")
			}
		})
		cl.take()
		w.ItemUse(id, necklace, ps+1)
		w.ItemUse(id, mirror, ps+1)
		w.ItemUse(id, mirror, 0)
		w.MagicUse(id, es, ps+1)
		got := fmtMsgs(cl.take())
		if strings.Count(got, "搭乘中不能变身") != 3 || !strings.Contains(got, "搭乘中无法使用") {
			t.Errorf("missing refusals air=%v", air)
		}
		w.Do(func() {
			e := w.players[id]
			if e.metamo != nil || e.follow != nil || e.pets.Pets[ps] == nil || e.inv[necklace] == nil || e.inv[mirror] == nil || e.char.MP != 1000 {
				t.Error("passenger effect or cost")
			}
			w.leaveParty(vehicle, false)
		})
	}
	leader, _ := petOwner(t, w, db, "friend", 60, 60)
	w.Do(func() {
		e, a := w.players[id], w.players[int(leader.ID)]
		w.placeOnFloor(e, a.floor, a.x, a.y, 5)
		w.joinPartyMain(e, a)
	})
	w.MagicUse(id, es, ps+1)
	w.Do(func() {
		e := w.players[id]
		if e.metamo == nil || e.char.MP >= 1000 {
			t.Error("normal member could not cast")
		}
	})
	w.ItemUse(id, mirror, 0)
	w.ItemUse(id, necklace, ps+1)
	w.Do(func() {
		e := w.players[id]
		if e.isPassenger() || !e.isFollower() || e.metamo != nil || e.follow == nil || e.inv[mirror] != nil || e.inv[necklace] == nil {
			t.Error("ordinary party blocked")
		}
	})
}

func TestPetFollowBattleRefusal(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "walker", 60, 60)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	ps := givePet(t, w, id, enemy, 30)
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = ps
		en := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	for _, item := range []int{19011, 19012, 19013, 19014, 19537, 19624, 21581} {
		def := g.Items[item]
		if def == nil || def.UseFunc != "ITEM_petFollow" || def.Field != 0 || def.Target != 1 {
			t.Fatal(item)
		}
		slot := bagSlot(w, id, def)
		cl.take()
		w.BattleCommand(id, "item", 5, slot)
		w.BattlePetCommand(id, -1, 0)
		if !strings.Contains(fmtMsgs(cl.take()), "宠物跟随失败") {
			t.Errorf("%d missing refusal", item)
		}
		w.Do(func() {
			e := w.players[id]
			if e.follow != nil || e.pets.Pets[ps] == nil || e.inv[slot] == nil || e.pets.Battle != ps {
				t.Error("battle changed assets")
			}
		})
	}
}

func TestPetFollowBattleMemberTarget(t *testing.T) {
	w, db, g := setup(t)
	leader, _ := petOwner(t, w, db, "head", 60, 60)
	member, cl := petOwner(t, w, db, "member", 60, 60)
	a, b := int(leader.ID), int(member.ID)
	enemy := petEnemy(t, g, 1)
	pa, pb := givePet(t, w, a, enemy, 30), givePet(t, w, b, enemy, 30)
	slot := bagSlot(w, b, g.Items[19624])
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		w.joinPartyMain(eb, ea)
		ea.pets.Battle, eb.pets.Battle = pa, pb
		en := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(ea, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	for _, target := range []int{5, 6} {
		cl.take()
		w.BattleCommand(b, "item", target, slot)
		w.BattleCommand(a, "guard", 0, 0)
		w.BattlePetCommand(a, -1, 0)
		w.BattlePetCommand(b, -1, 0)
		msgs := cl.take()
		if _, ok := find[*proto.BattleTurn](msgs); !ok || strings.Contains(fmtMsgs(msgs), "宠物跟随失败") != (target == 6) {
			t.Errorf("wrong member target %d", target)
		}
		w.Do(func() {
			ea, eb := w.players[a], w.players[b]
			if ea.follow != nil || eb.follow != nil || ea.pets.Pets[pa] == nil || eb.pets.Pets[pb] == nil || eb.inv[slot] == nil {
				t.Error("member battle changed assets")
			}
		})
	}
}
