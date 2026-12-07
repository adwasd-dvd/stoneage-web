package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// 观战：面向正在战斗的人按"参战"而加不进去（没开求救）就观战：收到 watch 的 BattleStart、每回合的 BattleTurn，
// 观战中不能走；"离开"或那场打完收到 result "watch" 的 BattleEnd。
func TestWatchBattle(t *testing.T) {
	w, db, g := setup(t)
	a := newChar(t, db, "fighter", 1000, 47, 82)
	b := newChar(t, db, "watcher", 1000, 48, 82)
	cla, clb := &fakeClient{}, &fakeClient{}
	w.Enter(a, cla)
	w.Enter(b, clb)
	ia, ib := int(a.ID), int(b.ID)
	w.Do(func() {
		ea, eb := w.players[ia], w.players[ib]
		for d := range MOVE { // B 面向 A
			if eb.x+MOVE[d][0] == ea.x && eb.y+MOVE[d][1] == ea.y {
				eb.dir = d
			}
		}
		en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Atk = 100000, 100000, 1 // 别被一下打死、也打不死人
		w.startBattleWith(ea, []*battle.Fighter{en}, nil, nil)
		ea.fight.b.F[0].HP, ea.fight.b.F[0].MaxHP = 100000, 100000
	})
	cla.take()
	clb.take()
	w.JoinBattle(ib)
	bs, ok := find[*proto.BattleStart](clb.take())
	if !ok || !bs.Watch || bs.MySlot != -1 || bs.BattleMode != battleModePvE || len(bs.Fighters) < 2 {
		t.Fatalf("没开求救应改成观战：%+v", bs)
	}
	w.Move(ib, 49, 82, 6)
	if _, ok := find[*proto.PosCorrect](clb.take()); !ok {
		t.Error("观战中不能走")
	}
	w.BattleCommand(ia, "attack", battle.EnemySlot(0), -1)
	if _, ok := find[*proto.BattleTurn](clb.take()); !ok {
		t.Error("观战者应收到每回合的结果")
	}
	w.BattleCommand(ib, "leave", -1, -1)
	if end, ok := find[*proto.BattleEnd](clb.take()); !ok || end.Result != "watch" {
		t.Fatalf("离开观战应收到 result watch 的 BattleEnd：%+v", end)
	}
	w.Do(func() {
		if w.players[ib].watch != nil || len(w.players[ia].fight.room.watchers) != 0 {
			t.Error("离开后不该还在观战名单里")
		}
	})
	// 再看一次，这次等那场打完
	w.JoinBattle(ib)
	if _, ok := find[*proto.BattleStart](clb.take()); !ok {
		t.Fatal("应能再观战")
	}
	w.Do(func() { w.endBattle(w.players[ia].fight.room, 0) })
	if end, ok := find[*proto.BattleEnd](clb.take()); !ok || end.Result != "watch" {
		t.Fatalf("那场打完观战者应回地图：%+v", end)
	}
	w.Do(func() {
		if w.players[ib].watch != nil {
			t.Error("打完后 watch 应清掉")
		}
	})
}

func TestWatchThroughAnotherSpectator(t *testing.T) {
	w, db, g := setup(t)
	fighter := newChar(t, db, "fighter", 1000, 47, 82)
	first := newChar(t, db, "first", 1000, 48, 82)
	second := newChar(t, db, "second", 1000, 49, 82)
	client := &fakeClient{}
	w.Enter(fighter, &fakeClient{})
	w.Enter(first, &fakeClient{})
	w.Enter(second, client)
	w.Do(func() {
		w.players[int(first.ID)].dir = moveDir(-1, 0)
		w.players[int(second.ID)].dir = moveDir(-1, 0)
		en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Atk = 100000, 100000, 1
		actor := w.players[int(fighter.ID)]
		w.startBattleWith(actor, []*battle.Fighter{en}, nil, nil)
		actor.fight.b.F[0].HP, actor.fight.b.F[0].MaxHP = 100000, 100000
	})
	w.JoinBattle(int(first.ID))
	client.take()
	w.JoinBattle(int(second.ID))
	if start, ok := find[*proto.BattleStart](client.take()); !ok || !start.Watch || len(start.Fighters) < 2 {
		t.Fatalf("second spectator did not get the original battle: %+v", start)
	}
	w.BattleCommand(int(first.ID), "leave", -1, -1)
	w.BattleCommand(int(fighter.ID), "attack", battle.EnemySlot(0), -1)
	if _, ok := find[*proto.BattleTurn](client.take()); !ok {
		t.Fatal("second spectator must still receive turns after the first leaves")
	}
	w.Do(func() { w.endBattle(w.players[int(fighter.ID)].fight.room, 0) })
	if end, ok := find[*proto.BattleEnd](client.take()); !ok || end.Result != "watch" {
		t.Fatalf("second spectator did not leave when the battle ended: %+v", end)
	}
}

