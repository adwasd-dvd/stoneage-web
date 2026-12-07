package battle

import (
	"testing"

	"sa/server/internal/data"
)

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
