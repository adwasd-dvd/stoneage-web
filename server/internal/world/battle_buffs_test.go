package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestBattleItemBuffs(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "fruit", 60, 100)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	ps := givePet(t, w, id, enemy, 30)
	fruit, herb := g.Items[1221], g.Items[1721]
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = ps
		en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		if e.fight.pet != ps {
			t.Error("missing combat pet")
		}
	})
	cl.take()
	use := func(def *data.ItemDef, target int, want bool, msg string) {
		t.Helper()
		slot := bagSlot(w, id, def)
		var before int
		w.Do(func() { before = w.countItem(w.players[id], def.ID) })
		w.BattleCommand(id, "item", target, slot)
		w.BattlePetCommand(id, -1, 0)
		msgs := cl.take()
		turn, ok := find[*proto.BattleTurn](msgs)
		if !ok {
			t.Fatal("missing turn")
		}
		seen := false
		for _, ev := range turn.Events {
			if ev.Actor == 0 && ev.Kind == string(battle.UseItem) {
				seen = true
				if want && (ev.Target != target || ev.Result != string(battle.MagicHit)) || !want && (ev.Target != -1 || ev.Result != "" || ev.Effect != 0) {
					t.Errorf("incorrect feedback for %d", def.ID)
				}
			}
		}
		if !seen {
			t.Error("no battle item action")
		}
		got := fmtMsgs(msgs)
		if !strings.Contains(got, msg) {
			t.Errorf("item %d missing %q", def.ID, msg)
		}
		w.Do(func() {
			after := w.countItem(w.players[id], def.ID)
			if want {
				before--
			}
			if after != before {
				t.Errorf("item %d left %d want %d", def.ID, after, before)
			}
		})
	}
	w.Do(func() { w.players[id].addExp = addExp{argNum(fruit.Argument, "增", 0), 172800*60 - 60} })
	use(fruit, 0, false, "已达上限")
	w.Do(func() { w.players[id].addExp = addExp{} })
	use(fruit, battle.EnemySlot(0), false, "只能为自己或自己的宠物使用")
	w.Do(func() {
		w.players[id].pets.Pets[ps].fruitEffect = addExp{argNum(fruit.Argument, "增", 0), 172800*60 - 60}
	})
	use(fruit, 5, false, "已达上限")
	w.Do(func() { w.players[id].pets.Pets[ps].fruitEffect = addExp{} })
	use(fruit, 5, true, "学习经验的能力提升")
	use(fruit, 5, true, "学习经验的能力提升")
	w.Do(func() {
		if w.players[id].pets.Pets[ps].fruitEffect.secs != 120*argNum(fruit.Argument, "分", 0) {
			t.Error("pet duration did not accumulate")
		}
	})
	w.Do(func() {
		if w.players[id].addExp.secs != 0 {
			t.Error("pet fruit granted owner XP")
		}
	})
	use(fruit, 0, true, "学习经验的能力提升")
	use(fruit, 0, true, "学习经验的能力提升")
	use(herb, 0, true, "水中呼吸时间增加")
	use(herb, 0, false, "水中呼吸时间不得累积")
	var want addExp
	w.Do(func() {
		e := w.players[id]
		want = addExp{argNum(fruit.Argument, "增", 0), 2 * 60 * argNum(fruit.Argument, "分", 0)}
		if e.addExp != want || e.water != waterBreathMinutes(herb) {
			t.Errorf("boosts %+v, %d", e.addExp, e.water)
		}

	})

	slot := bagSlot(w, id, fruit)

	w.BattleCommand(id, "item", 0, slot)
	w.Do(func() {
		ft := w.players[id].fight
		if ft.cmd == nil {
			t.Error("not awaiting pet")
			return
		}
		ft.b.F[ft.slot].HP = 0
	})
	w.BattlePetCommand(id, -1, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || e.addExp != want {
			t.Error("used fruit while down")
		}
		if e.fight != nil {
			w.endBattle(e.fight.room, 0)
		}
	})
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if e.addExp != want || e.water != 0 || e.inv[slot] == nil || e.pets.Pets[ps].fruitEffect.secs != 0 {
			t.Error("wrong buff or inventory after reconnect")
		}
	})
}
