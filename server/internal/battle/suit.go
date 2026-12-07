package battle

// EquipmentSuit holds the active player suit's combat work values.
type EquipmentSuit struct {
	RoundHP, RoundMP                         int
	StatusResist, WeakenResist               int
	Counter, MagicPower, Dodge               int
	MagicPowerChance, MagicReduction, Poison int
	Attr                                     [4]int
}

// The physical damage calculation reads the suit's elements. Battle spells
// use the separate BATTLE_GetAttr in battle_magic.c, which omits them.
func (f *Fighter) physicalAttrs() [4]int {
	attr := f.attrs()
	bonus := f.Suit.Attr
	if f.reversed {
		bonus[0], bonus[2], bonus[1], bonus[3] = bonus[2], bonus[0], bonus[3], bonus[1]
	}
	for i, extra := range bonus {
		if extra != 0 {
			attr[i] = max(0, min(100, attr[i]+extra))
		}
	}
	return attr
}
