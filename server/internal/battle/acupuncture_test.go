package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeAcupuncture(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[622]
	if skill == nil || skill.Func != "PETSKILL_Acupuncture" || skill.Field != 1 || skill.Target != 0 {
		t.Fatal("missing original Acupuncture skill and its self target")
	}
	b := New(rnd(17))
	attacker := &Fighter{Slot: SideOffset, Level: 50, HP: 1200, MaxHP: 1200, Atk: 220, Def: 30, Quick: 1,
		Weapon: data.ItemBow}
	pet := &Fighter{Slot: 5, Pet: true, Level: 50, HP: 1800, MaxHP: 1800, Def: 40, Quick: 1}
	b.Add(attacker)
	b.Add(pet)
	var events []Event
	command := b.setup(pet, Command{Kind: Attack, Target: pet.Slot, Skill: skill})
	if pet.acupuncture {
		t.Fatal("needle skin must begin at the action, after command selection")
	}
	b.act(pet, command, &events)
	if !pet.acupuncture || len(events) != 1 || events[0].Kind != NeedleCoat {
		t.Fatalf("incorrect needle skin action: %+v", events)
	}
	hit, _ := b.attackOnce(attacker, pet, attackOpts{}, false)
	if hit.Shoot != 1 || hit.Damage <= 0 || hit.Recoil != nil || !pet.acupuncture || attacker.HP != 1200 {
		t.Fatalf("a bow hit must bypass needle skin: %+v", hit)
	}
	attacker.Weapon = -1
	pet.Vanish = 1
	blocked, _ := b.attackOnce(attacker, pet, attackOpts{}, false)
	if blocked.Result != Vanished || !pet.acupuncture || blocked.Recoil != nil {
		t.Fatalf("a protecting spirit must take priority: %+v", blocked)
	}
	before := pet.HP
	pet.HP = 1
	spared, _ := b.attackOnce(attacker, pet, attackOpts{mercy: true}, false)
	if spared.Damage != 0 || !pet.acupuncture || spared.Recoil != nil {
		t.Fatalf("a zero-damage hit must leave the reaction armed: %+v", spared)
	}
	pet.HP = before
	hit, counter := b.attackOnce(attacker, pet, attackOpts{}, false)
	if hit.Recoil == nil || hit.Damage%2 != 0 || counter || pet.acupuncture ||
		hit.Recoil.Damage != hit.Damage/2 || hit.HP != before-hit.Damage || hit.ActorHP != 1200-hit.Recoil.Damage {
		t.Fatalf("incorrect native melee recoil: %+v", hit)
	}
	followUp, _ := b.attackOnce(attacker, pet, attackOpts{}, false)
	if followUp.Recoil != nil {
		t.Fatal("a consumed needle skin still reflected the next hit")
	}
	b.act(pet, command, &events)
	if !pet.acupuncture {
		t.Fatal("needle skin did not rearm before checking battle reentry")
	}
	next := New(rnd(17))
	next.Add(pet)
	if pet.acupuncture {
		t.Fatal("a new battle inherited the previous needle skin")
	}
}

func TestNativeAcupunctureCanDefeatBothCombatants(t *testing.T) {
	b := New(rnd(17))
	b.ShareExp = true
	owner := &Fighter{Slot: 0, Player: true, HP: 1000, MaxHP: 1000, Level: 50}
	pet := &Fighter{Slot: 5, Pet: true, HP: 1, MaxHP: 1000, Level: 50, Quick: 1}
	attacker := &Fighter{Slot: SideOffset, HP: 20, MaxHP: 1000, Level: 50, Atk: 200, Quick: 1, Exp: 3000}
	for _, f := range []*Fighter{owner, pet, attacker} {
		b.Add(f)
	}
	pet.acupuncture = true
	hit, _ := b.attackOnce(attacker, pet, attackOpts{}, false)
	b.settleActionRewards(attacker, nil)
	if !hit.Dead || hit.Recoil == nil || !hit.Recoil.Dead || pet.KilledBy != attacker.Slot ||
		attacker.KilledBy != pet.Slot || owner.SharedExp <= 0 {
		t.Fatalf("incorrect simultaneous defeat or PvE experience: %+v", hit)
	}
}

func TestNativeAcupunctureMountedRecoil(t *testing.T) {
	source := &Fighter{Slot: 5, Pet: true}
	f := &Fighter{Slot: SideOffset, Player: true, HP: 19, MaxHP: 100, Def: 30,
		Ride: &Mount{HP: 8, MaxHP: 100, Def: 70}}
	// In the reference, 52 splits into 37 and 16, then 37 rounds to 38.
	// Both mount and rider are therefore damaged for 19 and 8 respectively.
	recoil := f.needleRecoil(source, 52)
	if recoil.Damage != 19 || recoil.PetDamage != 8 || recoil.RideHP != 0 || !recoil.Fall || !recoil.Dead ||
		f.HP != 0 || f.Ride.HP != 0 || f.KilledBy != source.Slot || f.Flown {
		t.Fatalf("wrong rider and mount result: %+v", recoil)
	}
}

