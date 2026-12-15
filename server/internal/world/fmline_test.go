package world

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestFamilyWarLine(t *testing.T) {
	home, db, g := setup(t)
	other := New(g, db, home.log, 2)
	other.Name = "甲线"
	other.ShareFamilies(home.fam)
	home.Do(func() { home.Name = "乙线"; home.ShareFamilies(home.fam) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); other.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	a, ca := foundFamily(t, home, db, g, "主家", "族长甲")
	b, cb := foundFamily(t, other, db, g, "客家", "族长乙")
	c, cc := petOwner(t, home, db, "同线成员", 15, 60)
	d, cd := petOwner(t, other, db, "异线成员", 15, 60)
	home.Family(int(c.ID), "J|0|1|主家|0")
	home.Family(a, "M|同线成员|1|1")
	other.Family(int(d.ID), "J|0|1|主家|0")
	home.Family(a, "M|异线成员|2|1")
	at := time.Date(2026, 12, 14, 20, 0, 0, 0, time.Local)
	clock := func(now time.Time) {
		for _, w := range []*World{home, other} {
			w.Do(func() { w.now = func() time.Time { return now } })
		}
	}
	clock(at.Add(-time.Minute))
	home.Do(func() {
		defer home.famLock()()
		home.fam.list[1].Setup = true
		x := home.warOf(15)
		*x = fmWar{ID: 15, Manor: -1, Host: 1, Guest: 2, At: at.Unix(), Prepare: 5, Flag: warScheduled}
		if home.handlesWar(15) || !other.handlesWar(15) {
			t.Error("legacy schedule not on first line")
		}
		x.HomeLine = "removed"
		if home.handlesWar(15) || !other.handlesWar(15) {
			t.Error("missing line fallback")
		}
		x.HomeLine = home.Name
		if !home.handlesWar(15) || other.handlesWar(15) {
			t.Error("stored line not restored")
		}
	})
	call := findNPC(t, home, "FMPKCallMan", "wpm_141_26_16")
	summon := func() {
		moveBeside(home, ca, a, call)
		cc.take()
		cd.take()
		home.Talk(a, call.id)
		seq, sel := bookingChoice(t, ca, "召唤家族成员")
		home.NpcWindowReply(a, call.id, seq, 0, sel)
		win := transWin(t, ca, "族长你好")
		home.NpcWindowReply(a, call.id, win.Seq, BtnYes, "")
		other.Do(func() {})
		msgs := cd.take()
		if _, ok := find[*proto.NpcWindow](msgs); ok {
			t.Error("cross-line summon")
		}
		if !strings.Contains(fmtMsgs(msgs), home.Name) {
			t.Error("missing direction to host line")
		}
		transWin(t, cc, "家族已经")
	}
	summon()
	// Cancel and rebook the same time and teams before accepting the old prompt.
	home.Do(func() {
		defer home.famLock()()
		previous := home.warOf(15)
		identical := *previous
		home.resetWar(previous)
		*home.warOf(15) = identical
	})
	home.NpcWindowReply(int(c.ID), 0, callComeSeq, BtnYes, "")
	home.Do(func() {
		if home.players[int(c.ID)].floor == 141 {
			t.Error("stale summon succeeded")
		}

	})
	summon()
	home.NpcWindowReply(int(c.ID), 0, callComeSeq, BtnYes, "")
	home.Do(func() {
		if home.players[int(c.ID)].floor != 141 {
			t.Error("member was not summoned")
		}
	})
	clock(at)
	other.Do(other.tickWars)
	check := func(flag int) {
		home.Do(func() {
			defer home.famLock()()
			if x := home.warOf(15); x.Flag != flag || !home.handlesWar(15) {
				t.Errorf("state on wrong line %+v", x)
			}
		})
	}
	check(warScheduled)
	home.Do(home.tickWars)
	check(warPrepare)
	// Simulate a reply queued before the next scheduler tick. Keep the phase
	// unchanged while testing both sides of the exact deadline.
	home.Do(func() {
		defer home.famLock()()
		old := home.now
		defer func() { home.now = old }()
		x := home.warOf(15)
		invite := &warInvite{home.fam.list[1], x, x.At}
		end := at.Add(5 * time.Minute)
		for _, offset := range []time.Duration{-time.Nanosecond, 0, time.Second} {
			home.now = func() time.Time { return end.Add(offset) }
			if got := home.validWarInvite(home.players[a], invite); got != (offset < 0) {
				t.Errorf("invite valid=%v at cutoff offset %v", got, offset)
			}
		}
	})
	check(warPrepare)
	guide := findNPC(t, other, "FMWarpMan", "ID:15")
	moveBeside(other, cb, b, guide)
	other.Talk(b, guide.id)
	win := transWin(t, cb, home.Name)
	if win.Buttons != BtnOK {
		t.Error("wrong line offered entry")
	}
	other.Do(func() {
		defer other.famLock()()
		p := other.players[b]
		p.window = &npcWindow{npc: guide.id, seq: fmWarpEnterSeq, kind: "message", buttons: BtnYesNo, invite: &warInvite{other.fam.list[2], other.warOf(15), at.Unix()}}
	})
	other.NpcWindowReply(b, guide.id, fmWarpEnterSeq, BtnYes, "")
	other.Do(func() {
		if other.players[b].floor != 141 {
			t.Error("wrong line entered arena")
		}
	})
	clock(at.Add(5 * time.Minute))
	other.Do(other.tickWars)
	check(warPrepare)
	home.Do(home.tickWars)
	check(warFighting)
	other.Do(func() {
		guest := other.players[b]
		other.placeOnFloor(guest, 142, 15, 2, 0)
		if other.warOpponents(guest, &entity{floor: 142, fm: famView{Index: 1}}) {
			t.Error("wrong line granted free duel")
		}
		other.warLose(guest)
		if guest.warOut {
			t.Error("wrong line marked loser")
		}
		other.tickWars()
	})
	check(warFighting)
	home.Do(home.tickWars)
	check(warDone)
	if _, ok := find[*proto.NpcWindow](cd.take()); ok {
		t.Error("cross-line summon")
	}
}
