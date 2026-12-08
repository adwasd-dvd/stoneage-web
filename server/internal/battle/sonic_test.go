package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeSonicSkillHitsPetAndOwner(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[618]
	if skill == nil || skill.Func != "PETSKILL_Sonic" {
		t.Fatal("missing original Sonic skill 618")
	}
	for _, tc := range []struct {
		name              string
		side, effect      int
		petTarget, absorb bool
	}{
		{name: "enemy pet and guarding owner", side: SideOffset, effect: 101703, petTarget: true},
		{name: "player pet and guarding owner", effect: 101704, petTarget: true},
		{name: "owner directly", side: SideOffset, effect: 101703},
		{name: "existing absorption", side: SideOffset, effect: 101703, petTarget: true, absorb: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(41))
			attacker := &Fighter{Slot: SideOffset - tc.side + 5, Pet: true, Loyalty: 100, Level: 50, Atk: 200,
				Quick: 1, HP: 1000, MaxHP: 1000}
			owner := &Fighter{Slot: tc.side, Player: true, Level: 50, Def: 40, Quick: 1, HP: 500, MaxHP: 1000}
			targetPet := &Fighter{Slot: tc.side + 5, Pet: true, Loyalty: 100, Level: 50, Def: 40,
				Quick: 1, HP: 1000, MaxHP: 1000}
			for _, f := range []*Fighter{attacker, owner, targetPet} {
				b.Add(f)
			}
			owner.guard = !tc.absorb
			if tc.absorb {
				owner.Absorb = 1
			}
			target := owner.Slot
			if tc.petTarget {
				target = targetPet.Slot
				targetPet.guard = true
			}
			command := b.setup(attacker, Command{Kind: Attack, Target: target, Skill: skill})
			if command.Skill != skill || attacker.com != skillCom {
				t.Fatal("original Sonic was not registered as its own attack")
			}
			var events []Event
			b.skillAttack(attacker, command, &events)
			wantHits := 1
			if tc.petTarget {
				wantHits = 2
			}
			if len(events) != wantHits || events[0].Target != target || events[0].Kind != Attack ||
				events[0].Effect != tc.effect || !events[0].Guarded || events[0].Combo != tc.petTarget {
				t.Fatalf("invalid primary hit: %+v", events)
			}
			if !tc.petTarget {
				return
			}
			hit := events[1]
			if hit.Target != owner.Slot || hit.Kind != Attack || hit.Effect != 0 || hit.Guarded || owner.dizzy != 0 {
				t.Fatalf("invalid owner's follow-up: %+v", hit)
			}
			// Ordinary defense 40 × 0.70 gives 28. The pre-random
			// base damage is 2 × (200 − 28), then the 70% server rate.
			low, high := 231, 250
			if tc.absorb {
				if hit.Result != Absorbed || hit.Damage < low || hit.Damage > high || owner.HP != 500+hit.Damage {
					t.Fatalf("existing absorption must use unscaled damage: %+v", hit)
				}
			} else if hit.Result != Normal || hit.Damage < low/2 || hit.Damage > high/2 {
				t.Fatalf("owner's guard must not reduce the half-strength hit: %+v", hit)
			}
		})
	}
}
