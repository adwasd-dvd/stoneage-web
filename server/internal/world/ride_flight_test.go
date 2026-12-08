package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestMountedPlayerKeepsFightingAfterNonlethalFall(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "ride-flight", 20, 100)
	id := int(c.ID)
	tiger := petByTemp(t, game, 193)
	mount := givePet(t, w, id, tiger, 1)
	w.Do(func() { w.players[id].pets.Pets[mount].VariableAI = 10000 })
	w.PetRide(id, mount)
	const target = 15
	w.Do(func() {
		e := w.players[id]
		e.char.HP = -1
		enemy := enemyFighter(w, tiger, 30, target)
		enemy.Atk, enemy.Tactics = 700, "at:1;1;1|gu:0|es:0|rn:|wa:0;0;0;0;0;0;0;"
		w.startBattleWith(e, []*battle.Fighter{enemy}, nil, nil)
		ft := e.fight
		if ft == nil || ft.b.F[ft.slot].Ride == nil {
			t.Error("expected the character to enter while mounted")
			return
		}
		player := ft.b.F[ft.slot]
		player.HP, player.MaxHP, player.FixDef = 100, 100, 150
		player.Ride.HP, player.Ride.Def = 1, 2
	})
	if t.Failed() {
		return
	}
	client.take()
	fell := false
	for range 8 {
		w.BattleCommand(id, "none", -1, -1)
		messages := client.take()
		if turn, ok := find[*proto.BattleTurn](messages); ok {
			for _, event := range turn.Events {
				if event.Actor != target || !event.Fall {
					continue
				}
				if event.Damage+event.PetDamage-1 < 140 || event.HP <= 0 || event.Dead || event.Fly != 0 {
					t.Fatalf("a full hit past the threshold should only dismount this player: %+v", event)
				}
				fell = true
			}
		}
		if ended, ok := find[*proto.BattleEnd](messages); ok {
			t.Fatalf("nonlethal fall ended battle: %+v", ended)
		}
		if fell {
			break
		}
	}
	if !fell {
		t.Fatal("the wild enemy did not cause the expected fall")
	}
	w.Do(func() {
		ft := w.players[id].fight
		if ft == nil {
			t.Error("player could not continue the existing battle")
			return
		}
		player := ft.b.F[ft.slot]
		player.FixAtk, player.FixQuick = 2000, 2000
		enemy := ft.b.F[target]
		enemy.HP, enemy.FixQuick, enemy.Tactics = 1, 1, "gu:1"
	})
	if t.Failed() {
		return
	}
	for range 6 {
		w.BattleCommand(id, "attack", target, -1)
		if end, ok := find[*proto.BattleEnd](client.take()); ok {
			if end.Result != "win" {
				t.Fatalf("player should win with a later command after falling: %+v", end)
			}
			return
		}
	}
	t.Fatal("later attack commands did not win the existing battle")
}
