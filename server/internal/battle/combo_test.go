package battle

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/data"
)

func TestAutoAttackTargetPrefersLivingVisibleFrontRow(t *testing.T) {
	b := New(rand.New(rand.NewPCG(1, 2)))
	back := &Fighter{Slot: 10, HP: 1, MaxHP: 100}
	front := &Fighter{Slot: 15, HP: 25, MaxHP: 100}
	hidden := &Fighter{Slot: 16, HP: 2, MaxHP: 60, hidden: true}
	for _, f := range []*Fighter{back, front, hidden} {
		b.Add(f)
	}
	if got := b.AutoAttackTarget(0); got != front.Slot {
		t.Fatalf("front row target = %d, want %d", got, front.Slot)
	}
	front.HP = 0
	if got := b.AutoAttackTarget(0); got != back.Slot {
		t.Fatalf("after knockout target = %d, want %d", got, back.Slot)
	}
	back.HP = 0
	if got := b.AutoAttackTarget(0); got != -1 {
		t.Fatalf("an unseen foe was selected: %d", got)
	}
}

func TestCombinedKnockoutAwardsOnlyActualParticipantsBonus(t *testing.T) {
	for seed := uint64(1); seed <= 32; seed++ {
		b := New(rand.New(rand.NewPCG(seed, 42)))
		b.ShareExp = true
		first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 125, Quick: 500}
		second := &Fighter{Slot: 1, Player: true, Level: 30, HP: 100, MaxHP: 100, Atk: 125, Quick: 200}
		pet := &Fighter{Slot: 5, Pet: true, Level: 20, HP: 100, MaxHP: 100, Loyalty: 100}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5, MaxHP: 300, Exp: 150, Tactics: "gu:1"}
		for _, f := range []*Fighter{first, second, pet, foe} {
			b.Add(f)
		}
		events := b.Resolve(map[int]Command{
			0: {Kind: Attack, Target: foe.Slot},
			1: {Kind: Attack, Target: foe.Slot},
			5: {Kind: Guard},
		})
		if len(events) == 0 || events[0].Skill != "合击" {
			continue
		}
		if len(events) != 2 || events[0].Actor != 0 || events[0].Dead ||
			events[1].Actor != 1 || !events[1].Dead || events[1].Skill != "合击" {
			t.Fatalf("both strikes must land before the knockout: %+v", events)
		}
		if first.SharedExp != 300 || second.SharedExp != 200 || pet.SharedExp != 150 {
			t.Fatalf("experience: first %d, second %d, non-participant pet %d",
				first.SharedExp, second.SharedExp, pet.SharedExp)
		}
		return
	}
	t.Fatal("none of the seeded rounds formed a combo")
}

func TestCombinedKnockoutWithoutSharingRewardsOnlyParticipants(t *testing.T) {
	for seed := uint64(1); seed <= 32; seed++ {
		b := New(rand.New(rand.NewPCG(seed, 42)))
		first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 125, Quick: 500,
			Ride: &Mount{HP: 100, MaxHP: 100, Level: 30}}
		second := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Quick: 100}
		pet := &Fighter{Slot: 6, Pet: true, Level: 25, HP: 100, MaxHP: 100, Atk: 125, Quick: 300, Loyalty: 100}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5, MaxHP: 300, Exp: 150, Tactics: "gu:1"}
		for _, f := range []*Fighter{first, second, pet, foe} {
			b.Add(f)
		}
		events := b.Resolve(map[int]Command{
			0: {Kind: Attack, Target: foe.Slot},
			1: {Kind: Guard},
			6: {Kind: Attack, Target: foe.Slot},
		})
		if len(events) == 0 || events[0].Skill != "合击" {
			continue
		}
		b.settleActionRewards(nil, []*Fighter{first, pet}) // a repeated settlement must not add a second award
		if foe.HP > 0 || first.SharedExp != 150 || first.Ride.SharedExp != 60 || second.SharedExp != 0 ||
			pet.SharedExp != 150 || pet.AIDelta != AIFixPetWin {
			t.Fatalf("player=%d mount=%d bystander=%d pet=%d pet loyalty=%d: %+v",
				first.SharedExp, first.Ride.SharedExp, second.SharedExp, pet.SharedExp, pet.AIDelta, events)
		}
		return
	}
	t.Fatal("none of the seeded rounds formed a combo")
}

