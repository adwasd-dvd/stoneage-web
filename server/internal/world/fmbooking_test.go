package world

import (
	"encoding/json"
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
	// The challenge deadline must survive a save, including legacy schedules
	// that only specify the start time.
	done := make(chan struct{})
	w.Do(func() { w.fam.saves <- func() { close(done) } })
	<-done
	raw, err := db.GetKV(t.Context(), "fmwars")
	var saved map[int]*fmWar
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved[15] == nil || saved[15].ChallengeUntil != x.ChallengeUntil {
		t.Fatal("challenge deadline not saved")
	}
	legacy := fmWar{At: x.At}
	if legacy.challengeExpired(at.Add(-time.Second)) || !legacy.challengeExpired(at) {
		t.Fatal("old schedule should expire at start")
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
		guest := w.fam.list[x.Guest]
		guest.Adv, guest.Feed = 8000, 2009
		w.fam.list[x.Host].leader().Fame, w.players[a].char.Fame = 20000, 20000
		guest.leader().Fame, w.players[b].char.Fame = 50000, 50000
	})
	// Stage facing adjacent tiles after entry. Neither leader opts into ordinary duels.
	w.Do(func() {
		host, guest := w.players[a], w.players[b]
		guest.char.HP = 1
		host.fs &^= fsDuel
		guest.fs &^= fsDuel
		host.pets.Battle, guest.pets.Battle = -1, -1
		w.placeOnFloor(guest, host.floor, host.x+MOVE[host.dir][0], host.y+MOVE[host.dir][1], (host.dir+4)%8)
	})
	cb.take()
	w.Duel(a)
	w.Do(func() {
		if ft := w.players[a].fight; ft == nil || !ft.room.familyWar {
			t.Error("expected family duel")
		}
	})
	// Floor 142 forbids fleeing. A refused escape must leave both leaders in combat.
	w.BattleCommand(a, "guard", -1, -1)
	w.BattleCommand(b, "escape", -1, -1)
	if !strings.Contains(fmtMsgs(cb.take()), "定身法") {
		t.Fatal("expected no-escape rule")
	}
	var end *proto.BattleEnd
	for i := 0; i < 20 && end == nil; i++ {
		w.BattleCommand(a, "attack", 10, -1)
		w.BattleCommand(b, "none", -1, -1)
		end, _ = find[*proto.BattleEnd](cb.take())
	}
	if end == nil || end.Result != "lose" {
		t.Fatalf("guest did not lose: %+v", end)
	}
	w.Do(w.tickWars)
	result := get()
	if result.Flag != warDone || result.Winner != x.Host {
		t.Fatalf("unexpected result %+v", result)
	}
	w.Do(func() {
		defer w.famLock()()
		if win, lose := w.fam.list[x.Host].PK, w.fam.list[x.Guest].PK; win != 1000 || lose != -1000 {
			t.Errorf("PK scores %d/%d, want +1000/-1000 excluding member fame", win, lose)
		}
		for _, id := range []int{a, b} {
			if w.players[id].floor != w.warPlaces()[15].exit[0] {
				t.Error("not returned")
			}
		}
	})
	if !strings.Contains(fmtMsgs(ca.take()), "家族声望提高了10点") || !strings.Contains(fmtMsgs(cb.take()), "家族声望减少了10点") {
		t.Error("missing reputation notifications")
	}
	done = make(chan struct{})
	w.fam.saves <- func() { close(done) }
	<-done
	savedFamilies := NewFamilies(db, w.log)
	defer close(savedFamilies.saves)
	if savedFamilies.list[x.Host].PK != 1000 || savedFamilies.list[x.Guest].PK != -1000 {
		t.Error("PK scores did not survive reload")
	}
	for _, side := range []struct {
		id              int
		cl              *fakeClient
		total, personal string
	}{
		{a, ca, "210", "200"}, {b, cb, "590", "500"},
	} {
		var account int64
		w.Do(func() { account = w.players[side.id].char.AccountID })
		<-w.Leave(side.id, side.cl)
		if !w.Flush(5 * time.Second) {
			t.Fatal("flush")
		}
		row, err := db.GetCharacter(t.Context(), account, int64(side.id))
		if err != nil {
			t.Fatal(err)
		}
		cl := &fakeClient{}
		w.Enter(row, cl)
		cl.take()
		w.Family(side.id, "S|D2")
		detail, ok := find[*proto.NpcWindow](cl.take())
		if !ok || detail.Kind != "fmdetail" {
			t.Fatalf("missing detail %+v", detail)
		}
		fields := strings.Split(detail.Text, "|")
		if len(fields) < 6 || fields[4] != side.total || fields[5] != side.personal {
			t.Errorf("wrong total or personal fame after login: %v", fields)
		}
	}
}

