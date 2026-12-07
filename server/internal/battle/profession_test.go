package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionBurstUsesCurrentAttack(t *testing.T) {
	for seed := uint64(1); seed <= 25; seed++ {
		b, control := New(rnd(seed)), New(rnd(seed))
		f, plain := player(0), player(0)
		target := Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"}
		copy := target
		b.Add(f)
		b.Add(&target)
		control.Add(plain)
		control.Add(&copy)
		want, _ := control.attackOnce(plain, &copy, attackOpts{}, false)
		var ev []Event
		b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10,
			ProfessionSkill: &data.ProfessionSkill{ID: 22, Name: "暴击"}}, &ev)
		if len(ev) != 1 || ev[0].Skill != "暴击" || ev[0].Damage != want.Damage || ev[0].Result != want.Result ||
			f.FixAtk != plain.FixAtk || f.Atk != plain.Atk {
			t.Fatalf("burst changed the current hit or persistent attack: got %+v want %+v", ev, want)
		}
	}
}

func TestProfessionShieldAttack(t *testing.T) {
	skill := &data.ProfessionSkill{ID: 38, Name: "盾击", Options: "晕|成%30|效%2|回%2", AttackSprite: 101631}
	for _, rank := range []int{0, 10} {
		stuns, hits := 0, 0
		for seed := uint64(1); seed <= 80; seed++ {
			b := New(rnd(seed))
			f := player(0)
			f.Atk = 100
			target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000}
			b.Add(f)
			b.Add(target)
			var ev []Event
			b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: rank, ProfessionSkill: skill}, &ev)
			wantAtk := 50
			if rank == 10 {
				wantAtk = 100
			}
			if f.Atk != wantAtk || len(ev) != 1 || ev[0].Skill != "盾击" {
				t.Fatalf("rank %d produced attack %d and events %+v", rank, f.Atk, ev)
			}
			hit := ev[0].Result == Normal || ev[0].Result == Critical
			if hit {
				hits++
			}
			if target.dizzy > 0 {
				stuns++
				if !hit || target.dizzy != 2 {
					t.Fatalf("stun without a hit or incorrect duration: %+v, turns %d", ev, target.dizzy)
				}
				for range 2 {
					if _, ok := b.statusSeq(target, Command{Kind: Guard}, &ev); ok {
						t.Fatal("stunned target could act")
					}
				}
				if _, ok := b.statusSeq(target, Command{Kind: Guard}, &ev); !ok {
					t.Fatal("stun failed to expire")
				}
			}
		}
		if stuns == 0 || stuns >= hits {
			t.Fatalf("rank %d: want both hit outcomes, got %d stuns in %d hits", rank, stuns, hits)
		}
	}
}

func TestProfessionChainAttack(t *testing.T) {
	for raw, want := range map[int]int{1000: 0, 1099: 0, 1100: 1, 9000: 8, 9900: 9, 10000: 10} {
		if got := ProfessionAttackRank(raw); got != want {
			t.Fatalf("physical skill rank at %d: got %d want %d", raw, got, want)
		}
	}
	success, single := 0, 0
	for seed := uint64(1); seed <= 40; seed++ {
		b := New(rnd(seed))
		f := player(0)
		target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"}
		b.Add(f)
		b.Add(target)
		var ev []Event
		b.useProfessionSkill(f, Command{Kind: Profession, Target: target.Slot, ProfessionRank: 1,
			ProfessionSkill: &data.ProfessionSkill{ID: 23, Name: "连环攻击"}}, &ev)
		if len(ev) < 1 || ev[0].Skill != "连环攻击" || ev[0].Target != target.Slot {
			t.Fatalf("missing first strike: %+v", ev)
		}
		if ev[0].Combo {
			success++
			if len(ev) < 2 || ev[1].Target != target.Slot || ev[1].Kind != Attack {
				t.Fatalf("missing the second strike: %+v", ev)
			}
		} else {
			single++
		}
	}
	if success == 0 || single == 0 {
		t.Fatalf("should see ordinary and chained outcomes, single=%d chained=%d", single, success)
	}
}

