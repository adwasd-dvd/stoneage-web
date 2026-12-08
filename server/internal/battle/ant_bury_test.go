package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeAntBurial(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[639]
	if skill == nil || skill.Func != "PETSKILL_AntInter" || skill.Target != 10 {
		t.Fatal("missing original Ant Burial skill and dead-pet target mode")
	}
	for _, tc := range []struct {
		name                 string
		slot, hp             int
		bury, revived, dodge bool
		protection           Result
	}{
		{name: "fallen owned pet", slot: 15, bury: true},
		{name: "revived before execution", slot: 15, revived: true},
		{name: "living owned pet", slot: 15, hp: 500},
		{name: "living enemy player", slot: 10, hp: 800},
		{name: "existing vanish ward", slot: 15, protection: Vanished},
		{name: "existing absorb ward", slot: 15, protection: Absorbed},
		{name: "existing reflect ward", slot: 15, protection: Reflected},
		{name: "miss while reflect remains active", slot: 15, protection: Reflected, dodge: true},
		{name: "existing profession trap", slot: 15, protection: Trapped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(12))
			attacker := &Fighter{Slot: 5, Pet: true, Level: 60, Atk: 160, Quick: 1, HP: 800, MaxHP: 800}
			owner := &Fighter{Slot: 10, Player: true, Level: 60, Def: 40, Quick: 1, HP: 800, MaxHP: 800}
			pet := &Fighter{Slot: 15, Pet: true, PetIndex: 2, Level: 60, Def: 40, Quick: 1, HP: tc.hp, MaxHP: 800}
			for _, fighter := range []*Fighter{attacker, owner, pet} {
				b.Add(fighter)
			}
			command := b.setup(attacker, Command{Kind: Attack, Target: tc.slot, Skill: skill})
			if command.Skill != skill {
				t.Fatal("skill was discarded by setup")
			}
			if tc.revived {
				pet.HP = 500
			}
			wearTarget := pet
			switch tc.protection {
			case Vanished:
				pet.Vanish = 1
			case Absorbed:
				pet.Absorb = 1
			case Reflected:
				pet.Reflect = 1
				wearTarget = attacker
			case Trapped:
				pet.professionTrapTurns, pet.professionTrapDamage = 1, 50
				wearTarget = attacker
			}
			wantResult := tc.protection
			if tc.dodge {
				pet.Suit.Dodge = 100
				wantResult = Dodge
			}
			wearCalls := 0
			if tc.bury || tc.protection != "" {
				b.OnHit = func(a, d *Fighter, damage int) {
					wearCalls++
					if a != attacker || d != wearTarget || damage != 1 {
						t.Errorf("wrong equipment wear inputs: attacker %v, defender %v, damage %d", a.Slot, d.Slot, damage)
					}
				}
			}
			var events []Event
			b.skillAttack(attacker, command, &events)
			if len(events) != 1 || events[0].Target != tc.slot || events[0].Kind != Attack {
				t.Fatalf("unexpected execution: %+v", events)
			}
			hit := events[0]
			if !tc.bury {
				if hit.Result == AntBuried || pet.Escaped || owner.buriedPets != 0 ||
					tc.protection != "" && (hit.Result != wantResult || pet.hasDamageReaction() != tc.dodge || wearCalls != 1) ||
					tc.protection == "" && hit.Damage == 0 {
					t.Fatalf("unexpected fallback: %+v", hit)
				}
				if tc.protection == Absorbed {
					stored := pet.absorbedWhileDown
					if hit.HP != 0 || hit.Damage != 0 || pet.Alive() || stored <= 0 {
						t.Fatalf("absorption revived a downed pet: hit=%+v storedHP=%d", hit, stored)
					}
					b.OnHit = nil // The next attack follows ordinary equipment rules.
					b.skillAttack(attacker, command, &events)
					if pet.Escaped || events[len(events)-1].Result == AntBuried {
						t.Fatal("a second Ant Burial ignored the absorbed internal HP")
					}
					b.magicRessurect(owner, Command{Target: pet.Slot, Magic: &data.Magic{Func: "MAGIC_Ressurect", Option: "50"}}, &events)
					if !pet.Alive() || pet.absorbedWhileDown != 0 || pet.HP < stored+45 || pet.HP > stored+55 {
						t.Fatalf("actual resurrection lost the absorbed HP: alive=%t HP=%d stored=%d",
							pet.Alive(), pet.HP, stored)
					}
				}
				return
			}
			if hit.Result != AntBuried || !hit.Dead || hit.Fly != 2 || hit.Damage != 0 || !pet.Escaped ||
				pet.KilledBy != -1 || owner.Escaped || len(b.magicTargets(pet.Slot, true)) != 0 || wearCalls != 1 {
				t.Fatalf("incorrect burial: %+v", hit)
			}
			b.petSwap(owner, Command{Swap: &Fighter{Pet: true, PetIndex: 2, HP: 1}}, &events)
			if events[len(events)-1].Kind != None || b.F[pet.Slot] != pet {
				t.Fatal("the buried pet can be redeployed")
			}
			spare := &Fighter{Pet: true, PetIndex: 3, HP: 200}
			b.petSwap(owner, Command{Swap: spare}, &events)
			if events[len(events)-1].Kind != PetOut || b.F[pet.Slot] != spare {
				t.Fatal("a healthy replacement should still enter the battle")
			}
			next := New(rnd(12))
			next.Add(owner)
			returning := &Fighter{Pet: true, PetIndex: 2, HP: 100}
			next.petSwap(owner, Command{Swap: returning}, &events)
			if events[len(events)-1].Kind != PetOut || next.F[pet.Slot] != returning {
				t.Fatal("the original pet should be able to enter a new battle")
			}
		})
	}
}
