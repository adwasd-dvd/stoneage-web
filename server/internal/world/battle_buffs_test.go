package world

import (
	"fmt"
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

// Exercise the normal turn resolver, including changes between the two commands.
func TestTimedBattleItems(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "timed", 60, 100)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	ps := givePet(t, w, id, enemy, 30)
	var fruit, herb string
	var floor int
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = ps
		en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		floor = e.floor
		e.floor = 8015
		e.inv[9] = w.newItem(g.Items[1221]) // same use function, different family
		e.inv[10] = w.newItem(g.Items[1721])
		e.inv[11] = w.newItem(g.Items[20576])
		e.inv[11].Pile = 2
		e.inv[12] = w.newItem(g.Items[20577])
		if x, y := w.timedBattleItems(e); x != "" || y != "" {
			t.Error("non-wild encounter")
		}
		e.fight.room.practiceArea = &data.EncountArea{}
		fruit, herb = e.inv[11].dropGuard(), e.inv[10].dropGuard()
		e.water = 0
		w.sendInventory(e)
		w.sendBattleStart(e, 0, 0, 0)
	})
	var offered, bag bool
	for _, m := range cl.take() {
		if inv, ok := m.(*proto.Inventory); ok {
			var gotFruit, gotHerb bool
			for _, it := range inv.Items {
				gotFruit = gotFruit || it.Slot == 11 && it.Guard == fruit && it.Pile == 2
				gotHerb = gotHerb || it.Slot == 10 && it.Guard == herb && it.Pile == 1
			}
			bag = gotFruit && gotHerb
		}
		if start, ok := m.(*proto.BattleStart); ok && start.Wild {
			offered = start.TimedExpGuard == fruit && start.TimedWaterGuard == herb
		}
	}
	if !bag || !offered || fruit == "" || herb == "" {
		t.Fatal("missing or wrong native choices")
	}
	w.Do(func() {
		e := w.players[id]
		if w.timedBattleItemValid(e, 11, 5, fruit) || w.timedBattleItemValid(e, 12, 0, fruit) {
			t.Error("wrong target or replacement")
		}
		e.inv[24], e.inv[11], e.inv[12] = e.inv[11], nil, nil
		if x, _ := w.timedBattleItems(e); x != fruit || !w.timedBattleItemValid(e, 24, 0, fruit) {
			t.Error("second page fruit not offered")
		}
		e.inv[53], e.inv[24] = e.inv[24], nil
		if x, _ := w.timedBattleItems(e); x != fruit || !w.timedBattleItemValid(e, 53, 0, fruit) ||
			w.timedBattleItemValid(e, 24, 0, fruit) || w.timedBattleItemValid(e, 54, 0, fruit) {
			t.Error("last bag slot or stale position")
		}
		e.inv[11], e.inv[53] = e.inv[53], nil
		it := e.inv[11]
		for _, changed := range []Item{{ID: it.ID, Name: "自定义"}, {ID: it.ID, Merged: true}, {ID: it.ID, QuestReward: true}} {
			e.inv[11] = &changed
			if x, _ := w.timedBattleItems(e); x != "" {
				t.Error("special item selected")
			}
		}
		e.inv[11] = it
		e.floor = 1000
		if _, y := w.timedBattleItems(e); y != "" {
			t.Error("breathing on land")
		}
		e.floor = 8015
	})
	use := func(slot int, guard string, change func(*entity), ok bool) {
		t.Helper()
		w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "item", Item: slot, TimedGuard: guard})
		if change != nil {
			w.Do(func() { change(w.players[id]) })
		}
		w.BattlePetCommand(id, -1, 0)
		turn, found := find[*proto.BattleTurn](cl.take())
		if !found {
			t.Fatal("missing resolved turn")
		}
		hit := false
		for _, ev := range turn.Events {
			if ev.Actor == 0 && ev.Kind == "item" && ev.Target == 0 && ev.Result == "hit" {
				hit = true
			}
		}
		if hit != ok {
			t.Errorf("slot %d hit %v want %v", slot, hit, ok)
		}
	}
	use(11, "stale", nil, false)
	use(11, fruit, func(e *entity) { e.inv[9], e.inv[11] = e.inv[11], e.inv[9] }, false)
	w.Do(func() {
		e := w.players[id]
		if e.inv[11] == nil || e.inv[9].count() != 2 || e.addExp.secs != 0 {
			t.Error("spent replacement or stale item")
		}
		e.inv[9], e.inv[11] = e.inv[11], e.inv[9]
	})
	use(11, fruit, func(e *entity) { e.addExp = addExp{100, 1800} }, false)
	w.Do(func() {
		e := w.players[id]
		if e.inv[11].count() != 2 || e.addExp.power != 100 || e.addExp.secs != 1800 {
			t.Error("overwrote an effect granted while waiting for pet")
		}
		e.addExp = addExp{}
	})
	use(11, fruit, nil, true)
	use(10, herb, func(e *entity) { e.inv[10].Pile = 2 }, false)
	w.Do(func() {
		e := w.players[id]
		if e.inv[11].count() != 1 || e.addExp.secs <= 0 || e.water != 0 || e.inv[10].count() != 2 {
			t.Error("wrong quantity or buff")
		}
		e.inv[10].Pile = 1
	})
	use(10, herb, nil, true)
	w.Do(func() {
		e := w.players[id]
		if e.inv[10] != nil || e.water != 60 {
			t.Error("single herb not applied")
		}
		e.inv[10] = w.newItem(g.Items[1721])
		if x, y := w.timedBattleItems(e); x != "" || y != "" {
			t.Error("active effects must suppress both groups")
		}
		e.floor = floor
		e.fight.room.practiceArea = nil
		w.endBattle(e.fight.room, 0)
	})
}