func TestSingleAttackerMultiHitIsNotGroupCombo(t *testing.T) {
	b := New(rand.New(rand.NewPCG(2, 42)))
	b.ShareExp = true
	player := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Quick: 100}
	pet := &Fighter{Slot: 5, Pet: true, Level: 20, HP: 100, MaxHP: 100, Loyalty: 100, Atk: 40, Quick: 500}
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 6, MaxHP: 100, Exp: 100, Tactics: "gu:1"}
	for _, f := range []*Fighter{player, pet, foe} {
		b.Add(f)
	}
	skill := &data.Skill{Name: "三段", Func: "PETSKILL_ContinuationAttack", Option: "3"}
	events := b.Resolve(map[int]Command{0: {Kind: Guard}, 5: {Kind: Attack, Target: foe.Slot, Skill: skill}})
	if foe.HP != 0 || player.SharedExp != 100 || pet.SharedExp != 100 {
		t.Fatalf("ordinary multi-hit XP: character=%d pet=%d events=%+v", player.SharedExp, pet.SharedExp, events)
	}
	attempts := 0
	for _, e := range events {
		if e.Actor == pet.Slot && e.Kind == Attack {
			attempts++
			if e.Skill == "合击" {
				t.Fatal("one attacker's multi-hit animation is not a group combo")
			}
		}
	}
	if attempts < 2 {
		t.Fatalf("expected multiple attacks from one fighter, got %d", attempts)
	}
}

func comboTestBattle(seed uint64, fighters ...*Fighter) *Battle {
	b := New(rand.New(rand.NewPCG(seed, 24)))
	for _, f := range fighters {
		b.Add(f)
	}
	return b
}

// ComboCheck walks the sorted entries: only neighbours on the same side that
// make a plain melee attack on the same target join, and the opener rolls
// 50% for players and pets, 20% for enemies (battle.c:5436-5523).
func TestComboPlanFollowsComboCheck(t *testing.T) {
	foe := func() *Fighter { return &Fighter{Slot: EnemySlot(0), HP: 100, MaxHP: 100} }
	attack := Command{Kind: Attack, Target: EnemySlot(0)}
	t.Run("rates", func(t *testing.T) {
		const trials = 4000
		players, enemies := 0, 0
		for seed := uint64(0); seed < trials; seed++ {
			p0 := &Fighter{Slot: 0, Player: true, HP: 10, MaxHP: 10}
			p5 := &Fighter{Slot: 5, Pet: true, HP: 10, MaxHP: 10}
			e0 := &Fighter{Slot: EnemySlot(0), HP: 10, MaxHP: 10}
			e1 := &Fighter{Slot: EnemySlot(1), HP: 10, MaxHP: 10}
			b := comboTestBattle(seed, p0, p5, e0, e1)
			ends := b.planCombos([]turnAction{{0, 9, p0}, {5, 8, p5}, {10, 7, e0}, {11, 6, e1}},
				map[int]Command{0: attack, 5: attack, 10: {Kind: Attack, Target: 0}, 11: {Kind: Attack, Target: 0}})
			if ends[0] == 2 {
				players++
			}
			if ends[2] == 4 {
				enemies++
			}
		}
		if players < trials*46/100 || players > trials*54/100 || enemies < trials*17/100 || enemies > trials*23/100 {
			t.Fatalf("combo rates: allies %d/%d, enemies %d/%d", players, trials, enemies, trials)
		}
	})
	t.Run("breaks", func(t *testing.T) {
		for seed := uint64(0); seed < 64; seed++ {
			p0 := &Fighter{Slot: 0, Player: true, HP: 10, MaxHP: 10}
			p1 := &Fighter{Slot: 1, Player: true, HP: 10, MaxHP: 10}
			archer := &Fighter{Slot: 2, Player: true, HP: 10, MaxHP: 10, Weapon: data.ItemBow}
			e0, e1 := foe(), &Fighter{Slot: EnemySlot(1), HP: 10, MaxHP: 10}
			b := comboTestBattle(seed, p0, p1, archer, e0, e1)
			for name, c := range map[string]struct {
				order []turnAction
				cmds  map[int]Command
			}{
				"enemy between": {[]turnAction{{0, 9, p0}, {11, 8, e1}, {1, 7, p1}},
					map[int]Command{0: attack, 11: {Kind: Guard}, 1: attack}},
				"other target": {[]turnAction{{0, 9, p0}, {1, 8, p1}},
					map[int]Command{0: attack, 1: {Kind: Attack, Target: EnemySlot(1)}}},
				"thrown weapon": {[]turnAction{{2, 9, archer}, {0, 8, p0}},
					map[int]Command{2: attack, 0: attack}},
				"skill": {[]turnAction{{0, 9, p0}, {1, 8, p1}},
					map[int]Command{0: attack, 1: {Kind: Attack, Target: EnemySlot(0), Skill: &data.Skill{Func: "PETSKILL_Mighty"}}}},
			} {
				if ends := b.planCombos(c.order, c.cmds); ends != [Slots]int{} {
					t.Fatalf("%s formed a combo: %v", name, ends)
				}
			}
		}
	})
}

