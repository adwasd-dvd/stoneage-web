package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionEntwineSuppressesOnlyThePendingAction(t *testing.T) {
	b := New(rnd(1))
	a := &Fighter{Slot: 0, Player: true, HP: 400, MaxHP: 400}
	target := &Fighter{Slot: 10, Player: true, HP: 200, MaxHP: 400, Quick: 100, ProfessionRecoveryRank: 2}
	b.Add(a)
	b.Add(target)
	skill := data.ProfessionSkill{ID: 46, Use: 1, MP: 13, Options: "缠|成%100|敏%30|回%5"}
	use, ok := ProfessionUse(skill, 5100)
	if !ok || use.MP != 13 || use.Rank != 5 || !b.ValidProfessionTarget(a, target.Slot, use) || b.ValidProfessionTarget(a, a.Slot, use) {
		t.Fatalf("incorrect native parameters: %+v", use)
	}
	events := []Event{}
	b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot, ProfessionSkill: &skill, ProfessionRank: use.Rank}, &events)
	if target.status[StEntwine] != 6 || target.FixQuick != 50 || target.Quick != 100 || len(events) != 2 ||
		events[0].Status != StEntwine || events[1].StatVal != -50 {
		t.Fatalf("the cast did not change fixed dexterity for the current round: %+v", events)
	}
	events = nil
	if _, ok := b.statusSeq(target, Command{Kind: Attack}, &events); ok || target.HP != 216 {
		t.Fatalf("the pending command should be blocked and trigger status recovery: %+v", events)
	}
	events = b.Resolve(map[int]Command{0: {Kind: Guard}, 10: {Kind: Guard}})
	if target.FixQuick != 100 || target.Quick != 100 || target.status[StEntwine] != 4 {
		t.Fatalf("pre-command recomputation did not restore dexterity: %+v", events)
	}
	for _, e := range events {
		if e.Actor == target.Slot && e.Kind == Guard {
			return
		}
	}
	t.Fatalf("the following round's command was lost: %+v", events)
}

func TestProfessionDragnetUsesOccupiedSlotsAndCancelsCharge(t *testing.T) {
	b := New(rnd(1))
	a := &Fighter{Slot: 0, Player: true, HP: 400, MaxHP: 400}
	b.Add(a)
	for id := 10; id < 20; id++ {
		b.Add(&Fighter{Slot: id, Player: id == 10, HP: 200, MaxHP: 400})
	}
	target := b.F[10]
	b.F[11].HP = 0
	b.F[12].Escaped = true
	b.F[13].status[StDragnet] = 2
	if got := b.dragnetChance(1, 80); got != 64 {
		t.Fatalf("dead slots count, but escaped and already netted slots do not: %d", got)
	}
	for id := 11; id <= 13; id++ {
		b.F[id].HP, b.F[id].Escaped, b.F[id].status[StDragnet] = 200, false, 0
	}
	skill := data.ProfessionSkill{ID: 48, Use: 1, MP: 11, Options: "罗|成%100|回%2"}
	use, ok := ProfessionUse(skill, 10000)
	if !ok || use.MP != 11 || use.Rank != 10 {
		t.Fatalf("incorrect native parameters: %+v", use)
	}
	target.professionChargeTurns = 2
	b.professionChargers = map[*Fighter]struct{}{target: {}}
	target.ProfessionRecoveryRank = 2
	cmd := Command{Kind: Profession, Target: target.Slot, ProfessionSkill: &skill, ProfessionRank: use.Rank}
	var events []Event
	target.status[StPoison] = 3
	b.useProfessionSkill(a, cmd, &events)
	if events[0].Result != MagicFail || target.professionChargeTurns != 2 {
		t.Fatal("the cast must respect the existing abnormal status")
	}
	target.status[StPoison] = 0
	events = nil
	b.useProfessionSkill(a, cmd, &events)
	if events[0].Result != MagicHit || target.status[StDragnet] != 3 || target.professionChargeTurns != 0 ||
		len(b.professionChargers) != 0 || target.canMove() {
		t.Fatalf("netting did not cancel the charge or block movement: %+v", events)
	}
	events = nil
	for remaining := 2; remaining >= 0; remaining-- {
		if _, ok := b.statusSeq(target, Command{Kind: Attack}, &events); ok || target.status[StDragnet] != remaining {
			t.Fatalf("wrong net duration at countdown %d: %+v", remaining, events)
		}
	}
	if !target.canMove() || target.HP != 232 {
		t.Fatalf("net expiration or recovery did not settle correctly: HP %d", target.HP)
	}
}