func TestSTWBattleDose(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-battle-dose", 60, 100)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	ps := givePet(t, w, id, enemy, 30)
	cl.take()
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		e.pets.Battle = ps
		en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		e.inv[9] = w.newItem(g.Items[stackTestMeat])
		e.inv[9].Pile = 3
		e.fight.b.F[0].HP, e.fight.b.F[5].HP = 1, 1
	})
	use := func(target int, guard string, change func(*entity), want bool) {
		t.Helper()
		var hp, pile int
		w.Do(func() {
			e := w.players[id]
			hp, pile = e.fight.b.F[target].HP, e.inv[9].count()
		})
		w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "item", Item: 9, Target: target, DoseGuard: guard})
		if change != nil {
			w.Do(func() { change(w.players[id]) })
		}
		w.BattlePetCommand(id, -1, 0)
		if _, ok := find[*proto.BattleTurn](cl.take()); !ok {
			t.Fatal("no battle turn")
		}
		w.Do(func() {
			e := w.players[id]
			if want {
				pile--
			}
			if e.inv[9] == nil || e.inv[9].count() != pile || (e.fight.b.F[target].HP > hp) != want {
				t.Errorf("target %d expected healed=%v and %d remaining, got HP %d -> %d",
					target, want, pile, hp, e.fight.b.F[target].HP)
			}
		})
	}
	token := func() string {
		cl.take()
		w.Do(func() { w.sendInventory(w.players[id]) })
		bag, ok := find[*proto.Inventory](cl.take())
		if !ok || len(bag.Items) != 1 || bag.Items[0].BattleRecovery != "hp" {
			t.Fatal("no battle medicine")
		}
		i := bag.Items[0]
		return fmt.Sprintf("%s:%s:%d", i.Guard, i.Instance, i.Pile)
	}
	swap := func(e *entity) {
		other := *e.inv[9]
		e.inv[9] = &other
	}
	stale := token()
	w.Do(func() {
		e := w.players[id]
		for _, slot := range []int{23, 24, 38, 39, 53} {
			e.inv[slot], e.inv[9] = e.inv[9], nil
			if !w.validBattleDose(e, slot, stale) || w.validBattleDose(e, 9, stale) {
				t.Errorf("dose position %d", slot)
			}
			e.inv[9], e.inv[slot] = e.inv[slot], nil
		}
		if w.validBattleDose(e, 8, stale) || w.validBattleDose(e, 54, stale) {
			t.Error("dose outside the bag")
		}
	})
	use(0, stale, swap, false) // replacement while waiting for the pet command
	use(0, stale, nil, false)  // replacement before the human command
	fresh := token()
	use(0, fresh, nil, true)
	use(5, fresh, nil, false) // same instance but a different pile
	use(5, token(), nil, true)
}
