package world

import (
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestRescuerWaitsForFollowingRound(t *testing.T) {
	for _, departure := range []string{"stays", "knockout", "flight", "escape"} {
		t.Run(departure, func(t *testing.T) {
			w, db, _ := setup(t)
			h := data.Hometowns[0]
			leader := newChar(t, db, "caller", h.Floor, h.X, h.Y)
			rescuer := newChar(t, db, "rescuer", h.Floor, h.X, h.Y)
			callerClient, rescueClient := &fakeClient{}, &fakeClient{}
			w.Enter(leader, callerClient)
			w.Enter(rescuer, rescueClient)
			callerID, rescuerID := int(leader.ID), int(rescuer.ID)

			var room *battleRoom
			var reserveHP int
			w.Do(func() {
				caller, helper := w.players[callerID], w.players[rescuerID]
				caller.char.HP, helper.char.HP = -1, -1
				caller.char.Vital, caller.char.Tgh = 100, 60
				if departure == "flight" {
					caller.pets.Battle = 0
					caller.pets.Pets[0] = &Pet{Name: "原战宠", HP: 20, Level: 1, Vital: 500}
				}
				helper.pets.Battle = 0
				helper.pets.Pets[0] = &Pet{Name: "救援战宠", HP: 20, Level: 1, Vital: 500, VariableAI: 10000}
				foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 100, MaxHP: 100, Atk: 20,
					Tactics: "at:1;2;3"}
				w.startBattleWith(caller, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
				room = caller.fight.room
				room.help = true
				w.rescueEntry(helper, caller)
				reserveHP = room.b.F[1].HP
			})
			if _, ok := find[*proto.BattleStart](rescueClient.take()); ok {
				t.Fatal("rescuers should not open the command menu during the current round")
			}
			w.BattleCommand(rescuerID, "attack", battle.EnemySlot(0), -1)
			w.BattlePetCommand(rescuerID, -1, -1)
			w.Do(func() {
				helper := w.players[rescuerID]
				if room.turn != 0 || helper.fight.cmd != nil || helper.fight.petCmd != nil {
					t.Error("pending rescue commands should be ignored")
				}
				f := room.b.F[0]
				switch departure {
				case "knockout":
					f.HP = 0
				case "flight":
					f.HP, f.Flown = 0, true
				case "escape":
					f.Escaped = true
				}
				caller := w.players[callerID]
				caller.fight.cmd = &battle.Command{Kind: battle.Guard}
				if departure == "flight" {
					caller.fight.petCmd = &battle.Command{Kind: battle.Guard}
				}
				w.tryResolve(room)
				if room.turn != 1 || helper.fight == nil || helper.fight.rescuePending || room.b.F[1].HP != reserveHP {
					t.Error("the round must finish without targeting or waiting for the rescuer")
				}
				if stillInBattle := caller.fight != nil; stillInBattle != (departure == "stays") {
					t.Errorf("caller still fighting = %t after %s", stillInBattle, departure)
				}
				if departure != "stays" && (room.b.F[0] != nil || room.b.F[5] != nil) {
					t.Errorf("%s did not release both battle positions", departure)
				}
				if departure == "flight" {
					if caller.pets.Battle != 0 || caller.pets.Pets[0].HP <= 1 {
						t.Error("owner flight must preserve the active pet selection and surviving pet")
					}
					pos := w.elderPos(caller)
					if caller.floor != pos.Floor || caller.x != pos.X || caller.y != pos.Y {
						t.Error("a blown-away caller should return to the record point")
					}
				}
			})
			msgs := rescueClient.take()
			start, ok := find[*proto.BattleStart](msgs)
			if !ok || start.MySlot != 1 {
				t.Fatalf("expected the rescuer to enter at the round boundary: %+v", msgs)
			}
			if departure == "flight" {
				for _, fighter := range start.Fighters {
					if fighter.Slot == 0 || fighter.Slot == 5 {
						t.Errorf("departed character or pet in the rescuer's battle roster: %+v", fighter)
					}
				}
			}
			if _, ok := find[*proto.BattleTurn](msgs); ok {
				t.Fatal("rescuer should not receive playback of the round before joining")
			}
			msgs = callerClient.take()
			if departure == "stays" {
				if _, ok := find[*proto.BattleJoin](msgs); !ok {
					t.Fatal("original participants should see the rescuer and pet enter")
				}
			} else {
				want := "lose"
				if departure == "escape" {
					want = "escape"
				}
				if end, ok := find[*proto.BattleEnd](msgs); !ok || end.Result != want {
					t.Fatalf("caller should leave with %q, got %+v", want, end)
				}
			}
		})
	}
}

func TestJoinBattleWatchFallback(t *testing.T) {
	for _, name := range []string{"ordinary rescue", "full battle", "departed slot", "configured floor", "global watch", "help-disabled floor"} {
		t.Run(name, func(t *testing.T) {
			w, db, g := setup(t)
			caller := newChar(t, db, "caller", 1000, 47, 82)
			rescuer := newChar(t, db, "rescuer", 1000, 48, 82)
			client := &fakeClient{}
			callerClient := &fakeClient{}
			w.Enter(caller, callerClient)
			w.Enter(rescuer, client)
			var participants []int
			leavingClient, watchClient := &fakeClient{}, &fakeClient{}
			var watcherID int
			if name == "departed slot" {
				watcher := newChar(t, db, "watcher", 1000, 48, 82)
				watcherID = int(watcher.ID)
				w.Enter(watcher, watchClient)
			}
			if name == "full battle" || name == "departed slot" {
				for _, name := range []string{"two", "three", "four", "five"} {
					char := newChar(t, db, name, 1000, 49, 82)
					memberClient := &fakeClient{}
					if name == "three" {
						memberClient = leavingClient
					}
					w.Enter(char, memberClient)
					participants = append(participants, int(char.ID))
				}
			}
			var room *battleRoom
			w.Do(func() {
				e := w.players[int(rescuer.ID)]
				e.dir = moveDir(-1, 0)
				actor := w.players[int(caller.ID)]
				en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
				w.startBattleWith(actor, []*battle.Fighter{en}, nil, nil)
				room = actor.fight.room
				switch name {
				case "full battle", "departed slot":
					const leaving = 2
					for i, id := range participants {
						member := w.players[id]
						if name == "departed slot" && i+1 == leaving {
							member.pets.Battle = 0
							member.pets.Pets[0] = &Pet{Name: "departing pet", HP: 10, Level: 1, Vital: 20}
						}
						w.joinRoom(room, member, i+1)
					}
					if name == "departed slot" {
						for i, killer := range []int{leaving, leaving + 5} {
							foe := &battle.Fighter{Slot: battle.EnemySlot(i + 1), MaxHP: 10, Exp: 200}
							room.b.Add(foe)
							foe.KilledBy = killer
						}
						w.startWatch(w.players[watcherID], room)
					}
				case "configured floor":
					w.Rules.WatchOnlyFloors = []int{e.floor}
				case "global watch":
					w.Rules.WatchOnly = true
				case "help-disabled floor":
					w.Rules.NoHelpFloors = []int{e.floor}
				}
			})
			if name == "departed slot" {
				w.Leave(participants[1], leavingClient)
			}
			w.BattleHelp(int(caller.ID), true)
			client.take()
			w.JoinBattle(int(rescuer.ID))
			msgs := client.take()
			start, _ := find[*proto.BattleStart](msgs)
			w.Do(func() {
				e := w.players[int(rescuer.ID)]
				if name == "ordinary rescue" || name == "departed slot" {
					if e.watch != nil || e.fight == nil || !e.fight.rescuePending || e.fight.room != room || start != nil {
						t.Error("ordinary rescue should join from the next round")
					} else if name == "departed slot" {
						if e.fight.slot != 2 || room.b.F[7] != nil ||
							room.b.F[battle.EnemySlot(1)].KilledBy != -1 || room.b.F[battle.EnemySlot(2)].KilledBy != -1 {
							t.Error("reused positions retained the departed player or pet's state")
						}
					}
				} else if e.fight != nil || e.watch != room || start == nil || !start.Watch {
					t.Errorf("expected observation of the original battle, got start %+v", start)
				}
				if (name == "help-disabled floor") == room.help {
					t.Error("opening help did not honor the floor's setting")
				}
				if name == "full battle" && len(room.members) != partyMax {
					t.Error("a spectator changed a full battle's roster")
				}
			})
			if name == "departed slot" && !t.Failed() {
				callerClient.take()
				watchClient.take()
				w.Do(func() {
					// Round one after being admitted: the rescuer waits while the
					// current group guards, then the rescuer and caller each get the roster update.
					for _, member := range room.members {
						member.fight.cmd = &battle.Command{Kind: battle.Guard}
					}
					w.resolveTurn(room)
				})
				start, _ := find[*proto.BattleStart](client.take())
				joined, _ := find[*proto.BattleJoin](callerClient.take())
				watched, _ := find[*proto.BattleJoin](watchClient.take())
				if start == nil || start.MySlot != 2 || joined == nil || len(joined.Fighters) != 1 ||
					joined.Fighters[0].Slot != 2 || joined.Fighters[0].Name != rescuer.Name ||
					watched == nil || !slices.Equal(watched.Fighters, joined.Fighters) {
					t.Fatalf("incorrect roster after slot reuse: start=%+v join=%+v watch=%+v", start, joined, watched)
				}
			}
			if name == "full battle" {
				if msg, ok := find[*proto.ChatMsg](msgs); !ok || msg.Text != "无法参战。" {
					t.Fatalf("full battle did not report failed rescue: %+v", msg)
				}
			}
		})
	}
}

func TestRescueSelectionUsesTileOrderAndRechecksTarget(t *testing.T) {
	w, db, g := setup(t)
	rescuer := newChar(t, db, "rescuer", 1000, 48, 82)
	client := &fakeClient{}
	w.Enter(rescuer, client)
	id := int(rescuer.ID)
	var callers []int
	for _, name := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight"} {
		c := newChar(t, db, name, 1000, 47, 82)
		w.Enter(c, &fakeClient{})
		callers = append(callers, int(c.ID))
	}
	w.Do(func() {
		w.players[id].dir = moveDir(-1, 0)
		first := w.players[callers[0]]
		w.placeOnFloor(first, 1000, 49, 82, first.dir)
		w.placeOnFloor(first, 1000, 47, 82, first.dir)
		for _, charID := range callers {
			o := w.players[charID]
			en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
			w.startBattleWith(o, []*battle.Fighter{en}, nil, nil)
			o.fight.room.help = true
		}
	})
	open := func() {
		t.Helper()
		client.take()
		w.JoinBattle(id)
		win, ok := find[*proto.NpcWindow](client.take())
		if !ok || win.Seq != battleSelectSeq {
			t.Fatalf("expected rescue selection, got %+v", win)
		}
	}
	open()
	w.Do(func() {
		ids := w.players[id].window.ids
		if len(ids) != 7 {
			t.Errorf("expected seven rescue candidates, got %v", ids)
			return
		}
		for i, candidate := range ids {
			if candidate != callers[i+1] {
				t.Errorf("selection %d = %d, want %d", i+1, candidate, callers[i+1])
			}
		}
		w.players[callers[7]].fight.room.help = false
	})
	w.NpcWindowReply(id, 0, battleSelectSeq, 0, "7")
	w.Do(func() {
		e := w.players[id]
		if e.fight != nil || e.watch != nil {
			t.Error("closing the target's call should prevent either entry")
		}
	})
	open()
	w.NpcWindowReply(id, 0, battleSelectSeq, 0, "1")
	w.Do(func() {
		e := w.players[id]
		if e.watch != nil || e.fight == nil || e.fight.room != w.players[callers[1]].fight.room || !e.fight.rescuePending {
			t.Error("valid selection did not join the displayed rescue battle")
		}
	})
}

