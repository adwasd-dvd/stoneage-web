package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestNativeDevilGemCadenceInAbuB6(t *testing.T) {
	w, db, game := setup(t)
	const floor, x, y = 10006, 25, 50
	c := newChar(t, db, "abu devil gem", floor, x, y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	gem := game.Items[20129]
	if gem == nil || gem.UseFunc != "ITEM_useDeathcounter" {
		t.Fatal("native devil gem unavailable")
	}
	slot := bagSlot(w, id, gem)
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
	})
	w.ItemUse(id, slot, 0)
	if state, ok := find[*proto.StayEncounterState](client.take()); !ok || !state.Active {
		t.Fatalf("gem did not report the running encounter state: %+v", state)
	}
	w.Do(func() {
		e := w.players[id]
		if !e.stay || e.stayAt.Sub(now) != 2500*time.Millisecond {
			t.Error("devil gem did not arm the native interval")
			return
		}
		now = now.Add(2499 * time.Millisecond)
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("encounter fired before the first deadline")
			return
		}
		now = now.Add(time.Millisecond)
		w.tickHumanStayEncounters()
		first := e.fight
		if first == nil || first.room.practiceArea == nil || first.room.practiceArea.Floor != floor {
			t.Error("first native encounter did not start on Abu B6")
			return
		}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight != first {
			t.Error("the interval retriggered a fight still in progress")
			return
		}
		w.endBattle(first.room, 0)
		e.closeBattleScreen() // the client's BattleDone
		messages := client.take()
		if msg, ok := find[*proto.BattleEnd](messages); !ok || msg.Result != "win" || e.fight != nil {
			t.Error("a battle must fully settle before another attempt")
			return
		}
		if _, ok := find[*proto.StayEncounterState](messages); ok || !e.stay {
			t.Error("settling one battle must leave the encounter option active on the field")
		}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight == nil || e.fight == first {
			t.Error("a new encounter should start after the prior battle")
			return
		}
		w.endBattle(e.fight.room, 0)
		e.closeBattleScreen()
		for slot := 0; slot < data.EquipSlots; slot++ {
			if e.inv[slot] == nil {
				e.inv[slot] = &Item{ID: angelTokenID}
				break
			}
		}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("a player wearing the original angel token started an encounter")
			return
		}
		for slot := 0; slot < data.EquipSlots; slot++ {
			if it := e.inv[slot]; it != nil && it.ID == angelTokenID {
				e.inv[slot] = nil
			}
		}
		e.party = &party{slots: [partyMax]*entity{{}, e}}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		e.party = nil
		if e.fight != nil {
			t.Error("a following party member started an encounter")
			return
		}
		e.watch = &battleRoom{}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		e.watch = nil
		if e.fight != nil {
			t.Error("a spectator started an encounter")
			return
		}
		e.stall = &vendorStall{}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		e.stall = nil
		if e.fight != nil {
			t.Error("a player with an open stall started an encounter")
			return
		}
		w.Rules.EncounterRate = 0
		for dir, step := range MOVE {
			if game.Tiles.Walkable(game.Floors[floor], x+step[0], y+step[1]) {
				if _, isWarp := game.WarpAt(floor, x+step[0], y+step[1]); !isWarp {
					w.movePlayer(e, x, y, dir)
					break
				}
			}
		}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.stay || e.fight != nil || e.x == x && e.y == y {
			t.Error("walking should cancel the running devil gem")
		}
		if state, ok := find[*proto.StayEncounterState](client.take()); !ok || state.Active {
			t.Errorf("walking did not report the cleared encounter state: %+v", state)
		}
		w.startStayEncounter(e)
		client.take()
		w.placeOnFloor(e, floor, x, y, 0)
		if state, ok := find[*proto.StayEncounterState](client.take()); !ok || state.Active {
			t.Errorf("warping did not report the cleared encounter state: %+v", state)
		}
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.stay || e.fight != nil {
			t.Error("warping should cancel the running devil gem")
		}
	})
	client.take()
	var current *fight
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 1
		w.startStayEncounter(e)
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		current = e.fight
	})
	if start, ok := find[*proto.BattleStart](client.take()); !ok || !start.StayEncounter || current == nil {
		t.Fatalf("gem battle did not advertise its stop option: %+v", start)
	}
	w.StopStayEncounter(id)
	if state, ok := find[*proto.StayEncounterState](client.take()); !ok || state.Active {
		t.Fatalf("stopping did not report the cleared encounter state: %+v", state)
	}
	w.Do(func() {
		e := w.players[id]
		if e.stay || !e.stayAt.IsZero() || e.fight != current {
			t.Error("stopping must cancel only future encounters")
			return
		}
		w.endBattle(current.room, 0)
		e.closeBattleScreen()
		now = now.Add(2 * stayEncounterInterval)
		w.tickHumanStayEncounters()
		if e.fight != nil {
			t.Error("gem started another encounter after it was stopped")
		}
		if end, ok := find[*proto.BattleEnd](client.take()); !ok || end.Result != "win" {
			t.Fatalf("the current battle did not send its normal result: %+v", end)
		}
	})
}
