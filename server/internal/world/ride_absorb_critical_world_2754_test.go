package world

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// These isolated inputs exercise the stock damage/critical rolls; they do
// not set damage or synthesize a reaction result. With neutral stats and
// Atk 83 against Def 4 + mount Def 4 the high damage roll yields 114;
// the low roll yields 106, plus the same-level critical bonus of 2.
// Repeating a word per round makes this independent of other random draws.
type rideRoll2754 uint64

func (r rideRoll2754) Uint64() uint64 { return uint64(r) }

const (
	rideHighRoll2754 rideRoll2754 = 0xffff000000000001
	rideLowRoll2754  rideRoll2754 = 0x0020000000000001
)

type rideTruth2754 struct {
	hp, mountHP, absorb, reflect int
	fell, present, hasMount      bool
}

type rideHit2754 struct {
	actor, target                  int
	result                         battle.Result
	damage, hp, actorHP, petDamage int
	ride                           *proto.BattleRideState
	legacyHP                       int
	dead, fall                     bool
}

type rideReceipt2754 struct {
	view string
	msg  proto.Message
	raw  []byte
}

// TestWorldAbsorbCritical2754 binds truth to actual World commands, then
// independently checks the untouched output of proto.Encode in three views.
// Synthetic setup: one light/mirror charge, controlled attack inputs and
// random draws. This is neither the archived run nor a WebSocket capture.
func TestWorldAbsorbCritical2754(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("fixture data unavailable (not a battle result): %v", err)
	}
	g := testWorldGame(t)
	var tiger *data.Enemy
	for _, e := range g.Battle.Enemies {
		if e.TempNo == 193 && e.PetFlag != 0 && (tiger == nil || e.ID < tiger.ID) {
			tiger = e
		}
	}
	if tiger == nil {
		t.Fatal("fixture has no catchable mount template 193")
	}
	const rider, foe, foePet = 0, battle.SideOffset, battle.SideOffset + 5
	for _, name := range []string{"absorb_then_critical", "reflect_shared", "reflect_distinct_same_name"} {
		t.Run(name, func(t *testing.T) {
			mirror := name != "absorb_then_critical"
			shared := name == "reflect_shared"
			w, db, _ := setupWithGame(t, g)
			o, oc := petOwner(t, w, db, "r2754rider", 25, 100)
			a, ac := petOwner(t, w, db, "r2754foe", 25, 100)
			v, vc := petOwner(t, w, db, "r2754watch", 25, 100)
			oid, aid, vid := int(o.ID), int(a.ID), int(v.ID)
			clients := [...]*fakeClient{oc, ac, vc}
			mount := givePet(t, w, oid, tiger, 20)
			pet, twin := -1, -1
			if mirror {
				pet, twin = givePet(t, w, aid, tiger, 20), givePet(t, w, aid, tiger, 20)
			}
			xMount := twin
			if shared {
				xMount = pet
			}
			separate := !mirror
			panics := w.Panics()
			w.Do(func() {
				owner, opp, watch := w.players[oid], w.players[aid], w.players[vid]
				owner.x, owner.y, owner.dir = 47, 82, moveDir(1, 0)
				opp.x, opp.y = 48, 82
				watch.x, watch.y, watch.dir = 46, 82, moveDir(1, 0)
				for _, p := range []*entity{owner, opp} {
					p.char.Vital, p.char.HP = 1000, 2500
				}
				initPet := func(p *Pet, hp int) {
					p.FreeName, p.HP, p.Vital, p.Str, p.Tgh, p.Dex = "fixture2754", hp, 10500, 0, 0, 0
					p.VariableAI, p.Counter, p.Critical, p.Attr = 10000, 0, 0, [4]int{}
				}
				initPet(owner.pets.Pets[mount], 250)
				if mirror {
					p, q := opp.pets.Pets[pet], opp.pets.Pets[twin]
					separate = pet != twin && p != q
					initPet(p, 60)
					initPet(q, 60)
				}
			})
			if !separate || w.Panics() != panics {
				t.Fatal("fixture did not initialize independent pet slots")
			}
			w.PetRide(oid, mount)
			if mirror {
				w.PetState(aid, pet, "battle")
				w.PetRide(aid, xMount)
			}
			w.SetFlags(aid, fsDuel)
			for _, cl := range clients {
				cl.take() // login, setup and gear packets precede this evidence window
			}
			w.Duel(oid)
			w.JoinBattle(vid)
			var room *battleRoom
			var ready bool
			w.Do(func() {
				o, a := w.players[oid], w.players[aid]
				if o.fight == nil || a.fight == nil {
					return
				}
				room = o.fight.room
				stopRideTimer2754(room)
				x, y, p := room.b.F[rider], room.b.F[foe], room.b.F[foePet]
				ready = room.pvp && room.turn == 0 && o.fight.slot == rider && a.fight.slot == foe &&
					a.fight.room == room && w.players[vid].watch == room && o.pets.Ride == mount &&
					x != nil && y != nil && x.HP == 2500 && y.HP == 2500 && x.MaxHP >= 2614 &&
					x.Ride != nil && x.Ride.HP == 250 && !x.Ride.Fell && x.Ride.Fighter == nil
				if !ready {
					return
				}
				if mirror {
					ready = p != nil && p.Alive() && p.HP == 60 && p.MaxHP == 420 && a.fight.pet == pet && a.pets.Ride == xMount &&
						y.Ride != nil && y.Ride.HP == 60 && !y.Ride.Fell && (y.Ride.Fighter == p) == shared && p.Name == y.Ride.Name
				} else {
					ready = p == nil && y.Ride == nil
				}
				if !ready {
					return
				}
				for _, f := range []*battle.Fighter{x, y} {
					f.Attr, f.FixQuick, f.FixDef, f.HitBonus, f.Luck = [4]int{}, 100, 4, 1000, 5
					f.Weapon, f.AttackMin, f.AttackMax = data.ItemAxe, 1, 1
				}
				x.Ride.Def, y.FixAtk = 4, 83
				if mirror {
					x.FixAtk, p.FixDef = 160, 0
				} else {
					x.Absorb = 1 // isolated light charge, not a claim of a live cast
				}
			})
			opened := captureRide2754(t, clients, "open", "BattleStart")
			if !ready || w.Panics() != panics {
				t.Fatal("fixture did not open the expected real duel/watch and mount links")
			}
			opening := map[int]snapshotSeat2754{rider: {ride: &snapshotRide2754{hp: 250}}, foe: {}}
			if mirror {
				opening[foe], opening[foePet] = snapshotSeat2754{ride: &snapshotRide2754{hp: 60}}, snapshotSeat2754{pet: true}
			}
			for i, pkt := range opened {
				var frame snapshotFrame2754
				if err := json.Unmarshal(pkt.raw, &frame); err != nil || frame.Type != "BattleStart" || frame.MySlot != [...]int{rider, foe, -1}[i] || frame.Watch != (i == 2) {
					t.Fatalf("%s: invalid opening envelope: %+v, %v", pkt.view, frame, err)
				}
				if err := checkSnapshotSeats2754(frame.Fighters, opening); err != nil {
					t.Fatalf("%s opening: %v", pkt.view, err)
				}
				var openingFighters []proto.BattleFighter
				if err := json.Unmarshal(frame.Fighters, &openingFighters); err != nil {
					t.Fatalf("%s opening fighters: %v", pkt.view, err)
				}
				for _, f := range openingFighters {
					wantHP := 2500
					if f.Slot == foePet {
						wantHP = 60
					}
					if f.HP != wantHP {
						t.Fatalf("%s opening slot %d HP=%d want %d", pkt.view, f.Slot, f.HP, wantHP)
					}
				}
			}
			step := func(n, actor, target int, roll rideRoll2754) ([3]rideReceipt2754, [3]rideTruth2754, [3]rideTruth2754) {
				t.Helper()
				var before, after [3]rideTruth2754
				w.Do(func() {
					room.b.Rnd = rand.New(roll)
					if mirror && n == 2 {
						room.b.F[rider].Reflect = 1 // isolated mirror charge
					}
					before = readRideTruth2754(room)
				})
				for i, slot := range [...]int{rider, foe} {
					id := [...]int{oid, aid}[i]
					if slot == actor {
						w.BattleCommand(id, "attack", target, -1)
					} else {
						w.BattleCommand(id, "none", -1, -1)
					}
				}
				if mirror && n == 1 {
					w.BattlePetCommand(aid, -1, -1)
				}
				var turn int
				w.Do(func() {
					stopRideTimer2754(room)
					turn, after = room.turn, readRideTruth2754(room)
				})
				t.Logf("world-truth round=%d command=attack/%d/%d slots=0,10,15 before=%+v after=%+v", n, actor, target, before, after)
				packets := captureRide2754(t, clients, fmt.Sprintf("turn%d", n), "BattleTurn")
				if turn != n || w.Panics() != panics {
					t.Fatalf("first fixture difference: expected resolved turn %d, got %d (panics +%d)", n, turn, w.Panics()-panics)
				}
				return packets, before, after
			}
			if !mirror {
				p1, b1, a1 := step(1, foe, rider, rideHighRoll2754)
				lit, opponent := fighterRideTruth2754(2500, 250), fighterRideTruth2754(2500, -1)
				lit.absorb = 1
				assertRideTruth2754(t, "absorb", b1, a1,
					[3]rideTruth2754{lit, opponent, {}},
					[3]rideTruth2754{fighterRideTruth2754(2614, 250), opponent, {}})
				h1 := rideHit2754{actor: foe, target: rider, result: battle.Absorbed, damage: 114, hp: 2614, actorHP: 2500}
				e1, i1 := requireRideTurn2754(t, p1, 1, h1)
				p2, b2, a2 := step(2, foe, rider, rideLowRoll2754)
				assertRideTruth2754(t, "critical", b2, a2, a1, [3]rideTruth2754{fighterRideTruth2754(2559, 196), opponent, {}})
				h2 := rideHit2754{actor: foe, target: rider, result: battle.Critical, damage: 55, hp: 2559, actorHP: 2500,
					petDamage: 54, legacyHP: 196, ride: &proto.BattleRideState{Slot: rider, HP: 196}}
				e2, i2 := requireRideTurn2754(t, p2, 2, h2)
				t.Run("negative_wire", func(t *testing.T) {
					for _, raw := range []string{"0", "null"} {
						rejectRideMutation2754(t, e1, i1, h1, "rideHp", raw)
					}
					rejectRideMutation2754(t, e1, i1, h1, "rideUpdates", `[{"slot":0,"hp":0,"fell":false}]`)
					rejectRideMutation2754(t, e2, i2, h2, "rideUpdates", "") // legacy 196 still present
					rejectRideMutation2754(t, e2, i2, h2, "rideUpdates", `[{"slot":10,"hp":196,"fell":false}]`)
					rejectRideMutation2754(t, e2, i2, h2, "result", `"normal"`)
					moved := slices.Clone(e2)
					moved[i2] = maps.Clone(e2[i2])
					delete(moved[i2], "rideUpdates")
					moved[(i2+1)%len(e2)] = maps.Clone(moved[(i2+1)%len(e2)])
					moved[(i2+1)%len(e2)]["rideUpdates"] = e2[i2]["rideUpdates"]
					if len(e2) < 2 || checkRideWire2754(moved, i2, h2) == nil {
						t.Error("fixture needs an off-source event and must reject moving the update there")
					}
				})
				return
			}
			p1, b1, a1 := step(1, rider, foePet, rideHighRoll2754)
			mountHP := 60
			var zero *proto.BattleRideState
			if shared {
				mountHP, zero = 0, &proto.BattleRideState{Slot: foe}
			}
			assertRideTruth2754(t, "pet down before reflection", b1, a1,
				[3]rideTruth2754{fighterRideTruth2754(2500, 250), fighterRideTruth2754(2500, 60), fighterRideTruth2754(60, -1)},
				[3]rideTruth2754{fighterRideTruth2754(2500, 250), fighterRideTruth2754(2500, mountHP), fighterRideTruth2754(0, -1)})
			h1 := rideHit2754{actor: rider, target: foePet, result: battle.Normal, damage: -1, hp: 0, actorHP: 2500, dead: true, ride: zero}
			e1, i1 := requireRideTurn2754(t, p1, 1, h1)
			p2, b2, a2 := step(2, foe, rider, rideHighRoll2754)
			a1[0].reflect = 1 // expected truth only; never used to supply a wire field
			loss := 2500 - a2[1].hp
			if loss <= 0 || loss >= 2500 {
				t.Fatalf("first fixture difference: reflected attack must leave actor 10 alive with a real HP loss, got %d", loss)
			}
			reflected := fighterRideTruth2754(2500-loss, mountHP)
			reflected.fell = shared
			assertRideTruth2754(t, "reflect", b2, a2, a1,
				[3]rideTruth2754{fighterRideTruth2754(2500, 250), reflected, fighterRideTruth2754(0, -1)})
			var fell *proto.BattleRideState
			if shared {
				fell = &proto.BattleRideState{Slot: foe, Fell: true}
			}
			h2 := rideHit2754{actor: foe, target: rider, result: battle.Reflected, damage: loss, hp: 2500, actorHP: 2500 - loss, fall: shared, ride: fell}
			e2, i2 := requireRideTurn2754(t, p2, 2, h2)
			if shared {
				t.Run("negative_wire", func(t *testing.T) {
					rejectRideMutation2754(t, e1, i1, h1, "rideUpdates", "") // real zero cannot be omitted
					rejectRideMutation2754(t, e1, i1, h1, "rideUpdates", `[{"slot":10,"hp":0}]`)
					rejectRideMutation2754(t, e2, i2, h2, "rideUpdates", `[{"slot":0,"hp":0,"fell":true}]`)
				})
			}
		})
	}
}

