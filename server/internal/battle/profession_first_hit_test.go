package battle

import (
	"testing"

	"sa/server/internal/data"
)

// firstStrike returns the first physical strike of a profession command.
func firstStrike(t *testing.T, events []Event) Event {
	t.Helper()
	for _, e := range events {
		if e.Kind == Attack {
			return e
		}
	}
	t.Fatalf("no strike in %+v", events)
	return Event{}
}

// battle_profession_attack_fun lets BATTLE_AttackSeq consult a guardian, but
// applies the damage to the selected fighter (battle_event.c:8216-8226).
func TestProfessionFirstHitIgnoresGuardianRedirect(t *testing.T) {
	for _, id := range []int{22, 23, 40, 42, 51, 54} {
		hit := false
		for seed := uint64(1); seed <= 40 && !hit; seed++ {
			b := New(rnd(seed))
			a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 500, MaxHP: 500, Atk: 400, FixAtk: 400, Weapon: -1}
			target := &Fighter{Slot: 12, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
			guardian := &Fighter{Slot: 13, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
			for _, f := range []*Fighter{a, target, guardian} {
				b.Add(f)
			}
			b.guardian = map[int]int{target.Slot: guardian.Slot}
			var events []Event
			b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot,
				ProfessionSkill: &data.ProfessionSkill{ID: id, Name: "职业"}}, &events)
			first := firstStrike(t, events)
			if first.Result == Dodge {
				continue
			}
			hit = true
			if first.Target != target.Slot || first.Guardian != -1 || first.Damage <= 0 {
				t.Fatalf("skill %d: first strike went to the guardian: %+v", id, first)
			}
			if id != 23 && id != 42 && (guardian.HP != 5000 || target.HP >= 5000) {
				t.Fatalf("skill %d: target %d, guardian %d", id, target.HP, guardian.HP)
			}
		}
		if !hit {
			t.Fatalf("skill %d never landed", id)
		}
	}
}

// Follow-up strikes are BATTLE_Attack calls, which still redirect to a
// guardian (battle_event.c:2637-2640).
func TestProfessionChainFollowUpStillUsesGuardian(t *testing.T) {
	for seed := uint64(1); seed <= 80; seed++ {
		b := New(rnd(seed))
		a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 500, MaxHP: 500, Atk: 400, FixAtk: 400, Weapon: -1}
		a.Suit.Poison = 100
		target := &Fighter{Slot: 12, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
		guardian := &Fighter{Slot: 13, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
		for _, f := range []*Fighter{a, target, guardian} {
			b.Add(f)
		}
		b.guardian = map[int]int{target.Slot: guardian.Slot}
		var events []Event
		b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot, ProfessionRank: 10,
			ProfessionSkill: &data.ProfessionSkill{ID: 23, Name: "连环攻击"}}, &events)
		if len(events) != 2 || events[0].Damage <= 0 || events[1].Damage <= 0 {
			continue
		}
		first, second := events[0], events[1]
		if first.Target != target.Slot || first.Guardian != -1 || target.MaxHP-target.HP != first.Damage ||
			first.Status != StNone || target.status[StPoison] != 0 {
			t.Fatalf("profession strike: target HP %d, status %d, events %+v", target.HP, target.Status(), events)
		}
		if second.Target != target.Slot || second.Guardian != guardian.Slot || guardian.MaxHP-guardian.HP != second.Damage ||
			second.Status != guardian.Status() {
			t.Fatalf("follow-up: guardian HP %d, status %d, events %+v", guardian.HP, guardian.Status(), events)
		}
		// Only the redirected BATTLE_Attack rolls suit poison (battle_event.c:2879).
		if second.Status == StPoison {
			return
		}
	}
	t.Fatal("no double hit with suit poison on the guardian")
}

// Only BATTLE_Attack rolls the suit's poison (battle_event.c:2879); the
// profession strike itself and the toxin loop never do.
func TestProfessionOwnStrikesSkipSuitPoison(t *testing.T) {
	poisoned := func(id int, normal bool) bool {
		for seed := uint64(1); seed <= 60; seed++ {
			b := New(rnd(seed))
			a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 500, MaxHP: 500, Atk: 400, FixAtk: 400, Weapon: -1}
			a.Suit.Poison = 100
			target := &Fighter{Slot: 12, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
			b.Add(a)
			b.Add(target)
			var events []Event
			if normal {
				b.skillAttack(a, Command{Kind: Attack, Target: target.Slot}, &events)
			} else {
				b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot,
					ProfessionSkill: &data.ProfessionSkill{ID: id, Name: "职业", Options: "毒|前|成%0|回%5"}}, &events)
			}
			if target.status[StPoison] > 0 {
				return true
			}
		}
		return false
	}
	if !poisoned(0, true) {
		t.Fatal("fixture never poisons through a normal attack")
	}
	for _, id := range []int{22, 40, 50, 51, 54, 57} {
		if poisoned(id, false) {
			t.Fatalf("skill %d applied the suit's poison", id)
		}
	}
}