func TestFamilyBookingPages(t *testing.T) {
	w, db, g := setup(t)
	a, ca := foundFamily(t, w, db, g, "主家族", "主族长")
	for i := 1; i <= 11; i++ {
		suffix := strconv.Itoa(i)
		foundFamily(t, w, db, g, "对手"+suffix, "族长"+suffix)
	}
	n := findNPC(t, w, "Scheduleman", "id:11")
	moveBeside(w, ca, a, n)
	w.Talk(a, n.id)
	seq, sel := bookingChoice(t, ca, "预约对战")
	w.NpcWindowReply(a, n.id, seq, 0, sel)
	first := transWin(t, ca, "对手7")
	if first.Buttons != BtnCancel|BtnNext || strings.Contains(first.Text, "对手8") {
		t.Fatal("bad first page")
	}
	w.NpcWindowReply(a, n.id, first.Seq, BtnNext, "")
	last := transWin(t, ca, "对手11")
	if last.Buttons != BtnCancel|BtnPrev {
		t.Fatal("bad last page")
	}
	w.NpcWindowReply(a, n.id, last.Seq, BtnPrev, "")
	transWin(t, ca, "对手7")
	w.NpcWindowReply(a, n.id, first.Seq, BtnNext, "")
	seq, sel = bookingChoice(t, ca, "对手11")
	w.NpcWindowReply(a, n.id, seq, 0, sel)
	transWin(t, ca, "对战时间")
	w.NpcWindowReply(a, n.id, schedTimeSeq, 0, "6")
	transWin(t, ca, "打飞战")
	w.NpcWindowReply(a, n.id, schedRuleSeq, 0, "2")
	transWin(t, ca, "设定完成")
	w.Do(func() {
		defer w.famLock()()
		x := w.warOf(11)
		if x.GuestName != "对手11" || x.Flag != warChallenge || x.Win != 1 || x.ChallengeUntil == 0 {
			t.Error("wrong paged booking")
		}
	})
}

func TestFamilyBookingDismissal(t *testing.T) {
	w, db, g := setup(t)
	a, ca := foundFamily(t, w, db, g, "甲家", "甲族长")
	b, cb := foundFamily(t, w, db, g, "乙家", "乙族长")
	n := findNPC(t, w, "Scheduleman", "id:15")
	pick := func(id int, cl *fakeClient, label string) {
		seq, data := bookingChoice(t, cl, label)
		w.NpcWindowReply(id, n.id, seq, 0, data)
	}
	plan := func() {
		moveBeside(w, ca, a, n)
		w.Talk(a, n.id)
		pick(a, ca, "预约对战")
		pick(a, ca, "乙家")
		transWin(t, ca, "对战时间")
		w.NpcWindowReply(a, n.id, schedTimeSeq, 0, "6")
	}
	plan()
	w.Family(b, "E|1")
	b, cb = foundFamily(t, w, db, g, "乙家", "新族长")
	pick(a, ca, "生存战")
	transWin(t, ca, "不可选")
	plan()
	pick(a, ca, "打飞战")
	transWin(t, ca, "设定完成")
	moveBeside(w, cb, b, n)
	w.Talk(b, n.id)
	pick(b, cb, "接受挑战")
	win := transWin(t, cb, "接受挑战吗")
	w.Family(a, "E|1")
	w.NpcWindowReply(b, n.id, win.Seq, BtnYes, "")
	w.Do(func() {
		defer w.famLock()()
		if w.warOf(15).Flag != warNone || w.fam.warHome[15] != nil {
			t.Error("dismissal left arena occupied")
		}
	})
}

func TestFamilyPKFame(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		win, lose, adv, gain, loss int
	}{
		{"member only", 0, 0, 0, 0, 0},
		{"truncate", 0, 0, 1019, 101, 101},
		{"near loser floor", 0, -19999997, 21000000, 3, 3},
		{"at loser floor", 0, -20000000, 21000000, 0, 0},
		{"winner ceiling", 99999995, 0, 1000, 5, 100},
		{"negative popularity", 0, -500, 100, 0, 0},
		{"legacy below floor", 0, -21000000, 22000000, 0, 0},
		{"legacy above ceiling", 100000001, 0, 1000, 0, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			win, lose := family{PK: tc.win}, family{PK: tc.lose, Adv: tc.adv}
			lose.Members[0] = &fmMember{Duty: fmDutyLeader, Fame: 50000}
			gain, loss := transferPKFame(&win, &lose)
			if gain != tc.gain || loss != tc.loss || win.PK != tc.win+tc.gain || lose.PK != tc.lose-tc.loss || lose.leader().Fame != 50000 {
				t.Fatalf("gain/loss %d/%d balances %d/%d member %d", gain, loss, win.PK, lose.PK, lose.leader().Fame)
			}
		})
	}
}
