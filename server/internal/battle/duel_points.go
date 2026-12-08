package battle

func (b *Battle) settleActionRewards(actor *Fighter, combo []*Fighter) {
	if b.DuelPointBattle {
		b.settleDuelPointDefeats(actor, combo)
	} else {
		b.shareDefeatedEnemyExp(combo)
	}
}

// settleDuelPointDefeats is BATTLE_AddDuelPoint for PvE. Points belong to
// the owners of the attack commands, including owners of participating pets.
func (b *Battle) settleDuelPointDefeats(actor *Fighter, combo []*Fighter) {
	for _, defeated := range b.F {
		if defeated == nil || defeated.Pet || defeated.Captured || defeated.Escaped {
			continue
		}
		if defeated.Alive() {
			defeated.dpDeathCounted = false
			continue
		}
		if defeated.dpDeathCounted {
			continue
		}
		defeated.dpDeathCounted = true
		lost := max(0, defeated.DuelPoints/10)
		defeated.DuelDelta -= lost

		source := actor
		if len(combo) != 0 {
			source = combo[0]
		} else if source == nil && defeated.KilledBy >= 0 && defeated.KilledBy < Slots {
			source = b.F[defeated.KilledBy]
		}
		if source != nil && source.Side() != defeated.Side() {
			if len(combo) == 0 {
				if owner := b.pointOwner(source); owner != nil {
					owner.DuelDelta += max(1, lost)
				}
			} else {
				var owners [Slots]*Fighter
				for _, attacker := range combo {
					if owner := b.pointOwner(attacker); owner != nil {
						owners[owner.Slot] = owner
					}
				}
				splitDuelPoints(owners[:], lost)
			}
			continue
		}
		var opponents [SideOffset]*Fighter
		sideBase := (1 - defeated.Side()) * SideOffset
		for i, f := range b.F[sideBase : sideBase+SideOffset] {
			if f == nil {
				f = b.waitingRescuers[sideBase+i] // BATTLE_AddDpAlive includes pending rescuers.
			}
			if f.Alive() && f.Player {
				opponents[i] = f
			}
		}
		splitDuelPoints(opponents[:], lost)
	}
}

func (b *Battle) pointOwner(f *Fighter) *Fighter {
	if f.Pet {
		f = b.F[f.Slot-5]
	}
	if f != nil && f.Player && !f.Escaped {
		return f
	}
	return nil
}

func splitDuelPoints(recipients []*Fighter, points int) {
	count := 0
	for _, f := range recipients {
		if f != nil {
			count++
		}
	}
	if count == 0 {
		return
	}
	share := max(1, points/count)
	for _, f := range recipients {
		if f != nil {
			f.DuelDelta += share
		}
	}
}
