package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestRoarUsesNativeTemplateIDs(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[581]
	if skill == nil || skill.Func != "PETSKILL_Roar" || book.Temps[901] == nil || book.Temps[1056] == nil {
		t.Fatal("missing original Roar and template data")
	}
	for _, tc := range []struct {
		name  string
		petID int
		kind  string
		flees bool
	}{
		{name: "listed wild template", petID: 901, kind: "enemy", flees: true},
		{name: "listed owned pet", petID: 1056, kind: "pet", flees: true},
		{name: "unlisted wild template", petID: 1, kind: "enemy"},
		{name: "player is not a template target", petID: 901, kind: "player"},
		{name: "self-target does nothing", petID: 901, kind: "self"},
		{name: "owned pet slot with no owner", petID: 1056, kind: "orphan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(43))
			attackerOwner := player(0)
			attacker := pet(5, 100)
			b.Add(attackerOwner)
			b.Add(attacker)
			target := &Fighter{Slot: 10, Name: "target", HP: 100, MaxHP: 100, Exp: 1000, Drops: []int{123}}
			var targetOwner *Fighter
			switch tc.kind {
			case "enemy":
				target.Seed = &PetSeed{TempNo: tc.petID}
			case "pet", "orphan":
				target.Pet, target.TempNo, target.Slot = true, tc.petID, 15
				if tc.kind == "pet" {
					targetOwner = player(10)
					b.Add(targetOwner)
				}
			case "player":
				target.Player, target.TempNo = true, tc.petID
			case "self":
				target = attacker
			}
			if target != attacker {
				b.Add(target)
			}
			before := target.HP
			cmd := b.setup(attacker, Command{Kind: Attack, Target: target.Slot, Skill: skill})
			var events []Event
			b.skillAttack(attacker, cmd, &events)
			if target.HP != before || target.Escaped != tc.flees ||
				target.KilledBy >= 0 || target.SharedExp != 0 || (targetOwner != nil && targetOwner.Escaped) {
				t.Fatalf("Roar changed the wrong battle state: %+v, events %+v", target, events)
			}
			if tc.flees {
				if len(events) != 2 || events[0].Result != "roar" || events[0].Damage != 0 ||
					events[1].Kind != Flee || events[1].Actor != target.Slot {
					t.Fatalf("missing zero-damage Roar and retreat sequence: %+v", events)
				}
			} else if len(events) != 0 {
				t.Fatalf("ineligible target produced events: %+v", events)
			}
		})
	}
}
