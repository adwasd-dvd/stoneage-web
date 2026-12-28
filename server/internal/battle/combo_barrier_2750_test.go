package battle

import (
	"math/rand/v2"
	"slices"
	"testing"

	"sa/server/internal/data"
)

func fighter2750(slot int) *Fighter {
	return &Fighter{Slot: slot, Player: true, Loyalty: 100, Level: 20, HP: 3000, MaxHP: 3000,
		Atk: 100, Def: 40, Quick: 500 - slot*20, Luck: 1, Sprite: 100000 + slot}
}

func mount2750(hp int) *Mount {
	return &Mount{Level: 9, MaxHP: 420, HP: hp, Def: 40, Atk: 30, Quick: 30}
}

func scene2750(seed, stream uint64, attackerRide, defenderRide int) (*Battle, *Fighter, *Fighter, *Fighter) {
	b := New(rand.New(rand.NewPCG(seed, stream)))
	a, last, d := fighter2750(0), fighter2750(1), fighter2750(10)
	if attackerRide >= 0 {
		last.Ride = mount2750(attackerRide)
	}
	if defenderRide >= 0 {
		d.Ride = mount2750(defenderRide)
	}
	b.Add(a)
	b.Add(last)
	b.Add(d)
	return b, a, last, d
}

func joint2750(t *testing.T, events []Event, first, last, target int) (Event, Event) {
	t.Helper()
	if len(events) != 2 || events[0].Kind != Attack || events[1].Kind != Attack ||
		events[0].Actor != first || events[1].Actor != last || events[0].Target != target || events[1].Target != target ||
		events[0].Joint <= 0 || events[0].Joint != events[1].Joint {
		t.Fatalf("expected the same two-member joint, %d,%d→%d: %+v", first, last, target, events)
	}
	return events[0], events[1]
}

func TestComboVanishedDoesNotAddDamage2750(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mountHP  int
		withTrap bool
	}{
		{"A_mounted_two_barriers", 250, false},
		{"A0_unmounted_two_barriers", -1, false},
		{"B_mounted_then_trap", 250, true},
		{"B0_unmounted_then_trap", -1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// DEV-02's direct-group sample (8095648397), not seed 28 Resolve.
			b, a, last, d := scene2750(1, 2750, 200, tc.mountHP)
			d.Vanish = 2
			if tc.withTrap {
				d.Vanish, d.professionTrapTurns, d.professionTrapDamage = 1, 5, 100
			}
			var events []Event
			b.strikeTogether([]*Fighter{a, last}, d.Slot, &events)
			first, end := joint2750(t, events, a.Slot, last.Slot, d.Slot)
			if first.Result != Vanished || first.Damage != 0 || first.PetDamage != 0 || first.HP != 3000 {
				t.Errorf("first nullified blow must add zero, leave target at 3000: %+v", first)
			}
			if d.HP != 3000 || d.rideHP() != max(0, tc.mountHP) || d.Vanish != 0 || end.HP != 3000 {
				t.Errorf("barrier consumption and target state: hp=%d ride=%d layers=%d final=%+v", d.HP, d.rideHP(), d.Vanish, end)
			}
			if tc.withTrap {
				if end.Result != Trapped || end.Damage != 51 || end.PetDamage != 50 || end.ActorHP != 2949 ||
					end.RideHP != 150 || end.Fall || last.HP != 2949 || last.rideHP() != 150 ||
					a.HP != 3000 || d.professionTrapTurns != 0 {
					t.Errorf("only last striker must spring and pay for the trap: event=%+v attacker=%d/%d lead=%d trapTurns=%d",
						end, last.HP, last.rideHP(), a.HP, d.professionTrapTurns)
				}
			} else if end.Result != Vanished || end.Damage != 0 || end.PetDamage != 0 || last.HP != 3000 || last.rideHP() != 200 {
				t.Errorf("second nullified blow and untouched attacker: %+v", end)
			}
		})
	}
}

