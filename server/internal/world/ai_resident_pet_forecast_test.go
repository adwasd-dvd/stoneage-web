package world

import "testing"

func TestResidentPetForecastUsesSameTargetAndNativeLevelCap(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		pet := w.petFromEnemy(game.Battle.Enemies[983])
		pet.Level, pet.GetLevel = 40, 40
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 1200, 800, 650, 530
		forecast := w.residentPetForecast(pet)
		grow := w.petExt(pet).Grow
		base := derive100([4]float64{1200, 800, 650, 530})
		if forecast.At120.Level != 120 || forecast.At140.Level != 140 ||
			forecast.At140.Attack != (base[0]+100*grow[0])/100 || forecast.At120.HP != (base[3]+80*grow[3])/100 {
			t.Fatalf("incorrect rank and current base projection: %+v / %+v", forecast.At120, forecast.At140)
		}
		pet.LimitLevel = 110
		limited := w.residentPetForecast(pet)
		if limited.At120.Level != 110 || *limited.At120 != *limited.At140 {
			t.Fatalf("forecast exceeded native cap: %+v", limited)
		}
		pet.GetLevel, pet.Trans, pet.Level, pet.LimitLevel = 46, 1, 6, 0
		pet.Born = &[4]int{700, 300, 150, 30}
		reborn := w.residentPetForecast(pet)
		if reborn.Rebirth != 1 || reborn.Source != "本次成长阶段实测" ||
			reborn.At140.Speed != (base[2]+(140-6)*100)/100 || w.petExt(pet).GetLevel != 46 {
			t.Fatalf("rebirth should use the new Lv.1 growth baseline and retain capture provenance: %+v", reborn)
		}
		pet.Trans = 0
		pet.LimitLevel, pet.Level = 0, 130
		if forecast := w.residentPetForecast(pet); forecast.At120 != nil || forecast.At140.Level != 140 {
			t.Fatalf("should not guess previous levels: %+v", forecast)
		}
	})
}

func TestResidentPlansPetPracticeWithGrowthWithoutSwitchingBattlePet(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level, e.char.Charm = 48, 100
		oldBattleSlot := e.pets.Battle
		veteran := w.petAt(e, oldBattleSlot)
		veteran.Level, veteran.GetLevel = 48, 1
		veteran.Vital, veteran.Str, veteran.Tgh, veteran.Dex = 4500, 4500, 4500, 4500
		veteran.Born = &[4]int{4000, 4000, 4000, 4000}
		veteran.HP, veteran.VariableAI = w.petMaxHP(veteran), 10000

		prospect := w.petFromEnemy(game.Battle.Enemies[983])
		prospect.Owner, prospect.Level, prospect.GetLevel = e.char.ID, 6, 1
		prospect.Vital, prospect.Str, prospect.Tgh, prospect.Dex = 2000, 2000, 2000, 2000
		prospect.Born = &[4]int{1000, 1000, 1000, 1000}
		prospect.HP, prospect.VariableAI = w.petMaxHP(prospect), 10000
		e.pets.Pets[1] = prospect

		state := w.residentDecisionState(e)
		var young, mature residentPetForecast
		for _, forecast := range state.PetForecasts {
			switch forecast.Slot {
			case 1:
				young = forecast
			case oldBattleSlot:
				mature = forecast
			}
		}
		if young.At120 == nil || mature.At120 == nil || young.At140 == nil || mature.At140 == nil ||
			young.At120.trainingValue() <= mature.At120.trainingValue() ||
			young.At140.trainingValue() <= mature.At140.trainingValue() ||
			young.Source != "本次成长阶段实测" || state.Charm != 100 {
			t.Fatalf("young and mature pets should compare by native growth: %+v versus %+v", young, mature)
		}
		if target := w.residentPetPracticeTarget(e, prospect); target != 16 {
			t.Errorf("should plan to raise prospect to 16, target=%d", target)
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle != oldBattleSlot {
			t.Error("long-term forecast must not promote an unready pet into live battle")
		}
	})
}
