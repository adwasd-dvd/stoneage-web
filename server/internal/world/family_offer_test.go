package world

import (
	"context"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestFamilyLeaderInvitation(t *testing.T) {
	w, db, g := setup(t)
	peer := New(g, db, w.log, 2)
	peer.ShareFamilies(w.fam)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); peer.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	leader, cl := foundFamily(t, w, db, g, "星家", "原族长")
	member := func(line *World, name, slot string) (int, *fakeClient) {
		c, client := petOwner(t, line, db, name, 30, 60)
		id := int(c.ID)
		line.Do(func() { line.players[id].setEventDone(4) })
		line.Family(id, "J|0|1|星家|0")
		w.Family(leader, "M|"+name+"|"+slot+"|1")
		line.Do(func() {})
		return id, client
	}
	a, ca := member(w, "甲员", "1")
	b, cb := member(peer, "乙员", "2")
	ask := func(line *World, client *fakeClient, target string) string {
		t.Helper()
		client.take()
		w.Family(leader, "L|CHANGE|Q|"+target)
		line.Do(func() {})
		win, ok := find[*proto.NpcWindow](client.take())
		if !ok || win.Kind != "fmleaderask" || !strings.HasPrefix(win.Text, "原族长|") {
			t.Fatalf("missing leadership invitation: %+v", win)
		}
		return win.Text
	}
	unchanged := func(reason string) {
		t.Helper()
		w.Do(func() {
			defer w.famLock()()
			if w.fam.list[1].leader().ID != int64(leader) || !hasGuard(w.players[leader]) {
				t.Errorf("%s changed leader or guard", reason)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	const yes = "L|CHANGE|A|1|"
	w.Do(func() {
		defer w.famLock()()
		w.fam.nextOffer = 0x7fffffff
	})
	first := ask(w, ca, "1|甲员")
	second := ask(peer, cb, "2|乙员")
	if first != "原族长|2147483647" || second != "原族长|0" {
		t.Fatalf("8.5 invitation number out of range: %q, %q", first, second)
	}
	w.Family(a, yes+first)
	unchanged("superseded invitation")
	cl.take()
	peer.Family(b, "L|CHANGE|A|0|"+second)
	w.Do(func() {})
	if !strings.Contains(fmtMsgs(cl.take()), "不愿意接受") {
		t.Fatal("leader did not receive refusal")
	}
	peer.Family(b, yes+second)
	unchanged("refused invitation")

	old := ask(w, ca, "1|甲员")
	w.Family(a, "E|1")
	w.Family(a, "J|0|1|星家|0")
	w.Family(leader, "M|甲员|1|1")
	w.Family(a, yes+old)
	unchanged("rejoined member")
	old = ask(w, ca, "1|甲员")
	w.Do(func() {
		e := w.players[leader]
		w.famLogout(e)
		w.famLogin(e)
	})
	w.Family(a, yes+old)
	unchanged("reconnected leader")

	current := ask(peer, cb, "2|乙员")
	for _, stale := range []string{second, strings.Replace(current, "原族长", "旧族长", 1), "原族长|", "原族长|garbage"} {
		peer.Family(b, yes+stale)
		unchanged("stale answer")
	}
	peer.Family(b, yes+current)
	w.Do(func() {})
	w.Do(func() {
		defer w.famLock()()
		fm := w.fam.list[1]
		if fm.leader().ID != int64(b) || hasGuard(w.players[leader]) || fm.PetName != "" {
			t.Error("current cross-line invitation did not transfer leadership and clear guardian")
		}
	})
}
