package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeHector(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{620, 704} {
		skill := book.Skills[id]
		if skill == nil || skill.Func != "PETSKILL_Hector" || skill.Option != "麻 turn 1 攻%-30 敏%-30" {
			t.Fatalf("missing original Hector skill %d or its original parameters", id)
		}
	}
	for _, tc := range []struct {
		name                   string
		roll, existing, status int
		ally                   bool
	}{
		{name: "59 paralyzes despite a blocked blow", roll: 59, status: StParalysis},
		{name: "60 fails the strict threshold", roll: 60},
		{name: "poison is not replaced", roll: 59, existing: StPoison, status: StPoison},
		{name: "a blocked hit preserves sleep", roll: 59, existing: StSleep, status: StSleep},
		{name: "allies cannot be targeted", roll: 59, ally: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seed uint64
			for seed = 1; seed < 2000; seed++ {
				if New(rnd(seed)).randi(1, 100) == tc.roll {
					break
				}
			}
			if seed == 2000 {
				t.Fatal("missing deterministic RNG fixture")
			}
			b := New(rnd(seed))
			attacker := &Fighter{Slot: 5, Pet: true, Level: 50, Atk: 203, Def: 30, Quick: 103, HP: 1000, MaxHP: 1000}
			target := &Fighter{Slot: 10, Level: 50, Quick: 1, HP: 1000, MaxHP: 1000, Vanish: 1}
			if tc.ally {
				target.Slot = 0
			}
			if tc.existing != StNone {
				target.status[tc.existing] = 2
			}
			target.Resist[StParalysis] = 100
			b.Add(attacker)
			b.Add(target)
			skill := book.Skills[620]
			command := b.setup(attacker, Command{Kind: Attack, Target: target.Slot, Skill: skill})
			if command.Skill != skill || attacker.Atk != 143 || attacker.Quick != 73 || attacker.Def != 30 {
				t.Fatalf("incorrect original attack/quickness penalty: %+v", command)
			}
			var events []Event
			b.skillAttack(attacker, command, &events)
			if len(events) != 1 || target.Status() != tc.status || target.HP != 1000 {
				t.Fatalf("incorrect status or attack: %+v", events)
			}
			if tc.ally {
				if events[0].Kind != None || target.Vanish != 1 {
					t.Fatalf("same-side attack must do nothing: %+v", events)
				}
				return
			}
			if events[0].Result != Vanished || events[0].Status != tc.status || attacker.com != Attack {
				t.Fatalf("guarding spirit must only consume the physical hit: %+v", events)
			}
			if tc.status == StParalysis {
				_, acts := b.statusSeq(target, Command{Kind: Attack}, &events)
				if acts || target.Status() != StNone {
					t.Fatal("the native paralysis must cancel exactly the next action")
				}
			}
		})
	}
}
