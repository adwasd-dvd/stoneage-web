package battle

import (
	"encoding/json"
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestNonJointRideUpdates2754(t *testing.T) {
	t.Run("down_absorb_is_not_a_revive", func(t *testing.T) {
		b, attacker, owner, pet := rideAttackFixture2754(0)
		pet.Absorb = 1
		skill := &data.Skill{ID: 639, Name: "埋葬", Func: "PETSKILL_AntInter", Target: 10}
		cmd := b.setup(attacker, Command{Kind: Attack, Target: pet.Slot, Skill: skill})
		if cmd.Skill != skill {
			t.Fatal("fixture did not enter Ant Burial")
		}
		wear := 0
		b.OnHit = func(a, d *Fighter, damage int) {
			if a != attacker || d != pet || damage != 1 {
				t.Errorf("unexpected Ant Burial equipment wear: %d -> %d damage=%d", a.Slot, d.Slot, damage)
			}
			wear++
		}
		var events []Event
		b.skillAttack(attacker, cmd, &events)
		if len(events) != 1 {
			t.Fatalf("expected one warded hit, got %+v", events)
		}
		hit := events[0]
		m := owner.Ride
		if hit.Kind != Attack || hit.Actor != attacker.Slot || hit.Target != pet.Slot || hit.Guardian >= 0 ||
			hit.Result != Absorbed || hit.HP != 0 || hit.Damage != 0 || hit.Fly != 0 || wear != 1 ||
			pet.Absorb != 0 || pet.absorbedWhileDown <= 0 || pet.HP != 0 || pet.Alive() || pet.Escaped ||
			m.Fighter != pet || m.HP != 0 || m.synced != 0 || m.unseen != 0 || m.Fell {
			t.Fatalf("fixture did not absorb and remain down: hit=%+v petHP=%d stored=%d mount=%+v", hit, pet.HP, pet.absorbedWhileDown, m)
		}
		requireBattleRideUpdates2754(t, hit)
		b.syncSharedMounts(&events)
		if len(events) != 1 || m.HP != 0 || m.Fell || pet.HP != 0 {
			t.Fatalf("sync changed the outcome of the downed absorption: events=%+v mount=%+v", events, m)
		}
	})

	t.Run("live_pet_hit_is_a_rider_update", func(t *testing.T) {
		const start = 640
		b, attacker, owner, pet := rideAttackFixture2754(start)
		pet.status[StSleep] = 1 // a real physical hit, without a dodge roll deciding the branch
		hit, _ := b.attackOnce(attacker, pet, attackOpts{}, false)
		m := owner.Ride
		if hit.Target != pet.Slot || hit.Dead || hit.Fall || hit.PetDamage != 0 ||
			hit.Damage <= 0 || hit.HP != start-hit.Damage || hit.HP != pet.HP ||
			pet.HP <= 0 || m.Fighter != pet || m.HP != start || m.synced != start || m.unseen != 0 || m.Fell {
			t.Fatalf("fixture did not leave a live, unsynced battle-pet loss: hit=%+v mount=%+v", hit, m)
		}
		want := rideAttackValue2754{Slot: owner.Slot, HP: hit.HP}
		events := []Event{hit}
		b.syncSharedMounts(&events)
		if len(events) != 1 || m.HP != hit.HP || m.synced != hit.HP || m.unseen != 0 {
			t.Fatalf("a pet-side hit was broadcast again by sync: events=%+v mount=%+v", events, m)
		}
		pet.HP = 0
		b.syncSharedMounts(&events)
		if m.HP != 0 {
			t.Fatal("fixture did not reach a different later value")
		}
		requireBattleRideUpdates2754(t, events[0], want)
	})

	t.Run("live_absorb_still_updates", func(t *testing.T) {
		const start = 400
		b, attacker, owner, pet := rideAttackFixture2754(start)
		pet.status[StSleep], pet.Absorb = 1, 1
		hit, _ := b.attackOnce(attacker, pet, attackOpts{}, false)
		if hit.Target != pet.Slot || hit.Result != Absorbed || hit.Damage <= 0 || pet.Absorb != 0 ||
			hit.HP != min(pet.MaxHP, start+hit.Damage) || hit.HP != pet.HP || pet.HP <= start ||
			owner.Ride.HP != start || owner.Ride.synced != start || owner.Ride.Fell {
			t.Fatalf("fixture did not absorb on a live shared pet: hit=%+v mount=%+v", hit, owner.Ride)
		}
		requireBattleRideUpdates2754(t, hit, rideAttackValue2754{Slot: owner.Slot, HP: hit.HP})
	})

	t.Run("unrelated_hit_does_not_sync_or_consume_pending_loss", func(t *testing.T) {
		b, attacker, owner, pet := rideAttackFixture2754(100)
		other := &Fighter{Slot: owner.Slot + 1, Player: true, Level: 60, Def: 40, Quick: 1, HP: 800, MaxHP: 800}
		b.Add(other)
		other.status[StSleep] = 1
		// A prior mount-side change and earlier unshown damage have not yet
		// reached syncSharedMounts. The unrelated hit must not touch either.
		m := owner.Ride
		m.HP, m.unseen = 75, 3
		hit, _ := b.attackOnce(attacker, other, attackOpts{}, false)
		if hit.Target != other.Slot || hit.Damage <= 0 || hit.HP != other.HP {
			t.Fatalf("fixture missed the unrelated target: %+v", hit)
		}
		if m.HP != 75 || pet.HP != 100 || m.synced != 100 || m.unseen != 3 || b.sharedSeen != 0 {
			t.Fatalf("sampling mutated the pending shared loss: mount=%+v petHP=%d sharedSeen=%d", m, pet.HP, b.sharedSeen)
		}
		requireBattleRideUpdates2754(t, hit)
		events := []Event{hit}
		b.syncSharedMounts(&events)
		if len(events) != 2 || events[1].Actor != pet.Slot || events[1].Kind != Poison ||
			events[1].Target != -1 || events[1].HP != 75 || events[1].Damage != 28 || events[1].Dead ||
			m.HP != 75 || pet.HP != 75 || m.synced != 75 || m.unseen != 0 || b.sharedSeen != 2 {
			t.Fatalf("ordinary sync did not show exactly the pending loss: events=%+v mount=%+v", events, m)
		}
		requireBattleRideUpdates2754(t, events[1])
		b.syncSharedMounts(&events)
		if len(events) != 2 || b.sharedSeen != 2 {
			t.Fatalf("shared pet loss was sent twice: %+v", events)
		}
	})
}

func rideAttackFixture2754(hp int) (*Battle, *Fighter, *Fighter, *Fighter) {
	b := New(rnd(12))
	attacker := &Fighter{Slot: 5, Pet: true, Level: 60, Atk: 160, Quick: 1, HP: 800, MaxHP: 800}
	owner := &Fighter{Slot: 10, Player: true, Level: 60, Def: 40, Quick: 1, HP: 800, MaxHP: 800,
		Ride: &Mount{HP: hp, MaxHP: 800, Def: 40, Quick: 1}}
	pet := &Fighter{Slot: 15, Pet: true, PetIndex: 2, Level: 60, Def: 40, Quick: 1, HP: hp, MaxHP: 800}
	for _, f := range []*Fighter{attacker, owner, pet} {
		b.Add(f)
	}
	owner.Ride.ShareHP(pet)
	return b, attacker, owner, pet
}

type rideAttackValue2754 struct {
	Slot, HP int
	Fell     bool
}

// Inspect metadata without depending on the new Event field at compile time:
// this test also builds on the parent, where the positive cases lack metadata.
// World tests separately assert the exact outbound field names and presence.
func requireBattleRideUpdates2754(t *testing.T, hit Event, want ...rideAttackValue2754) {
	t.Helper()
	raw, err := json.Marshal(hit)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ RideUpdates []rideAttackValue2754 }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.RideUpdates, want) {
		t.Fatalf("event %s/%s %d -> %d: ride updates %+v, want %+v", hit.Kind, hit.Result, hit.Actor, hit.Target, got.RideUpdates, want)
	}
}