func TestComboBarrierFirstStrike2750(t *testing.T) {
	t.Run("layer_only_no_accumulator_no_trap_consumption", func(t *testing.T) {
		b, a, _, d := scene2750(1, 2750, 200, 250)
		d.Vanish, d.professionTrapTurns, d.professionTrapDamage = 1, 5, 100
		var sum comboImpact
		e, _ := b.attackOnce(a, d, attackOpts{combined: &sum}, false)
		if e.Result != Vanished || e.Damage != 0 || e.PetDamage != 0 || sum.player != 0 || sum.pet != 0 ||
			d.HP != 3000 || d.rideHP() != 250 || d.Vanish != 0 || d.professionTrapTurns != 5 {
			t.Fatalf("first divergence: event=%+v accumulator=%+v hp=%d/%d layers=%d trapTurns=%d", e, sum, d.HP, d.rideHP(), d.Vanish, d.professionTrapTurns)
		}
	})
	t.Run("dead_shared_mount_still_falls", func(t *testing.T) {
		b, a, _, d := scene2750(1, 2750, 200, 250)
		pet := &Fighter{Slot: 15, Pet: true, MaxHP: 420}
		b.Add(pet)
		d.Ride.Fighter = pet
		d.Ride.ShareHP(pet)
		d.Vanish = 1
		var sum comboImpact
		e, _ := b.attackOnce(a, d, attackOpts{combined: &sum}, false)
		if e.Result != Vanished || !e.Fall || !d.Ride.Fell || d.HP != 3000 || d.rideHP() != 0 ||
			e.Damage != 0 || e.PetDamage != 0 || sum.player != 0 || sum.pet != 0 {
			t.Fatalf("zero barrier damage must still unseat the already-dead shared mount: %+v accumulator=%+v", e, sum)
		}
	})
	for _, tc := range []struct {
		name               string
		startRide, endRide int
		wantPetDamage      int
	}{
		{"effective_one_point_still_counts", 250, 249, 1},
		{"effective_one_point_unmounted", -1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, a, last, d := scene2750(1, 2750, 200, tc.startRide)
			mounted := tc.startRide >= 0
			if d.Def != 40 || d.riding() != mounted || (d.Ride != nil) != mounted || (mounted && d.Ride.Def != 40) {
				t.Fatalf("expected defender defense 40 and a live defense-40 mount only in the mounted case: defense=%d mount=%+v", d.Def, d.Ride)
			}
			checkHP := func(stage string, wantHP, wantRide int) {
				t.Helper()
				if d.HP != wantHP || d.rideHP() != wantRide || d.riding() != mounted ||
					a.HP != 3000 || a.Ride != nil || last.HP != 3000 || last.rideHP() != 200 || !last.riding() {
					t.Fatalf("%s: target=%d/%d mounted=%v, lead=%d/%d, tail=%d/%d mounted=%v; want target %d/%d mounted=%v and untouched attackers",
						stage, d.HP, d.rideHP(), d.riding(), a.HP, a.rideHP(), last.HP, last.rideHP(), last.riding(), wantHP, wantRide, mounted)
				}
			}
			checkHP("before add", 3000, max(0, tc.startRide))
			var sum comboImpact
			e := Event{Result: Normal}
			// GMSV BATTLE_DamageSubCale takes the pet remainder before
			// raising a positive blow's rider share to the one-point floor.
			sum.add(d, 1, &e)
			if e.Result != Normal || e.Damage != 1 || e.PetDamage != tc.wantPetDamage ||
				sum.player != 1 || sum.pet != tc.wantPetDamage || e.Fall {
				t.Fatalf("deferred effective 1-point hit: want player/pet 1/%d with no fall; event=%+v accumulator=%+v", tc.wantPetDamage, e, sum)
			}
			checkHP("after add, before apply", 3000, max(0, tc.startRide))
			sum.apply(a, d, &e)
			if e.Result != Normal || e.Damage != 1 || e.PetDamage != tc.wantPetDamage || e.HP != 2999 || e.RideHP != tc.endRide || e.Fall || e.Dead {
				t.Fatalf("settled effective 1-point hit: want damage 1/%d, hp 2999/%d with no fall or death; event=%+v", tc.wantPetDamage, tc.endRide, e)
			}
			checkHP("after apply", 2999, tc.endRide)
		})
	}
}

func TestComboFinalTrapSettlesRealPriorDamage2750(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		actorRide, targetRide         int
		wantDamage, wantPetDamage     int
		wantActorRide, wantTargetRide int
		wantActorFall, wantTargetFall bool
	}{
		{"C_both_keep_mount", 200, 250, 40, 41, 150, 209, false, false},
		{"C0_target_unmounted", 200, -1, 97, 0, 150, 0, false, false},
		{"D_only_target_falls", 200, 10, 40, 41, 150, 0, false, true},
		{"E_only_trapped_attacker_falls", 5, 250, 40, 41, 0, 209, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, a, last, d := scene2750(1, 2750, tc.actorRide, tc.targetRide)
			a.Weapon = data.ItemBow
			d.professionTrapTurns, d.professionTrapDamage = 5, 100
			if basicMelee(a, Command{Kind: Attack, Target: d.Slot}) {
				t.Fatal("internal control only: a bow must not qualify for a normal melee joint")
			}
			var events []Event
			b.strikeTogether([]*Fighter{a, last}, d.Slot, &events)
			first, end := joint2750(t, events, a.Slot, last.Slot, d.Slot)
			if first.Result != Normal || first.Damage != tc.wantDamage || first.PetDamage != tc.wantPetDamage || first.HP != 3000 {
				t.Errorf("first blow must be real and deferred: %+v", first)
			}
			if d.HP != 3000-tc.wantDamage || d.rideHP() != tc.wantTargetRide || (d.Ride != nil && d.Ride.Fell) != tc.wantTargetFall || end.HP != d.HP {
				t.Errorf("final blow must settle the prior sum once: target=%d/%d mount=%+v final=%+v", d.HP, d.rideHP(), d.Ride, end)
			}
			if end.Result != Trapped || end.Damage != 51 || end.PetDamage != 50 || end.ActorHP != 2949 ||
				last.HP != 2949 || last.rideHP() != tc.wantActorRide || last.Ride.Fell != tc.wantActorFall || d.professionTrapTurns != 0 {
				t.Errorf("trap must settle exactly once on the attacker: event=%+v attacker=%d/%d fall=%v trapTurns=%d",
					end, last.HP, last.rideHP(), last.Ride.Fell, d.professionTrapTurns)
			}
			if len(first.RideUpdates) != 0 {
				t.Errorf("deferred first blow must not report uncommitted damage: %+v", first.RideUpdates)
			}
			wantUpdates := []RideUpdate{{Slot: last.Slot, HP: tc.wantActorRide, Fell: tc.wantActorFall}}
			if tc.targetRide >= 0 {
				wantUpdates = append(wantUpdates, RideUpdate{Slot: d.Slot, HP: tc.wantTargetRide, Fell: tc.wantTargetFall})
			}
			if !slices.Equal(end.RideUpdates, wantUpdates) {
				t.Errorf("final trap ride updates by slot: got=%+v want=%+v", end.RideUpdates, wantUpdates)
			}
			if tc.wantTargetFall {
				// D: preserve the actual fighter states, legacy event fields and
				// attacker update. Removing only the target update must fail.
				missingTarget := end
				missingTarget.RideUpdates = slices.DeleteFunc(slices.Clone(end.RideUpdates), func(update RideUpdate) bool {
					return update.Slot == d.Slot
				})
				if slices.Equal(missingTarget.RideUpdates, wantUpdates) {
					t.Fatal("D: final trap accepted after removing only the target's zero/fell update")
				}
			}
			// The legacy fields must still describe only the trapped attacker.
			if end.RideHP != tc.wantActorRide || end.Fall != tc.wantActorFall {
				t.Errorf("trap event must retain attacker's ride/fall, got=%d/%v want=%d/%v: %+v",
					end.RideHP, end.Fall, tc.wantActorRide, tc.wantActorFall, end)
			}
		})
	}
}

