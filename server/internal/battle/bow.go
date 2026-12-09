package battle

// bowScatter is aBowW (battle/battle.c:8144-8151): for each column of the
// selected target, two orders of the five columns in its row.
var bowScatter = [5][2][5]int{
	{{0, 2, 1, 4, 3}, {0, 1, 2, 3, 4}},
	{{1, 0, 3, 2, 4}, {1, 3, 0, 2, 4}},
	{{2, 4, 0, 1, 3}, {2, 0, 4, 1, 3}},
	{{3, 1, 0, 2, 4}, {3, 1, 0, 2, 4}},
	{{4, 2, 0, 1, 3}, {4, 2, 0, 1, 3}},
}

// bowTargetList is the bow branch of BATTLE_TargetListSet
// (battle/battle.c:8222-8248). One RAND(0,1) picks the column order; each
// column of the target's row is followed by the same column in the paired
// row (rows 0-4 and 10-14 pair with +5, the others with -5). The attacker's
// own slot becomes -1, and slot 10 always holds the -1 terminator.
func (b *Battle) bowTargetList(a *Fighter, target int) [2*SideOffset + 1]int {
	var list [2*SideOffset + 1]int
	for i := range list {
		list[i] = -1
	}
	if target < 0 || target >= Slots {
		return list
	}
	col, row := target%5, target-target%5
	order := bowScatter[col][b.randi(0, 1)]
	for j, c := range order {
		front := row + c
		back := front + 5
		if row != 0 && row != SideOffset {
			back = front - 5
		}
		for k, slot := range [2]int{front, back} {
			if slot == a.Slot {
				slot = -1
			}
			list[2*j+k] = slot
		}
	}
	return list
}

// bowTargetOK is BATTLE_TargetCheck for a list entry. As elsewhere here, a
// fighter underground from 地球一周 cannot be struck.
func (b *Battle) bowTargetOK(slot int) bool {
	return slot >= 0 && slot < Slots && b.F[slot].Alive() && !b.F[slot].hidden
}
