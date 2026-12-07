package world

import (
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestFieldItemActionAndGroundBlocking(t *testing.T) {
	w, db, game := setup(t)
	sender, cl := petOwner(t, w, db, "field item owner", 20, 70)
	observer, peer := petOwner(t, w, db, "field item observer", 20, 70)
	id, slot := int(sender.ID), data.EquipSlots
	var dir, x, y, nx, ny int
	w.Do(func() {
		local := *game
		action := actHappy
		local.Items = map[int]*data.ItemDef{
			1: {ID: 1, Type: data.ItemDish, Name: "点心", UseFunc: "ITEM_useRecovery", Argument: "体5", UseAction: &action},
			2: {ID: 2, Type: data.ItemOther, Name: "障碍物", BlocksWalk: true},
			3: {ID: 3, Type: data.ItemOther, Name: "普通道具"},
		}
		w.game = &local
		w.Rules.EncounterRate = 0
		e := w.players[id]
		x, y = e.x, e.y
		var walkable bool
		dir, walkable = walkableStep(game, game.Floors[e.floor], x, y)
		if !walkable {
			t.Fatal("fixture has no walkable neighbor")
		}
		nx, ny = x+MOVE[dir][0], y+MOVE[dir][1]
		e.dir = dir
		e.inv[slot] = w.newItem(local.Items[1])
	})
	cl.take()
	peer.take()
	w.ItemUse(id, slot, 0)
	w.Do(func() {})
	for _, messages := range [][]proto.Message{cl.take(), peer.take()} {
		action, ok := find[*proto.ObjAction](messages)
		if !ok || action.ID != id || action.Action != actHappy {
			t.Fatalf("map item action must reach the target and visible players: %+v", messages)
		}
	}
	w.Do(func() {
		e, target := w.players[id], w.players[int(observer.ID)]
		group := &party{}
		group.slots[0], group.slots[1] = e, target
		e.party, target.party = group, group
		e.inv[slot] = w.newItem(w.game.Items[1])
	})
	w.ItemUse(id, slot, 7)
	w.Do(func() {})
	for _, messages := range [][]proto.Message{cl.take(), peer.take()} {
		action, ok := find[*proto.ObjAction](messages)
		if !ok || action.ID != int(observer.ID) || action.Action != actHappy {
			t.Fatalf("item action should follow the party-member target: %+v", messages)
		}
	}
	w.Do(func() {
		e := w.players[id]
		e.inv[slot] = w.newItem(w.game.Items[2])
	})
	w.ItemDrop(id, slot)
	w.Do(func() {})
	appear, ok := find[*proto.ObjAppear](peer.take())
	if !ok || len(appear.Objs) != 1 || !appear.Objs[0].BlocksWalk {
		t.Fatalf("blocker must be visible to other clients: %+v", appear)
	}
	w.Do(func() {
		e, follower := w.players[id], w.players[int(observer.ID)]
		w.aiActors = &aiActorRoster{}
		if w.aiWalkable(e.floor, nx, ny) || len(w.aiResidentPath(e, aiWaypoint{x: nx, y: ny})) != 0 {
			t.Fatal("pathfinding would walk through a blocking item")
		}
		w.partyFollow(e, nx, ny)
		if follower.x != x || follower.y != y {
			t.Fatal("party following ignored the ground blocker")
		}
	})
	cl.take()
	w.Move(id, x, y, dir)
	got, ok := find[*proto.PosCorrect](cl.take())
	if !ok || got.X != x || got.Y != y || got.Dir != dir {
		t.Fatalf("blocked walk should preserve position and face the item: %+v", got)
	}
	w.PickUp(id, dir)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || e.inv[slot].ID != 2 || !w.aiWalkable(e.floor, nx, ny) ||
			len(w.aiResidentPath(e, aiWaypoint{x: nx, y: ny})) != 1 {
			t.Fatal("pickup should restore movement through the tile")
		}
		w.putGround(e.floor, nx, ny, "item", "普通道具", 0, &ground{item: w.newItem(w.game.Items[3])})
	})
	w.Move(id, x, y, dir)
	w.Do(func() {
		e := w.players[id]
		if e.x != nx || e.y != ny {
			t.Fatal("ordinary ground items should allow players to walk over them")
		}
	})
}
