package battle

// shareDefeatedEnemyExp mirrors BATTLE_AddProfit with EXPSHARE: the
// award comes from the newly defeated enemy and uses each recipient's level.
func (b *Battle) shareDefeatedEnemyExp(combined []*Fighter) {
	if !b.ShareExp || b.PvP {
		return
	}
	for _, enemy := range b.F[SideOffset:] {
		if enemy == nil || !enemy.Enemy() || enemy.HP > 0 || enemy.Captured || enemy.expCounted ||
			enemy.KilledBy < 0 || enemy.KilledBy >= SideOffset {
			continue
		}
		enemy.expCounted = true
		for _, attacker := range combined {
			if attacker.Side() == 0 {
				addSharedExperience(attacker, enemy)
			}
		}
		for _, recipient := range b.F[:SideOffset] {
			if !recipient.Alive() || !recipient.canMove() {
				continue
			}
			addSharedExperience(recipient, enemy)
			if recipient.Pet && !b.NoRisk {
				if enemy.Level > recipient.Level {
					recipient.AIDelta += AIFixPetGoldWin
				} else {
					recipient.AIDelta += AIFixPetWin
				}
			}
		}
	}
}

func addSharedExperience(recipient, enemy *Fighter) {
	recipient.SharedExp += KillExp(enemy.Exp, recipient.Level, enemy.Level)
	if recipient.riding() {
		recipient.Ride.SharedExp += KillExp(enemy.Exp, recipient.Ride.Level, enemy.Level) * 3 / 5
	}
}