// BATTLE_CommandExec sets the stone thrower's paralysis for the whole
// command (battle.c:8729-8731). BATTLE_Attack strikes inside a profession
// command roll it; the toxin loop and the profession's own strike do not.
func TestProfessionStoneParalysisFollowsBattleAttack(t *testing.T) {
	paralysed := func(id, rank int) bool {
		for seed := uint64(1); seed <= 80; seed++ {
			b := New(rnd(seed))
			a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 500, MaxHP: 500, Atk: 400, FixAtk: 400,
				Weapon: data.ItemBreakThrow}
			target := &Fighter{Slot: 12, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
			b.Add(a)
			b.Add(target)
			var events []Event
			b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot, ProfessionRank: rank,
				ProfessionSkill: &data.ProfessionSkill{ID: id, Name: "职业", Options: "毒|前|成%0|回%5"}}, &events)
			if id == 42 {
				first := firstStrike(t, events)
				if first.Status == StParalysis {
					t.Fatalf("chaos first strike paralysed: %+v", first)
				}
				if first.Damage <= 0 {
					continue
				}
				for _, hit := range events {
					if hit.Kind == Attack && hit.Target == target.Slot && hit.Status == StParalysis && hit.Damage > 0 {
						return target.status[StParalysis] > 0
					}
				}
				continue
			}
			if target.status[StParalysis] > 0 {
				return true
			}
		}
		return false
	}
	for _, id := range []int{23, 24, 42} {
		if !paralysed(id, 10) {
			t.Errorf("skill %d: BATTLE_Attack strike never paralysed", id)
		}
	}
	for _, id := range []int{22, 50} {
		if paralysed(id, 10) {
			t.Errorf("skill %d: profession strike applied the stone paralysis", id)
		}
	}
}

// BATTLE_CommandExec divides fist damage by the rolled hit count for every
// BATTLE_Attack in the command (battle.c:8724-8726, battle_event.c:2642).
func TestProfessionDoubleAttackDividesFistDamage(t *testing.T) {
	damage := func(weapon, hits int) int {
		b := New(rnd(5))
		a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 500, MaxHP: 500, Atk: 400, FixAtk: 400,
			Weapon: weapon, AttackMin: hits, AttackMax: hits}
		target := &Fighter{Slot: 12, Player: true, Level: 1, HP: 50000, MaxHP: 50000}
		b.Add(a)
		b.Add(target)
		var events []Event
		b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot, ProfessionRank: 10,
			ProfessionSkill: &data.ProfessionSkill{ID: 24, Name: "双重攻击"}}, &events)
		return 50000 - target.HP
	}
	whole, split := damage(data.ItemFist, 1), damage(data.ItemFist, 4)
	if whole < 100 || split < whole/4-1 || split > whole/4+1 {
		t.Fatalf("fist double attack: one hit %d, four-way split %d", whole, split)
	}
}

// Chaos rolls new targets for BATTLE_Attack after the profession strike.
// Only count a redirect when the protected fighter was selected again.
func TestProfessionChaosFollowUpUsesGuardian(t *testing.T) {
	for seed := uint64(1); seed <= 40; seed++ {
		b := New(rnd(seed))
		a := &Fighter{Slot: 0, Player: true, Level: 50, HP: 500, MaxHP: 500, Atk: 400, FixAtk: 400, Weapon: -1}
		a.Suit.Poison = 100
		target := &Fighter{Slot: 12, Player: true, skillDuck: 1, duckP: 45, Level: 1, HP: 5000, MaxHP: 5000}
		guardian := &Fighter{Slot: 13, Player: true, skillDuck: 1, duckP: 45, Level: 1, HP: 5000, MaxHP: 5000}
		for _, f := range []*Fighter{a, target, guardian} {
			b.Add(f)
		}
		b.guardian = map[int]int{target.Slot: guardian.Slot}
		var events []Event
		b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot,
			ProfessionSkill: &data.ProfessionSkill{ID: 42, Name: "混乱攻击"}}, &events)
		if len(events) != 4 || events[0].Kind != StatChange {
			t.Fatalf("unexpected chaos sequence: %+v", events)
		}
		first := events[1]
		if first.Damage <= 0 {
			continue
		}
		if first.Target != target.Slot || first.Status != StNone || target.status[StPoison] != 0 {
			t.Fatalf("chaos first strike: target status %d, events %+v", target.Status(), events)
		}
		damage := 0
		for _, hit := range events[2:] {
			damage += hit.Damage
			if hit.Target == target.Slot && hit.Damage > 0 {
				if hit.Guardian != guardian.Slot {
					t.Fatalf("unprotected follow-up: %+v", hit)
				}
			}
		}
		if first.Guardian != -1 || target.MaxHP-target.HP != first.Damage || guardian.MaxHP-guardian.HP != damage {
			t.Fatalf("target HP %d, guardian HP %d: %+v", target.HP, guardian.HP, events)
		}
		// Only the first follow-up may land, so a later hit cannot supply the poison.
		if events[3].Result != Dodge || events[3].Damage != 0 {
			continue
		}
		follow := events[2]
		if follow.Target == target.Slot && follow.Damage > 0 && follow.Status == StPoison && guardian.Status() == StPoison {
			t.Logf("isolated redirect seed %d", seed)
			return
		}
	}
	t.Fatal("no redirected chaos follow-up with poison on the guardian")
}
