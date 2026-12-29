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

func TestRideMagicRiderDamage2754(t *testing.T) {
	for _, link := range []struct {
		name   string
		shared bool
	}{{"shared_pet", true}, {"distinct_same_name", false}} {
		t.Run(link.name, func(t *testing.T) {
			for _, tc := range []struct {
				name, opt string
				fell      bool
			}{{"partial_split", "火|20|1", false}, {"exhausts_mount", "火|100|1", true}} {
				t.Run(tc.name, func(t *testing.T) {
					b, caster, owner, pet := rideMagicFixture2754(link.shared, 60, 60)
					var events []Event
					e := requireRideMagicEvent2754(t, castRideMagic2754(t, b, caster, owner.Slot,
						"MAGIC_AttMagic", tc.opt, &events), caster.Slot, owner.Slot, MagicDamage)
					// The neutral owner and mount split equally (within one point).
					wantHP := max(0, 60-e.PetDamage)
					wantPet := 60
					if link.shared {
						wantPet = wantHP
					}
					if e.Damage <= 0 || e.PetDamage < e.Damage || e.PetDamage > e.Damage+1 || (wantHP == 0) != tc.fell ||
						e.RideHP != wantHP || owner.Ride.HP != wantHP || e.Fall != tc.fell || owner.Ride.Fell != tc.fell ||
						e.HP != 800-e.Damage || owner.HP != e.HP || pet.HP != wantPet || e.Dead {
						t.Fatalf("spell split or legacy fields changed: hit=%+v petHP=%d mount=%+v", e, pet.HP, owner.Ride)
					}
					requireRideMagicUpdates2754(t, e, RideUpdate{Slot: owner.Slot, HP: wantHP, Fell: tc.fell})
					b.syncSharedMounts(&events)
					if link.shared {
						if len(events) != 2 || events[1].Kind != Poison || events[1].Actor != pet.Slot ||
							events[1].Damage != 60-wantHP || events[1].HP != wantHP || events[1].Dead != tc.fell {
							t.Fatalf("missing original battle-pet-side sync: %+v", events)
						}
						requireRideMagicUpdates2754(t, events[1])
					} else if len(events) != 1 {
						t.Fatalf("independent pet received shared damage: %+v", events)
					}
				})
			}
		})
	}

	for _, tc := range []struct {
		name, opt  string
		hp, luck   int
		result     Result
		wantDamage bool
	}{
		{"already_down_stays_mounted", "火|20|1", 0, 0, MagicDamage, true},
		{"dodge", "火|100|1", 60, 34, Dodge, false},
		{"zero_damage", "火|0|1", 60, 0, MagicDamage, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, caster, owner, pet := rideMagicFixture2754(true, tc.hp, 60)
			owner.Luck = tc.luck
			var events []Event
			e := requireRideMagicEvent2754(t, castRideMagic2754(t, b, caster, owner.Slot,
				"MAGIC_AttMagic", tc.opt, &events), caster.Slot, owner.Slot, tc.result)
			if (e.Damage > 0) != tc.wantDamage || e.PetDamage != 0 || e.Fall || owner.Ride.Fell ||
				e.HP != 800-e.Damage || owner.HP != e.HP || owner.Ride.HP != tc.hp || pet.HP != tc.hp || !owner.mounted() {
				t.Fatalf("non-splitting impact changed the ride: hit=%+v ride=%+v petHP=%d", e, owner.Ride, pet.HP)
			}
			requireRideMagicUpdates2754(t, e)
		})
	}
}

