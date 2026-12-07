package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionScapegoatCoversNativeSlotsForBothSides(t *testing.T) {
	for _, side := range []int{0, 1} {
		for _, tc := range []struct {
			rank  int
			slots []int
		}{
			{0, []int{7}},
			{5, []int{5, 6, 7, 8, 9}},
			{10, []int{0, 1, 3, 4, 5, 6, 7, 8, 9}},
		} {
			b := New(rnd(8))
			base := side * SideOffset
			caster := &Fighter{Slot: base + 2, Player: true, HP: 900, Def: 100}
			b.Add(caster)
			skill := data.ProfessionSkill{ID: 34}
			var events []Event
			b.useProfessionSkill(caster, Command{Target: caster.Slot, ProfessionSkill: &skill, ProfessionRank: tc.rank}, &events)
			var got []int
			for slot, protector := range b.guardian {
				if protector != caster.Slot {
					t.Fatalf("incorrect guardian slot %d", protector)
				}
				got = append(got, slot-base)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.slots) || caster.Def != 100 || caster.FixDef != 70+2*tc.rank ||
				len(events) != 1 || events[0].Stat != 39 || events[0].StatVal != -30+2*tc.rank {
				t.Fatalf("side %d, rank %d: covered %v, fixed defense %d, events %+v", side, tc.rank, got, caster.FixDef, events)
			}
			b.Resolve(map[int]Command{caster.Slot: {Kind: Guard}})
			if len(b.guardian) != 0 || caster.FixDef != 100 || caster.Def != 100 {
				t.Fatal("the previous round's protection or defense change persisted")
			}
		}
	}
}

func TestProfessionScapegoatProtectsMeleeButNotRangedOrCombo(t *testing.T) {
	for _, tc := range []struct {
		name     string
		weapon   int
		combined *comboImpact
		asleep   bool
		hidden   bool
		want     int
	}{
		{name: "melee", weapon: data.ItemSpear, want: 0},
		{name: "arrow", weapon: data.ItemBow, want: -1},
		{name: "combo", weapon: data.ItemSpear, combined: &comboImpact{}, want: -1},
		{name: "sleeping guardian", weapon: data.ItemSpear, asleep: true, want: -1},
		{name: "hidden guardian", weapon: data.ItemSpear, hidden: true, want: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(7))
			caster := &Fighter{Slot: 0, Player: true, Level: 1, HP: 900, MaxHP: 900, Def: 100}
			pet := &Fighter{Slot: 5, Pet: true, Level: 1, HP: 900, MaxHP: 900, guard: true}
			foe := &Fighter{Slot: 10, Player: true, Level: 1, HP: 900, MaxHP: 900, Atk: 200, Weapon: tc.weapon}
			for _, f := range []*Fighter{caster, pet, foe} {
				b.Add(f)
			}
			var events []Event
			b.useProfessionScapegoat(caster, 4, &events)
			if tc.asleep {
				caster.status[StSleep] = 2
			}
			caster.hidden = tc.hidden
			hit, _ := b.attackOnce(foe, pet, attackOpts{combined: tc.combined}, false)
			if hit.Guardian != tc.want || tc.want == caster.Slot && (pet.HP != 900 || caster.HP == 900) {
				t.Fatalf("incorrect protection: %+v", hit)
			}
		})
	}
}
