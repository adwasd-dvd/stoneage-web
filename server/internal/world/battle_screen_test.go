package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestBattleScreenWaitFollowsTheFinalRound(t *testing.T) {
	for events, want := range map[int]time.Duration{
		0:   battleScreenSlack,
		4:   4*battleScreenPerEvent + battleScreenSlack,
		100: battleScreenMax,
	} {
		if got := battleScreenWait(events); got != want {
			t.Errorf("battleScreenWait(%d) = %v, want %v", events, got, want)
		}
	}
}

// GMSV keeps a player in BATTLE_CHARMODE_FINAL until the client sends EO.
// CHAR_BattleStayLoop and the assist's stationary hunt must not start the next
// fight while the client still plays the last round.
func TestServerEncountersWaitForTheBattleScreen(t *testing.T) {
	w, db, _ := setup(t)
	const floor, x, y = 10006, 25, 50
	c := newChar(t, db, "battle screen", floor, x, y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
	})
	var first *fight
	w.Do(func() {
		e := w.players[id]
		w.startStayEncounter(e)
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		first = e.fight
		if first == nil {
			t.Error("gem encounter did not start")
			return
		}
		first.room.lastEvents = 4
		w.endBattle(first.room, 0)
		if e.fight != nil || !e.battleScreenUntil.Equal(now.Add(battleScreenWait(4))) {
			t.Errorf("battle end did not hold the screen: until %v", e.battleScreenUntil.Sub(now))
			return
		}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("gem started the next fight during the last round's movie")
			return
		}
		if e.stayAt.After(now) {
			t.Error("a held attempt must stay due so it runs right after BattleDone")
		}
	})
	end, ok := find[*proto.BattleEnd](client.take())
	if !ok || end.Result != "win" || end.Seq == 0 {
		t.Fatalf("battle result was not sent with its sequence: %+v", end)
	}
	w.BattleDone(id, end.Seq)
	w.Do(func() {
		e := w.players[id]
		if !e.battleScreenUntil.IsZero() {
			t.Error("BattleDone did not release the screen")
			return
		}
		w.tickHumanStayEncounters()
		if e.fight == nil || e.fight == first {
			t.Error("gem did not resume once the client closed the battle screen")
			return
		}
		w.clearStayEncounter(e)

		// A client that never sends BattleDone is released by the deadline.
		e.battleDoneSeen = false
		w.endBattle(e.fight.room, 0)
		e.assist.hunt = "stationary"
		next := now.Add(-time.Second)
		w.assistStationary(e, &next)
		if e.fight != nil {
			t.Error("stationary hunt started during the last round's movie")
			return
		}
		now = e.battleScreenUntil
		w.assistStationary(e, &next)
		if e.fight == nil {
			t.Error("stationary hunt did not resume after the deadline")
			return
		}
		w.endBattle(e.fight.room, 0)

		// Any member still watching holds the party leader's server encounters.
		other := &entity{battleScreenUntil: now.Add(time.Second)}
		e.battleScreenUntil = time.Time{}
		e.party = &party{slots: [partyMax]*entity{e, other}}
		if !w.battleScreenOpen(e) {
			t.Error("a member's open battle screen must hold the leader")
		}
		other.battleScreenUntil = time.Time{}
		if w.battleScreenOpen(e) {
			t.Error("closed screens must not hold the party")
		}
		e.party = nil
	})
}

func TestBattleScreenSkipsActorsWithoutClients(t *testing.T) {
	w, _, _ := setup(t)
	e := &entity{aiActor: &aiActorProfile{}}
	w.holdBattleScreen(e, &battleRoom{lastEvents: 5})
	if !e.battleScreenUntil.IsZero() || w.battleScreenOpen(e) {
		t.Fatal("AI actors have no battle screen to wait for")
	}
}

// A confirming client is never cut off by the short deadline, and a late
// BattleDone for an earlier fight does not release a newer one.
func TestBattleDoneIsTiedToItsFight(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "battle seq", 10006, 25, 50)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var now time.Time
	var seqA, seqB int
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		// Old client (never confirmed): fight A ends and its short deadline passes.
		w.startStayEncounter(e)
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("fight A did not start")
			return
		}
		e.fight.room.lastEvents = 2
		w.endBattle(e.fight.room, 0)
		seqA = e.battleScreenSeq
		now = e.battleScreenUntil
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("fight B did not start after A's deadline")
			return
		}
		w.endBattle(e.fight.room, 0)
		seqB = e.battleScreenSeq
		if seqB == seqA {
			t.Error("fights share a sequence")
		}
	})
	client.take()
	w.BattleDone(id, seqA) // A's late answer, sent while B's screen is open
	w.Do(func() {
		e := w.players[id]
		if !w.battleScreenOpen(e) {
			t.Error("a late BattleDone for fight A released fight B")
			return
		}
		w.battleDone(e, seqA) // a duplicate changes nothing either
		if !w.battleScreenOpen(e) {
			t.Error("a duplicate BattleDone for fight A released fight B")
			return
		}
		w.battleDone(e, seqB)
		if w.battleScreenOpen(e) {
			t.Error("fight B's own BattleDone did not release it")
			return
		}
		// Now known to confirm: the next hold waits for BattleDone, not the short deadline.
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("fight C did not start")
			return
		}
		e.fight.room.lastEvents = 2
		w.endBattle(e.fight.room, 0)
		if got := e.battleScreenUntil.Sub(now); got != battleScreenSafety {
			t.Errorf("a confirming client got a %v wait, want the %v safety cap", got, battleScreenSafety)
			return
		}
		now = now.Add(battleScreenWait(2) + stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("a slow confirming client was cut off by the short deadline")
		}
	})
}