func TestRideMagicRecovery2754(t *testing.T) {
	for _, tc := range []struct {
		name   string
		shared bool
	}{{"shared_pet", true}, {"distinct_same_name", false}} {
		t.Run(tc.name, func(t *testing.T) {
			b, _, owner, pet := rideMagicFixture2754(tc.shared, 60, 90)
			var events []Event
			heal := func(target *Fighter, fn, opt string) Event {
				return requireRideMagicEvent2754(t, castRideMagic2754(t, b, owner, target.Slot,
					fn, opt, &events), owner.Slot, target.Slot, MagicHeal)
			}
			e := heal(pet, "MAGIC_OtherRecovery", "100")
			want := 60
			if tc.shared {
				want = 90
			}
			if e.HP != 90 || e.Damage != 30 || e.PetDamage != 0 || pet.HP != 90 ||
				owner.Ride.effectiveHP() != want || owner.Ride.Fell {
				t.Fatalf("heal did not fill the battle pet alone: %+v ride=%+v", e, owner.Ride)
			}
			if tc.shared {
				requireRideMagicUpdates2754(t, e, RideUpdate{Slot: owner.Slot, HP: 90})
			} else {
				requireRideMagicUpdates2754(t, e)
			}
			b.syncSharedMounts(&events)
			if len(events) != 1 || owner.Ride.HP != want {
				t.Fatalf("heal replayed during action-boundary sync: %+v", events)
			}
			full := heal(pet, "MAGIC_OtherRecovery", "100")
			if full.Damage != 0 || full.HP != 90 {
				t.Fatalf("full pet was not a no-op: %+v", full)
			}
			requireRideMagicUpdates2754(t, full)

			atOwner := heal(owner, "MAGIC_Recovery", "300")
			if atOwner.HP != 1000 || atOwner.Damage != 200 || atOwner.PetDamage != 90-want ||
				atOwner.RideHP != 90 || owner.Ride.HP != 90 || owner.Ride.Fell {
				t.Fatalf("owner heal did not use the existing split: %+v ride=%+v", atOwner, owner.Ride)
			}
			if tc.shared {
				requireRideMagicUpdates2754(t, atOwner)
			} else {
				requireRideMagicUpdates2754(t, atOwner, RideUpdate{Slot: owner.Slot, HP: 90})
			}
		})
	}

	t.Run("healing_rider_also_changes_live_shared_pet", func(t *testing.T) {
		b, _, owner, pet := rideMagicFixture2754(true, 60, 90)
		var events []Event
		e := requireRideMagicEvent2754(t, castRideMagic2754(t, b, owner, owner.Slot,
			"MAGIC_Recovery", "300", &events), owner.Slot, owner.Slot, MagicHeal)
		if e.HP != 1000 || e.Damage != 200 || e.PetDamage != 30 || e.RideHP != 90 || pet.HP != 90 || owner.Ride.Fell {
			t.Fatalf("owner heal did not refill both parts of a live ride: %+v ride=%+v petHP=%d", e, owner.Ride, pet.HP)
		}
		requireRideMagicUpdates2754(t, e, RideUpdate{Slot: owner.Slot, HP: 90})
	})

	t.Run("rider_still_up_on_zero_hp_pet", func(t *testing.T) {
		b, _, owner, pet := rideMagicFixture2754(true, 0, 60)
		var events []Event
		e := requireRideMagicEvent2754(t, castRideMagic2754(t, b, owner, owner.Slot,
			"MAGIC_Recovery", "300", &events), owner.Slot, owner.Slot, MagicHeal)
		if e.Damage != 200 || e.PetDamage != 0 || pet.HP != 0 || owner.Ride.HP != 0 || owner.Ride.Fell || !owner.mounted() {
			t.Fatalf("ordinary recovery must not resurrect the mount: %+v ride=%+v", e, owner.Ride)
		}
		requireRideMagicUpdates2754(t, e)
	})
}

func TestRideMagicRevive2754(t *testing.T) {
	for _, tc := range []struct {
		name         string
		shared, fell bool
		downTarget   int
	}{
		{"up_on_shared_pet", true, false, rideMagicPet2754},
		{"distinct_same_name", false, false, rideMagicPet2754},
		{"fell_then_revive_then_heal_owner", true, true, rideMagicOwner2754},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, caster, owner, pet := rideMagicFixture2754(tc.shared, 60, 60)
			b.PvP = true // genuine pet revival remains legal in PvP
			var events []Event
			down := requireRideMagicEvent2754(t, castRideMagic2754(t, b, caster, tc.downTarget,
				"MAGIC_AttMagic", "火|100|1", &events), caster.Slot, tc.downTarget, MagicDamage)
			b.syncSharedMounts(&events)
			if down.Fall != tc.fell || owner.Ride.Fell != tc.fell || pet.HP != 0 ||
				owner.mounted() == tc.fell {
				t.Fatalf("incorrect pre-revive fall state: down=%+v ride=%+v petHP=%d", down, owner.Ride, pet.HP)
			}
			if tc.shared {
				requireRideMagicUpdates2754(t, down, RideUpdate{Slot: owner.Slot, HP: 0, Fell: tc.fell})
			} else {
				requireRideMagicUpdates2754(t, down)
			}
			revive := requireRideMagicEvent2754(t, castRideMagic2754(t, b, owner, pet.Slot,
				"MAGIC_Ressurect", "0", &events), owner.Slot, pet.Slot, MagicRevive)
			if revive.HP != 60 || revive.Damage != 60 || pet.HP != 60 || revive.Dead || revive.Fall ||
				owner.Ride.effectiveHP() != 60 || owner.Ride.Fell != tc.fell {
				t.Fatalf("revive changed the fall state or missed the pet: %+v ride=%+v", revive, owner.Ride)
			}
			if tc.shared {
				requireRideMagicUpdates2754(t, revive, RideUpdate{Slot: owner.Slot, HP: 60, Fell: tc.fell})
			} else {
				requireRideMagicUpdates2754(t, revive)
			}
			length := len(events)
			b.syncSharedMounts(&events)
			if len(events) != length || owner.Ride.HP != 60 || owner.mounted() == tc.fell {
				t.Fatalf("pet revival replayed or returned owner to saddle: %+v ride=%+v", events, owner.Ride)
			}
			before := owner.HP
			heal := requireRideMagicEvent2754(t, castRideMagic2754(t, b, owner, owner.Slot,
				"MAGIC_Recovery", "500", &events), owner.Slot, owner.Slot, MagicHeal)
			if heal.HP != 1000 || heal.Damage != 1000-before || heal.PetDamage != 0 || heal.RideHP != 60 ||
				pet.HP != 60 || owner.Ride.HP != 60 || owner.Ride.Fell != tc.fell || owner.mounted() == tc.fell {
				t.Fatalf("owner heal changed the positive-HP ride state: %+v ride=%+v", heal, owner.Ride)
			}
			requireRideMagicUpdates2754(t, heal)
		})
	}
}

