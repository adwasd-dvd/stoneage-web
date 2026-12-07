package battle

import (
	"math/rand/v2"
	"testing"
)

func TestDuelPointDefeatsSplitAcrossDistinctOwners(t *testing.T) {
	b := New(rand.New(rand.NewPCG(1, 2)))
	b.ShareExp, b.DuelPointBattle = true, true
	lead := &Fighter{Slot: 0, Player: true, HP: 100, DuelPoints: 500}
	ally := &Fighter{Slot: 1, Player: true, HP: 100, DuelPoints: 30}
	pet := &Fighter{Slot: 5, Pet: true, HP: 100}
	foe := &Fighter{Slot: EnemySlot(0), HP: 10, Exp: 200, DuelPoints: 120}
	other := &Fighter{Slot: EnemySlot(1), HP: 10}
	for _, f := range []*Fighter{lead, ally, pet, foe, other} {
		b.Add(f)
	}
	foe.HP, foe.KilledBy = 0, pet.Slot
	b.settleActionRewards(nil, []*Fighter{lead, pet, ally})
	b.settleActionRewards(nil, nil)
	if lead.DuelDelta != 6 || ally.DuelDelta != 6 || pet.DuelDelta != 0 ||
		foe.DuelDelta != -12 || lead.SharedExp != 0 {
		t.Fatalf("combo: lead=%d ally=%d pet=%d foe=%d XP=%d",
			lead.DuelDelta, ally.DuelDelta, pet.DuelDelta, foe.DuelDelta, lead.SharedExp)
	}
	other.HP, other.KilledBy = 0, pet.Slot
	b.settleActionRewards(pet, nil)
	if lead.DuelDelta != 7 || ally.DuelDelta != 6 {
		t.Fatalf("zero-DP enemy's defeat still credits the pet's owner: %d, %d",
			lead.DuelDelta, ally.DuelDelta)
	}

	ally.HP = 0
	b.settleActionRewards(foe, nil)
	if ally.DuelDelta != 3 {
		t.Fatalf("opponent takes ten percent of the defeated player's points: %d", ally.DuelDelta)
	}
}
