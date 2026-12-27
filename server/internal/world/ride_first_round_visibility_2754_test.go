package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// TestSharedMountFirstRoundVisibility2754 freezes the ambiguity at the World
// client boundary. The pair uses actual party, mount, duel, watch and command
// handlers, but not a network connection. No fighter HP is patched after entry.
func TestSharedMountFirstRoundVisibility2754(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("fixture data unavailable (not a battle failure): %v", err)
	}
	g := testWorldGame(t)
	const (
		ownerSeat = battle.SideOffset
		petSeat   = ownerSeat + 5
	)
	views := [...]string{"owner", "teammate", "opponent", "watcher"}
	seats := [...]int{ownerSeat, ownerSeat + 1, 0, -1}
	var tiger *data.Enemy
	for _, e := range g.Battle.Enemies {
		if e.TempNo == 193 && e.PetFlag != 0 && (tiger == nil || e.ID < tiger.ID) {
			tiger = e
		}
	}
	if tiger == nil {
		t.Fatal("fixture has no catchable mount template 193")
	}
	// Compare within each recipient, not between recipients. Keep every raw
	// message in the log, but unrelated marks/chats must not satisfy the red.
	var visible [2][4][]string
	for n, variant := range []string{"distinct_same_profile", "shared"} {
		if !t.Run(variant, func(t *testing.T) {
			w, db, _ := setupWithGame(t, g)
			owner, ownerCl := petOwner(t, w, db, "r2754o", 25, 100)
			ally, allyCl := petOwner(t, w, db, "r2754a", 25, 100)
			foe, foeCl := petOwner(t, w, db, "r2754f", 25, 100)
			watch, watchCl := petOwner(t, w, db, "r2754w", 25, 100)
			o, a, f, v := int(owner.ID), int(ally.ID), int(foe.ID), int(watch.ID)
			clients := [...]*fakeClient{ownerCl, allyCl, foeCl, watchCl}
			for _, cl := range clients {
				cl.take() // bootstrap/logins are outside the observation window
			}
			petSlot := givePet(t, w, o, tiger, 20)
			otherSlot := givePet(t, w, o, tiger, 20)
			mountSlot := otherSlot
			if n == 1 {
				mountSlot = petSlot
			}
			var separate bool
			w.Do(func() {
				p := w.players[o]
				separate = petSlot != otherSlot && p.pets.Pets[petSlot] != p.pets.Pets[otherSlot]
				for _, slot := range []int{petSlot, otherSlot} {
					pet := p.pets.Pets[slot]
					pet.FreeName, pet.HP, pet.Vital, pet.Str, pet.Tgh, pet.Dex = "same2754", 60, 10500, 0, 0, 0
					pet.VariableAI, pet.Counter, pet.Critical = 10000, 0, 0
					pet.Attr = [4]int{}
				}
				p.x, p.y = 48, 82
				w.players[a].x, w.players[a].y, w.players[a].dir = 48, 83, moveDir(0, -1)
				w.players[f].x, w.players[f].y, w.players[f].dir = 47, 82, moveDir(1, 0)
				w.players[v].x, w.players[v].y, w.players[v].dir = 49, 82, moveDir(-1, 0)
				w.rnd = rand.New(rand.NewPCG(2, 2754)) // new World fixture, not the archived r2 run
			})
			if !separate {
				t.Fatal("the two bag entries must be distinct pets in both variants")
			}
			w.PetState(o, petSlot, "battle")
			w.PetRide(o, mountSlot)
			w.SetFlags(o, fsParty|fsDuel)
			w.PartyRequest(a, 1)
			w.Duel(f)
			w.JoinBattle(v)
			var room *battleRoom
			var ready bool
			w.Do(func() {
				p := w.players[o]
				if p.fight == nil {
					return
				}
				room = p.fight.room
				rider, pet, aggressor := room.b.F[ownerSeat], room.b.F[petSeat], room.b.F[0]
				ready = room.pvp && room.turn == 0 && p.fight.pet == petSlot && p.pets.Ride == mountSlot &&
					rider != nil && rider.Ride != nil && pet != nil && aggressor != nil &&
					(rider.Ride.Fighter == pet) == (n == 1) && w.players[v].watch == room
				if ready {
					// Tune only the attacker so a normal hit defeats 60 HP without flight.
					aggressor.FixAtk, aggressor.FixQuick, aggressor.HitBonus = 160, 300, 1000
					aggressor.Attr = [4]int{}
				}
			})
			if room != nil {
				defer w.Do(func() {
					if room.timer != nil {
						room.timer.Stop()
					}
				})
			}
			if !ready {
				t.Fatal("fixture did not enter the expected real duel/watch or link the correct pet")
			}
			capture := func(phase string, turn int) {
				t.Helper()
				for i, cl := range clients {
					var starts, turns, knocks int
					var bag *proto.Pets
					var ownerRoster bool
					for _, msg := range cl.take() {
						raw, err := proto.Encode(msg)
						if err != nil {
							t.Fatalf("%s %s serialize %s: %v", views[i], phase, msg.MsgType(), err)
						}
						t.Logf("%s %s %s", views[i], phase, raw)
						keep := false
						switch m := msg.(type) {
						case *proto.BattleStart:
							starts++
							keep = true
							var rider, pet proto.BattleFighter
							for _, x := range m.Fighters {
								switch x.Slot {
								case ownerSeat:
									rider = x
								case petSeat:
									pet = x
								}
							}
							if m.MySlot != seats[i] || m.Watch != (i == 3) || !m.Pvp || !pet.Pet ||
								rider.RideName != pet.Name || rider.RideLevel != 20 || pet.Level != 20 ||
								rider.RideHp != 60 || pet.HP != 60 || rider.RideMaxHp != 420 || pet.MaxHp != 420 {
								t.Fatalf("%s bad opening: %s", views[i], raw)
							}
						case *proto.BattleTurn:
							turns++
							keep = true
							if m.Turn != turn || i == 3 && m.Self != nil {
								t.Fatalf("%s wrong turn or watcher received private state: %s", views[i], raw)
							}
							for _, ev := range m.Events {
								if ev.Actor == 0 && ev.Target == petSeat && ev.Kind == string(battle.Attack) && ev.Dead && ev.Fly == 0 && ev.Damage > 0 {
									knocks++
								}
							}
						case *proto.Pets:
							bag = m // owner's own bag can disclose opening relation; never feed it to other views
						case *proto.PartyMember:
							ownerRoster = ownerRoster || m.Used && m.ID == o
							keep = m.Used && m.ID == o
						}
						if keep && turn < 2 {
							visible[n][i] = append(visible[n][i], phase+":"+string(raw))
						}
					}
					if turn == 0 && (starts != 1 || turns != 0 || i == 0 && (bag == nil || bag.Battle != petSlot || bag.Ride != mountSlot) || i == 1 && !ownerRoster) ||
						turn > 0 && (starts != 0 || turns != 1 || turn == 1 && knocks != 1 || turn == 2 && knocks != 0) {
						t.Fatalf("%s %s incomplete opening or round evidence: starts=%d turns=%d knocks=%d roster=%t", views[i], phase, starts, turns, knocks, ownerRoster)
					}
				}
			}
			capture("opening_and_side_packets", 0)
			checkState := func(turn, hp int) {
				t.Helper()
				var gotHP, petHP, gotTurn int
				var found, fell, flown bool
				w.Do(func() {
					gotTurn = room.turn
					rider, pet := room.b.F[ownerSeat], room.b.F[petSeat]
					if rider == nil || rider.Ride == nil || pet == nil {
						return
					}
					found = true
					ride := rider.Ride
					gotHP, fell, petHP, flown = ride.HP, ride.Fell, pet.HP, pet.Flown
				})
				if !found || gotTurn != turn || gotHP != hp || fell || petHP != 0 || flown {
					t.Fatalf("round %d truth: found=%t turn=%d rideHP=%d want=%d fell=%t petHP=%d flown=%t", turn, found, gotTurn, gotHP, hp, fell, petHP, flown)
				}
				t.Logf("round %d server truth (not used to decode packets): rider=%d HP=%d fell=%t pet=%d HP=%d", turn, ownerSeat, gotHP, fell, petSeat, petHP)
			}
			want := 60
			if n == 1 {
				want = 0
			}
			w.BattleCommand(f, "attack", petSeat, -1)
			w.BattleCommand(o, "none", -1, -1)
			w.BattleCommand(a, "none", -1, -1)
			w.BattlePetCommand(o, -1, -1)
			checkState(1, want)
			capture("round_1_and_side_packets", 1)
			// No hit on the rider, absorb, item, dismount or private snapshot injection.
			for _, id := range []int{f, o, a} {
				w.BattleCommand(id, "none", -1, -1)
			}
			checkState(2, want)
			capture("round_2_and_side_packets", 2)
		}) {
			return // Broken fixture is not evidence of a missing packet.
		}
	}
	// These are necessary visibility checks, not a decoder or schema for a
	// future fix. A difference alone does not prove a client can interpret 0.
	for i := 1; i < len(views); i++ {
		t.Run(views[i]+"_first_round_is_distinguishable", func(t *testing.T) {
			if slices.Equal(visible[0][i], visible[1][i]) {
				t.Error("same battle/roster input through first defeat, but rider 10 must show 60 for distinct pets and 0 for shared, neither dismounted")
			}
		})
	}
}
