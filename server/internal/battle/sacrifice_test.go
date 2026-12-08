package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeSacrifice(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[573]
	if skill == nil || skill.Func != "PETSKILL_Sacrifice" || skill.Field != 1 || skill.Target != 1 {
		t.Fatal("original Sacrifice skill is missing or has different targets")
	}
	for _, tc := range []struct {
		name              string
		before, atAction  int
		target, want      int
		wantHP, recipient int
	}{
		{name: "exactly 20 percent is rejected", before: 21, atAction: 21, target: 0, wantHP: 21, recipient: 51},
		{name: "just above the threshold is accepted", before: 22, atAction: 22, target: 0, wantHP: 11, recipient: 62},
		{name: "odd HP and capped recipient", before: 103, atAction: 103, target: 0, wantHP: 51, recipient: 100},
		{name: "changes before action alter the amount", before: 80, atAction: 47, target: 0, wantHP: 23, recipient: 74},
		{name: "dead target falls back to the opposite side", before: 80, atAction: 80, target: 1, want: 10, wantHP: 40, recipient: 70},
		{name: "self target", before: 43, atAction: 43, target: 5, want: 5, wantHP: 42, recipient: 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(8))
			pet := &Fighter{Slot: 5, Pet: true, Name: "宠物", HP: tc.before, MaxHP: 105, MP: 8, Loyalty: 100}
			rider := &Fighter{Slot: 0, Player: true, HP: 51, MaxHP: 100, Ride: &Mount{HP: 30, MaxHP: 100}}
			for _, fighter := range []*Fighter{pet, rider, {Slot: 1, Player: true, HP: 0, MaxHP: 100},
				{Slot: SideOffset, HP: 30, MaxHP: 100}} {
				b.Add(fighter)
			}
			var notice string
			b.Notice = func(_ int, message string) { notice = message }
			command := b.setup(pet, Command{Kind: Attack, Target: tc.target, Skill: skill})
			pet.HP = tc.atAction
			var events []Event
			b.act(pet, command, &events)
			if pet.HP != tc.wantHP || b.F[tc.want].HP != tc.recipient || rider.Ride.HP != 30 || pet.MP != 8 {
				t.Fatalf("incorrect HP or MP, pet=%d recipient=%d mount=%d MP=%d", pet.HP, b.F[tc.want].HP, rider.Ride.HP, pet.MP)
			}
			if tc.before == 21 {
				if notice != "宠物自身耐久力不足 救援失败!!" || len(events) != 1 || events[0].Kind != None {
					t.Fatalf("low-HP notice/action mismatch: %q %+v", notice, events)
				}
				return
			}
			if len(events) != 2 || events[0].Kind != Magic || events[0].Result != MagicHPCost || events[0].Target != pet.Slot ||
				!events[0].Combo || events[0].Damage != tc.atAction/2 || events[1].Kind != Magic ||
				events[1].Result != MagicHeal || events[1].Target != tc.want || events[1].Effect != sprHeal2 ||
				events[1].Damage != tc.atAction/2 || events[1].HP != tc.recipient {
				t.Fatalf("incorrect Sacrifice playback: %+v", events)
			}
		})
	}
}