func TestWatchPartyExit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start int
		leave int
	}{
		{"leader leaves", 0, 0},
		{"follower leaves", 0, 1},
		{"battle ends", 0, -1},
		{"follower starts alone", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			fighter := newChar(t, db, "fighter", 1000, 47, 82)
			w.Enter(fighter, &fakeClient{})
			clients := []*fakeClient{{}, {}, {}}
			ids := make([]int, len(clients))
			for i, name := range []string{"leader", "follower", "other"} {
				char := newChar(t, db, name, 1000, 48+i, 82)
				w.Enter(char, clients[i])
				ids[i] = int(char.ID)
			}
			var room *battleRoom
			w.Do(func() {
				lead := w.players[ids[0]]
				lead.dir = moveDir(-1, 0)
				for _, id := range ids[1:] {
					w.joinPartyMain(w.players[id], lead)
				}
				actor := w.players[int(fighter.ID)]
				if tc.start != 0 {
					starter := w.players[ids[tc.start]]
					starter.x, starter.dir = 48, moveDir(-1, 0)
				}
				en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
				w.startBattleWith(actor, []*battle.Fighter{en}, nil, nil)
				room = actor.fight.room
			})
			for _, c := range clients {
				c.take()
			}
			w.JoinBattle(ids[tc.start])
			for i, c := range clients {
				wantStart := tc.start == 0 || tc.start == i
				if start, ok := find[*proto.BattleStart](c.take()); (ok && start.Watch) != wantStart {
					t.Fatalf("party member did not start watching: %+v", start)
				}
			}
			if tc.start != 0 {
				w.Do(func() {
					for _, m := range w.battleMembers(w.players[ids[0]]) {
						if m == w.players[ids[tc.start]] {
							t.Error("a follower already watching must not be enrolled in another battle")
						}
					}
				})
			}
			if tc.leave < 0 {
				w.Do(func() { w.endBattle(room, 0) })
			} else {
				w.BattleCommand(ids[tc.leave], "leave", -1, -1)
				msgs := clients[tc.leave].take()
				if end, ok := find[*proto.BattleEnd](msgs); !ok || end.Result != "watch" {
					t.Fatalf("voluntary exit did not end watch: %+v", end)
				}
				if chat, ok := find[*proto.ChatMsg](msgs); !ok || chat.Text != "战斗中止。" {
					t.Fatalf("missing voluntary exit notification: %+v", chat)
				}
			}
			w.Do(func() {
				for i, id := range ids {
					e := w.players[id]
					wantParty := tc.leave != 0 && tc.leave != i
					wantWatch := tc.leave >= 0 && tc.leave != i && (tc.start == 0 || tc.start == i)
					if (e.party != nil) != wantParty || (e.watch != nil) != wantWatch {
						t.Errorf("member %d: party=%v, watching=%v, want %v and %v", i, e.party != nil, e.watch != nil, wantParty, wantWatch)
					}
				}
			})
		})
	}
}

func TestWatchSelectionChecksFacingTileAndCapsChoices(t *testing.T) {
	w, db, g := setup(t)
	watcher := newChar(t, db, "watcher", 1000, 48, 82)
	client := &fakeClient{}
	w.Enter(watcher, client)
	id := int(watcher.ID)
	w.Do(func() { w.players[id].dir = moveDir(-1, 0) })
	client.take()
	w.JoinBattle(id)
	if chat, ok := find[*proto.ChatMsg](client.take()); !ok || chat.Text != "那里没有任何人。" {
		t.Fatalf("empty tile response = %+v", chat)
	}

	first := newChar(t, db, "idle", 1000, 47, 82)
	w.Enter(first, &fakeClient{})
	client.take()
	w.JoinBattle(id)
	if chat, ok := find[*proto.ChatMsg](client.take()); ok {
		t.Fatalf("idle player should not produce a no-target message: %+v", chat)
	}

	ids := []int{int(first.ID)}
	for _, name := range []string{"two", "three", "four", "five", "six", "seven", "eight"} {
		char := newChar(t, db, name, 1000, 47, 82)
		w.Enter(char, &fakeClient{})
		ids = append(ids, int(char.ID))
	}
	w.Do(func() {
		first := w.players[ids[0]]
		w.placeOnFloor(first, 1000, 48, 82, first.dir)
		w.placeOnFloor(first, 1000, 47, 82, first.dir)
		for _, id := range ids {
			en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
			w.startBattleWith(w.players[id], []*battle.Fighter{en}, nil, nil)
		}
	})
	client.take()
	w.JoinBattle(id)
	if win, ok := find[*proto.NpcWindow](client.take()); !ok || win.Seq != watchSelectSeq {
		t.Fatalf("watch selection did not open: %+v", win)
	}
	w.Do(func() {
		e := w.players[id]
		if len(e.window.ids) != 7 {
			t.Errorf("watch options = %v, want seven", e.window.ids)
			return
		}
		for i, id := range e.window.ids {
			if id != ids[i+1] {
				t.Errorf("option %d = %d, want %d in tile arrival order", i+1, id, ids[i+1])
			}
		}
		w.watchSelectReply(e, e.window, 0, "7")
		if e.watch != w.players[ids[7]].fight.room {
			t.Error("seventh selection did not start the displayed battle")
		}
	})
}
