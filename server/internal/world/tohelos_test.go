package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestTohelosBattle(t *testing.T) {
	w, db, g := setup(t)
	def := g.Items[13000]
	if def == nil || def.UseFunc != "ITEM_useEffectTohelos" || def.Field != 1 || def.Target != 0 || def.Argument != "-80|100" {
		t.Fatal("wrong meat data")
	}
	ca, cla := petOwner(t, w, db, "leader", 50, 60)
	cb, clb := petOwner(t, w, db, "member", 50, 60)
	a, b := int(ca.ID), int(cb.ID)
	slot := bagSlot(w, b, def)
	w.ItemUse(b, slot, 0)
	enemy := petEnemy(t, g, 1)
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if eb.inv[slot] == nil || eb.tohelos.steps != 0 {
			t.Error("field use")
		}
		if it := invItem(slot, eb.inv[slot], def); !it.Usable || it.Equip >= 0 || !strings.Contains(it.Memo, "消耗整格") {
			t.Error("missing advance warning")
		}
		w.joinPartyMain(eb, ea)
		en := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(ea, []*battle.Fighter{en}, nil, nil)
	})
	turn := func(target int) {
		w.BattleCommand(b, "item", target, slot)
		w.BattleCommand(a, "guard", 0, 0)
	}
	turn(0)
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if eb.inv[slot] == nil || ea.tohelos.steps != 0 || eb.tohelos.steps != 0 {
			t.Error("wrong target")
		}
		ea.tohelos = tohelosEffect{50, 5}
		eb.inv[slot].Pile = 2
	})
	w.BattleCommand(b, "item", 1, slot)
	var original *Item
	w.Do(func() {
		e := w.players[b]
		original = e.inv[slot]
		e.inv[slot] = w.newItem(g.Items[1221])
	})
	w.BattleCommand(a, "guard", 0, 0)
	w.Do(func() {
		e := w.players[b]
		if e.inv[slot] == nil || e.inv[slot].ID != 1221 || w.players[a].tohelos.steps != 5 {
			t.Error("changed slot consumed")
		}
		e.inv[slot] = original
	})
	cla.take()
	clb.take()
	turn(1)
	got := clb.take()
	if _, ok := find[*proto.Inventory](got); !ok || !strings.Contains(fmtMsgs(got), "遇敌率") || !strings.Contains(fmtMsgs(cla.take()), "member 抓到了") {
		t.Error("missing refresh or party messages")
	}
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if eb.inv[slot] != nil || ea.tohelos != (tohelosEffect{0, 100}) || eb.tohelos.steps != 0 {
			t.Error("leader overwrite or consumption")
		}
		w.endBattle(ea.fight.room, 0)
		ea.closeBattleScreen()
		eb.closeBattleScreen()
	})
	<-w.Leave(b, clb)
	<-w.Leave(a, cla)
	for _, c := range []struct {
		id int
		cl *fakeClient
	}{{a, cla}, {b, clb}} {
		acc := ca.AccountID
		if c.id == b {
			acc = cb.AccountID
		}
		saved, err := db.GetCharacter(t.Context(), acc, int64(c.id))
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, c.cl)
		w.Do(func() {
			e := w.players[c.id]
			if e.tohelos.steps != 0 || w.countItem(e, def.ID) != 0 {
				t.Error("effect or item survived reconnect")
			}
		})
	}
}

func TestTohelosSteps(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "walker", 50, 60)
	id := int(c.ID)
	slot := bagSlot(w, id, g.Items[13000])
	enemy := petEnemy(t, g, 1)
	w.Do(func() {
		e := w.players[id]
		en := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
	})
	w.BattleCommand(id, "item", 0, slot)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] != nil || e.tohelos.steps != 100 {
			t.Error("self use")
		}
		w.endBattle(e.fight.room, 0)
		e.closeBattleScreen()
		w.movePlayer(e, e.x, e.y, -1)
		if e.tohelos.steps != 100 {
			t.Error("rejected movement counted")
		}
		for d, m := range MOVE {
			if g.Tiles.Walkable(g.Floors[e.floor], e.x+m[0], e.y+m[1]) {
				w.movePlayer(e, e.x, e.y, d)
				break
			}
		}
		if e.tohelos.steps != 99 {
			t.Error("expected one step")
		}
		for range 99 {
			w.stepTohelos(e)
		}
		w.stepTohelos(e)
		if e.tohelos != (tohelosEffect{}) {
			t.Error("did not expire")
		}
	})
	if strings.Count(fmtMsgs(cl.take()), "道具的效力已到") != 1 {
		t.Error("expiration notification")
	}
	for _, v := range [][4]int{{0, 100, 17, 17}, {25, 2, 5, 7}, {25, 1, 86, 100}, {25, 0, 5, 5}, {25, 1, -2, 0}} {
		if got := (tohelosEffect{v[0], v[1]}).bound(v[2]); got != v[3] {
			t.Errorf("%v got %d", v, got)
		}
	}
}

func TestTohelosInvalidArguments(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "badarg", 50, 60)
	id := int(c.ID)
	def := *g.Items[13000]
	slot := bagSlot(w, id, &def)
	cl.take()
	w.Do(func() {
		e := w.players[id]
		item := e.inv[slot]
		item.Pile = 2
		before := tohelosEffect{25, 7}
		e.tohelos = before
		for _, arg := range []string{"-80", "-80|", "oops|100", "1|2|3", "1|2147483648"} {
			def.Argument = arg
			if w.useTohelos(e, slot, &def) || e.inv[slot] != item || item.count() != 2 || e.tohelos != before {
				t.Errorf("changed state on invalid argument %q", arg)
			}
		}
	})
	if strings.Count(fmtMsgs(cl.take()), "未消耗") != 5 {
		t.Error("missing refusal")
	}
}
