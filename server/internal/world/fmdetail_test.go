package world

import (
	"testing"
	"time"
)

func TestFamilyDetailSchedule(t *testing.T) {
	w, db, g := setup(t)
	a, ca := foundFamily(t, w, db, g, "甲甲甲甲甲甲甲甲", "甲族长")
	b, cb := foundFamily(t, w, db, g, "乙乙乙乙乙乙乙乙", "乙族长")
	c, cc := foundFamily(t, w, db, g, "丙族", "丙族长")
	at := time.Date(2027, 1, 2, 20, 0, 0, 0, time.FixedZone("east", 8*3600))
	var x *fmWar
	w.Do(func() {
		defer w.famLock()()
		w.now = func() time.Time { return at.Add(-time.Hour) }
		h, j := w.players[a].fm, w.players[b].fm
		w.claimManor(w.fam.list[h.Index], 9)
		x = w.warOf(10)
		*x = fmWar{ID: 10, Manor: 9, Host: h.Index, Guest: j.Index, HostName: h.Name, GuestName: j.Name, Flag: warScheduled, At: at.Unix(), Prepare: 15}
		w.fam.warHome[10] = &World{Name: "二|线"}
	})
	check := func(id int, cl *fakeClient, want string) {
		t.Helper()
		cl.take()
		w.Family(id, "S|D2")
		win := transWin(t, cl, "")
		p := fmSplit(win.Text)
		if win.Kind != "fmdetail" || len(p) != 12 || fmField(p, 8) != want || p[9] == "" || p[10] == "" || p[11] != "0" {
			t.Errorf("unexpected family detail %+v", win)
		}
	}
	const yes = "1/2 20:00【二|线】\n乙乙乙乙乙乙乙乙 ｖｓ 甲甲甲甲甲甲甲甲"
	const no = "无挑战排程"
	for _, flag := range []int{warScheduled, warPrepare, warFighting} {
		w.Do(func() { defer w.famLock()(); x.Flag = flag })
		check(a, ca, yes)
		check(b, cb, yes)
		check(c, cc, no)
	}
	w.Do(func() { defer w.famLock()(); x.HostName = "旧家族" })
	check(a, ca, no)
	w.Do(func() { defer w.famLock()(); x.Flag = warDone })
	check(b, cb, no)
	w.Do(func() {
		defer w.famLock()()
		delete(w.fam.wars, 10)
		x.Flag = warScheduled
		x.Manor = -1
		x.ID = 15
		w.fam.wars[15] = x
	})
	check(b, cb, no)
}
