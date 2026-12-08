package world

import (
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

func TestResidentBattleRiskUsesNativeSettlementAndEncounterPolicy(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 1
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingOutskirts, 119, 660)
		e.char.Level, e.char.Charm = 10, 70
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("requires a current battle pet")
			return
		}
		pet.VariableAI = 1200

		program := &activities.Script{ID: "resident-risk-test", Code: [][]string{
			{"set", "原地遇敌", "1"}, {"encounter", "1"},
		}}
		w.startResidentScript(e, program)
		w.residentScriptSetting(e, profile.resident.script, []string{"自动逃跑", "1"})
		stall := residentStall{key: residentStallKey{Kind: residentTrainingRouteStall}}
		risk := w.residentStallFacts(e, stall).BattleRisk
		if risk == nil {
			t.Error("the model request should include training battle risk")
			return
		}
		if risk.Scope != "wildPvEIfEncountered" || risk.AutoEscapePolicy != "escapeIncidentalEncounter" {
			t.Errorf("should report the native travel policy: %+v", risk)
		}
		if risk.PlayerDown != (residentBattleConsequence{CharmDelta: -1, LoyaltyModifierDelta: -0.5}) ||
			risk.PlayerFlown != (residentBattleConsequence{CharmDelta: -2, LoyaltyModifierDelta: -5}) ||
			*risk.BattlePetDown != (residentBattleConsequence{LoyaltyModifierDelta: -2.5}) ||
			*risk.BattlePetFlown != (residentBattleConsequence{LoyaltyModifierDelta: -5}) ||
			*risk.BattlePetFled != (residentBattleConsequence{CharmDelta: -1}) {
			t.Errorf("wrong event forecast for a level-10 owner: %+v", risk)
		}
		if e.fight != nil || e.char.Charm != 70 || pet.VariableAI != 1200 || profile.resident.script.pc != 0 {
			t.Error("reading the tools should leave the world and script untouched")
		}

		w.stepResidentScript(e)
		if got := w.residentReadBattleRisk(e).AutoEscapePolicy; got != "noAutomaticTravelEscape" {
			t.Errorf("wrong policy for a deliberate encounter: %s", got)
		}
		w.Rules.NoEscapeFloors = append(w.Rules.NoEscapeFloors, e.floor)
		if got := w.residentReadBattleRisk(e).AutoEscapePolicy; got != "mapDisallowsEscape" {
			t.Errorf("wrong policy for an escape-restricted map: %s", got)
		}
		w.Rules.NoEscapeFloors = nil

		b := battle.New(w.rnd)
		b.F[0] = &battle.Fighter{Slot: 0, HP: 1, Player: true}
		b.F[5] = &battle.Fighter{Slot: 5, HP: 0, Pet: true}
		ft := &fight{room: &battleRoom{b: b, pvp: true}, b: b, pet: e.pets.Battle}
		e.fight = ft
		risk = w.residentReadBattleRisk(e)
		if risk.Scope != "currentBattle" || risk.AutoEscapePolicy != "pvp" ||
			risk.PlayerDown != (residentBattleConsequence{}) || *risk.BattlePetDown != (residentBattleConsequence{}) ||
			risk.DownedPetRecalled == nil {
			t.Errorf("wrong forecast for PvP settlement: %+v", risk)
		} else {
			before := pet.VariableAI
			w.settlePet(e, ft)
			if pet.VariableAI != before {
				t.Error("ordinary PvP settlement should leave the loyalty modifier untouched")
			}
			w.settleRecalled(e, ft, b.F[5])
			if got := float64(pet.VariableAI-before) / 100; got != risk.DownedPetRecalled.LoyaltyModifierDelta {
				t.Errorf("PvP recall settled %v, forecast %+v", got, risk.DownedPetRecalled)
			}
		}
		ft.room.pvp = false
		b.NoRisk = true
		ft.room.onEnd = func(string, []*entity) {}
		risk = w.residentReadBattleRisk(e)
		if risk.AutoEscapePolicy != "guardedBattle" || risk.PlayerFlown != (residentBattleConsequence{}) ||
			*risk.BattlePetDown != (residentBattleConsequence{}) || *risk.BattlePetFled != (residentBattleConsequence{CharmDelta: -1}) {
			t.Errorf("wrong forecast for a protected battle: %+v", risk)
		}
		e.fight = nil
	})
}
