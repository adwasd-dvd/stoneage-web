package battle

import (
	"math"
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeMagicPetModifiers(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set STONEAGE_TEST_DATA")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, stat, percent, turns, target int }{
		{552, 39, 30, 3, 0}, {601, 39, 15, 3, 0}, {603, 38, 10, 3, 0}, {604, 40, 15, 3, 0},
		{665, 40, -15, 3, 10}, {666, 38, -15, 3, 10}, {667, 39, -15, 3, 10},
		{690, 38, -60, 3, 10}, {700, 38, 20, 3, 0}, {707, 38, -60, 3, 10}, {710, 38, 20, 4, 0},
		{602, 0, 300, 0, 0}, {699, 0, 600, 0, 0}, {712, 0, 600, 0, 0},
	} {
		s := book.Skills[tc.id]
		if s == nil || s.Func != "PETSKILL_SetMagicPet" {
			t.Fatalf("fixture %d", tc.id)
		}
		t.Run(s.Name, func(t *testing.T) {
			b := New(rnd(1))
			for _, i := range []int{0, 5, 10, 15} {
				b.Add(&Fighter{Slot: i, HP: 100, MaxHP: 1000, Atk: 201, Def: 113, Quick: 87, Pet: i%10 == 5, Player: i%10 == 0})
			}
			pet := b.F[5]
			cast := func() []Event {
				var ev []Event
				b.act(pet, b.setup(pet, Command{Kind: Attack, Skill: s, Target: tc.target}), &ev)
				return ev
			}
			ev := cast()
			n := 2
			if s.Target == 1 {
				n = 1
			}
			if tc.stat == 0 {
				if len(ev) != 2 || b.F[0].HP != 100+tc.percent || pet.HP != 100+tc.percent || b.F[10].HP != 100 {
					t.Fatal(ev)
				}
				return
			}
			if len(ev) != 2*n {
				t.Fatalf("expected %d hits and stat popups, got %+v", n, ev)
			}
			for j := 0; j < n; j++ {
				slot := tc.target + j*5
				if ev[j].Target != slot || ev[j].Result != MagicHit || ev[j].Combo != (j+1 < n) || ev[j+n].Kind != StatChange || ev[j+n].Target != slot || ev[j+n].Stat != tc.stat || ev[j+n].StatVal != tc.percent || ev[j+n].Combo {
					t.Fatalf("bad group %+v", ev)
				}
			}
			if again := cast(); len(again) != n || again[0].Result != MagicHit {
				t.Fatal("refreshed", again)
			}
			for k := 0; k <= tc.turns; k++ {
				for _, i := range []int{0, 5, 10, 15} {
					f := b.F[i]
					f.refreshWorkingStats()
					want := [3]int{201, 113, 87}
					affected := i == tc.target || n == 2 && i == tc.target+5
					if affected && k < tc.turns {
						want[tc.stat-38] += 113 * tc.percent / 100
					}
					if got := [3]int{f.Atk, f.Def, f.Quick}; got != want {
						t.Fatalf("tick %d slot %d got %v want %v", k, i, got, want)
					}
					var expiry []Event
					b.statusSeq(f, Command{}, &expiry)
					if affected && k == tc.turns-1 {
						if len(expiry) != 1 || expiry[0].Stat != tc.stat || expiry[0].StatVal != -tc.percent || expiry[0].Target != i {
							t.Fatal("expiry", expiry)
						}
					} else if len(expiry) != 0 {
						t.Fatal("unexpected expiry", expiry)
					}
				}
			}
			if len(cast()) != 2*n {
				t.Error("recast after expiration failed")
			}
		})
	}
}

