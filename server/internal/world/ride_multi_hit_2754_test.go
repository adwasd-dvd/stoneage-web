package world

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	rideMultiAttacker2754     = 0
	rideMultiAttackingPet2754 = 5
	rideMultiDefender2754     = battle.SideOffset
	rideMultiDefendingPet2754 = battle.SideOffset + 5
)

// At battle resolution, Float64 reads the low 53 bits (just over 1/2);
// IntN(10000) reads the product's high half (9997). This fixes damage and
// initiative without asking for a lucky non-dodge/critical sequence.
type rideMultiRoll2754 struct{}

func (rideMultiRoll2754) Uint64() uint64 { return 0xfff0000000000001 }

type rideMultiCase2754 struct {
	name                string
	multi, shared, coat bool
}

func TestSharedMountMultiHit2754(t *testing.T) {
	for _, tc := range []rideMultiCase2754{
		{name: "shared", multi: true, shared: true},
		{name: "distinct", multi: true},
	} {
		t.Run(tc.name, func(t *testing.T) { runRideMulti2754(t, tc) })
	}
}

func TestSharedMountNeedle2754(t *testing.T) {
	for _, tc := range []rideMultiCase2754{
		{name: "shared_coated", shared: true, coat: true},
		{name: "distinct_coated", coat: true},
		{name: "shared_uncoated", shared: true},
	} {
		t.Run(tc.name, func(t *testing.T) { runRideMulti2754(t, tc) })
	}
}

