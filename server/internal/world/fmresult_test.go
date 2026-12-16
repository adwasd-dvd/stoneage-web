package world

import (
	"strings"
	"testing"
	"time"
)

func TestFamilyWarResult(t *testing.T) {
	w, db, g := setup(t)
	a, ca := foundFamily(t, w, db, g, "甲甲甲甲甲甲甲甲", "甲族长")
	b, cb := foundFamily(t, w, db, g, "乙乙乙乙乙乙乙乙", "乙族长")
	c, cc := foundFamily(t, w, db, g, "丙族", "丙族长")
	desk := findNPC(t, w, "Scheduleman", "id:15")
	guide := findNPC(t, w, "FMWarpMan", "ID:15")
	var host, guest int
	now := time.Now()
	w.Do(func() {
		w.now = func() time.Time { return now }
		defer w.famLock()()
		h, j := w.players[a].fm, w.players[b].fm
		host, guest = h.Index, j.Index
		*w.warOf(15) = fmWar{ID: 15, Manor: -1, Host: host, Guest: guest, HostName: h.Name, GuestName: j.Name, At: now.Unix(), Prepare: 5, Flag: warFighting}
	})
	talk := func(id int, cl *fakeClient, n *entity) string {
		t.Helper()
		moveBeside(w, cl, id, n)
		w.Talk(id, n.id)
		return transWin(t, cl, "").Text
	}
	check := func(text, want, avoid string) {
		t.Helper()
		if !strings.Contains(text, want) || strings.Contains(text, avoid) {
			t.Errorf("want %q without %q, got %q", want, avoid, text)
		}
	}
	check(talk(a, ca, guide), "场内人数", "预约吧")
	check(talk(c, cc, guide), "预约", "场内人数")
	w.Do(func() {
		defer w.famLock()()
		w.finishWar(w.warOf(15), w.warPlaces()[15], host)
	})
	check(talk(b, cb, guide), "甲甲甲甲甲甲甲甲获胜", "预约吧")
	check(talk(c, cc, guide), "预约", "获胜")
	w.Family(a, "E|1")
	check(talk(b, cb, guide), "甲甲甲甲甲甲甲甲获胜", "？获胜")
	d, cd := foundFamily(t, w, db, g, "替补族", "新族长")
	w.Do(func() {
		if w.players[d].fm.Index != host {
			t.Error("expected reused family ID")
		}
	})
	check(talk(d, cd, guide), "预约", "获胜")
	check(talk(b, cb, guide), "甲甲甲甲甲甲甲甲获胜", "替补族")
	text := talk(b, cb, desk)
	check(text, "甲甲甲甲甲甲甲甲 获胜", "替补族")
	for _, line := range strings.Split(text, "\n") {
		if gbkLen(line) > 40 {
			t.Errorf("result overflows: %q", line)
		}
	}
	for _, tc := range []struct {
		winner int
		want   string
	}{{guest, "乙乙乙乙乙乙乙乙获胜"}, {0, "平手"}} {
		w.Do(func() { defer w.famLock()(); w.warOf(15).Winner = tc.winner })
		check(talk(b, cb, guide), tc.want, "替补族")
	}
}

func TestFamilyWarResultMissingName(t *testing.T) {
	for _, x := range []fmWar{
		{Host: 1, Guest: 2, GuestName: "乙", Winner: 1},
		{Host: 1, Guest: 2, HostName: "甲", Winner: 2},
		{Host: 1, Guest: 2, HostName: "甲", GuestName: "乙", Winner: 3},
	} {
		if x.winnerName() != "？" {
			t.Errorf("unrecorded winner: %+v", x)
		}
	}
}

// 原版战中和战后对话只查家族编号和名字。待审核者可查询，仍没有入场资格。
func TestFamilyWarGuideApplicant(t *testing.T) {
	x := fmWar{Host: 1, HostName: "甲族", Guest: 2, GuestName: "乙族"}
	f := famView{Index: 1, Name: "甲族", Duty: fmDutyApply}
	if !x.participant(f) || f.formal() {
		t.Fatal("applicant should see the family result without entry rights")
	}
	f.Name = "替补族"
	if x.participant(f) {
		t.Fatal("reused ID must not match")
	}
}
