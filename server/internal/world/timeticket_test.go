package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestForestTicket(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "WarpMan", "kraken88_04")
	c, cl := besideNPC(t, w, db, "forest", n)
	id := int(c.ID)
	const start = 1800000000
	clock := func(sec int64) { w.Do(func() { w.now = func() time.Time { return time.Unix(start+sec, 0) } }) }
	clock(0)
	w.Talk(id, n.id)
	if win, ok := find[*proto.NpcWindow](cl.take()); ok && win.Buttons == BtnYesNo {
		w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	}
	w.Do(func() {
		if w.players[id].floor == ticketFloor {
			t.Error("entered without a ticket")
		}
	})
	slot := bagSlot(w, id, g.Items[20646])
	w.ItemUse(id, slot, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "这个地点不可使用") {
		t.Fatal("outside use")
	}

	enterForest(t, w, id, cl, n)
	check := func(end int64, count int) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if e.floor != ticketFloor || e.ticketEnd != start+end || e.ticketStart != start || w.countItem(e, 20646) != count {
				t.Errorf("floor %d start %d end %d tickets %d", e.floor, e.ticketStart, e.ticketEnd, w.countItem(e, 20646))
			}
		})
	}
	check(180, 0)
	if !noPartyFloor(ticketFloor) {
		t.Fatal("party allowed")
	}
	slot = bagSlot(w, id, g.Items[20646])
	clock(159)
	w.ItemUse(id, slot, 0)
	check(180, 1)
	clock(160)
	w.ItemUse(id, slot, 0)
	check(360, 0)
	clock(360)
	w.Do(func() { w.ticks = 1; w.tickPlayers() })
	check(360, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "剩余时间0秒") {
		t.Fatal("no warning")
	}
	clock(361)
	w.Do(func() { e := w.players[id]; e.fight = &fight{}; w.checkTimeTicket(e); e.fight = nil })
	check(360, 0)
	w.Do(func() {
		e := w.players[id]
		w.ticks = 1
		w.tickPlayers()
		if e.floor != ticketExit || e.x != 41 || e.y != 6 || e.ticketEnd != 0 {
			t.Error("expiry")
		}
		w.placeOnFloor(e, n.floor, n.x+1, n.y, 2)
	})
	cl.take()
	bagSlot(w, id, g.Items[20646])
	enterForest(t, w, id, cl, n)
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.Floor != ticketExit || saved.X != 41 || saved.Y != 6 {
		t.Fatalf("logout exit %v", err)
	}
}

func enterForest(t *testing.T, w *World, id int, cl *fakeClient, n *entity) {
	t.Helper()
	w.Talk(id, n.id)
	msgs := cl.take()
	win, ok := find[*proto.NpcWindow](msgs)
	if !ok || win.Buttons != BtnYesNo {
		t.Fatalf("no admission window %s", fmtMsgs(msgs))
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
	if !strings.Contains(fmtMsgs(cl.take()), "自动使用门票") {
		t.Fatal("no automatic use")
	}
}

func TestForestTicketBattle(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "WarpMan", "kraken88_04")
	c, cl := besideNPC(t, w, db, "forestbattle", n)
	id := int(c.ID)
	bagSlot(w, id, g.Items[20646])
	enterForest(t, w, id, cl, n)
	slot := bagSlot(w, id, g.Items[20646])
	enDef := petEnemy(t, g, 1)
	w.Do(func() {
		e := w.players[id]
		en := enemyFighter(w, enDef, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	w.BattleCommand(id, "item", 0, slot)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok {
		t.Fatal("missing ticket turn")
	}
	rejected := false
	for _, x := range turn.Events {
		if x.Kind == string(battle.UseItem) && x.Target == -1 && x.Result == "" && x.Effect == 0 {
			rejected = true
		}
	}
	if !rejected {
		t.Fatal("early renewal looked successful")
	}
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || e.fight == nil {
			t.Error("early battle renewal")
			return
		}
		e.ticketEnd = w.now().Unix() - 25
		e.ticketStart = e.ticketEnd - 180
	})
	w.BattleCommand(id, "item", 0, slot)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] != nil || e.ticketEnd-e.ticketStart != 360 || e.fight == nil {
			t.Error("battle extension")
			return
		}
		e.ticketEnd = w.now().Unix() - 1
		w.ticks = 1
		w.tickPlayers()
		if e.floor != ticketFloor {
			t.Error("evicted during battle")
		}
		w.endBattle(e.fight.room, 0)
		if e.floor != ticketExit || e.ticketEnd != 0 {
			t.Error("did not exit at settlement")
		}
	})
	if !strings.Contains(fmtMsgs(cl.take()), "战斗结束时离开") {
		t.Error("missing expiry notice")
	}
}
