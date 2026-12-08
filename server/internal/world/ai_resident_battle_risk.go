package world

import (
	"slices"

	"sa/server/internal/battle"
)

type residentBattleConsequence struct {
	CharmDelta           int     `json:"baseCharmDelta,omitempty"`
	LoyaltyModifierDelta float64 `json:"battlePetLoyaltyModifierDelta,omitempty"`
}

type residentBattleRisk struct {
	Scope             string                     `json:"scope"`
	AutoEscapePolicy  string                     `json:"autoEscapePolicy"`
	PlayerDown        residentBattleConsequence  `json:"playerDown"`
	PlayerFlown       residentBattleConsequence  `json:"playerFlown"`
	BattlePetDown     *residentBattleConsequence `json:"battlePetDown,omitempty"`
	BattlePetFlown    *residentBattleConsequence `json:"battlePetFlown,omitempty"`
	BattlePetFled     *residentBattleConsequence `json:"battlePetFled,omitempty"`
	DownedPetRecalled *residentBattleConsequence `json:"downedPetRecalled,omitempty"`
}

// Forecasts each settlement event independently using the character's current
// stats. The pet modifier is just one input to the displayed loyalty.
func (w *World) residentReadBattleRisk(e *entity) *residentBattleRisk {
	forecast := &residentBattleRisk{Scope: "wildPvEIfEncountered"}
	pet := w.petAt(e, e.pets.Battle)
	fightAtLocation := e.fight
	if fightAtLocation == nil && w.game.Battle != nil {
		trigger := e
		if e.party != nil && e.party.slots[0] != nil {
			trigger = e.party.slots[0]
		}
		if area := w.game.Battle.AreaAt(trigger.floor, trigger.x, trigger.y); area != nil &&
			area.ProbMax > 0 && w.Rules.EncounterRate > 0 && !w.encounterBlocked(trigger) && !trigger.hasAngelEncounterProtection() {
			fightAtLocation = &fight{room: &battleRoom{practiceArea: area, members: w.battleMembers(trigger)}}
		}
	}
	forecast.AutoEscapePolicy = w.residentReadAutoEscapePolicy(e, fightAtLocation)

	pvp, noRisk := false, false
	if e.fight != nil {
		forecast.Scope = "currentBattle"
		pvp, noRisk = e.fight.room.pvp, e.fight.b.NoRisk
		pet = w.petAt(e, e.fight.pet)
	}
	div := deadDiv(e)
	consequence := func(charm, loyalty int) residentBattleConsequence {
		result := residentBattleConsequence{CharmDelta: max(0, min(100, e.char.Charm+charm)) - e.char.Charm}
		if pet != nil {
			after := max(battle.MinVariableAI, min(battle.MaxVariableAI, pet.VariableAI+loyalty))
			result.LoyaltyModifierDelta = float64(after-pet.VariableAI) / 100
		}
		return result
	}

	if !pvp && !noRisk {
		forecast.PlayerDown = consequence(battle.CHFixPlayerDead/div, battle.AIFixPlayerDead/div)
		forecast.PlayerFlown = consequence(battle.CHFixPlayerUltimate/div, battle.AIFixPlayerUltimate/div)
	}
	if pet != nil {
		down, flown, fled := residentBattleConsequence{}, residentBattleConsequence{}, consequence(battle.CHFixPetEscape, 0)
		if !noRisk {
			recalled := consequence(0, battle.AIFixPetDead/div)
			if pvp {
				// PvP ordinary settlement skips the penalty, but recall
				// uses settleRecalled and still applies it.
				forecast.DownedPetRecalled = &recalled
			} else {
				down, flown = recalled, consequence(0, battle.AIFixPetUltimate/div)
			}
		}
		forecast.BattlePetDown, forecast.BattlePetFlown, forecast.BattlePetFled = &down, &flown, &fled
	}
	return forecast
}

func (w *World) residentReadAutoEscapePolicy(e *entity, ft *fight) string {
	switch {
	case slices.Contains(w.Rules.NoEscapeFloors, e.floor):
		return "mapDisallowsEscape"
	case ft == nil:
		return "noWildEncounterHere"
	case ft.room.pvp:
		return "pvp"
	case ft.room.npc != nil || ft.room.onEnd != nil:
		return "guardedBattle"
	case w.residentEscapesWildEncounter(e, ft):
		return "escapeIncidentalEncounter"
	default:
		return "noAutomaticTravelEscape"
	}
}
