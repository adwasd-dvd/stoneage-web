package battle

// SilenceThreat checks whether a potential opponent can cast and is a
// possible recipient. Never draw a random number to preview a status roll.
func (b *Battle) SilenceThreat(pet, foe *Fighter) bool {
	if !foe.Alive() || foe.Pet || foe.Side() == pet.Side() || foe.Status() != StNone || foe.professionWard.turns > 0 || b.statusThreshold(pet, foe, StNocast, 50, 30, 1) <= 1 {
		return false
	}
	if foe.Player {
		return foe.MP > 0
	}
	for i, w := range tactic(foe.Tactics, "wa", len(foe.Skills)) {
		s := foe.Skills[i]
		if w <= 0 || s == nil {
			continue
		}
		switch s.Func {
		case "PETSKILL_AttackMagic":
			if b.Magics[magicNum(s.Option, "magic", 313)] != nil {
				return true
			}
		case "PETSKILL_Nocast", "PETSKILL_Barrier", "PETSKILL_Weaken", "PETSKILL_MagicStatusChange", "PETSKILL_Refresh", "PETSKILL_Deeppoison":
			return true
		}
	}
	return false
}
