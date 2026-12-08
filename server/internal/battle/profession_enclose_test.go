package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionEncloseUsesNativeRankTargetAndDuration(t *testing.T) {
	for _, tc := range []struct {
		id, status, turns int
		options           string
		practice          ProfessionPractice
	}{
		{15, StFireEnclose, 3, "炎|效%1|回%3|成%100", PracticeProfessionFire},
		{16, StThunderEnclose, 1, "击|效%1|回%1|成%100", PracticeProfessionThunder},
		{17, StIceEnclose, 3, "冻|效%1|回%3|成%100", PracticeProfessionIce},
	} {
		skill := data.ProfessionSkill{ID: tc.id, Use: 1, MP: 10, Options: tc.options}
		for _, cost := range []struct{ proficiency, mp, physicalRank int }{
			{1000, 20, 0}, {3100, 30, 3}, {6100, 40, 6}, {9100, 50, 9}, {10000, 50, 10},
		} {
			use, ok := ProfessionUse(skill, cost.proficiency)
			if !ok || use.Self || use.MP != cost.mp || use.Rank != cost.physicalRank || use.TargetMode != data.MagicTargetOther {
				t.Fatalf("skill %d has wrong rank, cost or target mode at %+v: %+v", tc.id, cost, use)
			}
		}

		b := New(rnd(3))
		caster := &Fighter{Slot: 0, Player: true, HP: 200}
		ally := &Fighter{Slot: 1, Player: true, HP: 200}
		b.Add(caster)
		b.Add(ally)
		var learned []ProfessionPractice
		b.OnProfessionPractice = func(f *Fighter, practice ProfessionPractice) {
			if f != caster {
				t.Error("the original caster should receive the practice")
			}
			learned = append(learned, practice)
		}
		var events []Event
		cmd := Command{Kind: Profession, Target: ally.Slot, ProfessionRank: 10, ProfessionSkill: &skill}
		b.useProfessionSkill(caster, cmd, &events)
		b.useProfessionSkill(caster, cmd, &events)
		if len(events) != 2 || events[0].Result != MagicHit || events[1].Result != MagicFail ||
			ally.status[tc.status] != tc.turns+1 || ally.encloseRank != 10 || len(learned) != 1 || learned[0] != tc.practice {
			t.Fatalf("skill %d has unexpected ally targeting, reapplication or practice: %+v", tc.id, events)
		}
		for range tc.turns + 1 {
			b.statusSeq(ally, Command{Kind: Guard}, &events)
		}
		if ally.Status() != StNone {
			t.Errorf("skill %d failed to expire", tc.id)
		}
	}
}

func TestProfessionEnclosePhysicalHitUsesGuardianAndNativeProc(t *testing.T) {
	var seed uint64
	found := false
	for ; seed < 100 && !found; seed++ {
		b := New(rnd(seed))
		caster := &Fighter{Slot: 0, Player: true, Level: 50, HP: 1000, MaxHP: 1000, Atk: 180}
		target := &Fighter{Slot: 10, Player: true, Level: 50, HP: 1000, MaxHP: 1000, guard: true}
		guardian := &Fighter{Slot: 15, Pet: true, Level: 50, HP: 1000, MaxHP: 1000}
		for _, f := range []*Fighter{caster, target, guardian} {
			b.Add(f)
		}
		b.guardian[target.Slot] = guardian.Slot
		caster.status[StFireEnclose], caster.encloseRank = 2, 10
		var events []Event
		b.skillAttack(caster, Command{Kind: Attack, Target: target.Slot}, &events)
		if guardian.Status() == StEncloseBurn {
			found = true
			if len(events) == 0 || events[0].Guardian != guardian.Slot || events[0].Status != StEncloseBurn ||
				events[0].Damage <= 0 || target.Status() != StNone || guardian.status[StEncloseBurn] != 4 {
				t.Fatalf("failed to apply proc only to the actual defender: %+v", events)
			}
		}
	}
	if !found {
		t.Fatal("no ordinary hit applied fire enclose")
	}

	for _, tc := range []struct{ rank, coat, chance, turns int }{
		{0, StIceEnclose, 20, 1}, {5, StIceEnclose, 30, 2}, {10, StIceEnclose, 40, 3}, {10, StThunderEnclose, 40, 1},
	} {
		for _, roll := range []int{tc.chance - 1, tc.chance} {
			var seed uint64
			for New(rnd(seed)).randi(1, 100) != roll {
				seed++
			}
			b := New(rnd(seed))
			attacker, defender := &Fighter{HP: 100}, &Fighter{HP: 100}
			attacker.status[tc.coat], attacker.encloseRank = 2, tc.rank
			b.applyEncloseHit(attacker, defender)
			status := StEncloseBurn + tc.coat - StFireEnclose
			if roll < tc.chance && defender.status[status] != tc.turns+1 ||
				roll == tc.chance && defender.Status() != StNone {
				t.Errorf("wrong proc at rank %d, roll %d: %d", tc.rank, roll, defender.Status())
			}
		}
	}
}

