package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 战斗中换宠物（"S|n"，BATTLE_PetIn / PetOut）：收回在场的宠物、叫出另一只，新宠物下回合才行动；"S|-1" 只收回；倒下的叫不出来。
func TestPetSwap(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "swapper", 20, 100)
	id := int(c.ID)
	a := givePet(t, w, id, ene, 10)
	b := givePet(t, w, id, ene, 12)
	dead := givePet(t, w, id, ene, 5)
	w.PetState(id, a, "battle")
	w.PetState(id, b, "standby")
	w.PetState(id, dead, "standby")
	w.Do(func() {
		e := w.players[id]
		for _, p := range e.pets.Pets {
			if p != nil {
				p.VariableAI = 100 * 100
			}
		}
		e.pets.Pets[dead].HP = 0
		en := enemyFighter(w, ene, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
		e.fight.b.F[5].HP = 3 // 收回时 HP 要写回
	})
	cl.take()
	turn := func() *proto.BattleTurn {
		t.Helper()
		tu, ok := find[*proto.BattleTurn](cl.take())
		if !ok {
			t.Fatal("应结算")
		}
		return tu
	}
	w.BattleCommand(id, "pet", -1, b)
	w.BattlePetCommand(id, -1, -1)
	tu := turn()
	var in, out *proto.BattleEvent
	for i, ev := range tu.Events {
		switch ev.Kind {
		case "petin":
			in = &tu.Events[i]
		case "petout":
			out = &tu.Events[i]
		case "none", "guard", "attack":
			if ev.Actor == 5 && out != nil {
				t.Error("新叫出的宠物这回合不应行动")
			}
		}
	}
	if in == nil || out == nil || out.Target != 5 || out.Level != 12 || out.Sprite == 0 || out.MaxHp <= 0 {
		t.Fatalf("应收回再叫出：%+v %+v", in, out)
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight.pet != b || e.pets.Battle != b || e.fight.b.F[5].Level != 12 {
			t.Errorf("出战的宠物应换成第 %d 格：%d %d", b, e.fight.pet, e.pets.Battle)
		}
		if e.pets.Pets[a].HP != 3 {
			t.Errorf("收回的宠物 HP 应写回：%d", e.pets.Pets[a].HP)
		}
	})
	// 新宠物下回合要下指令才结算
	w.BattleCommand(id, "guard", -1, -1)
	if _, ok := find[*proto.BattleTurn](cl.take()); ok {
		t.Fatal("新宠物还没下指令，不应结算")
	}
	w.BattlePetCommand(id, -1, -1)
	turn()
	// 倒下的宠物叫不出来：只收回
	w.BattleCommand(id, "pet", -1, dead)
	w.BattlePetCommand(id, -1, -1)
	tu = turn()
	for _, ev := range tu.Events {
		if ev.Kind == "petout" {
			t.Error("倒下的宠物不应叫出来")
		}
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight.pet != -1 || e.pets.Battle != -1 || e.fight.b.F[5] != nil {
			t.Errorf("应只收回：%d %d", e.fight.pet, e.pets.Battle)
		}
	})
	// 没有宠物时只等人的指令
	w.BattleCommand(id, "guard", -1, -1)
	turn()
}

func TestNonsharedRecallOfDefeatedPetDiscardsBattleExperience(t *testing.T) {
	w, db, g := setup(t)
	c, client := petOwner(t, w, db, "defeated-recall", 25, 100)
	id := int(c.ID)
	enemy := petEnemy(t, g, 1)
	slot := givePet(t, w, id, enemy, 25)
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = slot
		e.pets.Pets[slot].VariableAI = 10000
		w.Rules.ShareExp = false
		foe := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		foe.HP, foe.Tactics = 5, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		fighter := e.fight.b.F[5]
		fighter.SharedExp, fighter.HP = 150, 0
		e.fight.b.F[0].FixAtk = 2000
	})
	client.take()
	w.BattleCommand(id, "pet", -1, -1)
	turn, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("recall did not resolve")
	}
	recalled := false
	for _, event := range turn.Events {
		recalled = recalled || event.Kind == "petin" && event.Target == 5
	}
	if !recalled {
		t.Fatal("the defeated pet did not leave battle")
	}

	w.BattleCommand(id, "attack", battle.EnemySlot(0), -1)
	end, ok := find[*proto.BattleEnd](client.take())
	if !ok || end.Result != "win" || len(end.Pets) != 0 {
		t.Fatalf("a defeated, recalled pet must not receive experience: %+v", end)
	}
}