func runRideMulti2754(t *testing.T, tc rideMultiCase2754) {
	t.Helper()
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("fixture data unavailable: %v", err)
	}
	g := testWorldGame(t)
	var tiger *data.Enemy
	for _, e := range g.Battle.Enemies {
		if e.TempNo == 193 && e.PetFlag != 0 && (tiger == nil || e.ID < tiger.ID) {
			tiger = e
		}
	}
	if tiger == nil {
		t.Fatal("fixture needs catchable mount template 193")
	}
	const comboID, needleID, manualID, learnedSlot = 10, 622, 2355, 0
	combo, needle, manual := g.Battle.Skills[comboID], g.Battle.Skills[needleID], g.Items[manualID]
	if tc.multi && (combo == nil || combo.Func != "PETSKILL_ContinuationAttack" || combo.Option != "2" || combo.Field != 1 || combo.Target != 6) {
		t.Fatalf("fixture needs the native two-hit skill: %+v", combo)
	}
	if !tc.multi && (needle == nil || needle.Func != "PETSKILL_Acupuncture" || needle.Field != 1 || needle.Target != 0 || manual == nil || manual.Argument != "622") {
		t.Fatalf("fixture needs the native self-coat skill and manual: %+v / %+v", needle, manual)
	}
	w, db, _ := setupWithGame(t, g)
	aChar, aCl := petOwner(t, w, db, "ride2754a", 25, 100)
	dChar, dCl := petOwner(t, w, db, "ride2754d", 25, 100)
	vChar, vCl := petOwner(t, w, db, "ride2754v", 25, 100)
	a, d, v := int(aChar.ID), int(dChar.ID), int(vChar.ID)
	aPet := givePet(t, w, a, tiger, 20)
	dPet, twin := givePet(t, w, d, tiger, 20), givePet(t, w, d, tiger, 20)
	dMount := twin
	if tc.shared {
		dMount = dPet
	}
	startHP := 200
	if tc.multi {
		startHP = 100
	}
	const aMountHP, aHumanHP = 20, 300
	var separate bool
	w.Do(func() {
		pa, pd, pv := w.players[a], w.players[d], w.players[v]
		separate = dPet != twin && pd.pets.Pets[dPet] != pd.pets.Pets[twin]
		for _, p := range []*entity{pa, pd} {
			p.char.Vital, p.char.HP = 100, aHumanHP
		}
		pa.x, pa.y, pa.dir = 47, 82, moveDir(1, 0)
		pd.x, pd.y = 48, 82
		pv.x, pv.y, pv.dir = 46, 82, moveDir(1, 0)
		for _, input := range []struct {
			pet *Pet
			hp  int
		}{{pa.pets.Pets[aPet], aMountHP}, {pd.pets.Pets[dPet], startHP}, {pd.pets.Pets[twin], startHP}} {
			p := input.pet
			p.FreeName, p.HP, p.Vital, p.Str, p.Tgh, p.Dex = "same2754", input.hp, 10500, 0, 0, 0
			p.VariableAI, p.Counter, p.Critical, p.Attr = 10000, 0, 0, [4]int{}
		}
		if tc.multi {
			// Already knows #10 (native pet-skill shop); exercise the battle command.
			pa.pets.Pets[aPet].Skills[learnedSlot] = comboID
		}
		if !tc.multi {
			pd.pets.Pets[dPet].Skills[learnedSlot] = -1
			pd.inv[data.EquipSlots] = &Item{ID: manualID, Pile: 1} // possession, not a drop-rate test
		}
	})
	if !separate {
		t.Fatal("fixture needs separate same-name bag entries")
	}
	if !tc.multi {
		w.ItemUse(d, data.EquipSlots, dPet+1)
		win, ok := find[*proto.NpcWindow](dCl.take())
		if !ok || win.Kind != "petskillslot" || win.Text != strconv.Itoa(dPet) {
			t.Fatalf("manual did not open the real pet skill slot menu: %+v", win)
		}
		w.NpcWindowReply(d, win.ID, win.Seq, 0, strconv.Itoa(learnedSlot))
		var learned bool
		w.Do(func() {
			pd := w.players[d]
			learned = pd.pets.Pets[dPet].Skills[learnedSlot] == needleID && pd.inv[data.EquipSlots] == nil
		})
		if !learned {
			t.Fatal("slot selection did not learn #622 and consume the one supplied manual")
		}
		dCl.take()
	}
	if tc.multi {
		w.PetState(a, aPet, "battle")
	} else {
		w.PetRide(a, aPet)
	}
	w.PetState(d, dPet, "battle")
	w.PetRide(d, dMount)
	w.SetFlags(d, fsDuel)
	w.Duel(a)
	w.JoinBattle(v)

	var room *battleRoom
	var ready bool
	w.Do(func() {
		pa, pd := w.players[a], w.players[d]
		if pa.fight == nil || pd.fight == nil {
			return
		}
		room = pa.fight.room
		af, df, dp := room.b.F[rideMultiAttacker2754], room.b.F[rideMultiDefender2754], room.b.F[rideMultiDefendingPet2754]
		ap := room.b.F[rideMultiAttackingPet2754]
		ready = room.pvp && room.turn == 0 && pd.fight.room == room && w.players[v].watch == room &&
			af != nil && af.HP == aHumanHP && df != nil && df.Alive() && df.Ride != nil && !df.Ride.Fell &&
			df.Ride.HP == startHP && dp != nil && dp.Pet && dp.HP == startHP && dp.MaxHP == 420 && dp.Loyalty == 100 &&
			(df.Ride.Fighter == dp) == tc.shared && pd.pets.Ride == dMount && pd.fight.pet == dPet &&
			(tc.multi || dp.Skills[learnedSlot] == needle)
		if room.timer != nil {
			room.timer.Stop()
		}
		if !ready {
			return
		}
		if tc.multi {
			ready = af.Ride == nil && ap != nil && ap.Alive() && ap.Loyalty == 100 && ap.Skills[learnedSlot] == combo
			if ready {
				ap.FixAtk, ap.FixQuick, ap.Attr = 100, 300, [4]int{}
			}
		} else {
			ready = ap == nil && af.Weapon == -1 && af.Ride != nil && af.Ride.Fighter == nil && af.Ride.HP == aMountHP && !af.Ride.Fell
			if ready {
				// Effective melee attack 100, initiative 100, rider/mount defence 40/40.
				af.FixAtk, af.FixDef, af.FixQuick, af.Luck, af.Attr = 75, 40, 100, 0, [4]int{}
				af.Ride.Atk, af.Ride.Def, af.Ride.Quick, af.Ride.Attr = 50, 40, 100, [4]int{}
			}
		}
		dp.FixDef, dp.FixQuick, dp.Attr = 20, 50, [4]int{}
		if !tc.multi {
			dp.FixQuick = 300 // self-coat before the one incoming melee hit
		}
		room.b.Rnd = rand.New(rideMultiRoll2754{})
	})
	if room != nil {
		defer w.Do(func() {
			if room.timer != nil {
				room.timer.Stop()
			}
		})
	}
	if !ready {
		t.Fatal("fixture did not enter the duel with the required living slots, skills and mount identity")
	}
	clients := [...]*fakeClient{aCl, dCl, vCl}
	for i, cl := range clients {
		start, ok := find[*proto.BattleStart](cl.take())
		if !ok || start.MySlot != [...]int{rideMultiAttacker2754, rideMultiDefender2754, -1}[i] || start.Watch != (i == 2) {
			t.Fatalf("recipient %d missing its real opening: %+v", i, start)
		}
	}
	if tc.multi {
		w.BattleCommand(a, "none", -1, -1)
		w.BattlePetCommand(a, learnedSlot, rideMultiDefendingPet2754)
	} else {
		w.BattleCommand(a, "attack", rideMultiDefendingPet2754, -1)
	}
	w.BattleCommand(d, "none", -1, -1)
	if tc.coat {
		w.BattlePetCommand(d, learnedSlot, rideMultiDefendingPet2754)
	} else {
		w.BattlePetCommand(d, -1, -1)
	}

	var turns [3]*proto.BattleTurn
	var hits [3][]int
	if !t.Run("legacy", func(t *testing.T) {
		for i, cl := range clients {
			for _, msg := range cl.take() {
				if turn, ok := msg.(*proto.BattleTurn); ok {
					if turns[i] != nil {
						t.Fatalf("recipient %d received more than one turn", i)
					}
					turns[i] = turn
				}
			}
			if turns[i] == nil || turns[i].Turn != 1 || i == 2 && turns[i].Self != nil {
				t.Fatalf("recipient %d missing its round-1 frame: %+v", i, turns[i])
			}
			skill := ""
			if tc.multi {
				skill = combo.Name
			} else if tc.coat {
				skill = needle.Name
			}
			hits[i] = requireRideMultiLegacy2754(t, turns[i].Events, tc, skill)
		}
	}) {
		return // never let an invalid fixture count as a wire-contract red
	}
	// Fixed expectations, independent of both the ending state and rideUpdates.
	var want [2][]proto.BattleRideState
	if tc.multi && tc.shared {
		want[0] = []proto.BattleRideState{{Slot: rideMultiDefender2754, HP: 41}}
		want[1] = []proto.BattleRideState{{Slot: rideMultiDefender2754, HP: 0}}
	} else if !tc.multi {
		if tc.coat {
			want[0] = append(want[0], proto.BattleRideState{Slot: rideMultiAttacker2754, HP: 0, Fell: true})
		}
		if tc.shared {
			hp := 81
			if tc.coat {
				hp = 80
			}
			want[0] = append(want[0], proto.BattleRideState{Slot: rideMultiDefender2754, HP: hp})
		}
	}
	for i, name := range [...]string{"attacker", "defender", "watcher"} {
		t.Run(name, func(t *testing.T) {
			requireRideMultiWire2754(t, turns[i], hits[i], want)
		})
	}
}

