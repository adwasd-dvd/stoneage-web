package world

import (
	"context"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
)

func TestPassageQueue(t *testing.T) {
	w, db, _ := setup(t)
	a, _ := petOwner(t, w, db, "passOwner", 60, 100)
	b, _ := petOwner(t, w, db, "passTarget", 60, 100)
	id := int(a.ID)
	giveItem(w, id, 1682)
	gate := findNPC(t, w, "WarpMan", "wpm_40_12_18")
	w.Do(func() {
		p := w.players[id]
		to := w.players[int(b.ID)]
		to.x = 52
		const slot = data.EquipSlots
		p.inv[slot].Arg = strconv.Itoa(int(b.ID))
		p.inv[slot].Uses = 1
		p.char.Gold = 5000
		ring := func() { w.itemUse(p, slot, 0) }
		pass := func() { w.settleSeaPass(p, gate, seaPassID) }
		// Simulate an earlier save still holding the single writer. Release even
		// on a regression so the world loop and its cleanup cannot deadlock.
		release := make(chan struct{})
		w.saves <- func() { <-release }
		watchdog := time.AfterFunc(3*time.Second, func() { close(release) })
		x, floor := p.x, p.floor
		ring()
		pass()
		if !watchdog.Stop() {
			t.Error("world waited for the older save past the queue deadline")
		} else {
			close(release)
		}
		if !w.Flush(3 * time.Second) {
			t.Error("save queue did not drain")
			return
		}
		if p.x != x || p.floor != floor || p.inv[slot] == nil || p.inv[slot].Uses != 1 || p.char.Gold != 5000 {
			t.Error("timeout changed player state")
			return
		}
		row, err := db.GetCharacter(t.Context(), a.AccountID, a.ID)
		if err != nil || row.X != a.X || row.Floor != a.Floor || row.Gold != a.Gold {
			t.Errorf("late write after timeout: %v", err)
			return
		}
		ring()
		if p.x != 52 || p.inv[slot] != nil {
			t.Error("last use did not retry")
			return
		}
		w.placeOnFloor(p, 40, 12, 17, 0)
		pass()
		row, err = db.GetCharacter(t.Context(), a.AccountID, a.ID)
		if err != nil || p.floor != 31501 || p.char.Gold != 4700 || row.Floor != 31501 || row.Gold != 4700 || parseInventory(row.Items)[slot] != nil {
			t.Errorf("retry did not persist both passages: %v", err)
		}
	})
}

func TestPassageCommitInProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &World{saves: make(chan func(), 1)}
		go func() { (<-w.saves)() }()
		committed := false
		err := w.savePassage(func(ctx context.Context) error {
			// The store has accepted the statement. Simulate success reported
			// after cancellation, which must not be treated as a refused fare.
			<-ctx.Done()
			time.Sleep(time.Second)
			committed = true
			return nil
		})
		if err != nil || !committed {
			t.Fatalf("lost commit after deadline: %v", err)
		}
	})
}

func TestPassageQueueExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &World{saves: make(chan func(), 1)}
		for _, full := range []bool{false, true} {
			if full {
				w.saves <- func() {}
			}
			before := time.Now()
			err := w.savePassage(func(context.Context) error { t.Error("expired write started"); return nil })
			if err != context.DeadlineExceeded || time.Since(before) != 250*time.Millisecond {
				t.Fatalf("queue full=%v: %v after %s", full, err, time.Since(before))
			}
			(<-w.saves)()
		}
	})
}
