package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionEnragePetKeepsNonlethalPhysicalResultAndAppliesBonus(t *testing.T) {
	for _, tc := range []struct {
		name      string
		health    int
		rank      int
		dodge     bool
		expectHit bool
		turns     int
	}{
		{"low rank", 1500, 0, false, true, 3},
		{"rank five", 1500, 5, false, true, 4},
		{"lethal attack is cancelled", 1, 10, false, false, 5},
		{"dodge still grants the buff", 1500, 10, true, false, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(6))
			caster := &Fighter{Slot: 0, Player: true, Level: 1, HP: 100, Atk: 500, Weapon: data.ItemSpear}
			pet := &Fighter{Slot: 15, Pet: true, Level: 1, HP: tc.health, MaxHP: tc.health, Atk: 100, Def: 50}
			monster := &Fighter{Slot: 16, Level: 1, HP: 500}
			for _, f := range []*Fighter{caster, pet, monster} {
				b.Add(f)
			}
			if tc.dodge {
				pet.skillDuck, pet.duckP = 1, 100
			} else {
				pet.status[StParalysis] = 1
			}
			skill := data.ProfessionSkill{ID: 57, Use: 1, MP: 13, AttackSprite: 26521, ReadySprite: 101698}
			use, ok := ProfessionUse(skill, 10000)
			if !ok || use.MP != 13 || !b.ValidProfessionTarget(caster, pet.Slot, use) ||
				b.ValidProfessionTarget(caster, monster.Slot, use) || b.ValidProfessionTarget(caster, caster.Slot, use) {
				t.Fatalf("incorrect skill targeting: %+v", use)
			}
			pet.professionModifiers[professionAttackMod] = professionModifier{80, 7}
			var events []Event
			b.useProfessionSkill(caster, Command{Target: pet.Slot, ProfessionSkill: &skill, ProfessionRank: tc.rank}, &events)
			bonus := 10 + 2*tc.rank
			if len(events) != 2 || events[0].Target != pet.Slot || events[0].Effect != 26521 ||
				events[0].Att != "0|0|0|0|0|101698" || events[0].HP != pet.HP ||
				(pet.HP < tc.health) != tc.expectHit || !pet.Alive() || pet.Flown ||
				pet.professionModifiers[professionAttackMod] != (professionModifier{bonus, tc.turns}) ||
				events[1].Stat != 38 || events[1].StatVal != bonus {
				t.Fatalf("incorrect pet hit or temporary bonus: %+v", events)
			}
			pet.applyProfessionModifiers()
			if pet.Atk != 100+50*bonus/100 || pet.Def != 50 {
				t.Fatalf("wrong attack or defense after recompute: %d / %d", pet.Atk, pet.Def)
			}
			events = nil
			for range tc.turns {
				pet.tickProfessionModifiers(&events)
			}
			if len(events) != 1 || events[0].Stat != 38 || events[0].StatVal != -bonus {
				t.Fatalf("missing expiry event: %+v", events)
			}
		})
	}
}
