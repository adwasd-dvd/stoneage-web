package world

import (
	"fmt"
	"strings"
	"testing"
)

func TestResidentPetGateShortfallNamesMissedConditions(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.Charm = 56, 100
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("companion profile should start with a battle pet")
			return
		}
		pet.Level, pet.VariableAI = 40, 10000
		pet.HP = w.petMaxHP(pet) / 2

		got := w.residentPetGateShortfall(e, 0, 75, residentSafeBattleLoyalty)
		for _, want := range []string{"最接近的是", "Lv.40", "等级 40 需≥42", "需≥75%"} {
			if !strings.Contains(got, want) {
				t.Errorf("route shortfall %q should mention %q", got, want)
			}
		}
		if strings.Contains(got, "忠诚") {
			t.Errorf("a loyal pet should not be reported for loyalty: %q", got)
		}

		e.char.Charm, pet.VariableAI = 0, 0
		got = w.residentPetGateShortfall(e, 30, 0, residentSeaMinPetLoyalty)
		if !strings.Contains(got, fmt.Sprintf("需≥%d", residentSeaMinPetLoyalty)) || strings.Contains(got, "等级 40") {
			t.Errorf("sea shortfall should name loyalty, not the met level gate: %q", got)
		}

		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		e.char.Charm = 100
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 2
		if got := w.residentSeaGateShortfall(e); !strings.Contains(got, "人物 HP") {
			t.Errorf("sea shortfall should report the resident's own health first: %q", got)
		}

		for i := range e.pets.Pets {
			e.pets.Pets[i] = nil
		}
		if got := w.residentPetGateShortfall(e, 0, 75, residentSafeBattleLoyalty); got != "没有宠物" {
			t.Errorf("no pets: got %q", got)
		}
	})
}
