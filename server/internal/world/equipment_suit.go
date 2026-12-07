package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

type equipmentSuit struct {
	battle                                battle.EquipmentSuit
	water, maxHP                          int
	attackPercent                         int
	attack, defense, quick                int
	attackRatio, defenseRatio, quickRatio int
}

func (w *World) refreshEquipmentSuit(e *entity) {
	e.equipmentSuit = w.readEquipmentSuit(e.inv)
	e.water = e.equipmentSuit.water
}

// ITEM_CheckSuitEquip selects the first suit in equipment slot order that
// appears at least three times. Later pieces overwrite values from earlier ones.
func (w *World) readEquipmentSuit(inv *inventory) equipmentSuit {
	var codes [data.EquipSlots]int
	for slot, item := range inv[:data.EquipSlots] {
		if def := w.itemDef(item); def != nil {
			codes[slot] = def.SuitCode
		}
	}
	selected := 0
	for _, code := range codes {
		if code <= 0 {
			continue
		}
		count := 0
		for _, candidate := range codes {
			if candidate == code {
				count++
			}
		}
		if count >= 3 {
			selected = code
			break
		}
	}
	if selected == 0 {
		return equipmentSuit{}
	}

	var values equipmentSuit
	suit := &values.battle
	keys := [...]struct {
		name string
		dest *int
	}{
		{"VIT", &values.maxHP}, {"FSTR", &values.attackPercent}, {"MSTR", &values.attack}, {"MTGH", &values.defense}, {"MDEX", &values.quick},
		{"SUITSTRP", &values.attackRatio}, {"SUITTGH_P", &values.defenseRatio}, {"SUITDEXP", &values.quickRatio},
		{"HP", &suit.RoundHP}, {"MP", &suit.RoundMP},
		{"RESIST", &suit.StatusResist}, {"COUNTER", &suit.Counter}, {"M_POW", &suit.MagicPower},
		{"EARTH", &suit.Attr[0]}, {"WRITER", &suit.Attr[1]}, {"FIRE", &suit.Attr[2]}, {"WIND", &suit.Attr[3]},
		{"WDUCKPOWER", &suit.Dodge}, {"RENOCASE", &suit.WeakenResist},
		{"WAST", &values.water}, {"SUITPOISON", &suit.Poison},
		{"M2_POW", &suit.MagicPowerChance}, {"UN_POW_M", &suit.MagicReduction},
	}
	for slot, code := range codes {
		if code != selected {
			continue
		}
		item := inv[slot]
		arg := item.Arg
		if arg == "" {
			arg = w.itemDef(item).Argument
		}
		for _, key := range keys {
			if raw, ok := data.ArgField(arg, key.name); ok {
				*key.dest = data.Atoi(raw)
			}
		}
	}

	return values
}

func (s equipmentSuit) apply(stats *workStats) {
	stats.Suit = s.battle
	// Other_DefcharWorkInt applies the integer FSTR adjustment before the
	// flat attack increase. The three percentage bonuses require a positive
	// base and truncate the full result after adding the flat increase.
	stats.Atk += stats.Atk * s.attackPercent / 100
	stats.Atk = suitStat(stats.Atk, s.attack, s.attackRatio)
	stats.Def = suitStat(stats.Def, s.defense, s.defenseRatio)
	stats.Quick = suitStat(stats.Quick, s.quick, s.quickRatio)
	stats.MaxHP += s.maxHP
}

func suitStat(base, flat, percent int) int {
	if base <= 0 {
		return base + flat
	}
	return int(float64(base+flat) + float64(base*percent)/100)
}
