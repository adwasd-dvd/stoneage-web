package world

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func checkWarArrival(t *testing.T, w *World, db store.Store, row store.Character, cl *fakeClient, want [3]int) {
	t.Helper()
	cl.take()
	w.Enter(row, cl)
	messages := cl.take()
	seen := 0
	for _, m := range messages {
		if loc, ok := m.(*proto.EnterFloor); ok {
			seen++
			if [3]int{loc.Floor, loc.X, loc.Y} != want {
				t.Fatalf("login sent %d (%d,%d), want %v", loc.Floor, loc.X, loc.Y, want)
			}
		}
	}
	if seen != 1 || !strings.Contains(fmtMsgs(messages), "返回场外") {
		t.Fatal("missing single arena redirect")
	}
	flushSaves(w)
	got, err := db.GetCharacter(t.Context(), row.AccountID, row.ID)
	if err != nil || [3]int{got.Floor, got.X, got.Y} != want {
		t.Fatalf("exit not persisted: %v", err)
	}
}

func TestFamilyWarLegacyLogin(t *testing.T) {
	w, db, g := setup(t)
	row := newChar(t, db, "旧场地", 1000, 47, 82)
	cl := &fakeClient{}
	var places map[int]*warPlace
	w.Do(func() { places = w.warPlaces() })
	// The deployed add80 overlay also defines five paired arenas without open booking.
	for _, id := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13, 14, 15} {
		if id >= 5 && id <= 9 && places[id] == nil {
			continue
		}
		place := places[id]
		if place == nil || place.floor == 0 || place.exit[0] == 0 || g.Floors[place.exit[0]] == nil || !g.Tiles.Walkable(g.Floors[place.exit[0]], place.exit[1], place.exit[2]) {
			t.Fatalf("invalid arena %d: %+v", id, place)
		}
		for _, entry := range place.enter {
			row.Floor, row.X, row.Y = entry[0], entry[1], entry[2]
			checkWarArrival(t, w, db, row, cl, place.exit)
			<-w.Leave(int(row.ID), cl)
		}
	}
	row.Floor, row.X, row.Y = 141, 45, 16
	cl.take()
	w.Enter(row, cl)
	msgs := cl.take()
	if loc, ok := find[*proto.EnterFloor](msgs); !ok || loc.Floor != 141 || loc.X != 45 || loc.Y != 16 || strings.Contains(fmtMsgs(msgs), "返回场外") {
		t.Fatal("lobby login changed")
	}
}

func TestFamilyWarRelogin(t *testing.T) {
	w, db, g := setup(t)
	other := New(g, db, w.log, 2)
	w.Do(func() { w.Name = "主线"; w.ShareFamilies(w.fam) })
	other.Name = "另一线"
	other.ShareFamilies(w.fam)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); other.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	a, ca := foundFamily(t, w, db, g, "主家", "甲族长")
	b, cb := foundFamily(t, w, db, g, "客家", "乙族长")
	guide := findNPC(t, w, "FMWarpMan", "ID:15")
	var account int64
	var place *warPlace
	now := time.Date(2026, 12, 14, 20, 0, 0, 0, time.Local)
	w.Do(func() {
		w.now = func() time.Time { return now }
		account = w.players[b].char.AccountID
		place = w.warPlaces()[15]
		defer w.famLock()()
		*w.warOf(15) = fmWar{ID: 15, Manor: -1, Host: 1, Guest: 2, At: now.Unix(), Prepare: 5, Flag: warPrepare, HomeLine: w.Name}
		w.fam.warHome[15] = w
		w.fam.list[2].Adv = 10000
	})
	enter := func(id int, cl *fakeClient) {
		moveBeside(w, cl, id, guide)
		w.Talk(id, guide.id)
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Seq != fmWarpEnterSeq {
			t.Fatal("no entry")
		}
		w.NpcWindowReply(id, guide.id, win.Seq, BtnYes, "")
	}
	leave := func(line *World) store.Character {
		<-line.Leave(b, cb)
		row, err := db.GetCharacter(t.Context(), account, int64(b))
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	enter(a, ca)
	enter(b, cb)
	row := leave(w)
	if row.Floor != place.floor {
		t.Fatal("expected saved arena position")
	}
	checkWarArrival(t, w, db, row, cb, place.exit)
	w.Do(func() {
		defer w.famLock()()
		if h, v := w.warCount(w.warOf(15), place); h != 1 || v != 0 {
			t.Error("relogin counted without admission")
		}
	})
	enter(b, cb)
	w.Do(func() {
		w.now = func() time.Time { return now.Add(5 * time.Minute) }
		w.tickWars()
		if !w.warOpponents(w.players[a], w.players[b]) {
			t.Error("no duel after readmission")
		}
	})
	row = leave(w)
	checkWarArrival(t, other, db, row, cb, place.exit)
	leave(other)
	checkWarArrival(t, w, db, row, cb, place.exit)
	moveBeside(w, cb, b, guide)
	w.Talk(b, guide.id)
	if win, ok := find[*proto.NpcWindow](cb.take()); !ok || win.Buttons != BtnOK {
		t.Fatal("late entry offered")
	}
	w.Do(func() {
		w.tickWars()
		w.tickWars()
		defer w.famLock()()
		x := w.warOf(15)
		if x.Flag != warDone || x.Winner != 1 || w.fam.list[1].PK != 1000 || w.fam.list[2].PK != -1000 {
			t.Error("expected one settlement")
		}
	})
	leave(w)
	checkWarArrival(t, w, db, row, cb, place.exit)
	leave(w)
	w.Do(func() {
		defer w.famLock()()
		x := w.warOf(15)
		w.resetWar(x)
	})
	checkWarArrival(t, w, db, row, cb, place.exit)
	w.Do(func() {
		w.tickWars()
		defer w.famLock()()
		if w.warOf(15).Flag != warNone || w.fam.list[1].PK != 1000 || w.fam.list[2].PK != -1000 {
			t.Error("cleared schedule settled again")
		}
	})
}
