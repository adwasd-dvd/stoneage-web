package world

import (
	"testing"
	"time"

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
	if end, ok := find[*proto.BattleEnd](client.take()); !ok || end.Result != "win" {
		t.Fatalf("battle result was not sent: %+v", end)
	}
	w.BattleDone(id)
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
		second := e.fight
		w.endBattle(second.room, 0)
		w.clearStayEncounter(e)

		// A client that never sends BattleDone is released by the deadline.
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
