package world

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"os"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// The draft wire contract is checked against actual World messages after
// proto.Encode (the encoder used by the websocket session). These test-only
// decoders never annotate an event or read battle state to fill missing JSON.
type rideStateWire2754 struct {
	Slot *int  `json:"slot"`
	HP   *int  `json:"hp"`
	Fell *bool `json:"fell"`
}

func requireRideStateWire2754(t *testing.T, label string, state rideStateWire2754, hp int, fell bool) {
	t.Helper()
	if state.Slot == nil || *state.Slot != 0 || state.HP == nil || *state.HP != hp || state.Fell == nil || *state.Fell != fell {
		got, _ := json.Marshal(state)
		t.Errorf("%s: want explicit {slot:0,hp:%d,fell:%t} on wire, parsed %s (null means absent or null)", label, hp, fell, got)
	}
}

const hitOrderStartMountHP2754 = 60

func TestSharedMountHitOrder2754(t *testing.T) {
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
		t.Fatal("fixture has no catchable mount template 193")
	}
	const ownerSeat, petSeat, foeSeat, secondSeat = 0, 5, battle.SideOffset, battle.SideOffset + 1
	for _, tc := range []struct {
		name          string
		shared, spell bool
	}{
		{name: "shared_physical", shared: true},
		{name: "distinct_physical"},
		{name: "shared_spell", shared: true, spell: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := *g
			var spellItem *data.ItemDef
			if tc.spell {
				// Use a bounded synthetic equipment/skill input, not a synthetic
				// battle event. The real command validation, MP and spell damage run.
				const id = 2754001
				spellItem = &data.ItemDef{ID: id, Name: "2754 spell fixture", Type: data.ItemHelm, MagicID: id, MagicMP: 3}
				game.Items = maps.Clone(g.Items)
				game.Items[id] = spellItem
				bd := *g.Battle
				game.Battle = &bd
				bd.Magics = map[int]*data.Magic{
					id: {ID: id, Name: spellItem.Name, Func: "MAGIC_AttMagic", Field: 1, Option: "火|12|1", Idx: 0},
				}
				var centre data.AttMagic
				centre.Field[1][2] = true
				bd.AttMagics = []data.AttMagic{centre, centre}
			}
			w, db, _ := setupWithGame(t, &game)
			owner, ownerCl := petOwner(t, w, db, "hit2754o", 25, 100)
			foe, foeCl := petOwner(t, w, db, "hit2754f", 25, 100)
			second, secondCl := petOwner(t, w, db, "hit2754s", 25, 100)
			watcher, watchCl := petOwner(t, w, db, "hit2754w", 25, 100)
			o, f, s, v := int(owner.ID), int(foe.ID), int(second.ID), int(watcher.ID)
			clients := [...]*fakeClient{ownerCl, foeCl, secondCl, watchCl}
			petSlot, twinSlot := givePet(t, w, o, tiger, 20), givePet(t, w, o, tiger, 20)
			mountSlot := twinSlot
			if tc.shared {
				mountSlot = petSlot
			}
			var separate bool
			w.Do(func() {
				p := w.players[o]
				separate = petSlot != twinSlot && p.pets.Pets[petSlot] != p.pets.Pets[twinSlot]
				for _, slot := range []int{petSlot, twinSlot} {
					pet := p.pets.Pets[slot]
					pet.FreeName, pet.HP, pet.Vital, pet.Str, pet.Tgh, pet.Dex = "same2754", hitOrderStartMountHP2754, 10500, 0, 0, 0
					pet.VariableAI, pet.Counter, pet.Critical = 10000, 0, 0
					pet.Attr = [4]int{}
				}
				p.char.Vital, p.char.HP = 100, 300
				p.x, p.y, p.dir = 47, 82, moveDir(1, 0)
				w.players[f].x, w.players[f].y = 48, 82
				w.players[s].x, w.players[s].y, w.players[s].dir = 48, 83, moveDir(0, -1)
				w.players[v].x, w.players[v].y, w.players[v].dir = 46, 82, moveDir(1, 0)
				w.rnd = rand.New(rand.NewPCG(2, 2754))
			})
			if !separate {
				t.Fatal("fixture requires two independent bag entries")
			}
			magicSlot := -1
			if tc.spell {
				magicSlot = equipMagicItem(w, s, spellItem)
				w.Do(func() {
					w.players[s].char.MP = 20
					w.players[s].magic = &battle.MagicSkill{Lv: [4]int{100, 100, 100, 100}}
				})
			}
			w.PetState(o, petSlot, "battle")
			w.PetRide(o, mountSlot)
			w.SetFlags(f, fsParty|fsDuel)
			w.PartyRequest(s, 1)
			w.Duel(o) // rider is on seat 0, not the pet or event target on the first blow
			w.JoinBattle(v)
			var room *battleRoom
			var ready bool
			w.Do(func() {
				p := w.players[o]
				if p.fight == nil {
					return
				}
				room = p.fight.room
				x, pet, a, b := room.b.F[ownerSeat], room.b.F[petSeat], room.b.F[foeSeat], room.b.F[secondSeat]
				ready = room.pvp && room.turn == 0 && p.fight.pet == petSlot && p.pets.Ride == mountSlot &&
					x != nil && x.Ride != nil && x.Ride.HP == hitOrderStartMountHP2754 && pet != nil && pet.HP == hitOrderStartMountHP2754 && pet.MaxHP == 420 &&
					(x.Ride.Fighter == pet) == tc.shared && a != nil && b != nil && w.players[v].watch == room
				if ready {
					// Only tune fixture inputs. 0..10% initiative jitter cannot
					// reverse 300 and 100. No HP/Fell/event is patched after entry.
					a.FixAtk, a.FixQuick, a.HitBonus, a.Attr = 160, 300, 1000, [4]int{}
					b.FixAtk, b.FixQuick, b.HitBonus, b.Attr = 55, 100, 1000, [4]int{}
					x.FixDef, x.Ride.Def, x.Luck = 30, 30, 0
					if room.timer != nil {
						room.timer.Stop()
					}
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
				t.Fatal("fixture did not enter the expected duel/party/watch with the correct mount")
			}
			for i, cl := range clients {
				start, ok := find[*proto.BattleStart](cl.take())
				if !ok || start.MySlot != [...]int{0, foeSeat, secondSeat, -1}[i] || start.Watch != (i == 3) {
					t.Fatalf("fixture: recipient %d missing real opening: %+v", i, start)
				}
			}
			w.BattleCommand(f, "attack", petSeat, -1)
			follow := "attack"
			if tc.spell {
				follow = "magic"
			}
			w.BattleCommand(s, follow, ownerSeat, magicSlot)
			w.BattleCommand(o, "none", -1, -1)
			w.BattlePetCommand(o, -1, -1)

			var truthOK bool
			var mountHP int
			wantFall := tc.shared && !tc.spell
			w.Do(func() {
				x, p := room.b.F[ownerSeat], room.b.F[petSeat]
				if x != nil && x.Alive() && x.Ride != nil && p != nil && p.HP == 0 && !p.Flown && room.turn == 1 {
					mountHP = x.Ride.HP
					truthOK = x.Ride.Fell == wantFall && (tc.shared && mountHP == 0 || !tc.shared && mountHP > 0 && mountHP < hitOrderStartMountHP2754)
				}
			})
			if !truthOK {
				t.Fatalf("fixture never reached round 1 truth: shared=%t spell=%t wantFell=%t mountHP=%d", tc.shared, tc.spell, wantFall, mountHP)
			}
			viewNames := [...]string{"rider", "opposing_lead", "opposing_ally", "watcher"}
			for i, cl := range clients {
				msgs := cl.take()
				t.Run(viewNames[i], func(t *testing.T) {
					checkRideHitTurn2754(t, i, msgs, tc.shared, tc.spell, mountHP)
				})
			}
			// Re-enter via the real watch path after the action pair. This is a
			// snapshot, not a replay of the hit or the fall. PvP is not rescue.
			if tc.shared {
				w.BattleCommand(v, "leave", -1, -1)
				watchCl.take() // deliberate exit boundary
				w.JoinBattle(v)
				msgs := watchCl.take()
				t.Run("watch_reentry", func(t *testing.T) {
					checkRideRewatch2754(t, msgs, 0, wantFall)
				})
			}
		})
	}
}