// Each strike of one combo carries the same Joint number, the strikes are
// adjacent in the event list and a later combo gets a new number.
func TestComboStrikesShareJointNumber(t *testing.T) {
	var seen []int
	for seed := uint64(1); seed <= 64 && len(seen) < 2; seed++ {
		first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 500}
		second := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 200}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5000, MaxHP: 5000, Exp: 10, Tactics: "gu:1"}
		b := comboTestBattle(seed, first, second, foe)
		b.jointSeq = len(seen) * 10
		events := b.Resolve(map[int]Command{0: {Kind: Attack, Target: foe.Slot}, 1: {Kind: Attack, Target: foe.Slot}})
		var joint []Event
		for _, e := range events {
			if e.Joint > 0 {
				joint = append(joint, e)
			}
		}
		if len(joint) == 0 {
			continue
		}
		if len(joint) != 2 || events[0].Joint != joint[0].Joint || events[1].Joint != joint[0].Joint ||
			joint[0].Actor != 0 || joint[1].Actor != 1 || joint[0].Skill != "合击" {
			t.Fatalf("combo strikes are not one adjacent group: %+v", events)
		}
		if len(seen) > 0 && seen[0] == joint[0].Joint {
			t.Fatalf("two combos reused joint %d", joint[0].Joint)
		}
		seen = append(seen, joint[0].Joint)
	}
	if len(seen) < 2 {
		t.Fatal("too few seeded rounds formed a combo")
	}
}

// Only the opener's command goes through BATTLE_PetLoyalCheck; a pet that
// is absorbed into the combo strikes even with no loyalty.
func TestComboFollowerPetSkipsLoyaltyCheck(t *testing.T) {
	player := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 300}
	pet := &Fighter{Slot: 5, Pet: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 200}
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5000, MaxHP: 5000}
	b := comboTestBattle(3, player, pet, foe)
	attack := Command{Kind: Attack, Target: foe.Slot}
	var ev []Event
	got := b.executeCombo([]turnAction{{0, 9, player}, {5, 8, pet}}, map[int]Command{0: attack, 5: attack}, &ev)
	if len(got) != 2 || got[0] != player || got[1] != pet {
		t.Fatalf("participants = %v, events %+v", got, ev)
	}
	for _, e := range ev {
		if e.Kind == Disobey {
			t.Fatalf("follower loyalty was checked: %+v", ev)
		}
	}
}