func TestNativeAcupunctureSeparatesBothMountedSides(t *testing.T) {
	b := New(rnd(17))
	a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 1000, MaxHP: 1000, Atk: 220, Def: 30, Quick: 1,
		Ride: &Mount{HP: 600, MaxHP: 600, Def: 70}}
	d := &Fighter{Slot: SideOffset, Player: true, Level: 50, HP: 1500, MaxHP: 1500, Def: 80, Quick: 1,
		Ride: &Mount{HP: 800, MaxHP: 800, Def: 20}}
	b.Add(a)
	b.Add(d)
	d.acupuncture = true
	hit, _ := b.attackOnce(a, d, attackOpts{}, false)
	if hit.Recoil == nil || hit.Damage <= 0 || hit.PetDamage <= hit.Damage || hit.Damage%2 != 0 ||
		hit.PetDamage%2 != 0 || hit.HP != 1500-hit.Damage || hit.RideHP != 800-hit.PetDamage ||
		hit.Recoil.PetDamage <= 0 || hit.Recoil.Damage <= hit.Recoil.PetDamage ||
		hit.ActorHP != 1000-hit.Recoil.Damage || hit.Recoil.RideHP != 600-hit.Recoil.PetDamage {
		t.Fatalf("damage and remaining health must be separate for both riders and mounts: %+v, recoil %+v", hit, hit.Recoil)
	}
}

func TestNativeAcupunctureSummonDoesNotHurtSummoner(t *testing.T) {
	for _, physical := range []bool{true, false} {
		b := New(rnd(17))
		a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 1000, MaxHP: 1000, Atk: 220, Quick: 1}
		d := &Fighter{Slot: SideOffset, Pet: true, Level: 50, HP: 1500, MaxHP: 1500, Def: 40, Quick: 1}
		b.Add(a)
		b.Add(d)
		d.acupuncture = true
		hit, _ := b.attackOnce(a, d, attackOpts{summon: true, summonPhysical: physical}, false)
		wantArmed := !physical
		if hit.Damage <= 0 || hit.Recoil != nil || a.HP != 1000 ||
			d.acupuncture != wantArmed || (physical && hit.Damage%2 != 0) {
			t.Errorf("physical summon %t: damage or reaction did not follow the native summon branch: %+v", physical, hit)
		}
	}
}

func TestAcupunctureHitSettlesOutsideComboDamage(t *testing.T) {
	for _, tc := range []struct {
		name string
		hp   int
	}{
		{name: "survives until final strike", hp: 1000},
		{name: "dies before final strike", hp: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(17))
			first := &Fighter{Slot: 0, HP: 1000, MaxHP: 1000, Atk: 200, Level: 50}
			last := &Fighter{Slot: 1, HP: 1000, MaxHP: 1000, Atk: 200, Level: 50}
			defender := &Fighter{Slot: SideOffset, HP: tc.hp, MaxHP: 1000, Level: 50}
			for _, f := range []*Fighter{first, last, defender} {
				b.Add(f)
			}
			defender.acupuncture = true

			var events []Event
			b.strikeTogether([]*Fighter{first, last}, defender.Slot, &events)
			if len(events) == 0 {
				t.Fatal("combo produced no strikes")
			}
			lead := events[0]
			if lead.Joint == 0 || lead.Recoil == nil || lead.Damage <= 0 ||
				lead.ActorHP != first.MaxHP-lead.Recoil.Damage ||
				lead.HP != max(0, tc.hp-lead.Damage) {
				t.Fatalf("first combo hit and recoil must settle immediately: %+v", lead)
			}
			if lead.Dead {
				if len(events) != 1 || defender.KilledBy != first.Slot || defender.HP != 0 {
					t.Fatalf("defeat must end the combo on the first hit: %+v", events)
				}
				return
			}
			if len(events) != 2 || events[1].Joint != lead.Joint || events[1].Recoil != nil ||
				events[1].Damage <= 0 || defender.HP != lead.HP-events[1].Damage {
				t.Fatalf("final settlement must apply only the deferred hits: %+v", events)
			}
			if first.HP != lead.ActorHP {
				t.Fatalf("first attacker's HP after the combo = %d, want %d after recoil", first.HP, lead.ActorHP)
			}
		})
	}
}