func TestMagicPetSharesProfessionSlots(t *testing.T) {
	b, pet := skillBattle(1, bigFoe(10))
	ally := b.F[0]
	ally.professionModifiers[professionQuickMod] = professionModifier{10, 2}
	pet.skillDuck = 1
	var ev []Event
	cast := func(opt string) {
		ev = nil
		b.setMagicPet(pet, Command{Skill: &data.Skill{Target: 2, Option: opt}}, &ev)
	}
	cast("3|30|TGH")
	if len(ev) != 2 || ev[0].Result != MagicHit || ev[1].Result != MagicHit {
		t.Fatal("overlap", ev)
	}
	pet.skillDuck = 0
	cast("3|30|TGH")
	if len(ev) != 3 || ev[0].Target != 0 || ev[1].Target != 5 || ev[2].Stat != 39 || ev[2].Target != 5 {
		t.Fatal("partial", ev)
	}
	cast("3|10|STR")
	if len(ev) != 2 || ev[0].Result != MagicHit || ev[1].Result != MagicHit {
		t.Fatal("stacked", ev)
	}
	ev = nil
	b.useProfessionAssist(pet, Command{ProfessionSkill: &data.ProfessionSkill{ID: 35}, ProfessionRank: 1}, &ev)
	if pet.professionModifiers[professionDefenseMod] != (professionModifier{-12, 3}) || pet.professionModifiers[professionAttackMod] != (professionModifier{22, 3}) {
		t.Fatal("profession did not replace pet effect", pet.professionModifiers)
	}
	ally.HP--
	pet.HP--
	cast("3|600|HP")
	if len(ev) != 2 || ev[0].Result != MagicHeal || ev[1].Result != MagicHeal {
		t.Fatal("healing blocked", ev)
	}
}

// A fast caster spends one tick on allies that have not acted yet. A slow
// caster leaves their full duration for the following rounds.
func TestMagicPetTurnOrder(t *testing.T) {
	for _, quick := range []int{1, 500} {
		b := New(rnd(17))
		for _, i := range []int{0, 5, 10} {
			f := &Fighter{Slot: i, HP: 9999, MaxHP: 9999, Player: i != 5, Pet: i == 5, Atk: 200, Quick: 100, Def: 100}
			if i == 5 {
				f.Loyalty = 100
				f.Quick = quick
			}
			b.Add(f)
		}
		s := &data.Skill{Func: "PETSKILL_SetMagicPet", Option: "3|30|TGH", Target: 2}
		petUse(b, s, 0)
		ally := b.F[0]
		if ally.Def != 100 {
			t.Fatal("changed the current round")
		}
		remaining := 3
		if quick > 100 {
			remaining--
		}
		for k := 0; k <= remaining; k++ {
			b.Resolve(nil)
			want := 130
			if k == remaining {
				want = 100
			}
			if ally.Def != want {
				t.Fatalf("speed %d turn %d got def %d want %d", quick, k, ally.Def, want)
			}
		}
	}
}

func TestMagicPetDamageAndInitiative(t *testing.T) {
	b, pet := skillBattle(3, bigFoe(10))
	ally, enemy := b.F[0], b.F[10]
	ally.FixDef, ally.FixAtk, ally.FixQuick = 100, 200, 100
	enemy.FixAtk, enemy.FixDef = 200, 100
	enemy.refreshWorkingStats()
	roll := func(a, d *Fighter) int { b.Rnd = rnd(22); return b.damage(a, d) }
	ally.refreshWorkingStats()
	dealt, taken := roll(ally, enemy), roll(enemy, ally)
	for _, stat := range []string{"STR", "TGH", "DEX"} {
		var ev []Event
		b.setMagicPet(pet, Command{Target: 0, Skill: &data.Skill{Target: 1, Option: "1|30|" + stat}}, &ev)
		ally.refreshWorkingStats()
		switch stat {
		case "STR":
			if roll(ally, enemy) <= dealt {
				t.Error("unchanged damage")
			}
		case "TGH":
			if roll(enemy, ally) >= taken {
				t.Error("unchanged incoming damage")
			}
		case "DEX":
			if ally.NormalInitiative() != 150 {
				t.Error("unchanged turn speed")
			}
		}
		b.statusSeq(ally, Command{}, &ev)
		ally.refreshWorkingStats()
		if roll(ally, enemy) != dealt || roll(enemy, ally) != taken || ally.NormalInitiative() != 120 {
			t.Error("expired effect leaked", stat)
		}
	}
}