func TestComboGuardAndTrapFromBattleCommands2750(t *testing.T) {
	for seed := uint64(1); seed <= 64; seed++ {
		b, a, last, d := scene2750(seed, 2750, 200, 250)
		// Same-side group guard (gamedata magic #425), and the trap owner
		// casts #47 on itself in the preceding turn using its learned rank.
		ally := fighter2750(11)
		ally.MP, d.MP = 100, 100
		ally.Quick, d.FixQuick = 1, 1 // Keep both melee actions adjacent even after mounted initiative.
		b.Add(ally)
		guard := &data.Magic{ID: 425, Name: "守护的精灵", Func: "MAGIC_MagicDef", Option: "无 turn 1"}
		trap := &data.ProfessionSkill{ID: 47, Name: "陷阱", Use: 1, MP: 20}
		use, ok := ProfessionUse(*trap, 10000)
		if !ok || !use.Self || !b.ValidProfessionTarget(d, d.Slot, use) || b.ValidProfessionTarget(d, ally.Slot, use) {
			t.Fatalf("invalid self-trap qualification: %+v", use)
		}
		d.MP -= use.MP // World prepares profession commands and charges before Resolve.
		b.Resolve(map[int]Command{
			ally.Slot: {Kind: Magic, Magic: guard, MP: 10, Target: 20 + ally.Side()},
			d.Slot:    {Kind: Profession, ProfessionSkill: trap, ProfessionRank: use.Rank, Target: d.Slot},
		})
		if d.Vanish != 1 || d.professionTrapTurns <= 0 || ally.MP != 90 || d.MP != 100-use.MP {
			t.Fatalf("setup turn must apply both real battle commands before any melee: guard=%d trap=%d MP=%d/%d",
				d.Vanish, d.professionTrapTurns, ally.MP, d.MP)
		}
		var group []Event
		for _, e := range b.Resolve(map[int]Command{
			a.Slot:    {Kind: Attack, Target: d.Slot},
			last.Slot: {Kind: Attack, Target: d.Slot},
		}) {
			if e.Kind == Attack && e.Joint > 0 {
				group = append(group, e)
			}
		}
		if len(group) == 0 { // No combo roll at this seed; no hit result is used to select seeds.
			continue
		}
		if len(group) != 2 || group[0].Actor+group[1].Actor != a.Slot+last.Slot {
			t.Fatalf("expected only the two ordinary melee attackers in the joint: %+v", group)
		}
		first, end := joint2750(t, group, group[0].Actor, group[1].Actor, d.Slot)
		if first.Result != Vanished || first.Damage != 0 || first.PetDamage != 0 || end.Result != Trapped ||
			d.HP != 3000 || d.rideHP() != 250 || d.Vanish != 0 || d.professionTrapTurns != 0 ||
			end.RideHP != b.F[end.Actor].rideHP() || end.ActorHP != b.F[end.Actor].HP || b.F[first.Actor].HP != 3000 {
			t.Fatalf("legal battle commands, seed %d: first=%+v final=%+v target=%d/%d layers=%d trap=%d",
				seed, first, end, d.HP, d.rideHP(), d.Vanish, d.professionTrapTurns)
		}
		return
	}
	t.Fatal("fixture produced no two-player melee combo across the fixed seed range")
}
