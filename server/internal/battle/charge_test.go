package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeCharge(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, wait int }{{30, 1}, {31, 2}, {605, 3}, {683, 4}} {
		s := book.Skills[tc.id]
		if s == nil || s.Func != "PETSKILL_ChargeAttack" {
			t.Fatalf("missing charge %d", tc.id)
		}
		for seed := uint64(1); seed <= 16; seed++ {
			b, _ := skillBattle(seed, bigFoe(10), bigFoe(11))
			events := petUse(b, s, 11)
			for turn := 1; turn <= tc.wait+1; turn++ {
				want := 11
				if turn > 1 {
					if turn == tc.wait+1 && seed%2 == 0 {
						b.F[11].HP = 0
						want = 10
					}
					events = petUse(b, nil, 10)
				}
				found := false
				for _, e := range events {
					if e.Actor != 5 {
						continue
					}
					if e.Skill != s.Name || (turn <= tc.wait && e.Kind != Charge) || (turn > tc.wait && (e.Kind == Charge || e.Target != want)) {
						t.Fatalf("id %d seed %d turn %d: %+v", tc.id, seed, turn, e)
					}
					found = true
				}
				if !found {
					t.Fatalf("missing action %d turn %d: %+v", tc.id, turn, events)
				}
			}
		}
	}
}

func TestChargeAttackModifier(t *testing.T) {
	b, p := skillBattle(5, bigFoe(10))
	p.appliedModifiers[professionAttackMod] = 50
	p.charge, p.chargeP = 0, 90
	var events []Event
	b.act(p, Command{Kind: Attack, Target: 10}, &events)
	if p.Atk != 430 {
		t.Fatalf("attack %d, want 200 + 180 + 50", p.Atk)
	}
}

func TestChargeEnemy(t *testing.T) {
	for seed := uint64(1); seed <= 12; seed++ {
		enemy := bigFoe(10)
		enemy.Tactics = "at:0;3|wa:1"
		enemy.Skills[0] = &data.Skill{Name: "突击", Func: "PETSKILL_ChargeAttack", Option: "1 攻%+90"}
		b, _ := skillBattle(seed, enemy)
		b.Resolve(nil)
		enemy.Tactics = "at:1;2"
		found := false
		for _, e := range b.Resolve(nil) {
			if e.Actor == 10 && e.Skill == "突击" && e.Target == 5 {
				found = true
			}
		}
		if !found {
			t.Fatalf("seed %d: enemy lost pet target", seed)
		}
	}
}
