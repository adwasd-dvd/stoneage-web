package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMoveEntryGuards(t *testing.T) {
	w, db, _ := setup(t)
	a := newChar(t, db, "lead", 5106, 16, 16)
	b := newChar(t, db, "peer", 5106, 17, 16)
	ca, cb := &fakeClient{}, &fakeClient{}
	w.Enter(a, ca)
	w.Enter(b, cb)
	id, peer := int(a.ID), int(b.ID)
	var old, current, follower int
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		leader, member := w.players[id], w.players[peer]
		w.joinPartyMain(member, leader)
		old = leader.moveEpoch
		w.placeOnFloor(leader, 5106, 16, 16, 5)
		current, follower = leader.moveEpoch, member.moveEpoch
		leader.stepTokens = 2
	})
	if old == 0 || current == old || follower == 0 {
		t.Fatal("missing entry change")
	}
	ca.take()
	cb.take()
	// Even identical origins cannot make a pre-warp step current.
	w.MoveFromEntry(id, 16, 16, 5, old)
	w.Do(func() {
		e := w.players[id]
		if e.x != 16 || e.y != 16 || e.stepTokens != 2 {
			t.Error("stale input moved or consumed a step")
		}
	})
	if _, ok := find[*proto.PosCorrect](ca.take()); ok {
		t.Error("stale input sent a correction")
	}
	w.MoveFromEntry(peer, 16, 16, 5, follower)
	if pos, ok := find[*proto.PosCorrect](cb.take()); !ok || pos.X != 16 || pos.Y != 16 {
		t.Error("follower moved independently")
	}
	w.MoveFromEntry(id, 16, 16, 5, current)
	w.MoveFromEntry(id, 17, 16, 1, current)
	if _, ok := find[*proto.PosCorrect](ca.take()); ok {
		t.Error("valid consecutive steps should not rewind the owner")
	}
	w.Do(func() {
		e, m := w.players[id], w.players[peer]
		if e.x != 16 || e.y != 16 || m.x != 17 || m.y != 16 || e.stepTokens != 0 {
			t.Error("wrong leader or follower landing")
		}
	})
	w.MoveFromEntry(id, 16, 16, 5, current)
	if pos, ok := find[*proto.PosCorrect](ca.take()); !ok || pos.X != 16 || pos.Y != 16 {
		t.Error("missing rate limit correction")
	}
	w.Move(id, 10, 10, 5)
	if pos, ok := find[*proto.PosCorrect](ca.take()); !ok || pos.X != 16 || pos.Y != 16 {
		t.Error("legacy client lost its correction")
	}
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
