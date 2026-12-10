package battle

// BATTLE_AddProfit assigns the drop to one attacker before granting
// separately calculated experience to eligible shared-EXP recipients.
func (b *Battle) settleEnemyRewards(combined []*Fighter) {
	if b.PvP {
		return
	}
	for _, enemy := range b.F[SideOffset:] {
		if enemy == nil || !enemy.Enemy() || enemy.HP > 0 || enemy.Captured || enemy.rewardsCounted ||
			enemy.KilledBy < 0 || enemy.KilledBy >= SideOffset {
			continue
		}
		enemy.rewardsCounted = true
		b.assignEnemyLoot(enemy, combined)
		if !b.ShareExp {
			if len(combined) > 1 && combined[0].Side() == 0 {
				enemy.experienceAwarded = true
				for _, attacker := range combined {
					b.awardDefeatExperience(attacker, enemy)
				}
			} else if attacker := b.F[enemy.KilledBy]; attacker != nil && attacker.Pet {
				enemy.experienceAwarded = true
				b.awardDefeatExperience(attacker, enemy)
			}
			continue
		}
		// BATTLE_AddComboExp needs a second entry in the attack list
		// (battle.c:6708-6711); a combo left with only its opener has none.
		for _, attacker := range combined {
			if len(combined) > 1 && attacker.Side() == 0 {
				addSharedExperience(attacker, enemy)
			}
		}
		for _, recipient := range b.F[:SideOffset] {
			// GMSV sets CHAR_DOOMTIME when accepting the spell command,
			// before faster allies can defeat an enemy on that turn.
			if !recipient.Alive() || !recipient.canMove() || recipient.chargeQueued || recipient.ProfessionCharging() {
				continue
			}
			b.awardDefeatExperience(recipient, enemy)
		}
	}
}

// ExperienceFromLastHit identifies defeats that still need a final-strike award.
func (f *Fighter) ExperienceFromLastHit(slot int) bool {
	return f != nil && f.Enemy() && f.HP <= 0 && f.KilledBy == slot && !f.experienceAwarded
}

func (b *Battle) awardDefeatExperience(recipient, enemy *Fighter) {
	addSharedExperience(recipient, enemy)
	if recipient.Pet && !b.NoRisk {
		if enemy.Level > recipient.Level {
			recipient.AIDelta += AIFixPetGoldWin
		} else {
			recipient.AIDelta += AIFixPetWin
		}
	}
}

func addSharedExperience(recipient, enemy *Fighter) {
	recipient.SharedExp += KillExp(enemy.Exp, recipient.Level, enemy.Level)
	if recipient.riding() {
		recipient.Ride.SharedExp += KillExp(enemy.Exp, recipient.Ride.Level, enemy.Level) * 3 / 5
	}
}
