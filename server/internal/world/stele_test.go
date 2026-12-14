package world

import (
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func TestAlldomanVillage(t *testing.T) {
	w, db := setupQuestChains(t)
	var n *entity
	w.Do(func() {
		for _, o := range w.floors[2000] {
			if o.x == 77 && o.y == 39 && o.npc != nil && o.npc.Function == "Alldoman" {
				n = o
			}
		}
	})
	if n == nil {
		t.Fatal("missing fishing village memorial")
	}
	a, ca := besideNPC(t, w, db, "readerA", n)
	b, cb := besideNPC(t, w, db, "readerB", n)
	id := int(a.ID)
	moveBeside(w, ca, id, n)
	moveBeside(w, cb, int(b.ID), n)
	open := func(id int, cl *fakeClient) {
		cl.take()
		w.Talk(id, n.id)
		win := transWin(t, cl, "吉鲁")
		if win.Seq != steleFirst || win.Buttons != BtnNext {
			t.Fatal("bad start")
		}
	}
	open(id, ca)
	w.NpcWindowReply(id, n.id, steleFirst, BtnNext, "")
	transWin(t, ca, "霍特尔")
	open(int(b.ID), cb)
	w.NpcWindowReply(id, n.id, steleFirst, BtnNext, "")
	if _, ok := find[*proto.NpcWindow](ca.take()); ok {
		t.Fatal("stale reply advanced page")
	}
	for _, choice := range []string{"4", "2", "6", "1"} {
		if choice != "4" {
			open(id, ca)
			w.NpcWindowReply(id, n.id, steleFirst, BtnNext, "")
			transWin(t, ca, "霍特尔")
		}
		w.NpcWindowReply(id, n.id, steleSecond, BtnNext, "")
		transWin(t, ca, "委员会")
		w.NpcWindowReply(id, n.id, steleThird, BtnOK, "")
		menu := transWin(t, ca, "刻写")
		lines := strings.Split(menu.Text, "\n")
		if menu.Kind != "select" || len(lines) != 7 || lines[0] != "0" || strings.TrimSpace(lines[2]) != "刻写石碑" || strings.TrimSpace(lines[4]) != "检视其他勇者" || strings.TrimSpace(lines[6]) != "取消" {
			t.Fatal("bad select indices")
		}
		w.NpcWindowReply(id, n.id, menu.Seq, 0, choice)
		switch choice {
		case "4":
			list := transWin(t, ca, "暂时无法查看")
			w.NpcWindowReply(id, n.id, list.Seq, BtnOK, "")
		case "2":
			m, ok := find[*proto.ChatMsg](ca.take())
			if !ok || m.Color != colorRed || !strings.Contains(m.Text, "真正的英雄") {
				t.Fatal("village inscription not refused")
			}
		default:
			msgs := ca.take()
			if _, ok := find[*proto.NpcWindow](msgs); ok {
				t.Fatal("unexpected window")
			}
			if _, ok := find[*proto.ChatMsg](msgs); ok {
				t.Fatal("unexpected inscription")
			}
		}
	}
	w.NpcWindowReply(int(b.ID), n.id, steleFirst, BtnNext, "")
	transWin(t, cb, "霍特尔")
	w.Do(func() { w.placeOnFloor(w.players[id], n.floor, n.x+2, n.y, 0) })
	ca.take()
	w.Talk(id, n.id)
	if _, ok := find[*proto.NpcWindow](ca.take()); ok {
		t.Fatal("read from two tiles away")
	}
}
