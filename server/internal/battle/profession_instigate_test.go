package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionInstigateTargetChanceAndDuration(t *testing.T) {
	for _, tc := range []struct {
		name              string
		player, pet       bool
		rank, roll, turns int
	}{
		{"human", true, false, 10, 1, 0},
		{"pet", false, true, 5, 44, 2},
		{"wild enemy", false, false, 10, 69, 4},
		{"exact threshold", false, false, 10, 70, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seed uint64
			for New(rnd(seed)).randi(1, 100) != tc.roll {
				seed++
			}
			b := New(rnd(seed))
			caster := &Fighter{Slot: 0, Player: true, HP: 200}
			target := &Fighter{Slot: 15, Player: tc.player, Pet: tc.pet, HP: 200}
			b.Add(caster)
			b.Add(target)
			var notice string
			b.Notice = func(_ int, text string) { notice = text }
			skill := &data.ProfessionSkill{ID: 52, Options: "挑|成%20|回%2"}
			var events []Event
			b.useProfessionSkill(caster, Command{Target: target.Slot, ProfessionSkill: skill, ProfessionRank: tc.rank}, &events)
			if (notice != "") != tc.player {
				t.Fatalf("unexpected warning %q", notice)
			}
			if tc.turns == 0 {
				if target.Status() != StNone || len(events) != 1 || events[0].Result == MagicHit {
					t.Fatalf("instigation was incorrectly applied: %+v", events)
				}
				return
			}
			if target.status[StInstigate] != tc.turns+1 || len(events) != 4 || events[0].Status != StInstigate {
				t.Fatalf("wrong countdown or failure to display status: %+v", events)
			}
			for i, change := range events[1:] {
				if change.Stat != 38+i || change.StatVal != -10-tc.rank {
					t.Errorf("wrong original stat popup: %+v", change)
				}
			}
		})
	}
}

func TestProfessionInstigateForcesOwnSideThenExpires(t *testing.T) {
	var seed uint64
	for New(rnd(seed)).randi(1, 100) > 80 {
		seed++
	}
	b := New(rnd(seed))
	target := &Fighter{Slot: 15, Pet: true, HP: 200, Atk: 51, Def: 61, Quick: 71}
	owner := &Fighter{Slot: 10, Player: true, HP: 200}
	other := &Fighter{Slot: 0, Player: true, HP: 200}
	b.Add(target)
	b.Add(owner)
	b.Add(other)
	target.status[StInstigate], target.instigateLoss = 3, 20
	var noOverride uint64
	for New(rnd(noOverride)).randi(1, 100) <= 80 {
		noOverride++
	}
	b.Rnd = rnd(noOverride)
	original := Command{Kind: Guard}
	var events []Event
	if cmd, ok := b.statusSeq(target, original, &events); !ok || cmd != original || target.FixAtk != 51 {
		t.Fatalf("an unaffected turn should keep the selected command: %+v", cmd)
	}
	b.Rnd = rnd(seed)
	target.guard, target.com = true, Guard
	cmd, ok := b.statusSeq(target, original, &events)
	if !ok || cmd.Kind != Attack || cmd.Target != owner.Slot || target.guard || target.com != Attack {
		t.Fatalf("instigated pet did not direct a normal attack at its own side: %+v", cmd)
	}
	if target.FixAtk != 40 || target.FixDef != 48 || target.FixQuick != 56 ||
		target.Atk != 51 || target.Def != 61 || target.Quick != 71 {
		t.Fatal("instigation should lower the temporary FIX values only")
	}
	b.Resolve(map[int]Command{owner.Slot: original, target.Slot: original, other.Slot: original})
	if target.Status() != StNone || target.FixAtk != 51 || target.FixDef != 61 || target.FixQuick != 71 {
		t.Fatal("instigation and its working modifiers should expire")
	}
}

func TestProfessionInstigatePreventsGuardianInterception(t *testing.T) {
	b := New(rnd(7))
	owner := &Fighter{Slot: 0, Player: true, Level: 1, HP: 900, MaxHP: 900}
	pet := &Fighter{Slot: 5, Pet: true, Level: 1, HP: 900, MaxHP: 900}
	foe := &Fighter{Slot: 10, Player: true, Level: 1, HP: 900, MaxHP: 900, Atk: 200, Weapon: data.ItemSpear}
	for _, f := range []*Fighter{owner, pet, foe} {
		b.Add(f)
	}
	b.guardian[owner.Slot] = pet.Slot
	pet.status[StInstigate] = 2
	hit, _ := b.attackOnce(foe, owner, attackOpts{}, false)
	if hit.Guardian != -1 || owner.HP == owner.MaxHP || pet.HP != pet.MaxHP {
		t.Fatalf("instigated guardian intercepted a hit: %+v", hit)
	}
}
