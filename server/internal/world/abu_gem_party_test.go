package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestAbuDevilGemPartyContinuesAfterRiderFalls(t *testing.T) {
	w, db, game := setup(t)
	const floor, x, y = 10006, 25, 50
	c, client := petOwner(t, w, db, "abu mounted party", 35, 100)
	id := int(c.ID)
	mount := givePet(t, w, id, petByTemp(t, game, 193), 1)
	gem := game.Items[20129]
	if gem == nil || gem.UseFunc != "ITEM_useDeathcounter" {
		t.Fatal("native gem is unavailable")
	}
	gemSlot := bagSlot(w, id, gem)
	var leader, resident *entity
	var now time.Time
	var dir int
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		w.rnd = rand.New(rand.NewPCG(36, 77))
		w.Rules.EncounterRate = 0 // Only the gem may start a battle in this fixture.
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		leader = w.players[id]
		w.placeOnFloor(leader, floor, x, y, 0)
		leader.char.HP = -1
		leader.pets.Pets[mount].VariableAI = 10000
		resident = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
		w.joinPartyMain(resident, leader)
		w.refreshView(leader)
		var ok bool
		dir, ok = walkableStep(game, game.Floors[floor], x, y)
		if !ok {
			t.Error("no walkable exit from the original encounter tile")
		}
	})
	if t.Failed() {
		return
	}
	w.PetRide(id, mount)
	w.ItemUse(id, gemSlot, 0)
	client.take()

	var first *battleRoom
	w.Do(func() {
		now = now.Add(stayEncounterInterval)
		w.tickHumanStayEncounters()
		if leader.fight == nil || resident.fight == nil || leader.fight.room != resident.fight.room {
			t.Error("the native gem did not start a mixed party battle")
			return
		}
		first = leader.fight.room
		player := first.b.F[leader.fight.slot]
		if player.Ride == nil || first.practiceArea == nil || first.practiceArea.Floor != floor {
			t.Error("expected the mounted character in the B6 native room")
			return
		}
		player.HP, player.MaxHP, player.FixDef = 100, 100, 150
		player.Ride.HP, player.Ride.Def = 1, 2
		companion := first.b.F[resident.fight.slot]
		companion.HP, companion.MaxHP, companion.FixDef = 10000, 10000, 10000
		attackerSelected := false
		for _, foe := range first.b.F {
			if foe != nil && foe.Enemy() {
				foe.Tactics = "gu:100"
				if !attackerSelected {
					foe.Tactics, foe.FixAtk = "at:1;2;3|gu:0|es:0|wa:0;0;0;0;0;0;0;", 700
					attackerSelected = true
				}
			}
		}
	})
	if t.Failed() {
		return
	}
	prepResident := func() {
		w.Do(func() {
			if ft := resident.fight; ft != nil {
				ft.cmd = &battle.Command{Kind: battle.Guard}
				if ft.pet >= 0 {
					ft.petCmd = &battle.Command{Kind: battle.Guard}
				}
			}
		})
	}
	fell := false
	client.take()
	for range 8 {
		prepResident()
		w.BattleCommand(id, "none", -1, -1)
		messages := client.take()
		if turn, ok := find[*proto.BattleTurn](messages); ok {
			for _, hit := range turn.Events {
				if hit.Target != 0 || !hit.Fall {
					continue
				}
				if hit.Damage+hit.PetDamage-1 < 140 || hit.Fly != 0 || hit.Dead || hit.HP <= 0 {
					t.Fatalf("after the strong blow the rider must survive dismount: %+v", hit)
				}
				fell = true
			}
		}
		if end, ok := find[*proto.BattleEnd](messages); ok {
			t.Fatalf("unexpected battle end: %+v", end)
		}
		if fell {
			break
		}
	}
	if !fell {
		t.Fatal("the mounted test character did not fall")
	}

	win := func(room *battleRoom) {
		t.Helper()
		w.Do(func() {
			if leader.fight == nil || leader.fight.room != room || resident.fight == nil || resident.fight.room != room {
				t.Error("the party did not remain in the same fight before recovery")
				return
			}
			player := room.b.F[leader.fight.slot]
			player.FixAtk, player.FixQuick = 10000, 10000
			for _, foe := range room.b.F {
				if foe != nil && foe.Enemy() && foe.Alive() {
					foe.HP, foe.FixQuick, foe.Tactics = 1, 1, "gu:100"
				}
			}
		})
		if t.Failed() {
			return
		}
		for range battle.Slots * 2 {
			target := -1
			w.Do(func() {
				for _, foe := range room.b.F {
					if foe != nil && foe.Enemy() && foe.Alive() {
						target = foe.Slot
						break
					}
				}
			})
			if target < 0 {
				break
			}
			prepResident()
			w.BattleCommand(id, "attack", target, -1)
			messages := client.take()
			if end, ok := find[*proto.BattleEnd](messages); ok {
				cleared := map[int]bool{}
				for _, message := range messages {
					if mark, ok := message.(*proto.ObjMark); ok && mark.Battle == 0 {
						cleared[mark.ID] = true
					}
				}
				if end.Result != "win" || !cleared[leader.id] || !cleared[resident.id] {
					t.Fatalf("expected victory and both field marks cleared: result=%s marks=%v", end.Result, cleared)
				}
				return
			}
		}
		t.Fatal("normal attack commands did not settle the existing fight")
	}
	win(first)
	if t.Failed() {
		return
	}
	var next *battleRoom
	w.Do(func() {
		leader.closeBattleScreen() // the client's BattleDone
		now = now.Add(stayEncounterInterval - time.Millisecond)
		w.tickHumanStayEncounters()
		if leader.fight != nil || resident.fight != nil {
			t.Error("the next fight appeared before the gem interval")
			return
		}
		now = now.Add(time.Millisecond)
		w.tickHumanStayEncounters()
		if leader.fight == nil || resident.fight == nil || leader.fight.room == first || resident.fight.room != leader.fight.room {
			t.Error("the gem did not start a new fight with the same party")
			return
		}
		next = leader.fight.room
	})
	if t.Failed() {
		return
	}
	client.take()
	win(next)
	if t.Failed() {
		return
	}
	w.Move(id, x, y, dir)
	w.Do(func() {
		if leader.x != x+MOVE[dir][0] || leader.y != y+MOVE[dir][1] || leader.fight != nil || resident.fight != nil ||
			resident.party != leader.party || leader.stay {
			t.Error("winning should let the leader walk normally and cancel the active gem")
		}
	})
}
