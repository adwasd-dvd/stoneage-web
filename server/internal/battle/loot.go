package battle

const battleLootLimit = 3 // GMSV GETITEM_MAX

// BATTLE_AddItem and BATTLE_AddExpItem draw from the attack list, not
// from players who are still in the room at the end of the battle.
func (b *Battle) assignEnemyLoot(enemy *Fighter, combined []*Fighter) {
	if len(enemy.Drops) == 0 {
		return
	}
	var owners [SideOffset]*Fighter
	n := 0
	for _, attacker := range combined {
		if owner := b.pointOwner(attacker); owner != nil && owner.Side() != enemy.Side() {
			// The native list has separate entries for a character and their
			// pet. Both entries point to the same owner's loot slots.
			owners[n] = owner
			n++
		}
	}
	if n == 0 {
		if killer := b.F[enemy.KilledBy]; killer != nil {
			if owner := b.pointOwner(killer); owner != nil {
				owners[0], n = owner, 1
			}
		}
	}
	if n == 0 {
		return
	}
	for _, id := range enemy.Drops {
		recipient := owners[0]
		if n > 1 {
			recipient = owners[b.Rnd.IntN(n)]
		}
		if len(recipient.Loot) < battleLootLimit {
			recipient.Loot = append(recipient.Loot, id)
		} else if b.Rnd.IntN(2) == 1 {
			recipient.Loot[b.Rnd.IntN(battleLootLimit)] = id
		}
	}
}