// When the opener cannot combine (here a pet with no loyalty and no skills
// does nothing), the next member opens the rest of the group.
func TestComboOpenerDisobeyingLeavesTheRestToCombine(t *testing.T) {
	pet := &Fighter{Slot: 5, Pet: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 900}
	first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 500}
	second := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 200}
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5000, MaxHP: 5000}
	b := comboTestBattle(5, pet, first, second, foe)
	attack := Command{Kind: Attack, Target: foe.Slot}
	var ev []Event
	got := b.executeCombo([]turnAction{{5, 9, pet}, {0, 8, first}, {1, 7, second}},
		map[int]Command{5: attack, 0: attack, 1: attack}, &ev)
	if len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("participants = %v, events %+v", got, ev)
	}
	if len(ev) < 3 || ev[0].Kind != Disobey || ev[0].Actor != pet.Slot || ev[len(ev)-1].Joint == 0 || ev[len(ev)-2].Joint != ev[len(ev)-1].Joint {
		t.Fatalf("events %+v", ev)
	}
}

// When only the opener is left, BATTLE_Combo still runs (the "一人combo"
// path) but BATTLE_AddComboExp needs a second attacker.
func TestSingleMemberComboHasNoComboBonus(t *testing.T) {
	lead := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100}
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 0, MaxHP: 100, Exp: 100}
	b := comboTestBattle(1, lead, foe)
	b.ShareExp = true
	foe.KilledBy = lead.Slot
	b.settleEnemyRewards([]*Fighter{lead})
	if lead.SharedExp != 100 {
		t.Fatalf("shared experience = %d, want 100 without a combo bonus", lead.SharedExp)
	}
}

// With _EQUIT_SEQUENCE the entries sort on dex plus equipment sequence.
func TestEquipmentSequenceMovesTurnOrder(t *testing.T) {
	for seed := uint64(0); seed < 32; seed++ {
		quick := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 150}
		belted := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 100, Sequence: 100}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
		b := comboTestBattle(seed, quick, belted, foe)
		events := b.Resolve(map[int]Command{0: {Kind: Attack, Target: foe.Slot}, 1: {Kind: Attack, Target: EnemySlot(0) + 1}})
		for _, e := range events {
			if e.Kind == Attack {
				if e.Actor != belted.Slot {
					t.Fatalf("seed %d: %d acted before the belted fighter: %+v", seed, e.Actor, events)
				}
				break
			}
		}
	}
}

// A solo strike from the opener that ends the battle stops the group: the
// next member's status sequence must not run (no posthumous poison death).
func TestComboSoloOpenerEndingBattleStopsTheRest(t *testing.T) {
	opener := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 300, Quick: 500}
	poisoned := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 200}
	poisoned.status[StParalysis], poisoned.status[StDeepPoison] = 3, 2
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 1, MaxHP: 100}
	b := comboTestBattle(7, opener, poisoned, foe)
	attack := Command{Kind: Attack, Target: foe.Slot}
	var ev []Event
	got := b.executeCombo([]turnAction{{0, 9, opener}, {1, 8, poisoned}}, map[int]Command{0: attack, 1: attack}, &ev)
	if over, _ := b.Over(); !over || got != nil {
		t.Fatalf("opener should end the battle alone: over=%v got=%v events %+v", over, got, ev)
	}
	if poisoned.HP != 100 {
		t.Fatalf("status ticked after the battle ended: HP %d, events %+v", poisoned.HP, ev)
	}
	for _, e := range ev {
		if e.Actor == poisoned.Slot {
			t.Fatalf("event after the battle ended: %+v", ev)
		}
	}
}