func TestProfessionWeakAttack(t *testing.T) {
	for _, human := range []bool{true, false} {
		b := New(rnd(3))
		f := player(0)
		f.Atk, f.Quick = 100, 100
		target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Player: human}
		b.Add(f)
		b.Add(target)
		var ev []Event
		b.useProfessionSkill(f, Command{Kind: Profession, Target: target.Slot, ProfessionRank: 4,
			ProfessionSkill: &data.ProfessionSkill{ID: 51, Name: "弱点攻击"}}, &ev)
		wantAtk := 118
		if human {
			wantAtk = 100
		}
		if f.Atk != wantAtk || f.Quick != 86 || len(ev) != 2 || ev[0].StatVal != -14 || ev[1].Skill != "弱点攻击" {
			t.Fatalf("wrong weak attack modifiers, human=%v atk=%d quick=%d events=%+v", human, f.Atk, f.Quick, ev)
		}
	}
}

func TestProfessionSelfBuffsUseDefenseAndIndependentDurations(t *testing.T) {
	b := New(rnd(7))
	f := player(0)
	f.Atk, f.Def, f.Quick = 80, 100, 60
	b.Add(f)
	b.Add(&Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"})
	enrage := &data.ProfessionSkill{ID: 35, MP: 20, Use: 1, Name: "激化攻击"}
	collect := &data.ProfessionSkill{ID: 36, MP: 10, Use: 1, Name: "能量聚集"}

	ev := b.Resolve(map[int]Command{0: {Kind: Profession, Target: 0, ProfessionSkill: enrage, ProfessionRank: 0}})
	if len(ev) < 3 || ev[0].Skill != "激化攻击" || ev[1].StatVal != -10 || ev[2].StatVal != 20 {
		t.Fatalf("enrage announcements: %+v", ev)
	}
	if f.professionModifiers[professionAttackMod].turns != 3 || f.Atk != 80 {
		t.Fatal("the original three-turn buff starts in the next stats refresh")
	}
	ev = b.Resolve(map[int]Command{0: {Kind: Profession, Target: 0, ProfessionSkill: collect, ProfessionRank: 0}})
	if f.Atk != 100 || f.Def != 90 {
		t.Fatalf("activation uses baseline defense, got atk=%d def=%d", f.Atk, f.Def)
	}
	if len(ev) < 3 || ev[1].Stat != 40 || ev[1].StatVal != -10 || ev[2].Stat != 39 || ev[2].StatVal != 20 {
		t.Fatalf("collect animations did not carry the reference popup values: %+v", ev)
	}

	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.Atk != 100 || f.Def != 120 || f.Quick != 70 {
		t.Fatalf("collect replaces defense, inherits remaining attack, and follows source agility math: %d/%d/%d", f.Atk, f.Def, f.Quick)
	}
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.Atk != 80 || f.Def != 120 || f.Quick != 70 {
		t.Fatalf("attack should expire before the newer effects: %d/%d/%d", f.Atk, f.Def, f.Quick)
	}
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.Atk != 80 || f.Def != 100 || f.Quick != 60 {
		t.Fatalf("all work stats should return to baseline: %d/%d/%d", f.Atk, f.Def, f.Quick)
	}
}

func TestProfessionTransposeCostAndExistingDodge(t *testing.T) {
	skill := &data.ProfessionSkill{ID: 21, MP: 10, Use: 1, Name: "移形换位"}
	for proficiency, want := range map[int]int{1000: 10, 3100: 20, 6100: 30, 8100: 40, 9100: 50} {
		got, ok := ProfessionUse(*skill, proficiency)
		if !ok || !got.Self || got.MP != want {
			t.Fatalf("transpose at %d: %+v, want %d MP", proficiency, got, want)
		}
	}
	b := New(rnd(11))
	f := player(0)
	b.Add(f)
	var ev []Event
	f.skillDuck, f.duckP = 2, 42
	cmd := Command{Kind: Profession, Target: 0, ProfessionSkill: skill, ProfessionRank: 10}
	b.useProfessionSkill(f, cmd, &ev)
	if len(ev) != 1 || ev[0].Result != MagicFail || f.skillDuck != 2 || f.duckP != 42 {
		t.Fatalf("active dodge should be preserved: %+v", ev)
	}
	f.skillDuck = 0
	ev = nil
	b.useProfessionSkill(f, cmd, &ev)
	if len(ev) != 2 || ev[1].Stat != 37 || ev[1].StatVal != 70 || f.skillDuck != 6 || !f.professionDuck {
		t.Fatalf("max-rank transpose should publish its 70-percent dodge and 5 effective turns: %+v", ev)
	}
}