// The guarded STW request must not inherit the manual command's recall
// semantics if a target disappears between selection and the resolved turn.
func TestAssistBattleSwapOnce(t *testing.T) {
	w, db, g := setup(t)
	enemy := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "swap-once", 25, 100)
	id := int(c.ID)
	old := givePet(t, w, id, enemy, 10)
	next := givePet(t, w, id, enemy, 12)
	ride := givePet(t, w, id, enemy, 14)
	cl.take()
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle, e.pets.Ride, e.pets.Standby = old, ride, 1<<next
		w.sendPets(e)
		en := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
		e.fight.room.practiceArea = &data.EncountArea{}
		w.sendBattleStart(e, 0, 0, 0)
	})
	var guard string
	var enabled bool
	for _, msg := range cl.take() {
		switch m := msg.(type) {
		case *proto.Pets:
			for _, p := range m.Pets {
				if p.Slot == next && p.State == "standby" {
					guard = p.FeedGuard
				}
			}
		case *proto.BattleStart:
			enabled = m.AssistSwap
		}
	}
	if guard == "" || !enabled {
		t.Fatal("missing supported wild fight or standby identity")
	}
	w.Do(func() {
		e := w.players[id]
		if e.validBattleSwap(ride, necklaceTargetGuard(ride, e.pets.Pets[ride])) ||
			e.validBattleSwap(old, necklaceTargetGuard(old, e.pets.Pets[old])) {
			t.Error("mounted or active pet offered")
		}
		e.pets.Standby = 0
		if e.validBattleSwap(next, guard) {
			t.Error("resting pet offered")
		}
		e.pets.Standby = 1 << next
		e.assistTask = &playerAssistTask{state: "running", training: &playerAssistTraining{}}
		e.assistTask.training.destination.petPair = true
		if e.canRequestBattleSwap() {
			t.Error("must preserve the original training pair")
		}
		e.assistTask = nil
	})
	turn := func(token string, change func(*entity), want bool) {
		t.Helper()
		w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "pet", Target: -1, Item: next, SwapGuard: token})
		if change != nil {
			w.Do(func() { change(w.players[id]) })
		}
		if want {
			w.Do(func() {
				ft := w.players[id].fight
				ft.b.F[5].FixQuick = 10000
				ft.petCmd = &battle.Command{Kind: battle.Attack, Target: battle.EnemySlot(0)}
				w.tryResolve(ft.room)
			})
		} else {
			w.BattlePetCommand(id, -1, -1)
		}
		msg, ok := find[*proto.BattleTurn](cl.take())
		if !ok {
			t.Fatal("missing turn")
		}
		in, out := false, false
		for _, ev := range msg.Events {
			if want && (ev.Actor == 5 || ev.Actor == 0 && ev.Kind != "petin" && ev.Kind != "petout") {
				t.Errorf("extra action while changing pets: %s", ev.Kind)
			}
			if ev.Actor != 0 {
				continue
			}
			in = in || ev.Kind == "petin"
			out = out || ev.Kind == "petout" && ev.Target == 5 && ev.Level == 12
		}
		if in != want || out != want {
			t.Fatalf("recall %t, summon %t, want both %t", in, out, want)
		}
		w.Do(func() {
			e := w.players[id]
			expected := old
			if want {
				expected = next
			}
			if e.pets.Battle != expected || e.fight.pet != expected || e.pets.Ride != ride {
				t.Error("wrong actual battle pet or ride")
			}
		})
	}
	for _, slot := range []int{next, ride} {
		w.Do(func() { w.players[id].pets.Standby = 0 })
		w.BattleCommand(id, "pet", -1, slot)
		w.BattlePetCommand(id, -1, -1)
		w.Do(func() {
			e := w.players[id]
			if e.pets.Battle != old || e.pets.Ride != ride {
				t.Error("manual swap to resting or mounted pet changed the lineup")
			}
			e.pets.Standby = 1 << next
		})
		cl.take()
	}
	turn("stale", nil, false)
	turn(guard, func(e *entity) { e.pets.Standby = 0 }, false)
	w.Do(func() {
		if w.players[id].pets.Standby != 0 {
			t.Error("swap silently promoted a resting pet")
		}
		w.players[id].pets.Standby = 1 << next
	})
	turn(guard, func(e *entity) {
		clone := *e.pets.Pets[next]
		e.pets.Pets[next] = &clone
	}, false)
	w.Do(func() {
		e := w.players[id]
		guard = necklaceTargetGuard(next, e.pets.Pets[next])
	})
	turn(guard, func(e *entity) { e.pets.Pets[next].HP = 0 }, false)
	w.Do(func() { w.players[id].pets.Pets[next].HP = 1 })
	turn(guard, nil, true)
}
