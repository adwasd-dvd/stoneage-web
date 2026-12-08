package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeRetraceAttack(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[621]
	if skill == nil || skill.Func != "PETSKILL_Retrace" {
		t.Fatal("missing original Retrace skill 621")
	}

	for _, tc := range []struct {
		name                    string
		duckChance, retraceRoll int
		first, second           Result
	}{
		{name: "first hit lands", duckChance: -1, first: Normal},
		{name: "80 fails the source threshold", duckChance: 99, retraceRoll: 80, first: Dodge},
		{name: "79 permits a single retry", duckChance: 99, retraceRoll: 79, first: Dodge, second: Dodge},
		{name: "retry can hit", duckChance: 20, retraceRoll: 79, first: Dodge, second: Normal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seed uint64
			for tc.retraceRoll != 0 {
				seed++
				sample := New(rnd(seed))
				if sample.Rnd.IntN(100) <= tc.duckChance && sample.randi(1, 100) == tc.retraceRoll &&
					(tc.second == "" || (sample.Rnd.IntN(100) <= tc.duckChance) == (tc.second == Dodge)) {
					break
				}
				if seed == 10000 {
					t.Fatal("missing deterministic RNG fixture")
				}
			}
			b := New(rnd(seed))
			attacker := &Fighter{Slot: 5, Pet: true, Loyalty: 100, Level: 50, Atk: 205, Quick: 1, HP: 1000, MaxHP: 1000}
			target := &Fighter{Slot: SideOffset, Level: 50, Def: 40, Quick: 1, HP: 1000, MaxHP: 1000}
			b.Add(attacker)
			b.Add(target)
			attacker.Atk = 77
			if tc.duckChance >= 0 {
				target.skillDuck, target.duckP = 1, tc.duckChance
			}
			command := b.setup(attacker, Command{Kind: Attack, Target: target.Slot, Skill: skill})
			if command.Skill != skill || attacker.com != skillCom {
				t.Fatal("original skill must remain a skill until the attack executes")
			}
			var events []Event
			b.skillAttack(attacker, command, &events)
			wantHits, wantAtk := 1, 77
			if tc.second != "" {
				wantHits, wantAtk = 2, 246
			}
			if len(events) != wantHits || events[0].Result != tc.first || events[0].Combo != (wantHits == 2) ||
				events[0].Skill != skill.Name || attacker.Atk != wantAtk || attacker.com != Attack {
				t.Fatalf("unexpected attack result, atk=%d events=%+v", attacker.Atk, events)
			}
			if wantHits == 2 && (events[1].Result != tc.second || events[1].Target != target.Slot || events[1].Combo ||
				events[1].Result == Normal && events[1].Damage < 290) {
				t.Fatalf("unexpected follow-up: %+v", events)
			}
		})
	}
}
