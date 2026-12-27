package world

import (
	"encoding/json"
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// The two duels differ only in whether the defender's same-name mount also
// occupies the battle pet slot. Capture the real opening, before any command.
func TestDuelMountStart2754(t *testing.T) {
	g := snapshotGame2754(t)
	tiger := snapshotTiger2754(t, g)
	const riderSeat, petSeat = battle.SideOffset, battle.SideOffset + 5
	const mountHP, distinctPetHP = 60, 71
	const petName = "same2754"
	for _, tc := range []struct {
		name  string
		petHP int
	}{
		{"shared", mountHP},
		{"distinct_same_name", distinctPetHP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setupWithGame(t, g)
			a, ac := petOwner(t, w, db, "duel2754a", 25, 100)
			d, dc := petOwner(t, w, db, "duel2754d", 25, 100)
			v, vc := petOwner(t, w, db, "duel2754v", 25, 100)
			ai, di, vi := int(a.ID), int(d.ID), int(v.ID)
			first := givePet(t, w, di, tiger, 20)
			twin := givePet(t, w, di, tiger, 20)
			shared := tc.petHP == mountHP
			battlePet := first
			if !shared {
				battlePet = twin
			}
			var separate bool
			w.Do(func() {
				pa, pd, pv := w.players[ai], w.players[di], w.players[vi]
				p, q := pd.pets.Pets[first], pd.pets.Pets[twin]
				separate = first != twin && p != nil && q != nil && p != q
				if !separate {
					return
				}
				p.FreeName, p.HP, p.Vital = petName, mountHP, 10500
				q.FreeName, q.HP, q.Vital = petName, distinctPetHP, 10500
				p.VariableAI = 10000
				pa.x, pa.y, pa.dir = 47, 82, moveDir(1, 0)
				pd.x, pd.y = 48, 82
				pv.x, pv.y, pv.dir = 46, 82, moveDir(1, 0)
			})
			if !separate {
				t.Fatal("fixture needs two independent pet records")
			}
			w.PetState(di, battlePet, "battle")
			w.PetRide(di, first)
			w.SetFlags(di, fsDuel)
			for _, c := range []*fakeClient{ac, dc, vc} {
				c.take() // login and pet selection are outside the opening window
			}
			w.Duel(ai)
			var room *battleRoom
			var ready bool
			w.Do(func() {
				pa, pd := w.players[ai], w.players[di]
				if pa.fight == nil {
					return
				}
				room = pa.fight.room
				if room.timer != nil {
					room.timer.Stop() // do not let the command timeout resolve a round
				}
				if pd.fight == nil || pd.fight.room != room {
					return
				}
				x, r, p := room.b.F[0], room.b.F[riderSeat], room.b.F[petSeat]
				ready = room.pvp && room.turn == 0 && pa.fight.slot == 0 && pd.fight.slot == riderSeat &&
					pd.pets.Ride == first && pd.fight.pet == battlePet &&
					x != nil && x.Ride == nil && r != nil && r.Ride != nil && p != nil && p.Pet &&
					r.Ride.HP == mountHP && !r.Ride.Fell && p.HP == tc.petHP && p.Name == petName &&
					(shared && r.Ride.Fighter == p || !shared && r.Ride.Fighter == nil)
			})
			if !ready {
				t.Fatal("fixture did not open the duel with the expected mount/pet identity and HP")
			}
			w.JoinBattle(vi) // attacker is one tile ahead; a PvP room can only be watched
			var watching bool
			w.Do(func() {
				watcher := w.players[vi]
				watching = watcher.fight == nil && watcher.watch == room && room.turn == 0
			})
			if !watching {
				t.Fatal("fixture did not join the same opening as a watcher")
			}
			want := map[int]snapshotSeat2754{0: {}, riderSeat: {ride: &snapshotRide2754{hp: mountHP}}, petSeat: {pet: true}}
			for _, view := range []struct {
				name  string
				cl    *fakeClient
				slot  int
				watch bool
			}{
				{"attacker", ac, 0, false}, {"defender", dc, riderSeat, false}, {"watcher", vc, -1, true},
			} {
				t.Run(view.name, func(t *testing.T) {
					msgs := view.cl.take()
					frame := snapshotFrames2754(t, msgs, "BattleStart")[0]
					checkSnapshotStart2754(t, frame, view.slot, view.watch)
					start, ok := find[*proto.BattleStart](msgs) // already proved unique
					if !ok || !start.Pvp {
						t.Fatal("expected a PvP BattleStart")
					}
					var rider, pet proto.BattleFighter
					for _, x := range start.Fighters {
						switch x.Slot {
						case riderSeat:
							rider = x
						case petSeat:
							pet = x
						}
					}
					if rider.Name != d.Name || rider.Pet || rider.RideName != petName || rider.RideHp != mountHP ||
						!pet.Pet || pet.Name != petName || pet.HP != tc.petHP {
						t.Fatalf("legacy opening: rider=%+v, pet=%+v; want rider HP %d and battle pet HP %d", rider, pet, mountHP, tc.petHP)
					}
					if err := checkSnapshotSeats2754(frame.Fighters, want); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

// Exercise the existing raw-JSON checker, including which guard rejects first.
// All ride-value mutations keep the legal roster and all three typed keys.
func TestDuelMountStartChecker2754(t *testing.T) {
	const a = `{}` // legacy slot 0 may be absent
	const p = `{"slot":15,"pet":true}`
	const r = `{"slot":10,"rideState":{"slot":10,"hp":60,"fell":false}}`
	const correct = `[` + a + `,` + r + `,` + p + `]`
	const badValue = "slot 10: want explicit {slot:10,hp:60,fell:false}, got "
	want := map[int]snapshotSeat2754{0: {}, 10: {ride: &snapshotRide2754{hp: 60}}, 15: {pet: true}}
	for _, tc := range []struct{ name, rows, firstError string }{
		{"accept", correct, ""},
		{"duplicate_pet_seat", `[` + a + `,` + r + `,` + p + `,` + p + `]`, "duplicate fighter slot 15"},
		{"unexpected_seat", `[` + a + `,` + r + `,` + p + `,{"slot":16}]`, "unexpected fighter slot 16 (pet=false)"},
		{"missing_pet_seat", `[` + a + `,` + r + `]`, "roster count=2, want 3"},
		{"pet_has_ride_state", strings.Replace(correct, p, `{"slot":15,"pet":true,"rideState":{"slot":15,"hp":60,"fell":false}}`, 1), "non-rider slot 15: rideState must be absent, got "},
		{"wrong_ride_slot", strings.Replace(correct, `"rideState":{"slot":10`, `"rideState":{"slot":15`, 1), badValue},
		{"wrong_ride_hp", strings.Replace(correct, `"hp":60`, `"hp":71`, 1), badValue},
		{"wrong_ride_fell", strings.Replace(correct, `"fell":false`, `"fell":true`, 1), badValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkSnapshotSeats2754(json.RawMessage(tc.rows), want)
			if tc.firstError == "" {
				if err != nil {
					t.Fatalf("valid opening rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), tc.firstError) {
				t.Fatalf("first refusal = %v, want %q", err, tc.firstError)
			}
		})
	}
}