func TestProfessionEncloseAilmentsUseNativeTurnOrder(t *testing.T) {
	b := New(rnd(1))
	f := &Fighter{Slot: 0, Player: true, HP: 120, MaxHP: 200, Quick: 82, MP: 33,
		Ride: &Mount{HP: 200, MaxHP: 200}, Base: [4]float64{0, 0, 0, 1800}}
	enemy := &Fighter{Slot: 10, Player: true, HP: 1000}
	b.Add(f)
	b.Add(enemy)
	f.EquippedMagic.ProfessionResist[ProfessionFire] = 20
	f.status[StEncloseBurn] = 4
	var events []Event
	if _, ok := b.statusSeq(f, Command{Kind: Guard}, &events); ok || f.HP != 0 ||
		f.Ride.HP != 200 || len(events) != 1 || events[0].Damage != 120 || !events[0].Dead || events[0].Effect != 101699 {
		t.Fatalf("burn should use fire resistance and knock out only the rider before the action: %+v", events)
	}

	f.HP, f.status[StEncloseBurn], f.status[StEncloseFrost] = 120, 0, 2
	events = nil
	if _, ok := b.statusSeq(f, Command{Kind: Guard}, &events); !ok || f.FixQuick != 1620 ||
		f.Quick != 82 || len(events) != 2 || events[0].Effect != 101700 || events[1].StatVal != -1 {
		t.Fatalf("frost should modify only FIXDEX and show its original effect: %+v", events)
	}
	f.status[StEncloseFrost], f.status[StEncloseShock], f.ProfessionRecoveryRank = 0, 2, 10
	b.Resolve(map[int]Command{f.Slot: {Kind: Guard}, enemy.Slot: {Kind: Guard}})
	if f.FixQuick != 82 || f.HP != 160 || f.canMove() {
		t.Fatalf("shock should block action, trigger status recovery and leave temporary FIXDEX restored: %+v", f)
	}
	events = nil
	if _, ok := b.statusSeq(f, Command{Kind: Guard}, &events); ok || !f.canMove() || f.HP != 160 ||
		len(events) != 2 || events[0].Kind != Cure || events[1].Kind != Stun || events[1].Status != StNone {
		t.Fatalf("shock must clear after blocking the last action, with no stale UI status: %+v", events)
	}
}

func TestProfessionEncloseInitiativeUsesNativePenalty(t *testing.T) {
	b := New(rnd(8))
	caster := &Fighter{Slot: 0, Player: true, HP: 1000, Quick: 120,
		Ride: &Mount{HP: 1000, Quick: 1000}}
	target := &Fighter{Slot: 10, Player: true, HP: 1000, Quick: 95}
	b.Add(caster)
	b.Add(target)
	events := b.Resolve(map[int]Command{
		caster.Slot: {Kind: Profession, Target: caster.Slot, ProfessionSkill: &data.ProfessionSkill{ID: 16}, ProfessionRank: 10},
		target.Slot: {Kind: Guard},
	})
	if len(events) != 2 || events[0].Actor != target.Slot || events[0].Kind != Guard ||
		events[1].Status != StThunderEnclose {
		t.Fatalf("casting should use the original 30–50%% initiative penalty without mount speed: %+v", events)
	}
}