func TestRideMagicMultiTarget2754(t *testing.T) {
	for _, tc := range []struct {
		name, opt string
		fell      bool
	}{{"distinct_state_per_impact", "火|20|1", false}, {"no_repeated_rider_update", "火|100|1", true}} {
		t.Run(tc.name, func(t *testing.T) {
			b, caster, owner, pet := rideMagicFixture2754(true, 60, 60)
			b.AttMagics[1].Field[0][2] = true // enemy side: rider row first, pet row second
			var events []Event
			hits := castRideMagic2754(t, b, caster, 21, "MAGIC_AttMagic", tc.opt, &events)
			if len(hits) != 2 || !hits[0].Combo || hits[1].Combo {
				t.Fatalf("expected one ordered two-target spell: %+v", hits)
			}
			ownerHit := requireRideMagicEvent2754(t, hits[:1], caster.Slot, owner.Slot, MagicDamage)
			petHit := requireRideMagicEvent2754(t, hits[1:], caster.Slot, pet.Slot, MagicDamage)
			wantHP := max(0, 60-ownerHit.PetDamage)
			if ownerHit.PetDamage <= 0 || ownerHit.Damage <= 0 || ownerHit.RideHP != wantHP ||
				(wantHP == 0) != tc.fell || ownerHit.Fall != tc.fell || petHit.Damage <= 0 ||
				!petHit.Dead || petHit.HP != 0 || petHit.Fall || owner.Ride.Fell != tc.fell || pet.HP != 0 {
				t.Fatalf("two-target spell did not produce its expected state sequence: %+v", hits)
			}
			requireRideMagicUpdates2754(t, ownerHit, RideUpdate{Slot: owner.Slot, HP: wantHP, Fell: tc.fell})
			if tc.fell {
				requireRideMagicUpdates2754(t, petHit)
			} else {
				requireRideMagicUpdates2754(t, petHit, RideUpdate{Slot: owner.Slot, HP: 0, Fell: false})
			}
			b.syncSharedMounts(&events)
			if len(events) != 2 || owner.Ride.HP != 0 {
				t.Fatalf("pet down was broadcast again at the action boundary: %+v", events)
			}
		})
	}

	for _, tc := range []struct {
		name, fn, opt string
		hp, maxHP     int
		result        Result
	}{
		{"heals_each_pet_in_order", "MAGIC_Recovery", "100", 60, 90, MagicHeal},
		{"revives_each_pet_in_order", "MAGIC_ResAndDef", "0 吸 turn 1", 0, 60, MagicRevive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _, owner, pet := rideMagicFixture2754(true, tc.hp, tc.maxHP)
			other, otherPet := addMagicRider2754(b, rideMagicOwner2754+1, tc.hp, tc.maxHP, true)
			var events []Event
			hits := castRideMagic2754(t, b, owner, 24, tc.fn, tc.opt, &events)
			if len(hits) != 2 || !hits[0].Combo || hits[1].Combo {
				t.Fatalf("expected one ordered two-pet spell: %+v", hits)
			}
			first := requireRideMagicEvent2754(t, hits[:1], owner.Slot, pet.Slot, tc.result)
			second := requireRideMagicEvent2754(t, hits[1:], owner.Slot, otherPet.Slot, tc.result)
			if first.HP != tc.maxHP || second.HP != tc.maxHP || first.Damage != tc.maxHP-tc.hp ||
				second.Damage != tc.maxHP-tc.hp || owner.Ride.effectiveHP() != tc.maxHP || other.Ride.effectiveHP() != tc.maxHP {
				t.Fatalf("two-pet spell restored wrong vitals: %+v", hits)
			}
			if tc.result == MagicRevive && (pet.Absorb != 1 || otherPet.Absorb != 1) {
				t.Fatal("revive with absorb lost its original barrier effect")
			}
			requireRideMagicUpdates2754(t, first, RideUpdate{Slot: owner.Slot, HP: tc.maxHP})
			requireRideMagicUpdates2754(t, second, RideUpdate{Slot: other.Slot, HP: tc.maxHP})
		})
	}
}
