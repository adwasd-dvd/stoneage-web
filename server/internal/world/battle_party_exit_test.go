package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestMixedPartyClearsBattleMarksAndCanMoveAfterVictory(t *testing.T) {
	w, db, g := setup(t)
	c, client := petOwner(t, w, db, "partyexit", 20, 80)
	var leader, resident *entity
	var x, y, dir int
	const target = 15

	start := func() {
		w.startBattleWith(leader, []*battle.Fighter{
			{Slot: target, Name: "测试野怪", HP: 1, MaxHP: 1, Tactics: "gu:1"},
		}, nil, nil)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		leader = w.players[int(c.ID)]
		x, y = leader.x, leader.y
		var ok bool
		dir, ok = walkableStep(g, g.Floors[leader.floor], x, y)
		if !ok {
			t.Error("no walkable step for the mixed team")
			return
		}
		resident = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], leader.floor, x, y)
		w.joinPartyMain(resident, leader)
		// Both entities must already be visible so the field receives their mark updates.
		w.refreshView(leader)
		start()
		if leader.fight == nil || resident.fight == nil || leader.fight.room != resident.fight.room {
			t.Error("mixed party did not enter one battle")
			return
		}
		room := leader.fight.room
		player := room.b.F[leader.fight.slot]
		player.FixAtk, player.FixQuick = 2000, 2000
		room.b.F[target].FixQuick = 1
		w.aiBattleCommands(resident)
	})
	if t.Failed() {
		return
	}
	marksShown := map[int]bool{}
	for _, msg := range client.take() {
		if mark, ok := msg.(*proto.ObjMark); ok && mark.Battle > 0 {
			marksShown[mark.ID] = true
		}
	}
	if !marksShown[leader.id] || !marksShown[resident.id] {
		t.Fatalf("expected both field marks during the battle: %v", marksShown)
	}

	w.BattleCommand(int(c.ID), "attack", target, -1)
	w.Do(func() {
		if leader.fight != nil || resident.fight != nil {
			t.Error("the winning round left the player or resident in battle")
		}
	})
	ended := false
	marksCleared := map[int]bool{}
	for _, msg := range client.take() {
		switch m := msg.(type) {
		case *proto.BattleEnd:
			ended = m.Result == "win"
		case *proto.ObjMark:
			if ended && m.Battle == 0 {
				marksCleared[m.ID] = true
			}
		}
	}
	if !ended || !marksCleared[leader.id] || !marksCleared[resident.id] {
		t.Fatalf("expected victory followed by both field marks clearing: win=%v marks=%v", ended, marksCleared)
	}

	wantX, wantY := x+MOVE[dir][0], y+MOVE[dir][1]
	// The follower may begin on the leader's tile. The second step checks it
	// follows to the leader's first destination, instead of only remaining free.
	var nextDir int
	w.Do(func() {
		var ok bool
		nextDir, ok = walkableStep(g, g.Floors[leader.floor], wantX, wantY)
		if !ok {
			t.Error("no second walkable step for the mixed team")
		}
	})
	w.Move(int(c.ID), x, y, dir)
	w.Move(int(c.ID), wantX, wantY, nextDir)
	w.Do(func() {
		if leader.x != wantX+MOVE[nextDir][0] || leader.y != wantY+MOVE[nextDir][1] ||
			resident.x != wantX || resident.y != wantY || resident.party != leader.party {
			t.Error("the leader could not walk with the resident after battle")
			return
		}
		start()
		if leader.fight == nil || resident.fight == nil || leader.fight.room != resident.fight.room {
			t.Error("the mixed party could not enter its next battle")
			return
		}
		w.endBattle(leader.fight.room, 0)
	})
	if next, ok := find[*proto.BattleStart](client.take()); !ok {
		t.Fatalf("the client did not receive the next battle: %+v", next)
	}
}