// A planned member downed and revived in place before the combo's turn keeps
// its combo slot: the BATTLE_COM_COMBO loop (battle.c:10397-10420) only checks
// the combo number, battle mode, BATTLE_CanMoveCheck and HP, not the command
// the knockout cleared, so it strikes and takes the combo share.
func TestComboRevivedMemberStillStrikes(t *testing.T) {
	first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 500}
	revived := &Fighter{Slot: 1, Player: true, Level: 20, HP: 0, MaxHP: 100, Atk: 30, Quick: 300}
	third := &Fighter{Slot: 2, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30, Quick: 200}
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5, MaxHP: 100, Exp: 100}
	b := comboTestBattle(9, first, revived, third, foe)
	b.ShareExp = true
	attack := Command{Kind: Attack, Target: foe.Slot}
	cmds := map[int]Command{0: attack, 1: attack, 2: attack}
	b.OnKnockout = func(f *Fighter) (int, string) { return 50, "复活" }
	var ev []Event
	b.reviveKnockedOutPlayers(cmds, &ev)
	if revived.HP != 50 || cmds[1].Kind != None {
		t.Fatalf("revive: HP %d command %v", revived.HP, cmds[1].Kind)
	}
	got := b.executeCombo([]turnAction{{0, 9, first}, {1, 8, revived}, {2, 7, third}}, cmds, &ev)
	if len(got) != 3 || got[1] != revived {
		t.Fatalf("participants = %v, events %+v", got, ev)
	}
	b.settleActionRewards(nil, got)
	if foe.HP != 0 || revived.SharedExp != 200 || first.SharedExp != 200 || third.SharedExp != 200 {
		t.Fatalf("foe HP %d, experience %d/%d/%d", foe.HP, first.SharedExp, revived.SharedExp, third.SharedExp)
	}
}

// BATTLE_Combo stops listing strikes once the defender or the next member is
// down before its strike; the summed damage is then never applied.
func TestComboStopsAtFallenDefenderOrMember(t *testing.T) {
	newGroup := func() (*Battle, []*Fighter, *Fighter) {
		a := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30}
		m := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30}
		c := &Fighter{Slot: 2, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5000, MaxHP: 5000}
		return comboTestBattle(5, a, m, c, foe), []*Fighter{a, m, c}, foe
	}
	b, group, foe := newGroup()
	group[1].HP = 0
	var ev []Event
	b.strikeTogether(group, foe.Slot, &ev)
	if n := countJoint(ev); n != 1 || foe.HP != 5000 {
		t.Fatalf("dead member: %d joint strikes, foe HP %d: %+v", n, foe.HP, ev)
	}
	b, group, foe = newGroup()
	foe.HP = 0
	ev = nil
	b.strikeTogether(group, foe.Slot, &ev)
	if n := countJoint(ev); n != 0 {
		t.Fatalf("dead defender: %d joint strikes: %+v", n, ev)
	}
}

// A combo has no counter phase and lands the summed damage once, on the
// last member's event; revives are not part of the joint group.
func TestComboSumsDamageOnLastStrikeWithoutCounter(t *testing.T) {
	for seed := uint64(1); seed <= 32; seed++ {
		a := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30}
		m := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 30}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5000, MaxHP: 5000, Atk: 300, Quick: 5000}
		b := comboTestBattle(seed, a, m, foe)
		var ev []Event
		b.strikeTogether([]*Fighter{a, m}, foe.Slot, &ev)
		var joint []Event
		for _, e := range ev {
			if e.Kind == Counter || e.Kind == Revive {
				t.Fatalf("seed %d: %s event inside combo: %+v", seed, e.Kind, ev)
			}
			if e.Joint > 0 {
				joint = append(joint, e)
			}
		}
		if len(joint) != 2 {
			t.Fatalf("seed %d: joint strikes %+v", seed, ev)
		}
		sum := joint[0].Damage + joint[1].Damage
		if joint[0].HP != 5000 || joint[1].HP != 5000-sum || foe.HP != 5000-sum {
			t.Fatalf("seed %d: HP %d/%d foe %d sum %d", seed, joint[0].HP, joint[1].HP, foe.HP, sum)
		}
	}
}

func countJoint(ev []Event) int {
	n := 0
	for _, e := range ev {
		if e.Joint > 0 {
			n++
		}
	}
	return n
}
