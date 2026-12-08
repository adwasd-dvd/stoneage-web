package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeBattleProperty(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{612, 652} {
		skill := book.Skills[id]
		if skill == nil || skill.Func != "PETSKILL_BattleProperty" || skill.Target != 5 ||
			skill.Option != "PET_PetskillPropertyEvent" {
			t.Fatalf("missing original property skill %d", id)
		}
	}
	b := New(rnd(1))
	pet := &Fighter{Slot: 5, Pet: true, HP: 100, MaxHP: 100, Attr: [4]int{0, 0, 100}}
	other := &Fighter{Slot: 10, HP: 100, MaxHP: 100, Attr: [4]int{0, 100}}
	b.Add(pet)
	b.Add(other)
	if got := b.scalePhysicalDamage(pet, other, 1000, 0, 0); got != 420 {
		t.Fatalf("fire against water before casting = %d, want 420", got)
	}
	beforeMagic := b.magicAdjust(pet, other, 3, 2, 1000)
	command := b.setup(pet, Command{Kind: Attack, Target: pet.Slot, Skill: book.Skills[612]})
	if pet.battleProperty || pet.com != skillCom {
		t.Fatal("property must only change when the action executes")
	}
	var events []Event
	b.act(pet, command, &events)
	if !pet.battleProperty || len(events) != 1 || events[0].Kind != None || other.HP != 100 {
		t.Fatalf("casting must only install a battle callback: %+v", events)
	}
	for _, tc := range []struct {
		name                    string
		at, df                  *Fighter
		field, override, damage int
	}{
		{name: "attack after adapting", at: pet, df: other, damage: 1050},
		{name: "defense adapts too", at: other, df: pet, damage: 420},
		{name: "field uses the adjusted element", at: pet, df: other, field: 1, damage: 1365},
		{name: "one-hit element override cannot replace the callback", at: pet, df: other, override: 3, damage: 1050},
		{name: "defensive callback reads base and not attack override", at: other, df: pet, override: 3, damage: 700},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.fieldAttr, b.fieldPow = tc.field, 30
			if got := b.scalePhysicalDamage(tc.at, tc.df, 1000, 0, tc.override); got != tc.damage {
				t.Fatalf("damage = %d, want %d", got, tc.damage)
			}
		})
	}
	b.fieldAttr = 0
	if got := b.magicAdjust(pet, other, 3, 2, 1000); got != beforeMagic {
		t.Fatal("spell damage must continue to read the normal properties")
	}
	other.Attr = [4]int{0, 60, 40}
	if got := b.scalePhysicalDamage(pet, other, 1000, 0, 0); got != 882 {
		t.Fatalf("adapting to a different mixed target = %d, want 882", got)
	}
	other.Attr = [4]int{0, 100, 20}
	if got := b.scalePhysicalDamage(pet, other, 1000, 0, 0); got != 1271 {
		t.Fatalf("the property callback retains a negative neutral remainder = %d, want 1271", got)
	}
	pet.Attr, other.Attr = [4]int{0, 0, 0, 100}, [4]int{0, 100}
	other.battleProperty = true
	b.fieldAttr, b.fieldPow = 1, 30
	if got := b.scalePhysicalDamage(pet, other, 1000, 0, 0); got != 910 {
		t.Fatalf("two callbacks using each opponent's ground-truth properties = %d, want 910", got)
	}
	if pet.Attr != [4]int{0, 0, 0, 100} || other.Attr != [4]int{0, 100} {
		t.Fatal("the battle callback overwrote persistent properties")
	}
	next := New(rnd(2))
	next.Add(pet)
	next.Add(other)
	if pet.battleProperty || other.battleProperty {
		t.Fatal("battle entry must clear the previous property callback")
	}
}
