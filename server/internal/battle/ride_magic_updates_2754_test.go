package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

const (
	rideMagicOwner2754 = 10
	rideMagicPet2754   = 15
)

// The only identity difference is sharing the fighting pet's HP, as World
// does for matching pet slots. Both fixtures have identical public vitals.
func addMagicRider2754(b *Battle, slot, hp, maxHP int, shared bool) (owner, pet *Fighter) {
	owner = &Fighter{Slot: slot, Name: "owner", Player: true, Level: 20,
		HP: 800, MaxHP: 1000, MP: 100, MaxMP: 100, Def: 40, Quick: 10,
		Ride: &Mount{Name: "same pet", Level: 1, HP: hp, MaxHP: maxHP, Def: 40, Quick: 10}}
	pet = &Fighter{Slot: slot + 5, Name: "same pet", Pet: true, Level: 1, PetIndex: 2,
		HP: hp, MaxHP: maxHP, Def: 40, Quick: 10}
	b.Add(owner)
	b.Add(pet)
	if shared {
		owner.Ride.ShareHP(pet)
	}
	return owner, pet
}

func rideMagicFixture2754(shared bool, hp, maxHP int) (b *Battle, caster, owner, pet *Fighter) {
	b = New(rnd(12))
	caster = &Fighter{Slot: 0, Player: true, Level: 20, HP: 1000, MaxHP: 1000, MP: 100, MaxMP: 100,
		Atk: 160, Def: 40, Quick: 10, Mag: &MagicSkill{Lv: [4]int{100, 100, 100, 100}}}
	b.Add(caster)
	owner, pet = addMagicRider2754(b, rideMagicOwner2754, hp, maxHP, shared)
	// Caster at slot 0 uses the odd entry. For a single slot take only
	// the centre cell, so the pet cannot be reached via hitting the rider.
	b.AttMagics = make([]data.AttMagic, 2)
	b.AttMagics[1].Field[1][2] = true
	return b, caster, owner, pet
}

func castRideMagic2754(t *testing.T, b *Battle, caster *Fighter, target int, fn, opt string, events *[]Event) []Event {
	t.Helper()
	first, mp := len(*events), caster.MP
	b.act(caster, Command{Kind: Magic, Target: target, MP: 1,
		Magic: &data.Magic{Name: "ride regression", Func: fn, Option: opt, Idx: 0, Target: data.MagicTargetOther}}, events)
	if caster.MP != mp-1 {
		t.Fatalf("spell MP = %d, want %d", caster.MP, mp-1)
	}
	return (*events)[first:]
}

func requireRideMagicEvent2754(t *testing.T, events []Event, actor, target int, result Result) Event {
	t.Helper()
	if len(events) != 1 || events[0].Kind != Magic || events[0].Actor != actor ||
		events[0].Target != target || events[0].Result != result {
		t.Fatalf("expected one magic/%s %d -> %d, got %+v", result, actor, target, events)
	}
	return events[0]
}

func requireRideMagicUpdates2754(t *testing.T, e Event, want ...RideUpdate) {
	t.Helper()
	if !slices.Equal(e.RideUpdates, want) {
		t.Fatalf("%s/%s %d -> %d: ride updates %+v, want %+v", e.Kind, e.Result, e.Actor, e.Target, e.RideUpdates, want)
	}
}

func TestRideMagicPetDownThenAbsorb2754(t *testing.T) {
	for _, tc := range []struct {
		name   string
		shared bool
		wantHP int
	}{
		{"shared_pet", true, 0},
		{"distinct_same_name", false, 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, caster, owner, pet := rideMagicFixture2754(tc.shared, 60, 60)
			var events []Event
			hit := requireRideMagicEvent2754(t, castRideMagic2754(t, b, caster, pet.Slot,
				"MAGIC_AttMagic", "火|100|1", &events), caster.Slot, pet.Slot, MagicDamage)
			if !hit.Dead || hit.Damage < 60 || hit.HP != 0 || hit.Fall || pet.HP != 0 ||
				owner.HP != 800 || owner.Ride.effectiveHP() != tc.wantHP || owner.Ride.Fell {
				t.Fatalf("spell did not down only the battle pet: hit=%+v ride=%+v petHP=%d", hit, owner.Ride, pet.HP)
			}
			if tc.shared {
				requireRideMagicUpdates2754(t, hit, RideUpdate{Slot: rideMagicOwner2754, HP: 0, Fell: false})
			} else {
				requireRideMagicUpdates2754(t, hit)
			}
			b.syncSharedMounts(&events)
			if len(events) != 1 || owner.Ride.HP != tc.wantHP {
				t.Fatalf("action boundary changed the source attribution: events=%+v ride=%+v", events, owner.Ride)
			}

			owner.Absorb, owner.status[StSleep] = 1, 1 // sleeping target cannot dodge
			absorb, _ := b.attackOnce(caster, owner, attackOpts{}, false)
			if absorb.Result != Absorbed || absorb.Target != owner.Slot || absorb.Damage <= 0 ||
				absorb.HP != min(1000, 800+absorb.Damage) || owner.HP != absorb.HP || owner.Absorb != 0 ||
				absorb.Fall || owner.Ride.Fell || owner.Ride.HP != tc.wantHP || pet.HP != 0 {
				t.Fatalf("physical absorb must only heal the owner: hit=%+v ride=%+v", absorb, owner.Ride)
			}
			requireRideMagicUpdates2754(t, absorb)
			// Check the earlier source again after the later event.
			if tc.shared {
				requireRideMagicUpdates2754(t, events[0], RideUpdate{Slot: rideMagicOwner2754, HP: 0, Fell: false})
			}
		})
	}
}