func TestFinalAcupunctureHitSettlesDeferredComboDamage(t *testing.T) {
	b := New(rnd(17))
	first := &Fighter{Slot: 0, HP: 1000, MaxHP: 1000, Atk: 200, Level: 50}
	last := &Fighter{Slot: 1, HP: 1000, MaxHP: 1000, Atk: 200, Level: 50}
	mount := &Mount{HP: 1000, MaxHP: 1000, Def: 10}
	defender := &Fighter{Slot: SideOffset, HP: 1, MaxHP: 1000, Def: 10, Level: 50, Player: true, Ride: mount}
	for _, f := range []*Fighter{first, last, defender} {
		b.Add(f)
	}
	// Enable needle skin after reaction selection on the first hit so
	// the opening damage is deferred and the last strike triggers recoil.
	b.OnHit = func(attacker, target *Fighter, damage int) {
		if attacker == first && target == defender {
			target.acupuncture = true
		}
	}

	var events []Event
	b.strikeTogether([]*Fighter{first, last}, defender.Slot, &events)
	if len(events) != 2 {
		t.Fatalf("expected two combo strikes: %+v", events)
	}
	lead, final := events[0], events[1]
	if lead.Dead || lead.Recoil != nil || lead.PetDamage <= 0 || !final.Dead ||
		final.Recoil == nil || defender.KilledBy != last.Slot || defender.KilledRide {
		t.Fatalf("expected the final needle hit to record the only defeat: %+v", events)
	}
	if want := mount.MaxHP - lead.PetDamage; mount.HP != want || final.RideHP != want {
		t.Fatalf("mount HP after settlement = %d (event %d), want %d", mount.HP, final.RideHP, want)
	}
	if want := final.Damage - 1 + lead.Damage; defender.ultimate != want {
		t.Fatalf("combined overkill = %d, want %d", defender.ultimate, want)
	}
}

func TestFinalAcupunctureHitDropsDeferredDamageToFallenMount(t *testing.T) {
	b := New(rnd(17))
	first := &Fighter{Slot: 0, HP: 1000, MaxHP: 1000, Atk: 200, Level: 50}
	last := &Fighter{
		Slot: 1, HP: 1000, MaxHP: 1000, Atk: 200, Level: 50, Player: true,
		Ride: &Mount{HP: 1000, MaxHP: 1000, Def: 10},
	}
	mount := &Mount{HP: 1, MaxHP: 1000, Def: 10}
	defender := &Fighter{Slot: SideOffset, HP: 1000, MaxHP: 1000, Def: 10, Level: 50, Player: true, Ride: mount}
	for _, f := range []*Fighter{first, last, defender} {
		b.Add(f)
	}
	// The opening strike queues damage to the mount. The mounted finisher
	// triggers needle skin, which can damage the defender's mount immediately.
	b.OnHit = func(attacker, target *Fighter, damage int) {
		if attacker == first && target == defender {
			target.acupuncture = true
		}
	}

	var events []Event
	b.strikeTogether([]*Fighter{first, last}, defender.Slot, &events)
	if len(events) != 2 {
		t.Fatalf("expected two combo strikes: %+v", events)
	}
	lead, final := events[0], events[1]
	if lead.PetDamage <= 0 || lead.RideHP != 1 || lead.Fall || lead.Recoil != nil {
		t.Fatalf("opening strike must defer damage to the mount: %+v", lead)
	}
	if final.Recoil == nil || final.PetDamage <= 0 || !final.Fall || !mount.Fell ||
		mount.HP != 0 || final.RideHP != 0 {
		t.Fatalf("final needle hit must defeat the mount: HP %d, event %+v", mount.HP, final)
	}
	// BATTLE_DamageSub2 finds no active mount after the fall and deducts
	// only the accumulated player share from the defender's remaining HP.
	if want := defender.MaxHP - final.Damage - lead.Damage; want <= 0 ||
		defender.HP != want || final.HP != want || final.Dead {
		t.Fatalf("defender HP = %d (event %d), want %d and alive", defender.HP, final.HP, want)
	}
}

func TestComboFliesDefenderOnEitherSide(t *testing.T) {
	for _, side := range []int{0, SideOffset} {
		for _, needle := range []bool{false, true} {
			b := New(rnd(17))
			first := &Fighter{Slot: side, HP: 2000, MaxHP: 2000, Atk: 400, Level: 50, Player: side == 0}
			last := &Fighter{Slot: side + 1, HP: 2000, MaxHP: 2000, Atk: 400, Level: 50, Player: side == 0}
			defender := &Fighter{Slot: SideOffset - side, HP: 40, MaxHP: 40, Level: 50, Player: side != 0}
			for _, f := range []*Fighter{first, last, defender} {
				b.Add(f)
			}
			defender.acupuncture = needle
			var events []Event
			b.strikeTogether([]*Fighter{first, last}, defender.Slot, &events)
			strikes := 2
			killer := last
			if needle {
				strikes = 1
				killer = first
			}
			if len(events) != strikes || events[strikes-1].Fly == 0 || !events[strikes-1].Dead || !defender.Flown || defender.KilledBy != killer.Slot || first.Flown || last.Flown {
				t.Fatalf("attacking side %d needle %t: victim flown=%t killer=%d attackers flown=%t/%t strikes=%+v", side, needle, defender.Flown, defender.KilledBy, first.Flown, last.Flown, events)
			}
		}
	}
}