func requireRideMultiLegacy2754(t *testing.T, events []proto.BattleEvent, tc rideMultiCase2754, skill string) []int {
	t.Helper()
	var hits []int
	coat, defenderWait := -1, false
	for i, ev := range events {
		switch ev.Kind {
		case string(battle.Attack):
			hits = append(hits, i)
		case string(battle.NeedleCoat):
			if !tc.coat || coat >= 0 || ev.Actor != rideMultiDefendingPet2754 || ev.Target != -1 || ev.Skill != skill || ev.HP != 200 {
				t.Fatalf("unexpected coat event %d: %+v", i, ev)
			}
			coat = i
		case string(battle.None):
			defenderWait = defenderWait || ev.Actor == rideMultiDefender2754
		default:
			t.Fatalf("unexpected legacy event %d: %+v", i, ev)
		}
	}
	if !defenderWait {
		t.Fatal("missing the defender's unchanged wait event")
	}
	if tc.multi {
		if len(hits) != 2 || hits[1] != hits[0]+1 {
			t.Fatalf("one pet action did not produce two consecutive hits: %+v", events)
		}
	} else if len(hits) != 1 || tc.coat && (coat < 0 || coat >= hits[0]) {
		t.Fatalf("expected one melee hit with the selected coat state: %+v", events)
	}
	for n, idx := range hits {
		ev := events[idx]
		actor, damage, hp := rideMultiAttacker2754, 119, 81
		skillName := ""
		if tc.multi {
			actor, damage, hp, skillName = rideMultiAttackingPet2754, 59, [...]int{41, 0}[n], skill
		} else if tc.coat {
			damage, hp = 120, 80
		}
		if ev.Actor != actor || ev.Target != rideMultiDefendingPet2754 || ev.Result != string(battle.Normal) || ev.Skill != skillName ||
			ev.Joint != 0 || ev.Combo != (tc.multi && n == 0) || ev.Shoot != 0 || ev.Guardian != -1 || ev.Guarded ||
			ev.Damage != damage || ev.HP != hp || ev.Dead != (hp == 0) || ev.Fly != 0 || ev.Fall || ev.PetDamage != 0 {
			t.Fatalf("legacy hit %d: want actor=%d damage=%d hp=%d, got %+v", n+1, actor, damage, hp, ev)
		}
		if tc.coat {
			r := ev.Recoil
			if r == nil || r.Damage != 31 || r.PetDamage != 30 || r.RideHp != 0 || !r.Fall || r.Dead || r.Fly != 0 || ev.ActorHp != 269 {
				t.Fatalf("legacy recoil must be real attacker-only fall: %+v (actor hp %d)", r, ev.ActorHp)
			}
		} else if ev.Recoil != nil {
			t.Fatalf("unexpected recoil without coat: %+v", ev.Recoil)
		}
	}
	return hits
}

