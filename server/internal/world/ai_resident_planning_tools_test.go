package world

import "testing"

func TestResidentTrainingChecksUseNativeRulesWithoutTakingActions(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingVillage, 91, 90)
		e.char.Level, e.char.Gold, e.char.Charm = 40, 1000, 100
		battleSlot := e.pets.Battle
		active := w.petAt(e, battleSlot)
		if active == nil {
			t.Error("requires the resident's current battle pet")
			return
		}
		active.HP, active.VariableAI = w.petMaxHP(active), 10000
		reserveSlot := e.pets.free()
		if reserveSlot < 0 {
			t.Error("requires a spare pet slot")
			return
		}
		reserve := *active
		reserve.HP = w.petMaxHP(&reserve) / 4
		e.pets.Pets[reserveSlot] = &reserve
		floor, x, y := e.floor, e.x, e.y
		inventory := e.inv.String()
		_, blocked := w.inspectResidentAbuPetPractice(e, false)
		checks := w.residentReadTrainingChecks(e)
		if blocked == "" || checks.AbuPractice.Blocked != blocked {
			t.Errorf("practice tool must return the actual eligibility result: checked=%q native=%q", checks.AbuPractice.Blocked, blocked)
		}
		var currentFound, reserveFound bool
		for _, pet := range checks.BattlePets {
			switch pet.Slot {
			case battleSlot:
				currentFound = pet.Current && pet.BattleEligible && pet.CurrentFit == w.residentBattlePetValue(e, active)
			case reserveSlot:
				reserveFound = !pet.BattleEligible && pet.Health < 50
			}
		}
		if !currentFound || !reserveFound {
			t.Errorf("should distinguish the current pet from the injured reserve: %+v", checks.BattlePets)
		}
		if e.floor != floor || e.x != x || e.y != y || e.char.Gold != 1000 || e.inv.String() != inventory ||
			e.pets.Battle != battleSlot || profile.resident.script != nil || w.aiActors.modelDecisions != 0 {
			t.Error("planning tools should only read native state")
		}
	})
}