func stopRideTimer2754(room *battleRoom) {
	if room.timer != nil {
		room.timer.Stop()
	}
}

func fighterRideTruth2754(hp, mountHP int) rideTruth2754 {
	return rideTruth2754{hp: hp, mountHP: mountHP, present: true, hasMount: mountHP >= 0}
}

func readRideTruth2754(room *battleRoom) (states [3]rideTruth2754) {
	for i, slot := range [...]int{0, battle.SideOffset, battle.SideOffset + 5} {
		if f := room.b.F[slot]; f != nil {
			v := fighterRideTruth2754(f.HP, -1)
			v.absorb, v.reflect = f.Absorb, f.Reflect
			if f.Ride != nil {
				v.mountHP, v.fell, v.hasMount = f.Ride.HP, f.Ride.Fell, true
			}
			states[i] = v
		}
	}
	return
}

func assertRideTruth2754(t *testing.T, stage string, before, after, wantBefore, wantAfter [3]rideTruth2754) {
	t.Helper()
	if before != wantBefore || after != wantAfter {
		t.Fatalf("first fixture difference (%s): slots 0/10/15 before=%+v want=%+v; after=%+v want=%+v", stage, before, wantBefore, after, wantAfter)
	}
}

func captureRide2754(t *testing.T, clients [3]*fakeClient, phase, want string) (packets [3]rideReceipt2754) {
	t.Helper()
	for i, cl := range clients {
		view := [...]string{"rider", "opponent", "watcher"}[i]
		var types []string
		for _, msg := range cl.take() {
			switch msg.(type) {
			case *proto.BattleStart, *proto.BattleJoin, *proto.BattleTurn, *proto.BattleEnd:
			default:
				continue
			}
			raw, err := proto.Encode(msg)
			if err != nil {
				t.Fatalf("%s %s encode: %v", view, phase, err)
			}
			// Only synthetic battle packets. Keep exact original bytes even if
			// a subsequent assertion fails; decoded fields never fill the raw.
			t.Logf("world-encode phase=%s view=%s index=%d type=%s bytes=%d sha256=%x base64=%s",
				phase, view, len(types), msg.MsgType(), len(raw), sha256.Sum256(raw), base64.StdEncoding.EncodeToString(raw))
			types = append(types, msg.MsgType())
			packets[i] = rideReceipt2754{view, msg, raw}
		}
		if !slices.Equal(types, []string{want}) {
			t.Errorf("%s %s: got battle messages %v, want exactly %s", view, phase, types, want)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	return
}

type rideRawEvent2754 map[string]json.RawMessage

func requireRideTurn2754(t *testing.T, packets [3]rideReceipt2754, round int, want rideHit2754) ([]rideRawEvent2754, int) {
	t.Helper()
	var original []rideRawEvent2754
	var originalIndex int
	for i, pkt := range packets {
		turn, ok := pkt.msg.(*proto.BattleTurn)
		var wire struct {
			Type   string             `json:"t"`
			Turn   int                `json:"turn"`
			Events []rideRawEvent2754 `json:"events"`
		}
		if err := json.Unmarshal(pkt.raw, &wire); err != nil || !ok || turn.Turn != round || wire.Type != "BattleTurn" || wire.Turn != round || len(wire.Events) != len(turn.Events) {
			t.Fatalf("%s round %d: typed/encoded turn boundary differs: %v", pkt.view, round, err)
		}
		index := -1
		for j, e := range turn.Events {
			if e.Kind == string(battle.Counter) {
				t.Fatalf("%s round %d: unexpected counter at %d: %+v", pkt.view, round, j, e)
			}
			if e.Kind != string(battle.Attack) {
				continue
			}
			if index >= 0 || e.Actor != want.actor || e.Target != want.target || e.Guardian != -1 || e.Joint != 0 || e.Combo || e.Skill != "" || e.Result != string(want.result) {
				t.Fatalf("%s round %d: unexpected real source hit %d: %+v; want %+v", pkt.view, round, j, e, want)
			}
			index = j
		}
		if err := checkRideWire2754(wire.Events, index, want); err != nil {
			t.Fatalf("%s round %d source %d: %v", pkt.view, round, index, err)
		}
		if i == 0 {
			original, originalIndex = wire.Events, index
		} else if index != originalIndex {
			t.Fatalf("%s round %d: source index %d differs from rider %d", pkt.view, round, index, originalIndex)
		}
	}
	return original, originalIndex
}

func checkRideWire2754(events []rideRawEvent2754, index int, want rideHit2754) error {
	if index < 0 || index >= len(events) {
		return fmt.Errorf("no single physical source hit")
	}
	// Compare literal values, not zero-filled structs. The old flat zero
	// slot/HP may be absent, but null is not a legal spelling of zero.
	e := events[index]
	for _, x := range []struct {
		key          string
		value        int
		optionalZero bool
	}{{"actor", want.actor, true}, {"target", want.target, true}, {"hp", want.hp, true}, {"actorHp", want.actorHP, false}} {
		raw := e[x.key]
		if x.value == 0 && x.optionalZero && raw == nil {
			continue
		}
		if string(raw) != fmt.Sprint(x.value) {
			return fmt.Errorf("%s = %s, want %d", x.key, raw, x.value)
		}
	}
	var damage int
	if json.Unmarshal(e["damage"], &damage) != nil || damage <= 0 || want.damage >= 0 && damage != want.damage ||
		string(e["kind"]) != `"attack"` || string(e["result"]) != fmt.Sprintf("%q", want.result) ||
		e["joint"] != nil || e["combo"] != nil || e["recoil"] != nil || e["fly"] != nil || e["guarded"] != nil {
		return fmt.Errorf("unexpected physical source fields: %+v (want %+v)", e, want)
	}
	for _, x := range []struct{ key, value string }{
		{"petDamage", rideLegacyInt2754(want.petDamage)}, {"rideHp", rideLegacyInt2754(want.legacyHP)},
		{"dead", rideLegacyBool2754(want.dead)}, {"fall", rideLegacyBool2754(want.fall)},
	} {
		if string(e[x.key]) != x.value {
			return fmt.Errorf("%s = %s, want %q (empty means absent)", x.key, e[x.key], x.value)
		}
	}
	for j, other := range events {
		if j == index {
			continue
		}
		for _, key := range []string{"rideUpdates", "rideHp", "petDamage", "fall"} {
			if other[key] != nil {
				return fmt.Errorf("%s also appears off-source at event %d", key, j)
			}
		}
	}
	raw := e["rideUpdates"]
	if want.ride == nil {
		if raw != nil {
			return fmt.Errorf("rideUpdates must be absent, got %s", raw)
		}
		return nil
	}
	var updates []rideStateWire2754
	if err := json.Unmarshal(raw, &updates); err != nil || len(updates) != 1 {
		return fmt.Errorf("want one explicit source update, got %s", raw)
	}
	u := updates[0]
	if u.Slot == nil || *u.Slot != want.ride.Slot || u.HP == nil || *u.HP != want.ride.HP || u.Fell == nil || *u.Fell != want.ride.Fell {
		return fmt.Errorf("want explicit %+v, got %s", *want.ride, raw)
	}
	return nil
}

func rideLegacyInt2754(v int) string {
	if v == 0 {
		return ""
	}
	return fmt.Sprint(v)
}

func rideLegacyBool2754(v bool) string {
	if v {
		return "true"
	}
	return ""
}

func rejectRideMutation2754(t *testing.T, original []rideRawEvent2754, index int, want rideHit2754, key, replacement string) {
	t.Helper()
	copyEvents := slices.Clone(original)
	copyEvents[index] = maps.Clone(original[index])
	if replacement == "" {
		delete(copyEvents[index], key)
	} else {
		copyEvents[index][key] = json.RawMessage(replacement)
	}
	if err := checkRideWire2754(copyEvents, index, want); err == nil {
		t.Errorf("accepted negative control %s=%q", key, replacement)
	}
}
