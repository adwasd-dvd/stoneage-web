package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionThroughAttacksBothSidesInNativeColumnOrder(t *testing.T) {
	skill := data.ProfessionSkill{ID: 39, Name: "贯穿攻击", ReadySprite: 101660,
		Options: "无|1|1|320|240|0|0|0|320|380|360|340|380|270|490|230|550|200|", Use: 1, MP: 21}
	for _, tc := range []struct {
		caster, clicked, front, back, effect int
		animation                            string
	}{
		{0, 13, 18, 13, 101676, "0|0|1|50|240|101671"},
		{0, 18, 18, 13, 101676, "0|0|1|50|240|101671"},
		{10, 2, 7, 2, 101662, "0|0|1|490|230|101660"},
		{10, 7, 7, 2, 101662, "0|0|1|490|230|101660"},
	} {
		b := New(rnd(7))
		a := &Fighter{Slot: tc.caster, Player: true, Level: 1, HP: 500, Atk: 500, Luck: 101, MP: 29}
		front := &Fighter{Slot: tc.front, Player: true, HP: 5000, Level: 1, guard: true, Vanish: 1}
		back := &Fighter{Slot: tc.back, Player: true, HP: 5000, Level: 1, guard: true}
		guardian := &Fighter{Slot: (tc.back + 1) % Slots, Player: true, HP: 5000, Level: 1}
		for _, f := range []*Fighter{a, front, back, guardian} {
			b.Add(f)
		}
		b.guardian = map[int]int{front.Slot: guardian.Slot}
		use, ok := ProfessionUse(skill, 10000)
		if !ok || use.MP != 21 || use.Rank != 10 || b.ValidProfessionTarget(a, a.Slot, use) {
			t.Fatalf("wrong native selection metadata: %+v", use)
		}
		var events []Event
		b.useProfessionSkill(a, Command{Kind: Profession, Target: tc.clicked, ProfessionSkill: &skill, ProfessionRank: use.Rank}, &events)
		got := make([]int, 0, len(events))
		for _, e := range events {
			got = append(got, e.Target)
			if e.Result != MagicDamage || e.Guardian != -1 || e.Effect != tc.effect ||
				e.Att != tc.animation || e.ActorMP != 29 {
				t.Fatalf("wrong impact for selected slot %d: %+v", tc.clicked, e)
			}
		}
		if !slices.Equal(got, []int{tc.front, tc.back}) || !events[0].Combo || events[1].Combo ||
			events[0].Damage < 600 || events[1].Damage < 460 || events[1].Damage >= events[0].Damage ||
			front.Vanish != 1 || guardian.HP != 5000 {
			t.Fatalf("slot %d: damage must reach both fighters directly: %+v", tc.clicked, events)
		}
	}
}

func TestProfessionThroughLoneTargetAndRetarget(t *testing.T) {
	for _, selected := range []int{12, 17} {
		for _, rank := range []int{0, 10} {
			b := New(rnd(8))
			a := &Fighter{Slot: 0, Level: 1, Player: true, HP: 100, Atk: 500, Luck: 101, professionHit: 25}
			target := &Fighter{Slot: 12, Level: 1, Player: true, HP: 5000, guard: true}
			for _, f := range []*Fighter{a, target} {
				b.Add(f)
			}
			cmd := Command{Target: selected, ProfessionSkill: &data.ProfessionSkill{ID: 39}, ProfessionRank: rank}
			var events []Event
			b.useProfessionSkill(a, cmd, &events)
			if len(events) != 1 || events[0].Target != 12 || events[0].Combo ||
				events[0].Damage < 475+14*rank || events[0].Damage > 520+14*rank || a.professionHit != 25 {
				t.Fatalf("slot %d, rank %d: incorrect first-target damage or accuracy adjustment: %+v", selected, rank, events)
			}
		}
	}
}

func TestProfessionThroughIndependentMagicAndPhysicalAvoidance(t *testing.T) {
	b := New(rnd(9))
	a := &Fighter{Slot: 0, Level: 1, Player: true, HP: 100, Atk: 500}
	front := &Fighter{Slot: 15, Level: 1, Player: true, HP: 120, Luck: 100}
	back := &Fighter{Slot: 10, Level: 1, Player: true, HP: 120, skillDuck: 1, duckP: 100}
	for _, f := range []*Fighter{a, front, back} {
		b.Add(f)
	}
	var events []Event
	cmd := Command{Target: 10, ProfessionSkill: &data.ProfessionSkill{ID: 39}}
	b.useProfessionSkill(a, cmd, &events)
	if len(events) != 2 || events[0].Result != Dodge || events[1].Result != MagicDamage ||
		events[0].Damage != 0 || events[1].Damage != 0 || front.HP != 120 || back.HP != 120 {
		t.Fatalf("incorrect independent avoidance: %+v", events)
	}
}

