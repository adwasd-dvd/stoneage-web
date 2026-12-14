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
			if i >= manorApplications {
				if !strings.Contains(fmtMsgs(ca.take()), "暂停") {
					t.Error("recovery accepted new manor")
				}
				w.Do(func() {
					w.gmFamily(w.players[a], "manor", i)
					if w.fam.manors[i].Owner != 0 {
						t.Error("GM claim during recovery")
					}
					defer w.famLock()()
					fm, _, _ := w.fmOf(w.players[a])
					w.claimManor(fm, i)
				})
				desk := manorNPC(t, w, lobby, "ManorSman", "")
				w.Do(func() { w.placeOnFloor(w.players[b], lobby, desk.x+1, desk.y, 1) })
				cb.take()
				w.Talk(b, desk.id)
				if !strings.Contains(fmtMsgs(cb.take()), "暂停") {
					t.Error("recovery accepted new booking")
				}
				return
			}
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
				giveItem(w, b, m.invitation)
				approach(b, cb, gate)
				w.NpcWindowReply(b, gate.id, seqNewWarpMan, BtnNo, "")
				w.Do(func() {
					if w.players[b].floor != lobby || !w.hasItem(w.players[b], m.invitation) {
						t.Error("cancelled invitation")
					}
				})
				approach(b, cb, gate)
				w.NpcWindowReply(b, gate.id, seqNewWarpMan, BtnYes, "")
				w.Do(func() {
					if w.players[b].floor != m.home || w.hasItem(w.players[b], m.invitation) {
						t.Error("invitation was not exchanged for admission")
					}
				})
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
			approach(b, cb, secretary)
			if !strings.Contains(fmtMsgs(cb.take()), "只有本庄园") {
				t.Error("visitor allowed to issue letters")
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
			w.Do(func() { w.gmFamily(w.players[b], "fame", 1000); w.gmFamily(w.players[b], "fill", 9) })
			cb.take()
			w.Family(b, "P|"+strings.Join(fmSplit(lines[(i+1)%manorApplications])[:4], "|"))
			if !strings.Contains(fmtMsgs(cb.take()), "已经有预约") {
				t.Fatal("challenger able to cancel by taking an empty manor")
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

func TestManorLegacyFourRows(t *testing.T) {
	w, db, g := setup(t)
	a, _ := foundFamily(t, w, db, g, "旧庄主", "原族长")
	var owner int
	flush := func() { done := make(chan struct{}); w.fam.saves <- func() { close(done) }; <-done }
	w.Do(func() {
		defer w.famLock()()
		fm, _, _ := w.fmOf(w.players[a])
		owner = fm.ID
		w.fam.save(fm)
		w.fam.saveKV("manors", [4]manorState{3: {Owner: owner, Since: 1234}})
	})
	flush()
	f := NewFamilies(db, w.log)
	defer close(f.saves)
	if len(f.manors) != 10 || f.manors[3] != (manorState{Owner: owner, Since: 1234}) {
		t.Fatal(f.manors)
	}
	for _, s := range f.manors[4:] {
		if s != (manorState{}) {
			t.Error("non-empty new slot")
		}
	}
	w.Do(func() {
		defer w.famLock()()
		w.claimManor(w.fam.list[owner], 9)
	})
	flush()
	next := NewFamilies(db, w.log)
	defer close(next.saves)
	if next.manors[9].Owner != owner || next.manors[3].Owner != 0 {
		t.Fatal(next.manors)
	}
}

func TestManorScheduledRecovery(t *testing.T) {
	w, db, g := setup(t)
	a, _ := foundFamily(t, w, db, g, "守方家族", "守方族长")
	b, _ := foundFamily(t, w, db, g, "攻方家族", "攻方族长")
	c, _ := foundFamily(t, w, db, g, "新家族", "新族长")
	var owner, guest, other int
	w.Do(func() {
		defer w.famLock()()
		for _, id := range []int{a, b, c} {
			fm, _, _ := w.fmOf(w.players[id])
			w.fam.save(fm)
		}
		owner, guest, other = w.players[a].fm.Index, w.players[b].fm.Index, w.players[c].fm.Index
		w.claimManor(w.fam.list[owner], 9)
		x := w.warOf(10)
		x.Host, x.Guest, x.HostName, x.GuestName = owner, guest, "守方家族", "攻方家族"
		x.Flag, x.At, x.Prepare = warScheduled, w.now().Unix()+3600, 15
		w.saveWars()
	})
	flush := func(f *Families) { done := make(chan struct{}); f.saves <- func() { close(done) }; <-done }
	flush(w.fam)
	restored := NewFamilies(db, w.log)
	defer close(restored.saves)
	rw := &World{fam: restored, now: w.now}
	if restored.manors[9].Owner != owner || restored.wars[10] == nil || rw.cancelStaleManorWar(restored.wars[10]) {
		t.Fatal("lost scheduled fight")
	}
	rw.claimManor(restored.list[other], 0)
	flush(restored)
	again := NewFamilies(db, w.log)
	defer close(again.saves)
	if again.manors[0].Owner != other || again.manors[9].Owner != owner || again.wars[10] == nil || again.wars[10].Guest != guest || again.wars[10].Flag != warScheduled {
		t.Fatal("four-village write lost tenth owner or booking")
	}
}