func TestMagicPetFixedDefenseAndCommandScaling(t *testing.T) {
	b, pet := skillBattle(3, bigFoe(10))
	ally, enemy := b.F[0], b.F[10]
	ally.FixDef, ally.FixAtk, ally.FixQuick = 100, 200, 100
	enemy.FixAtk = 220
	enemy.refreshWorkingStats()
	ally.refreshWorkingStats()
	regret := func() int { b.Rnd = rnd(22); return b.damageWithDefense(enemy, ally, true, 0) }
	base := regret()
	var ev []Event
	for i, stat := range []string{"STR", "TGH", "DEX"} {
		b.setMagicPet(pet, Command{Target: 0, Skill: &data.Skill{Target: 1, Option: "1|30|" + stat}}, &ev)
		if regret() != base {
			t.Fatal("applied before refresh")
		}
		ally.refreshWorkingStats()
		b.statusSeq(ally, Command{}, &ev)
		applyMods(ally, "攻%+50 防%-50 敏%+50")
		want := [3]int{300, 50, 150}
		want[i] += [3]int{45, 15, 45}[i]
		if got := [3]int{ally.Atk, ally.Def, ally.Quick}; got != want {
			t.Fatalf("command %s %v want %v", stat, got, want)
		}
		if stat == "TGH" && regret() >= base {
			t.Fatal("regret ignored temporary defense")
		}
		ally.refreshWorkingStats()
		if regret() != base || ally.Def != 100 || ally.Atk != 200 || ally.Quick != 100 {
			t.Fatal("modifier persisted after refresh")
		}
	}
}

func TestMagicPetFollowupCommands(t *testing.T) {
	for _, name := range []string{"double", "weak", "fire", "guard", "instigate"} {
		t.Run(name, func(t *testing.T) {
			b, pet := skillBattle(3, bigFoe(10))
			f := b.F[0]
			stat := "STR"
			switch name {
			case "weak":
				stat = "DEX"
			case "guard", "instigate":
				stat = "TGH"
			case "fire":
				f = pet
			}
			f.FixAtk, f.FixDef, f.FixQuick = 100, 100, 100
			var ev []Event
			b.setMagicPet(pet, Command{Target: f.Slot, Skill: &data.Skill{Target: 1, Option: "1|30|" + stat}}, &ev)
			f.refreshWorkingStats()
			switch name {
			case "double", "weak":
				id := 24
				if name == "weak" {
					id = 51
				}
				b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10, ProfessionSkill: &data.ProfessionSkill{ID: id, Name: name}}, &ev)
				if name == "double" && f.Atk != 156 || name == "weak" && f.Quick != 104 {
					t.Fatalf("atk=%d quick=%d", f.Atk, f.Quick)
				}
			case "fire":
				b.firekill(f, Command{Target: 10, Skill: &data.Skill{Name: name}}, &ev)
				if f.Atk != 104 {
					t.Fatal(f.Atk)
				}
			case "guard", "instigate":
				b.guardian = map[int]int{}
				if name == "guard" {
					b.useProfessionScapegoat(f, 5, &ev)
				} else {
					f.instigateLoss = 20
					f.applyInstigateLoss()
				}
				if f.modifiedDefense() != 104 || f.Def != 130 {
					t.Fatalf("fixed=%d working=%d", f.modifiedDefense(), f.Def)
				}
				f.professionModifiers = [3]professionModifier{}
				b.Resolve(map[int]Command{0: {Kind: Guard}, 5: {Kind: Guard}})
				if f.modifiedDefense() != 100 {
					t.Fatal(f.modifiedDefense())
				}
			}
		})
	}
}

func TestMagicPetQuickConsumers(t *testing.T) {
	b, pet := skillBattle(3, foe(10))
	f, d := b.F[0], b.F[10]
	f.Charm, f.Level, f.FixDef, f.FixQuick = 50, 10, 100, 90
	d.Level, d.Seed, d.HP = 5, &PetSeed{Capture: true, Get: 11}, 1
	base := CaptureRate(f, d)
	var ev []Event
	b.setMagicPet(pet, Command{Target: 0, Skill: &data.Skill{Target: 1, Option: "1|30|DEX"}}, &ev)
	f.refreshWorkingStats()
	if got := CaptureRate(f, d); math.Abs(got-base-2) > 1e-9 {
		t.Fatalf("capture %v want %v", got, base+2)
	}
	f.iceLossThisTurn = 20
	f.applyTurnIceLoss()
	if got := CaptureRate(f, d); math.Abs(got-base-0.4) > 1e-9 {
		t.Fatalf("capture under ice arrow %v want %v", got, base+0.4)
	}
	if f.Quick != 96 {
		t.Fatal(f.Quick)
	}
	b.useProfessionControl(d, f, Command{ProfessionSkill: &data.ProfessionSkill{ID: 46, Options: "成%+101"}}, &ev)
	if f.modifiedQuick() != 67 {
		t.Fatal(f.modifiedQuick())
	}
	f.Base[3] = 60
	f.tickEncloseFrost(&ev)
	if f.modifiedQuick() != 54 {
		t.Fatal(f.modifiedQuick())
	}
}
