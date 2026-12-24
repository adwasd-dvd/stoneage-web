package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestHeroTokenBattle(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, g := setup(t)
	angel, ac := petOwner(t, w, db, "token-a", 80, 80)
	hero, hc := petOwner(t, w, db, "token-h", 80, 80)
	aid, hid := int(angel.ID), int(hero.ID)
	var m store.AngelMission
	w.Do(func() {
		game := *g
		game.AngelMissions = missions
		w.game = &game
		m, err = w.offerAngelMission(w.players[aid], w.players[hid], 2)
	})
	if err != nil {
		t.Fatal(err)
	}
	w.NpcWindowReply(aid, 0, angelAskSeq, BtnYes, "")
	slot := -1
	w.Do(func() {
		for i, it := range w.players[aid].inv {
			if it != nil && it.ID == heroTokenID && it.AngelMissionID == m.ID {
				slot = i
			}
		}
	})
	if slot < data.EquipSlots {
		t.Fatal("hero token not issued")
	}
	// char_angel.c checks checkUnlawWarpFloor at both ends in both roles.
	w.Do(func() {
		a, h := w.players[aid], w.players[hid]
		for _, floor := range []int{32021, 8213, 850, 30695, 60034} {
			if !angelTokenWarpBlocked(floor) {
				t.Errorf("missing configured floor %d", floor)
				continue
			}
			for _, p := range []*entity{a, h} {
				cl, other, warpID, queryID := ac, h, heroTokenID, angelTokenID
				if p == h {
					cl, other, warpID, queryID = hc, a, angelTokenID, heroTokenID
				}
				warp := &Item{ID: warpID, AngelMissionID: m.ID}
				query := &Item{ID: queryID, AngelMissionID: m.ID}
				from, to := p.floor, other.floor
				cl.take()
				p.floor = floor
				if !w.useAngelMissionToken(p, query) || w.useAngelMissionToken(p, warp) || !strings.Contains(fmtMsgs(cl.take()), "你所在的地方无法传送") {
					t.Errorf("source %d role %d", floor, warpID)
				}
				p.floor, other.floor = from, floor
				if w.useAngelMissionToken(p, warp) || !strings.Contains(fmtMsgs(cl.take()), "对象所在的地方无法传送过去") {
					t.Errorf("destination %d role %d", floor, warpID)
				}
				other.floor = to
			}
			arrival := a.tileArrival
			w.finishHeroWarp(&heroTokenWarp{user: a, arrival: arrival, floor: floor, x: 1, y: 1})
			if a.tileArrival != arrival {
				t.Errorf("landed on blocked map %d", floor)
			}
			source := a.floor
			a.floor = floor
			w.finishHeroWarp(&heroTokenWarp{user: a, arrival: arrival, floor: h.floor, x: h.x, y: h.y})
			if a.tileArrival != arrival {
				t.Errorf("left blocked map %d after battle", floor)
			}
			a.floor = source
		}
	})
	enemy := petEnemy(t, g, 1)
	start := func(id int, cl *fakeClient) {
		w.Do(func() {
			en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
			en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
			w.startBattleWith(w.players[id], []*battle.Fighter{en}, nil, nil)
		})
		cl.take()
	}
	use := func(id int, cl *fakeClient, target int, success bool, msg string) {
		t.Helper()
		w.BattleCommand(id, "item", target, slot)
		msgs := cl.take()
		if _, ok := find[*proto.EnterFloor](msgs); ok {
			t.Fatal("changed map during turn")
		}
		turn, ok := find[*proto.BattleTurn](msgs)
		if !ok || !strings.Contains(fmtMsgs(msgs), msg) {
			t.Fatalf("missing turn or %q", msg)
		}
		found := false
		for _, ev := range turn.Events {
			if ev.Actor == 0 && ev.Kind == string(battle.UseItem) {
				found = true
				if success && (ev.Target != 0 || ev.Result != string(battle.MagicHit)) || !success && (ev.Target != -1 || ev.Result != "" || ev.Effect != 0) {
					t.Error("wrong token result")
				}
			}
		}
		if !found {
			t.Fatal("no item action")
		}
		w.Do(func() {
			e := w.players[id]
			if e.fight == nil || e.inv[slot] == nil || e.inv[slot].ID != heroTokenID || e.inv[slot].count() != 1 {
				t.Error("lost battle or token")
			}
		})
	}
	// A previous war can leave this marker set after a forced return home.
	// Outside the arena it must not prevent a fresh token action.
	w.Do(func() { w.players[aid].warOut = true })
	start(aid, ac)
	w.Do(func() { w.placeOnFloor(w.players[hid], ticketFloor, 143, 134, 2) })
	use(aid, ac, 0, false, "无法传送")
	dest := data.Hometowns[1]
	w.Do(func() { w.placeOnFloor(w.players[hid], dest.Floor, dest.X, dest.Y, 2) })
	use(aid, ac, battle.EnemySlot(0), false, "")
	use(aid, ac, 0, true, "战斗结束后传送")
	w.Do(func() {
		a := w.players[aid]
		if a.floor != angel.Floor || a.x != angel.X {
			t.Error("premature move")
		}
		w.placeOnFloor(w.players[hid], hero.Floor, hero.X, hero.Y, 2)
		w.endBattle(a.fight.room, 0)
	})
	ended, moved := false, false
	for _, msg := range ac.take() {
		switch v := msg.(type) {
		case *proto.BattleEnd:
			ended = true
		case *proto.EnterFloor:
			moved = ended && v.Floor == dest.Floor && v.X == dest.X && v.Y == dest.Y
		}
	}
	if !moved {
		t.Fatal("expected original destination after BattleEnd")
	}
	<-w.Leave(aid, ac)
	saved, err := db.GetCharacter(t.Context(), angel.AccountID, angel.ID)
	if err != nil || saved.Floor != dest.Floor || saved.X != dest.X || saved.Y != dest.Y {
		t.Fatal("warp did not persist")
	}
	w.Enter(saved, ac)
	// A forced return must not send a second, transient destination.
	start(aid, ac)
	use(aid, ac, 0, true, "战斗结束后传送")
	w.Do(func() {
		a := w.players[aid]
		a.fight.b.F[a.fight.slot].Flown = true
		w.endBattle(a.fight.room, 1)
		home := w.elderPos(a)
		if a.floor != home.Floor || a.x != home.X || a.y != home.Y {
			t.Error("failed to return home")
		}
	})
	moves := 0
	for _, msg := range ac.take() {
		switch v := msg.(type) {
		case *proto.EnterFloor:
			moves++
		case *proto.BattleEnd:
			w.BattleDone(aid, v.Seq)
		}
	}
	if moves != 1 {
		t.Fatal("expected only the forced return")
	}
	// NPC victory callbacks can move the winner on the very same floor.
	// They must observe the original tile and send the only EnterFloor.
	start(aid, ac)
	use(aid, ac, 0, true, "战斗结束后传送")
	w.Do(func() {
		a := w.players[aid]
		room := a.fight.room
		floor, x, y := a.floor, a.x, a.y
		room.onEnd = func(result string, members []*entity) {
			if result != "win" || members[0] != a || a.floor != floor || a.x != x || a.y != y {
				t.Error("token moved before NPC callback")
			}
			w.warpTo(a, floor, x+1, y)
		}
		w.endBattle(room, 0)
		if a.floor != floor || a.x != x+1 || a.y != y {
			t.Error("token overrode the NPC move")
		}
	})
	moves = 0
	for _, msg := range ac.take() {
		switch v := msg.(type) {
		case *proto.EnterFloor:
			moves++
		case *proto.BattleEnd:
			w.BattleDone(aid, v.Seq)
		}
	}
	if moves != 1 {
		t.Fatal("expected only the NPC move")
	}
	w.Do(func() {
		h := w.players[hid]
		w.placeOnFloor(w.players[aid], h.floor, h.x-1, h.y, 5)
		h.fs |= fsTrade
	})
	w.Trade(aid, "request", 0, 0)
	w.Trade(aid, "item", slot, 1)
	w.Trade(aid, "lock", 0, 0)
	w.Trade(hid, "lock", 0, 0)
	w.Trade(aid, "ok", 0, 0)
	w.Trade(hid, "ok", 0, 0)
	slot = -1
	w.Do(func() {
		for i, it := range w.players[hid].inv {
			if it != nil && it.ID == heroTokenID && it.AngelMissionID == m.ID {
				slot = i
				it.AngelMissionID++ // simulate a stale binding for the refusal case
			}
		}
	})
	if slot < data.EquipSlots {
		t.Fatal("bound token did not survive relog and trade")
	}
	start(hid, hc)
	use(hid, hc, 0, false, "并不是属于你的信物")
	w.Do(func() { w.players[hid].inv[slot].AngelMissionID-- })
	use(hid, hc, 0, true, missions[2].Detail)
	var items string
	w.Do(func() { items = w.players[hid].inv.String() })
	now := w.now().Unix()
	if err := db.CompleteAngelMission(t.Context(), m.ID, store.AngelMissionActor{ID: hero.ID}, now, 3600, items, store.AngelMissionEvents{}); err != nil {
		t.Fatal(err)
	}
	use(hid, hc, 0, true, "可以去领奖")
	if err := db.SweepAngelMissions(t.Context(), now+365*86400); err != nil {
		t.Fatal(err)
	}
	use(hid, hc, 0, true, "没有在时限内完成")
	w.Do(func() {
		h := w.players[hid]
		w.endBattle(h.fight.room, 0)
		if h.floor != hero.Floor || h.x != hero.X || h.y != hero.Y {
			t.Error("query warped hero")
		}
	})
}
