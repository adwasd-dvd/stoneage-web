package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type snapshotSeat2754 struct {
	pet  bool
	ride *snapshotRide2754
}

type snapshotRide2754 struct {
	hp   int
	fell bool
}

// Only the legacy fighter slot can default to 0. A rideState must actually
// contain all three fields, and the field itself must not exist on a non-rider.
func checkSnapshotSeats2754(raw json.RawMessage, want map[int]snapshotSeat2754) error {
	var rows []struct {
		Slot      int             `json:"slot"`
		Pet       bool            `json:"pet"`
		RideState json.RawMessage `json:"rideState"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	seen := make(map[int]struct{}, len(rows))
	for _, row := range rows {
		if _, dup := seen[row.Slot]; dup {
			return fmt.Errorf("duplicate fighter slot %d", row.Slot)
		}
		seen[row.Slot] = struct{}{}
		x, ok := want[row.Slot]
		if !ok || x.pet != row.Pet {
			return fmt.Errorf("unexpected fighter slot %d (pet=%t)", row.Slot, row.Pet)
		}
	}
	if len(seen) != len(want) {
		return fmt.Errorf("roster count=%d, want %d", len(seen), len(want))
	}
	for _, row := range rows {
		ride := want[row.Slot].ride
		if ride == nil {
			if row.RideState != nil {
				return fmt.Errorf("non-rider slot %d: rideState must be absent, got %s", row.Slot, row.RideState)
			}
			continue
		}
		var got rideStateWire2754
		if len(row.RideState) == 0 || json.Unmarshal(row.RideState, &got) != nil || got.Slot == nil || got.HP == nil || got.Fell == nil ||
			*got.Slot != row.Slot || *got.HP != ride.hp || *got.Fell != ride.fell {
			return fmt.Errorf("slot %d: want explicit {slot:%d,hp:%d,fell:%t}, got %s", row.Slot, row.Slot, ride.hp, ride.fell, row.RideState)
		}
	}
	return nil
}

type snapshotFrame2754 struct {
	Type     string          `json:"t"`
	MySlot   int             `json:"mySlot"`
	Watch    bool            `json:"watch"`
	Turn     int             `json:"turn"`
	Result   string          `json:"result"`
	Fighters json.RawMessage `json:"fighters"`
}

// Filter unrelated map/social packets, not battle duplicates. Encode each real
// receipt in arrival order; never reconstruct it from the room or a first match.
func snapshotFrames2754(t *testing.T, msgs []proto.Message, types ...string) []snapshotFrame2754 {
	t.Helper()
	var got []string
	var frames []snapshotFrame2754
	for _, msg := range msgs {
		switch msg.(type) {
		case *proto.BattleStart, *proto.BattleJoin, *proto.BattleTurn, *proto.BattleEnd:
		default:
			continue
		}
		raw, err := proto.Encode(msg)
		if err != nil {
			t.Fatal(err)
		}
		var f snapshotFrame2754
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		frames, got = append(frames, f), append(got, f.Type)
	}
	if !slices.Equal(got, types) {
		t.Fatalf("battle receipts in this window = %v, want %v", got, types)
	}
	return frames
}

func checkSnapshotStart2754(t *testing.T, f snapshotFrame2754, slot int, watch bool) {
	t.Helper()
	if f.MySlot != slot || f.Watch != watch {
		t.Fatalf("start as slot=%d watch=%t, want slot=%d watch=%t", f.MySlot, f.Watch, slot, watch)
	}
}

func snapshotGame2754(t *testing.T) *data.Game {
	t.Helper()
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("fixture data unavailable: %v", err)
	}
	return testWorldGame(t)
}

func snapshotTiger2754(t *testing.T, g *data.Game) *data.Enemy {
	t.Helper()
	var tiger *data.Enemy
	for _, e := range g.Battle.Enemies {
		if e.TempNo == 193 && e.PetFlag != 0 && (tiger == nil || e.ID < tiger.ID) {
			tiger = e
		}
	}
	if tiger == nil {
		t.Fatal("fixture has no catchable mount template 193")
	}
	return tiger
}

func TestBattleMountSnapshots2754(t *testing.T) {
	g := snapshotGame2754(t)
	tiger := snapshotTiger2754(t, g)
	foeSeat := battle.EnemySlot(0)
	t.Run("pve_start_watch_rescue", func(t *testing.T) {
		w, db, _ := setupWithGame(t, g)
		owner, oc := petOwner(t, w, db, "snap2754o", 25, 100)
		helper, hc := petOwner(t, w, db, "snap2754h", 25, 100)
		watcher, wc := petOwner(t, w, db, "snap2754w", 25, 100)
		o, h, v := int(owner.ID), int(helper.ID), int(watcher.ID)
		ownerPet := givePet(t, w, o, tiger, 20)
		helperPet := givePet(t, w, h, tiger, 20)
		helperMount := givePet(t, w, h, tiger, 20)
		w.Do(func() {
			a, b, c := w.players[o], w.players[h], w.players[v]
			w.Rules.EnemyGuardRate = 1 // deterministic non-damaging boundary round
			a.x, a.y = 47, 82
			b.x, b.y, b.dir = 48, 82, moveDir(-1, 0)
			c.x, c.y, c.dir = 46, 82, moveDir(1, 0)
			for _, p := range []*Pet{a.pets.Pets[ownerPet], b.pets.Pets[helperPet], b.pets.Pets[helperMount]} {
				p.Vital, p.VariableAI = 10500, 10000
			}
			a.pets.Pets[ownerPet].HP = 60
			b.pets.Pets[helperPet].HP = 93 // not the HP of the mount at seat 1
			b.pets.Pets[helperMount].HP = 71
			w.rnd = rand.New(rand.NewPCG(2, 2754))
		})
		w.PetState(o, ownerPet, "battle")
		w.PetRide(o, ownerPet)
		w.PetState(h, helperPet, "battle")
		w.PetRide(h, helperMount)
		oc.take()
		hc.take()
		wc.take()
		var room *battleRoom
		w.Do(func() {
			a := w.players[o]
			foe := &battle.Fighter{Slot: foeSeat, Name: "snapshot foe", HP: 100, MaxHP: 100, Tactics: "gu:1"}
			// The callback suppresses stochastic surprise, but uses the normal PvE
			// join, Start, command and round-boundary paths.
			w.startBattleWith(a, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
			if a.fight != nil {
				room = a.fight.room
			}
		})
		var initialOK bool
		w.Do(func() {
			if room != nil && !room.pvp && !room.help && room.turn == 0 {
				x, p := room.b.F[0], room.b.F[5]
				initialOK = x.Alive() && p.Alive() && x.Ride != nil && x.Ride.Fighter == p && x.Ride.HP == 60 && !x.Ride.Fell
			}
		})
		if !initialOK {
			t.Fatal("fixture: original PvE rider and shared battle pet did not enter")
		}
		initial := map[int]snapshotSeat2754{0: {ride: &snapshotRide2754{hp: 60}}, 5: {pet: true}, foeSeat: {}}
		joined := map[int]snapshotSeat2754{1: {ride: &snapshotRide2754{hp: 71}}, 6: {pet: true}}
		all := map[int]snapshotSeat2754{0: initial[0], 1: joined[1], 5: initial[5], 6: joined[6], foeSeat: {}}

		checkStart := func(t *testing.T, msgs []proto.Message, seat int, watch bool, roster map[int]snapshotSeat2754) {
			f := snapshotFrames2754(t, msgs, "BattleStart")[0]
			checkSnapshotStart2754(t, f, seat, watch)
			if err := checkSnapshotSeats2754(f.Fighters, roster); err != nil {
				t.Error(err)
			}
		}
		t.Run("fighter_start", func(t *testing.T) { checkStart(t, oc.take(), 0, false, initial) })
		w.JoinBattle(v) // help is closed: the public request enters spectate
		t.Run("initial_watch_start", func(t *testing.T) { checkStart(t, wc.take(), -1, true, initial) })
		w.BattleHelp(o, true)
		w.JoinBattle(h) // public request while help is open: reserve until the next round
		var pendingOK bool
		w.Do(func() {
			b := w.players[h]
			f, p := room.b.F[1], room.b.F[6]
			pendingOK = room.help && room.turn == 0 && w.players[v].watch == room && b.fight != nil &&
				b.fight.room == room && b.fight.slot == 1 && b.fight.rescuePending && f.Alive() && p.Alive() &&
				f.Ride != nil && f.Ride.Fighter == nil && f.Ride.HP == 71 && !f.Ride.Fell && p.HP == 93
		})
		if !pendingOK {
			t.Fatal("fixture: public JoinBattle did not reserve distinct mount/pet at 1/6")
		}
		t.Run("pending_rescuer_no_battle_receipt", func(t *testing.T) { snapshotFrames2754(t, hc.take()) })
		w.BattleCommand(o, "guard", -1, -1)
		w.BattlePetCommand(o, -1, -1)
		var arrived bool
		w.Do(func() {
			b := w.players[h]
			arrived = room.turn == 1 && b.fight != nil && b.fight.room == room && !b.fight.rescuePending
		})
		if !arrived {
			t.Fatal("fixture: original rider's commands did not activate the rescuer at the round boundary")
		}
		t.Run("rescue_start_full_no_old_turn", func(t *testing.T) { checkStart(t, hc.take(), 1, false, all) })
		checkJoin := func(t *testing.T, msgs []proto.Message) {
			frames := snapshotFrames2754(t, msgs, "BattleTurn", "BattleJoin")
			if frames[0].Turn != 1 {
				t.Errorf("existing recipient must receive live turn 1, got %d", frames[0].Turn)
			}
			if err := checkSnapshotSeats2754(frames[1].Fighters, joined); err != nil {
				t.Error(err)
			}
		}
		t.Run("old_fighter_live_turn_then_join_only_arrival", func(t *testing.T) { checkJoin(t, oc.take()) })
		t.Run("watcher_live_turn_then_join_only_arrival", func(t *testing.T) { checkJoin(t, wc.take()) })
		t.Run("watch_leave_boundary", func(t *testing.T) {
			w.BattleCommand(v, "leave", -1, -1)
			if f := snapshotFrames2754(t, wc.take(), "BattleEnd")[0]; f.Result != "watch" {
				t.Fatalf("spectate exit result=%q, want watch", f.Result)
			}
		})
		w.BattleHelp(o, false) // reenter as spectator, not as another rescuer
		w.JoinBattle(v)
		t.Run("watch_reentry_full_no_replay", func(t *testing.T) { checkStart(t, wc.take(), -1, true, all) })
	})

	t.Run("pve_positive_hp_after_real_fall", func(t *testing.T) {
		// Use the loaded PvE enemy/template and its real skill 210. Only the
		// fixture's action weight and combat budget are bounded: normal enemy
		// AI → skill attack → ride split → FallGround roll still execute.
		src := g.Battle.Enemies[2468]
		skill := g.Battle.Skills[210]
		if src == nil || g.Battle.Temps[src.TempNo] == nil || skill == nil || skill.Func != "PETSKILL_FallGround" {
			t.Fatal("fixture: PvE enemy 2468 / FallGround skill 210 missing")
		}
		w, db, _ := setupWithGame(t, g)
		owner, oc := petOwner(t, w, db, "snap2754fall", 25, 100)
		watcher, wc := petOwner(t, w, db, "snap2754fallwatch", 25, 100)
		o, v := int(owner.ID), int(watcher.ID)
		pet := givePet(t, w, o, tiger, 20)
		const startHP = 4000
		w.Do(func() {
			p, reader := w.players[o], w.players[v]
			p.x, p.y, p.char.Vital, p.char.HP = 47, 82, 1000, 3000
			reader.x, reader.y, reader.dir = 46, 82, moveDir(1, 0)
			m := p.pets.Pets[pet]
			m.HP, m.Vital, m.VariableAI = startHP, 105000, 10000
			m.Tgh, m.Attr = 10, [4]int{}
			w.rnd = rand.New(rand.NewPCG(210, 2754))
		})
		w.PetRide(o, pet) // carry only: enemy has exactly one valid target
		var room *battleRoom
		w.Do(func() {
			p := w.players[o]
			foe := enemyFighter(w, src, src.LvMin, foeSeat)
			if foe.Skills[2] != skill {
				return
			}
			foe.Tactics, foe.Atk = "at:0;2;2|wa:0;0;1;0;0;0;0", 120
			w.startBattleWith(p, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
			if p.fight != nil && p.fight.pet < 0 {
				room = p.fight.room
			}
		})
		var starting bool
		w.Do(func() {
			if room != nil && !room.pvp && room.turn == 0 {
				r := room.b.F[0].Ride
				starting = r != nil && !r.Fell && r.HP == startHP
			}
		})
		if !starting {
			t.Fatal("fixture: PvE enemy skill/owner did not enter mounted with the positive HP budget")
		}
		oc.take()
		wc.take()
		w.JoinBattle(v)
		checkSnapshotStart2754(t, snapshotFrames2754(t, wc.take(), "BattleStart")[0], -1, true)
		var hp int
		var fell, sawSkillFall bool
		for round := 1; round <= 16 && !fell; round++ {
			w.BattleCommand(o, string(battle.None), -1, -1)
			msgs := wc.take()
			f := snapshotFrames2754(t, msgs, "BattleTurn")[0]
			if f.Turn != round {
				t.Fatalf("fixture: expected live turn %d, got %d", round, f.Turn)
			}
			for _, msg := range msgs {
				if turn, ok := msg.(*proto.BattleTurn); ok {
					for _, ev := range turn.Events {
						sawSkillFall = sawSkillFall || ev.Actor == foeSeat && ev.Target == 0 && ev.Skill == skill.Name && ev.Fall
					}
				}
			}
			w.Do(func() {
				x := room.b.F[0]
				hp, fell = x.Ride.HP, x.Ride.Fell
			})
		}
		if !sawSkillFall || !fell || hp <= 0 || hp >= startHP {
			t.Fatalf("fixture: no actual positive-HP enemy skill dismount; event=%t fell=%t hp=%d", sawSkillFall, fell, hp)
		}
		w.BattleCommand(v, "leave", -1, -1)
		if f := snapshotFrames2754(t, wc.take(), "BattleEnd")[0]; f.Result != "watch" {
			t.Fatalf("spectate exit result=%q, want watch", f.Result)
		}
		w.JoinBattle(v)
		t.Run("watch_reentry_positive_and_fell_no_replay", func(t *testing.T) {
			f := snapshotFrames2754(t, wc.take(), "BattleStart")[0]
			checkSnapshotStart2754(t, f, -1, true)
			if err := checkSnapshotSeats2754(f.Fighters, map[int]snapshotSeat2754{0: {ride: &snapshotRide2754{hp: hp, fell: true}}, foeSeat: {}}); err != nil {
				t.Error(err)
			}
		})
	})
}

func TestBattleMountSnapshotNegatives2754(t *testing.T) {
	want := map[int]snapshotSeat2754{0: {ride: &snapshotRide2754{}}, 5: {pet: true}}
	const rider = `{"rideState":{"slot":0,"hp":0,"fell":false}}`
	const pet = `{"slot":5,"pet":true}`
	for _, tc := range []struct {
		name, rows string
		pass       bool
	}{
		{"explicit_zero_control", rider + "," + pet, true},
		{"duplicate_slot", rider + "," + rider + "," + pet, false},
		{"pet_cannot_own_a_ride_state", rider + `,{"slot":5,"pet":true,"rideState":{"slot":5,"hp":0,"fell":false}}`, false},
		{"non_rider_null_is_not_absent", rider + `,{"slot":5,"pet":true,"rideState":null}`, false},
		{"legacy_slot_zero_does_not_fill_state_slot", `{"rideState":{"hp":0,"fell":false}},` + pet, false},
		{"missing_hp_not_zero", `{"rideState":{"slot":0,"fell":false}},` + pet, false},
		{"missing_fell_not_false", `{"rideState":{"slot":0,"hp":0}},` + pet, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkSnapshotSeats2754(json.RawMessage("["+tc.rows+"]"), want)
			if (err == nil) != tc.pass {
				t.Fatalf("validator acceptance = %t, want %t (err=%v)", err == nil, tc.pass, err)
			}
		})
	}
}
