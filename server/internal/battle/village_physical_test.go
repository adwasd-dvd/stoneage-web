package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeVillagePhysical(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("needs game data")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, atk, def int }{{542, 200, 71}, {705, 200, 71}, {541, 400, 66}, {681, 340, 91}} {
		s := book.Skills[tc.id]
		if s == nil {
			t.Fatal(tc)
		}
		for seed := uint64(1); seed <= 16; seed++ {
			foe := bigFoe(10)
			foe.Quick, foe.Tactics = 119, "at:1"
			b, p := skillBattle(seed, foe)
			p.Def, p.FixDef, p.Quick, p.FixQuick = 101, 101, 100, 100
			events := petUse(b, s, 10)
			if p.Def != tc.def || p.Atk != tc.atk || p.Quick != 100 {
				t.Fatalf("%d atk=%d def=%d quick=%d", tc.id, p.Atk, p.Def, p.Quick)
			}
			hits := 0
			for _, ev := range events {
				if ev.Kind != Attack {
					continue
				}
				if ev.Actor == 10 && hits == 0 && s.Func == "PETSKILL_SpeedyAttack" {
					t.Fatal("lost initiative", seed)
				}
				if ev.Actor == 5 && ev.Skill == s.Name && ev.Target == 10 {
					hits++
				}
			}
			if s.Func == "PETSKILL_SpeedyAttack" && hits != 1 || s.Func == "PETSKILL_WildViolentAttack" && (hits < 3 || hits > 10) {
				t.Fatal(tc, seed, hits, events)
			}
		}
	}
}

// Replay the same first swing without the split, keeping the dodge modifier.
func TestWildDamageSplit(t *testing.T) {
	s := &data.Skill{ID: 541, Name: "狂暴攻击", Func: "PETSKILL_WildViolentAttack", Option: "攻%+100 防%-35 回避30"}
	landed := 0
	for seed := uint64(1); seed <= 32; seed++ {
		b, p := skillBattle(seed, bigFoe(10))
		ref, attacker := skillBattle(seed, bigFoe(10))
		count := ref.randi(3, 10)
		hit, _ := ref.attackOnce(attacker, ref.F[10], attackOpts{duckMod: 30}, false)
		var events []Event
		b.skillAttack(p, Command{Kind: Attack, Skill: s, Target: 10}, &events)
		for _, e := range events {
			if e.Actor != 5 || e.Kind != Attack {
				continue
			}
			want := 0
			if hit.Damage > 0 {
				want = max(1, hit.Damage/count)
				landed++
			}
			if e.Result != hit.Result || e.Damage != want {
				t.Fatal(seed, count, hit, e)
			}
			break
		}
	}
	if landed == 0 || landed == 32 {
		t.Fatal(landed)
	}
}