func TestProfessionThroughSplitsMountedDamage(t *testing.T) {
	b := New(rnd(4))
	a := &Fighter{Slot: 0, Level: 1, Player: true, HP: 100, Atk: 500, Luck: 101}
	rider := &Fighter{Slot: 15, Level: 1, Player: true, HP: 1000, guard: true, Ride: &Mount{HP: 20, MaxHP: 20}}
	b.Add(a)
	b.Add(rider)
	var events []Event
	b.useProfessionSkill(a, Command{Target: 15, ProfessionSkill: &data.ProfessionSkill{ID: 39}, ProfessionRank: 10}, &events)
	if len(events) != 1 || events[0].Damage < 300 || events[0].PetDamage != events[0].Damage && events[0].PetDamage != events[0].Damage+1 ||
		!events[0].Fall || rider.Ride.HP != 0 || rider.HP != 1000-events[0].Damage {
		t.Fatalf("wrong rider and mount split: %+v", events)
	}
}

// GMSV battle_magic.c:3432-3437 reduces THROUGH and CONVOLUTE damage by the
// defender's anti-wizard gear (CHAR_WORKUNMPOWER) before THROUGH's row rate.
func TestProfessionPhysicalMagicAppliesAntiMagicGear(t *testing.T) {
	cast := func(id, reduction int) Event {
		b := New(rnd(11))
		a := &Fighter{Slot: 0, Level: 1, Player: true, HP: 100, Atk: 500, Luck: 101, MP: 50}
		target := &Fighter{Slot: 12, Level: 1, Player: true, HP: 5000, guard: true}
		target.Suit.MagicReduction = reduction
		b.Add(a)
		b.Add(target)
		clicked := 12
		if id == 41 {
			clicked = 23 // the row holding slot 12
		}
		var events []Event
		b.useProfessionSkill(a, Command{Target: clicked, ProfessionSkill: &data.ProfessionSkill{ID: id}, ProfessionRank: 10}, &events)
		if len(events) != 1 || events[0].Result != MagicDamage || target.HP != 5000-events[0].Damage {
			t.Fatalf("skill %d, reduction %d: unexpected impact %+v", id, reduction, events)
		}
		return events[0]
	}

	// CONVOLUTE scales the working attack, so its damage is the physical
	// result and the gear reduction is exact.
	plain, reduced := cast(41, 0), cast(41, 40)
	if want := int(float64(plain.Damage) - float64(plain.Damage)*0.4); plain.Damage < 300 || reduced.Damage != want {
		t.Fatalf("convolute: plain %d, reduced %d, want %d", plain.Damage, reduced.Damage, want)
	}

	// THROUGH reduces first and then applies the 90% front rate at rank 10.
	plain, reduced = cast(39, 0), cast(39, 40)
	if want := plain.Damage * 60 / 100; plain.Damage < 300 || reduced.Damage < want-1 || reduced.Damage > want+1 {
		t.Fatalf("through: plain %d, reduced %d, want about %d", plain.Damage, reduced.Damage, want)
	}
}

// At rank 10, THROUGH scales the already truncated power by 90% and 70%.
// Replay the physical rolls separately to keep both rounding steps observable.
func TestProfessionThroughAntiMagicPerTarget(t *testing.T) {
	for _, gear := range [][2]int{{0, 0}, {35, 50}} {
		b, rolls := New(rnd(11)), New(rnd(11))
		a := &Fighter{Slot: 0, Level: 1, Player: true, HP: 100, Atk: 500, Luck: 101}
		b.Add(a)
		var want [2]int
		for i, slot := range []int{15, 10} {
			d := &Fighter{Slot: slot, Level: 1, Player: true, HP: 5000, guard: true}
			d.Suit.MagicReduction = gear[i]
			b.Add(d)
			rolls.randi(1, 100)   // magic avoidance
			rolls.randi(1, 10000) // critical hit, guaranteed for this seed
			raw := rolls.criDamage(a, d)
			keep, rate := 100-gear[i], 90-20*i
			want[i] = (raw * keep / 100) * rate / 100
			if gear[i] != 0 && want[i] == (raw * rate / 100) * keep / 100 {
				t.Fatalf("slot %d: raw damage %d does not distinguish reduction order", slot, raw)
			}
		}
		var events []Event
		b.useProfessionSkill(a, Command{Target: 10, ProfessionSkill: &data.ProfessionSkill{ID: 39}, ProfessionRank: 10}, &events)
		if len(events) != 2 {
			t.Fatalf("gear %v: got %d impacts", gear, len(events))
		}
		for i, slot := range []int{15, 10} {
			e := events[i]
			if e.Target != slot || e.Result != MagicDamage || e.Damage != want[i] || b.F[slot].HP != 5000-want[i] {
				t.Errorf("gear %v slot %d: want %d damage, got %+v", gear, slot, want[i], e)
			}
		}
	}
}
