package world

import (
	"math"
	"strings"

	"sa/server/internal/data"
)

const (
	maxRawBattleExperience = 1_000_000_000 // BATTLE_GetExp with _NEWOPEN_MAXEXP.
	maxPendingExperience   = 1_224_160_000 // CHAR_AddMaxExp.
)

type experienceRecipient string

const (
	expCharacter experienceRecipient = "人"
	expBattlePet experienceRecipient = "宠"
	expMount     experienceRecipient = "骑"
)

// battleExperience matches BATTLE_GetExp's equipment increment. Each item adds
// a percentage of the raw award independently of expRate and timed experience.
func (w *World) battleExperience(e *entity, raw, level, levelLimit int, recipient experienceRecipient) int {
	if raw <= 0 || level >= levelLimit || w.game.Battle.NextLevelExp(level) < 0 {
		return 0
	}
	raw = min(raw, maxRawBattleExperience)
	total := float64(e.addExp.boost(w.Rules.scaleExp(raw)))
	if rate := w.Rules.EquipmentExpRate; rate > 0 {
		for _, it := range e.inv[:data.EquipSlots] {
			if it == nil {
				continue
			}
			if def := w.game.Items[it.ID]; def != nil {
				percent := equipmentExpPercent(def.Argument, recipient)
				total = math.Trunc(total + float64(raw)*float64(percent)*0.01*float64(rate))
			}
		}
	}

	// Use wide arithmetic so high-rate item data cannot wrap to a negative award.
	return int(min(max(0, total), math.MaxInt32))
}

func equipmentExpPercent(arg string, recipient experienceRecipient) int {
	_, common, ok := strings.Cut(arg, "EXPUP")
	if !ok {
		return 0
	}
	// The original scans for these qualifiers in this order, then reads C atoi.
	for _, scope := range [...]experienceRecipient{expCharacter, expBattlePet, expMount} {
		if _, value, ok := strings.Cut(arg, string(scope)); ok {
			if scope == recipient {
				return data.Atoi(value)
			}
			return 0
		}
	}
	return data.Atoi(common)
}