func checkRideHitTurn2754(t *testing.T, view int, msgs []proto.Message, shared, spell bool, mountHP int) {
	t.Helper()
	var turn *proto.BattleTurn
	for _, msg := range msgs {
		if candidate, ok := msg.(*proto.BattleTurn); ok {
			if turn != nil {
				t.Fatalf("view %d saw more than one turn", view)
			}
			turn = candidate
		}
	}
	if turn == nil || turn.Turn != 1 || view == 3 && turn.Self != nil {
		t.Fatalf("view %d expected a single round-1 frame", view)
	}
	first, second := -1, -1
	kind := "attack"
	if spell {
		kind = "magic"
	}
	for i, ev := range turn.Events {
		if ev.Actor == battle.SideOffset && ev.Target == 5 && ev.Kind == "attack" && ev.Dead && ev.Fly == 0 && ev.Damage > 0 {
			if first != -1 || ev.Fall || ev.PetDamage != 0 {
				t.Fatalf("view %d ambiguous first defeat: %+v", view, ev)
			}
			first = i
		}
		if ev.Actor == battle.SideOffset+1 && ev.Target == 0 && ev.Kind == kind && ev.Damage > 0 {
			if second != -1 || ev.Dead || ev.Fall != (shared && !spell) || shared && ev.PetDamage != 0 {
				t.Fatalf("view %d unexpected legacy second hit: %+v", view, ev)
			}
			second = i
		}
	}
	if first < 0 || second <= first {
		t.Fatalf("view %d same-turn order not established: first=%d second=%d events=%+v", view, first, second, turn.Events)
	}
	secondHP := 0
	if !shared {
		// A separate mount starts at 60 and loses only the rider-targeted
		// blow's legacy pet damage. Check that accounting against server
		// truth separately; never fill a missing or zero wire HP from truth.
		petDamage := turn.Events[second].PetDamage
		secondHP = hitOrderStartMountHP2754 - petDamage
		if petDamage <= 0 || secondHP <= 0 || secondHP != mountHP {
			t.Fatalf("view %d legacy split does not explain positive mount remainder: start=%d petDamage=%d want=%d server=%d", view, hitOrderStartMountHP2754, petDamage, secondHP, mountHP)
		}
	}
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
		t.Fatalf("view %d cannot align encoded events: %v", view, err)
	}
	t.Run("first_hit", func(t *testing.T) {
		if shared {
			requireHitRideUpdate2754(t, first, frame.Events[first].RideUpdates, 0, false)
		} else if got := frame.Events[first].RideUpdates; got != nil {
			t.Errorf("event %d updated a separate mount on the pet hit: %s", first, got)
		}
	})
	t.Run("second_hit", func(t *testing.T) {
		if shared && spell {
			if got := frame.Events[second].RideUpdates; got != nil {
				t.Errorf("event %d updated the unchanged zero mount on a spell hit: %s", second, got)
			}
			return
		}
		requireHitRideUpdate2754(t, second, frame.Events[second].RideUpdates, secondHP, shared)
	})
	// The unrelated events must also omit updates in the distinct physical arm.
	if shared || !spell {
		t.Run("other_events", func(t *testing.T) {
			for i, ev := range frame.Events {
				if i != first && i != second && ev.RideUpdates != nil {
					t.Errorf("event %d received a displaced or duplicate ride update: %s", i, ev.RideUpdates)
				}
			}
		})
	}
}