// GMSV sends the rescue menu and, because BATTLE_RescueTry still returns FALSE,
// lssproto_JB_recv follows with BATTLE_WatchTry's watch menu (#102).
func TestRescueMultipleTargetsSendsJoinThenWatchMenus(t *testing.T) {
	w, db, g := setup(t)
	rescuer := newChar(t, db, "dual-rescuer", 1000, 48, 82)
	client := &fakeClient{}
	w.Enter(rescuer, client)
	id := int(rescuer.ID)
	names := []string{"dual-a", "dual-b", "dual-c"}
	var callers []int
	for _, name := range names {
		c := newChar(t, db, name, 1000, 47, 82)
		w.Enter(c, &fakeClient{})
		callers = append(callers, int(c.ID))
	}
	w.Do(func() {
		w.players[id].dir = moveDir(-1, 0)
		for i, charID := range callers {
			o := w.players[charID]
			en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
			w.startBattleWith(o, []*battle.Fighter{en}, nil, nil)
			o.fight.room.help = i != 1 // dual-b is fighting without calling for help
		}
	})
	open := func() []*proto.NpcWindow {
		t.Helper()
		client.take()
		w.JoinBattle(id)
		var wins []*proto.NpcWindow
		for _, m := range client.take() {
			if win, ok := m.(*proto.NpcWindow); ok {
				wins = append(wins, win)
			}
		}
		return wins
	}
	wins := open()
	if len(wins) != 2 {
		t.Fatalf("expected the rescue menu followed by the watch menu, got %+v", wins)
	}
	if wins[0].Seq != battleSelectSeq || wins[0].Buttons != BtnCancel || wins[0].Text != "1\n加入谁的战斗呢？\ndual-a\ndual-c\n" {
		t.Errorf("first menu should list rescue targets: %+v", wins[0])
	}
	if wins[1].Seq != watchSelectSeq || wins[1].Buttons != BtnCancel || wins[1].Text != "1\n观看谁的战斗呢？\ndual-a\ndual-b\ndual-c\n" {
		t.Errorf("second menu should list every battle on the tile: %+v", wins[1])
	}
	// Answering the rescue menu joins the battle it displayed.
	w.NpcWindowReply(id, 0, battleSelectSeq, 0, "2")
	w.Do(func() {
		e := w.players[id]
		if e.fight == nil || e.fight.room != w.players[callers[2]].fight.room || e.watch != nil {
			t.Error("rescue menu choice 2 should join dual-c's battle")
		}
		if e.window != nil {
			t.Error("answering one menu should consume both")
		}
	})
}

func TestRescueMultipleTargetsWatchMenuStillWorks(t *testing.T) {
	w, db, g := setup(t)
	rescuer := newChar(t, db, "dual-watcher", 1000, 48, 82)
	client := &fakeClient{}
	w.Enter(rescuer, client)
	id := int(rescuer.ID)
	var callers []int
	for _, name := range []string{"watch-a", "watch-b", "watch-c"} {
		c := newChar(t, db, name, 1000, 47, 82)
		w.Enter(c, &fakeClient{})
		callers = append(callers, int(c.ID))
	}
	w.Do(func() {
		w.players[id].dir = moveDir(-1, 0)
		for i, charID := range callers {
			o := w.players[charID]
			en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
			w.startBattleWith(o, []*battle.Fighter{en}, nil, nil)
			o.fight.room.help = i != 1
		}
	})
	w.JoinBattle(id)
	w.NpcWindowReply(id, 0, watchSelectSeq, 0, "2")
	w.Do(func() {
		e := w.players[id]
		if e.fight != nil || e.watch != w.players[callers[1]].fight.room {
			t.Error("watch menu choice 2 should watch watch-b's battle")
		}
	})
}