// The client sends its post-battle cleanup (auto-drop meat) before BattleDone.
// With the next gem encounter already due, the drop must land before the next fight.
func TestPostBattleCleanupLandsBeforeTheNextFight(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "battle cleanup", 10006, 25, 50)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var meat *data.ItemDef
	for _, def := range game.Items {
		if def != nil && def.Image >= 24000 && def.Image <= 24044 {
			meat = def
			break
		}
	}
	if meat == nil {
		t.Skip("no meat item in the game data")
	}
	slot := bagSlot(w, id, meat)
	var now time.Time
	var seq int
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		w.startStayEncounter(e)
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("gem fight did not start")
			return
		}
		w.endBattle(e.fight.room, 0)
		seq = e.battleScreenSeq
		now = now.Add(stayEncounterInterval) // the next encounter is due
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("the next fight started before the client finished")
		}
	})
	// The client's finish callback, in order: ItemDrop, then BattleDone.
	w.ItemDrop(id, slot)
	w.BattleDone(id, seq)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] != nil {
			t.Error("the auto-drop request was refused before the next fight")
			return
		}
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("the next fight did not start after BattleDone")
		}
	})
}

// A patched client announces support after CharEnter, so even the first fight
// of a new connection is held until its own receipt. Invalid receipts never
// enable the long limit.
func TestFirstFightOfANewConnectionWaitsForBattleDone(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "first fight", 10006, 25, 50)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
	})
	// An older patch's receipt has no seq; zero and stray numbers are invalid too.
	for _, seq := range []int{0, -1, 7} {
		w.BattleDone(id, seq)
	}
	w.Do(func() {
		if w.players[id].battleDoneSeen {
			t.Error("an invalid receipt enabled the long limit")
		}
	})
	w.BattleDoneSupport(id)
	var seq int
	w.Do(func() {
		e := w.players[id]
		w.startStayEncounter(e)
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("first fight did not start")
			return
		}
		e.fight.room.lastEvents = 2
		w.endBattle(e.fight.room, 0)
		seq = e.battleScreenSeq
		if got := e.battleScreenUntil.Sub(now); got != battleScreenSafety {
			t.Errorf("first fight on a new connection got %v, want %v", got, battleScreenSafety)
		}
		now = now.Add(battleScreenWait(2) + stayEncounterInterval) // a slow first movie
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("the slow first battle screen was cut by the short deadline")
		}
	})
	w.BattleDone(id, seq+1)
	w.Do(func() {
		if !w.battleScreenOpen(w.players[id]) {
			t.Error("a wrong seq released the first fight")
		}
	})
	w.BattleDone(id, seq)
	w.Do(func() {
		e := w.players[id]
		w.tickHumanStayEncounters()
		if e.fight == nil {
			t.Error("the matching receipt did not release the next fight")
		}
	})
}

// A due stationary hunt must stay due while the client finishes each fight.
func TestStationaryHuntWaitsForMatchingBattleDone(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "hunt seq", 10006, 25, 50)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.BattleDoneSupport(id)
	var now, next time.Time
	var clock func() time.Time
	defer func() {
		w.Do(func() {
			w.now = clock
			if e := w.players[id]; e != nil && e.fight != nil {
				w.endBattle(e.fight.room, 0)
			}
		})
		if n := w.Panics(); n != 0 {
			t.Errorf("stationary hunt recovered %d world panics", n)
		}
	}()
	w.Do(func() {
		clock = w.now
		now = clock()
		w.now = func() time.Time { return now }
		e := w.players[id]
		// Drive the local hunt timer directly so world ticks cannot start a second hunt.
		next = now
		w.assistStationary(e, &next)
	})
	var previous int
	for round := range 3 {
		timeout := round == 1
		var deadline time.Time
		w.Do(func() {
			e := w.players[id]
			if e.fight == nil {
				t.Error("stationary encounter did not start")
				return
			}
			e.fight.room.lastEvents = 2
			w.endBattle(e.fight.room, 0)
			deadline = now.Add(battleScreenSafety)
			now = next.Add(battleScreenWait(2))
			if timeout {
				now = deadline.Add(-time.Nanosecond)
			}
		})
		end, ok := find[*proto.BattleEnd](client.take())
		if !ok || end.Seq <= 0 || end.Seq == previous {
			t.Fatalf("expected a new battle result after %d, got %+v", previous, end)
		}
		if previous != 0 {
			w.BattleDone(id, previous)
		}
		w.Do(func() {
			e := w.players[id]
			due := next
			w.assistStationary(e, &next)
			if e.fight != nil || !next.Equal(due) {
				t.Errorf("hunt ran or rescheduled before confirmation of %d", end.Seq)
			}
		})
		// Let the middle fight time out. Its late reply must not release the third.
		if !timeout {
			w.BattleDone(id, end.Seq)
		}
		w.Do(func() {
			if timeout {
				now = deadline
			}
			e := w.players[id]
			w.assistStationary(e, &next)
			if e.fight == nil || !next.After(now) {
				t.Errorf("hunt did not restart and reschedule after release of %d (timeout=%t)", end.Seq, timeout)
			}
		})
		previous = end.Seq
	}
}
