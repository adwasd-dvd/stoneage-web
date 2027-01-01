package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestRideMagicRevivalItems2754(t *testing.T) {
	for _, tc := range []struct {
		name, fn, arg string
		fell          bool
		absorb        int
	}{
		{"plain_pet_down", "ITEM_useRessurect", "0", false, 0},
		{"plain_true_fall", "ITEM_useRessurect", "0", true, 0},
		{"barrier_pet_down", "ITEM_ResAndDef", "0 吸 turn 2", false, 2},
		{"barrier_true_fall", "ITEM_ResAndDef", "0 吸 turn 2", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, caster, owner, pet := rideMagicFixture2754(true, 60, 60)
			b.PvP = true // A player duel still permits revival of a pet.
			target := pet.Slot
			if tc.fell {
				target = owner.Slot
			}
			var events []Event
			down := requireRideMagicEvent2754(t, castRideMagic2754(t, b, caster, target,
				"MAGIC_AttMagic", "火|100|1", &events), caster.Slot, target, MagicDamage)
			b.syncSharedMounts(&events)
			if down.Fall != tc.fell || !owner.Alive() || pet.HP != 0 || owner.Ride.HP != 0 ||
				owner.Ride.Fell != tc.fell || pet.Absorb != 0 || owner.Absorb != 0 {
				t.Fatalf("wrong pre-item state: hit=%+v ride=%+v pet=%+v", down, owner.Ride, pet)
			}
			requireRideMagicUpdates2754(t, down, RideUpdate{Slot: owner.Slot, HP: 0, Fell: tc.fell})

			first, hp, mp := len(events), owner.HP, owner.MP
			const itemName = "revival regression item"
			b.act(owner, Command{Kind: UseItem, Target: pet.Slot, ItemFunc: tc.fn, ItemArg: tc.arg, ItemName: itemName}, &events)
			itemEvents := events[first:]
			wantCount := 1
			if tc.absorb != 0 {
				wantCount = 2
			}
			if len(itemEvents) != wantCount {
				t.Fatalf("%s: got %d item events, want %d: %+v", tc.fn, len(itemEvents), wantCount, itemEvents)
			}
			revive := requireRideMagicEvent2754(t, itemEvents[:1], owner.Slot, pet.Slot, MagicRevive)
			if revive.Skill != itemName || revive.Effect != sprRevive3 || revive.HP != 60 || revive.Damage != 60 ||
				revive.Dead || revive.Fall || revive.ActorMP != mp || !revive.Consume || revive.ConsumeAll ||
				revive.Combo != (wantCount == 2) {
				t.Fatalf("wrong revive or consumption event: %+v", revive)
			}
			requireRideMagicUpdates2754(t, revive, RideUpdate{Slot: owner.Slot, HP: 60, Fell: tc.fell})
			if wantCount == 2 {
				barrier := itemEvents[1]
				if barrier.Kind != UseItem || barrier.Result != MagicHit || barrier.Actor != owner.Slot ||
					barrier.Target != pet.Slot || barrier.Skill != itemName || barrier.Effect != sprMagicDef ||
					barrier.HP != 60 || barrier.Damage != 0 || barrier.Dead || barrier.Fall || barrier.ActorMP != mp ||
					barrier.Consume || barrier.ConsumeAll || barrier.Combo {
					t.Fatalf("wrong barrier or duplicate consumption: %+v", barrier)
				}
				requireRideMagicUpdates2754(t, barrier)
			}
			b.syncSharedMounts(&events)
			if len(events) != first+wantCount || owner.HP != hp || owner.MP != mp || pet.HP != 60 ||
				owner.Ride.HP != 60 || owner.Ride.Fell != tc.fell || owner.mounted() != !tc.fell ||
				pet.Absorb != tc.absorb || pet.Reflect != 0 || pet.Vanish != 0 || owner.Absorb != 0 {
				t.Fatalf("item replayed or changed the source state: events=%+v ride=%+v pet=%+v", events[first:], owner.Ride, pet)
			}
		})
	}
}

func TestRideMagicPetFirstSide2754(t *testing.T) {
	b := New(rnd(12))
	owner, pet := addMagicRider2754(b, 0, 60, 60, true)
	caster := &Fighter{Slot: 10, Player: true, Level: 20, HP: 1000, MaxHP: 1000, MP: 100, MaxMP: 100,
		Mag: &MagicSkill{Lv: [4]int{100, 100, 100, 100}}}
	b.Add(caster)
	// Slot 10 selects the even entry. The centre cells of the two rows
	// on the 0–9 side hold pet 5 first and owner 0 second.
	b.AttMagics = make([]data.AttMagic, 2)
	b.AttMagics[0].Field[0][2] = true
	b.AttMagics[0].Field[1][2] = true
	var events []Event
	b.act(caster, Command{Kind: Magic, Target: 20, MP: 1,
		Magic: &data.Magic{Name: "pet first", Func: "MAGIC_AttMagic", Option: "火|100|1", Idx: 0,
			Target: data.MagicTargetWholeOtherSide}}, &events)
	if len(events) != 2 || !events[0].Combo || events[1].Combo || caster.MP != 99 {
		t.Fatalf("expected exactly two ordered impacts and one MP charge, got MP=%d events=%+v", caster.MP, events)
	}
	petHit := requireRideMagicEvent2754(t, events[:1], 10, 5, MagicDamage)
	ownerHit := requireRideMagicEvent2754(t, events[1:], 10, 0, MagicDamage)
	if !petHit.Dead || petHit.HP != 0 || petHit.Damage < 60 || petHit.PetDamage != 0 || petHit.Fall {
		t.Fatalf("first impact did not down the pet directly: %+v", petHit)
	}
	requireRideMagicUpdates2754(t, petHit, RideUpdate{Slot: 0, HP: 0, Fell: false})
	if ownerHit.Dead || ownerHit.Damage <= 0 || ownerHit.HP != 800-ownerHit.Damage || ownerHit.PetDamage != 0 ||
		ownerHit.RideHP != 0 || ownerHit.Fall {
		t.Fatalf("second impact did not damage the owner alone: %+v", ownerHit)
	}
	requireRideMagicUpdates2754(t, ownerHit)
	b.syncSharedMounts(&events)
	if len(events) != 2 || pet.HP != 0 || owner.HP != ownerHit.HP || owner.Ride.HP != 0 ||
		owner.Ride.Fell || !owner.mounted() {
		t.Fatalf("action boundary repeated the change or dropped the rider: %+v ride=%+v", events, owner.Ride)
	}
}
