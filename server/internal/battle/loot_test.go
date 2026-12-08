package battle

import (
	"math/rand/v2"
	"testing"
)

func TestDefeatedEnemyLootUsesComboAndPetOwners(t *testing.T) {
	for _, shared := range []bool{false, true} {
		b := New(rand.New(rand.NewPCG(42, 19)))
		b.ShareExp = shared
		owner := &Fighter{Slot: 0, Player: true, HP: 10}
		other := &Fighter{Slot: 1, Player: true, HP: 10}
		watcher := &Fighter{Slot: 2, Player: true, HP: 10}
		pet := &Fighter{Slot: 5, Pet: true, HP: 10}
		for _, f := range []*Fighter{owner, other, watcher, pet} {
			b.Add(f)
		}
		foe := &Fighter{Slot: EnemySlot(0), HP: 0, Level: 1, Drops: []int{2890}}
		b.Add(foe)
		foe.KilledBy = pet.Slot
		b.settleActionRewards(pet, nil)
		b.settleActionRewards(nil, nil)
		if len(owner.Loot) != 1 || owner.Loot[0] != 2890 || len(other.Loot) != 0 || len(watcher.Loot) != 0 {
			t.Fatalf("shared=%t: the pet's one drop should go to its owner: %v %v %v", shared, owner.Loot, other.Loot, watcher.Loot)
		}

		foe = &Fighter{Slot: EnemySlot(1), HP: 0, Level: 1, Drops: []int{1234, 2138}}
		b.Add(foe)
		foe.KilledBy = other.Slot
		b.settleActionRewards(nil, []*Fighter{owner, pet, other})
		b.settleActionRewards(nil, nil)
		got := append(append([]int{}, owner.Loot...), other.Loot...)
		counts := map[int]int{}
		for _, id := range got {
			counts[id]++
		}
		if counts[2890] != 1 || counts[1234] != 1 || counts[2138] != 1 || len(watcher.Loot) != 0 {
			t.Fatalf("shared=%t: combo must award each item once, to its participants: %v / %v", shared, got, watcher.Loot)
		}
	}
}