func requireHitRideUpdate2754(t *testing.T, index int, raw json.RawMessage, hp int, fell bool) {
	t.Helper()
	var updates []rideStateWire2754
	if err := json.Unmarshal(raw, &updates); err != nil || len(updates) != 1 {
		t.Fatalf("event %d missing exactly one explicit ride update: %s", index, raw)
	}
	requireRideStateWire2754(t, "per-hit update", updates[0], hp, fell)
}

func checkRideRewatch2754(t *testing.T, msgs []proto.Message, hp int, fell bool) {
	t.Helper()
	start, ok := find[*proto.BattleStart](msgs)
	if !ok || start.MySlot != -1 || !start.Watch {
		t.Fatalf("watch re-entry did not send a fresh snapshot: %+v", start)
	}
	for _, msg := range msgs {
		if _, replayed := msg.(*proto.BattleTurn); replayed {
			t.Fatal("watch re-entry replayed a turn")
		}
	}
	raw, err := proto.Encode(start)
	if err != nil {
		t.Fatal(err)
	}
	var frame struct {
		Fighters []struct {
			Slot      int               `json:"slot"`
			RideHp    int               `json:"rideHp"`
			RideMaxHp int               `json:"rideMaxHp"`
			RideState rideStateWire2754 `json:"rideState"`
		} `json:"fighters"`
	}
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatal(err)
	}
	for _, x := range frame.Fighters {
		if x.Slot == 0 {
			if x.RideHp != hp || x.RideMaxHp != 420 {
				t.Fatalf("watch re-entry legacy mount values: hp=%d max=%d want=%d/420", x.RideHp, x.RideMaxHp, hp)
			}
			requireRideStateWire2754(t, "watch snapshot", x.RideState, hp, fell)
			return
		}
	}
	t.Fatal("watch re-entry missing original rider at slot 0")
}