func requireRideMultiWire2754(t *testing.T, turn *proto.BattleTurn, hits []int, want [2][]proto.BattleRideState) {
	t.Helper()
	raw, err := proto.Encode(turn)
	if err != nil {
		t.Fatal(err)
	}
	var frame struct {
		Events []struct {
			RideUpdates json.RawMessage `json:"rideUpdates"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &frame); err != nil || len(frame.Events) != len(turn.Events) {
		t.Fatalf("encoded events do not align: %v", err)
	}
	for n, idx := range hits {
		t.Run("hit_"+strconv.Itoa(n+1), func(t *testing.T) {
			requireRideMultiUpdates2754(t, idx, frame.Events[idx].RideUpdates, want[n])
		})
	}
	t.Run("other_events", func(t *testing.T) {
		for i, ev := range frame.Events {
			if i != hits[0] && (len(hits) == 1 || i != hits[1]) {
				requireRideMultiUpdates2754(t, i, ev.RideUpdates, nil)
			}
		}
	})
}

func requireRideMultiUpdates2754(t *testing.T, idx int, raw json.RawMessage, want []proto.BattleRideState) {
	t.Helper()
	if len(want) == 0 {
		if raw != nil {
			t.Errorf("event %d must omit rideUpdates, got %s", idx, raw)
		}
		return
	}
	var got []rideStateWire2754
	if err := json.Unmarshal(raw, &got); err != nil || len(got) != len(want) {
		t.Fatalf("event %d: want %d explicit ride states, got %s", idx, len(want), raw)
	}
	seen := make(map[int]bool, len(want))
	for _, v := range got {
		if v.Slot == nil || v.HP == nil || v.Fell == nil || seen[*v.Slot] {
			t.Fatalf("event %d: missing explicit key or duplicate slot: %s", idx, raw)
		}
		seen[*v.Slot] = true
		state := proto.BattleRideState{Slot: *v.Slot, HP: *v.HP, Fell: *v.Fell}
		matched := false
		for _, expected := range want {
			matched = matched || state == expected
		}
		if !matched {
			t.Errorf("event %d: unexpected state %+v, want unordered %v", idx, state, want)
		}
	}
}
