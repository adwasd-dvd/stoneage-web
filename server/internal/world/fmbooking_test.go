package world

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Follow the H5 SELECT row numbering including its header and button row.
func bookingChoice(t *testing.T, cl *fakeClient, label string) (int, string) {
	t.Helper()
	win := transWin(t, cl, label)
	lines := strings.Split(win.Text, "\n")
	start, err := strconv.Atoi(lines[0])
	if win.Kind != "select" || err != nil || start < 0 || start > 7 {
		t.Fatalf("invalid selection %q", win.Text)
	}
	for i, line := range lines[1:] {
		if gbkLen(line) > 40 || i > 7 {
			t.Fatalf("wrapped or obscured line %q", line)
		}
		if i >= start && strings.Contains(line, label) {
			return win.Seq, strconv.Itoa(i - start + 1)
		}
	}
	t.Fatalf("no selectable %s", label)
	return 0, ""
}

func TestFamilyBooking(t *testing.T) {
	w, db, g := setup(t)
	a, ca := foundFamily(t, w, db, g, "甲甲甲甲甲甲甲甲", "甲族长")
	b, cb := foundFamily(t, w, db, g, "乙乙乙乙乙乙乙乙", "乙族长")
	n := findNPC(t, w, "Scheduleman", "id:15")
	guide := findNPC(t, w, "FMWarpMan", "ID:15")
	start := time.Date(2026, 12, 14, 18, 59, 40, 0, time.Local)
	clock := func(at time.Time) { w.Do(func() { w.now = func() time.Time { return at } }) }
	clock(start)
	open := func(id int, cl *fakeClient) {
		moveBeside(w, cl, id, n)
		w.Talk(id, n.id)
	}
	pick := func(id int, cl *fakeClient, label string) {
		seq, data := bookingChoice(t, cl, label)
		w.NpcWindowReply(id, n.id, seq, 0, data)
	}
	plan := func(id int, cl *fakeClient, rival string) {
		open(id, cl)
		pick(id, cl, "预约对战")
		pick(id, cl, rival)
	}
	get := func() fmWar {
		var x fmWar
		w.Do(func() { defer w.famLock()(); x = *w.warOf(15) })
		return x
	}
	plan(a, ca, "乙乙")
	w.NpcWindowReply(a, n.id, schedTimeSeq, BtnCancel, "")
	if x := get(); x.Host != 0 || x.Guest != 0 {
		t.Fatal("cancel leaked choices")
	}
	plan(a, ca, "乙乙")
	plan(b, cb, "甲甲")
	clock(start.Add(25 * time.Second))
	pick(a, ca, "20:00")
	pick(b, cb, "20:00")
	pick(a, ca, "生存战")
	transWin(t, ca, "设定完成")
	pick(b, cb, "打飞战")
	transWin(t, cb, "有变动")
	x := get()
	at := start.Add(60*time.Minute + 20*time.Second)
	if x.Flag != warChallenge || x.At != at.Unix() || x.Win != 0 || x.ChallengeUntil != start.Add(2026*time.Second).UnixMilli() {
		t.Fatalf("unexpected challenge %+v", x)
	}
	open(b, cb)
	pick(b, cb, "接受挑战")
	win := transWin(t, cb, "接受挑战吗")
	open(a, ca)
	pick(a, ca, "取消预约")
	transWin(t, ca, "清除")
	w.NpcWindowReply(b, n.id, win.Seq, BtnYes, "")
	if get().Flag != warNone {
		t.Fatal("accepted a canceled challenge")
	}
	plan(a, ca, "乙乙")
	clock(start.Add(90 * time.Second))
	pick(a, ca, "20:00")
	transWin(t, ca, "过期")
	plan(a, ca, "乙乙")
	pick(a, ca, "20:00")
	pick(a, ca, "打飞战")
	transWin(t, ca, "设定完成")
	clock(start.Add(2091 * time.Second))
	w.Do(w.tickWars)
	if get().Flag != warNone {
		t.Fatal("unaccepted challenge did not expire")
	}
	plan(a, ca, "乙乙")
	pick(a, ca, "20:00")
	pick(a, ca, "生存战")
	transWin(t, ca, "设定完成")
	open(b, cb)
	pick(b, cb, "接受挑战")
	win = transWin(t, cb, "接受挑战吗")
	w.NpcWindowReply(b, n.id, win.Seq, BtnYes, "")
	transWin(t, cb, "已经接受")
	clock(at)
	w.Do(w.tickWars)
	for id, cl := range map[int]*fakeClient{a: ca, b: cb} {
		moveBeside(w, cl, id, guide)
		w.Talk(id, guide.id)
		enter, ok := find[*proto.NpcWindow](cl.take())
		if !ok || enter.Seq != fmWarpEnterSeq || enter.Buttons != BtnYesNo {
			t.Fatalf("missing entry %+v", enter)
		}
		w.NpcWindowReply(id, guide.id, enter.Seq, BtnYes, "")
	}
	clock(at.Add(pkWarPrepare * time.Minute))
	w.Do(w.tickWars)
	if x := get(); x.Flag != warFighting || x.Count0 != [2]int{1, 1} {
		t.Fatalf("not fighting %+v", x)
	}
	w.Do(func() {
		if !w.warOpponents(w.players[a], w.players[b]) {
			t.Error("cannot duel")
		}
		defer w.famLock()()
		w.fam.list[x.Guest].Adv = 10000
	})
	w.Do(func() { w.warLose(w.players[b]); w.tickWars() })
	result := get()
	if result.Flag != warDone || result.Winner != x.Host {
		t.Fatalf("unexpected result %+v", result)
	}
	w.Do(func() {
		defer w.famLock()()
		if w.fam.list[x.Host].PK <= 0 || w.fam.list[x.Host].PK != -w.fam.list[x.Guest].PK {
			t.Error("missing reputation transfer")
		}
		for _, id := range []int{a, b} {
			if w.players[id].floor != w.warPlaces()[15].exit[0] {
				t.Error("not returned")
			}
		}
	})
}
