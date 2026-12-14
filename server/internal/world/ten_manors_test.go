package world

import (
	"fmt"
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func manorNPC(t *testing.T, w *World, floor int, fn, part string) *entity {
	t.Helper()
	var found *entity
	w.Do(func() {
		for _, n := range w.floors[floor] {
			if n.npc != nil && n.npc.Function == fn && strings.Contains(n.npc.Arg, part) {
				if found != nil {
					t.Errorf("duplicate %s %d", fn, floor)
				}
				found = n
			}
		}
	})
	if found == nil {
		t.Fatalf("missing %s floor %d", fn, floor)
	}
	return found
}

func TestTenManors(t *testing.T) {
	for i, m := range manorTable {
		t.Run(m.name, func(t *testing.T) {
			w, db, g := setup(t)
			a, ca := foundFamily(t, w, db, g, "甲家族", "甲族长")
			b, cb := foundFamily(t, w, db, g, "乙家族", "乙族长")
			lobby := m.home - 1
			if i >= 4 {
				gate, ok := g.WarpAt(m.town, m.x, m.y)
				if !ok || gate.ToFloor != lobby {
					t.Fatal("missing application entrance")
				}
			}
			w.Do(func() {
				w.gmFamily(w.players[a], "fame", 1000)
				w.gmFamily(w.players[a], "fill", 9)
			})
			ca.take()
			w.Family(a, "D")
			menu := transWin(t, ca, "家族布告栏")
			w.NpcWindowReply(a, 0, menu.Seq, 0, "4")
			transWin(t, ca, "族 长 需 知")
			w.NpcWindowReply(a, 0, seqFmMessage1, BtnOK, "")
			win, ok := find[*proto.NpcWindow](ca.take())
			if !ok || win.Kind != "fmpoints" {
				t.Fatal(win)
			}
			lines := strings.Split(strings.TrimSpace(win.Text), "\n")
			if len(lines) != 10 {
				t.Fatalf("got %d rows", len(lines))
			}
			fields := fmSplit(lines[i])
			w.Family(a, "P|"+strings.Join(fields[:4], "|"))
			if !strings.Contains(fmtMsgs(ca.take()), "申请家族据点ＯＫ") {
				t.Fatal("application failed")
			}
			w.Family(a, "L|L|1")
			w.Family(a, "L|L|2")
			w.Do(func() {
				p := w.players[a]
				if p.fm.Floor != m.home || !w.hasItem(p, m.invitation) || !w.hasItem(p, m.permit) || g.Items[m.invitation].Name != "家族邀请函" || !strings.Contains(g.Items[m.permit].Name, "骑乘证明") {
					t.Error("wrong family or letters")
				}
			})
			approach := func(id int, cl *fakeClient, n *entity) {
				w.Do(func() { w.placeOnFloor(w.players[id], n.floor, n.x+1, n.y, 1) })
				cl.take()
				w.Talk(id, n.id)
			}
			if i >= 4 {
				gate := manorNPC(t, w, lobby, "WarpMan", fmt.Sprintf("WARP:%d,", m.home))
				if i == 9 && !g.Tiles.Walkable(g.Floors[7531], 9, 17) {
					t.Error("blocked tenth doorway")
				}
				approach(a, ca, gate)
				msg, _ := find[*proto.NpcWindow](ca.take())
				if msg == nil || msg.Buttons != BtnYesNo {
					t.Fatalf("gate %+v", msg)
				}
				w.NpcWindowReply(a, gate.id, msg.Seq, BtnYes, "")
				w.Do(func() {
					p := w.players[a]
					if p.floor != m.home || !w.hasItem(p, m.invitation) {
						t.Error("member entry failed or consumed invitation")
					}
				})
			}
			secretary := manorNPC(t, w, m.home, "FmLetter", "")
			if secretary.npc.Family != i+1 || !g.Tiles.Walkable(g.Floors[m.home], secretary.x, secretary.y) {
				t.Error("wrong secretary tile")
			}
			approach(a, ca, secretary)
			w.NpcWindowReply(a, secretary.id, 101, 0, "2")
			w.NpcWindowReply(a, secretary.id, 120, BtnYes, "")
			w.Do(func() {
				count := 0
				for _, it := range w.players[a].inv {
					if it != nil && it.ID == m.permit {
						count++
					}
				}
				if count != 2 {
					t.Errorf("secretary issued %d", count)
				}
			})
			desk := manorNPC(t, w, lobby, "ManorSman", "")
			approach(b, cb, desk)
			w.NpcWindowReply(b, desk.id, manorAskSeq, BtnYes, "")
			w.NpcWindowReply(b, desk.id, manorConfirmSeq, BtnYes, "")
			w.NpcWindowReply(b, desk.id, manorTimeSeq, 0, "1")
			if !strings.Contains(fmtMsgs(cb.take()), "设定完成") {
				t.Fatal("booking failed")
			}
			var x *fmWar
			var place *warPlace
			w.Do(func() {
				defer w.famLock()()
				x = w.fam.wars[i+1]
				place = w.warPlaces()[i+1]
				if x != nil {
					x.At = w.now().Unix()
				}
				if w.warOf(11).Manor != -1 {
					t.Error("ordinary PK captured")
				}
			})
			if x == nil || x.Manor != i || place == nil || place.floor != m.home+1 || place.exit[0] != lobby {
				t.Fatalf("wrong war %+v %+v", x, place)
			}
			w.Do(func() { w.tickWars() })
			guide := manorNPC(t, w, lobby, "FMWarpMan", "")
			for side, id := range []int{a, b} {
				cl := []*fakeClient{ca, cb}[side]
				approach(id, cl, guide)
				w.NpcWindowReply(id, guide.id, fmWarpEnterSeq, BtnYes, "")
				w.Do(func() {
					p := w.players[id]
					if [3]int{p.floor, p.x, p.y} != place.enter[side] {
						t.Errorf("side %d failed to enter", side)
					}
				})
			}
			w.Do(func() {
				x.At = w.now().Unix() - int64(x.Prepare*60+1)
				w.tickWars()
				if !w.warOpponents(w.players[a], w.players[b]) {
					t.Error("not opponents")
					return
				}
				w.warLose(w.players[a])
				w.tickWars()
				if w.players[a].floor != lobby || x.Flag != warDone || x.Winner != x.Guest || w.fam.manors[i].Owner != x.Guest {
					t.Errorf("failed transfer %+v", x)
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
