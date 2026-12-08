package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestWaitingResidentTrialsAbuOnlyWithNativeReturn(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		clock, now := w.now, w.now()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingVillage, 61, 56)
		e.char.Hometown, e.char.Elder, e.char.Level, e.char.Charm, e.char.HP = 1, -1, 60, 100, -1
		clear(e.inv[:])
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.LimitLevel, pet.VariableAI = 48, 48, 10000
		pet.HP = w.petMaxHP(pet)
		r := profile.resident
		training := &r.training
		training.gateLayover = true
		training.known = make(map[int]residentTrainingSample)
		for _, area := range game.Battle.Areas {
			if area.Index != residentAbuTrialArea {
				training.known[area.Index] = residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}
			}
		}
		if _, ok := w.residentTrainingTransportFallback(e); ok {
			t.Error("fixture unexpectedly qualified for a regular training stop")
			return
		}
		w.stepResidentGateLayover(e)
		if training.abuTrial != nil {
			t.Error("a fresh wait should not send the resident to Abu")
			return
		}
		def := game.Items[2517]
		if def == nil || !def.DropAtLogout {
			t.Error("fixture needs an original return-restricted item")
			return
		}
		blocker := w.newItem(def)
		e.inv[data.EquipSlots] = blocker
		r.nextSocial = now.Add(8 * time.Minute)
		for range 4 {
			now = now.Add(45 * time.Second)
			w.stepResidentGateLayover(e)
		}
		if training.abuTrial != nil || e.floor != fishingVillage || e.inv[data.EquipSlots] != blocker {
			t.Error("trial must keep the resident and its protected item in the village")
			return
		}
		if r.stall.exhausted {
			t.Error("an invitation cooldown must not be reported as exhausted to the model")
		}
		e.inv[data.EquipSlots] = nil
		for range 120 {
			if e.floor == residentAbuTrialFloor {
				break
			}
			now = now.Add(1600 * time.Millisecond)
			e.stepTokens = 2
			profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepResidentGateLayover(e)
		}
		if e.floor != residentAbuTrialFloor || training.abuTrial == nil || training.gateLayover {
			t.Errorf("an eligible waiting resident should reach Abu through the shared NPC during the invitation cooldown, floor %d", e.floor)
			return
		}
		now = training.abuTrial.until
		if !w.stepResidentAbuTrial(e) || training.abuTrial != nil || e.floor != w.elderPos(e).Floor {
			t.Error("the time cap must end trial and return to the record point")
			return
		}
		if !now.Before(training.nextAbuTrial) {
			t.Error("the trial cooldown must outlast the six-minute visit")
		}
	})
	if w.Panics() != 0 {
		t.Error("resident trial panicked")
	}
}

func TestResidentAbuTrialWithAnswerPaperRequiresAndUsesPublicReturn(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		clock, now := w.now, w.now()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingVillage, 61, 56)
		e.char.Hometown, e.char.Elder, e.char.Level, e.char.Charm, e.char.HP = 1, -1, 57, 100, -1
		e.noenemy = 1
		clear(e.inv[:])
		paper := w.newItem(game.Items[2507])
		e.inv[data.EquipSlots] = paper
		e.setEventNow(28)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 48, 10000
		pet.HP = w.petMaxHP(pet)
		r := profile.resident
		r.training.gateLayover = true
		if w.returnHome(e) {
			t.Error("the original answer paper must block return to the record point")
			return
		}

		fullPetHP := pet.HP
		pet.HP = fullPetHP * 7 / 10
		oldPetHP := pet.HP
		if !w.residentNeedsTrainingPetClinic(e) || pet.HP != oldPetHP {
			t.Error("safe trial should justify native clinic treatment without modifying the pet")
		}
		check := w.residentReadTrainingChecks(e).ProtectedTrial
		if check == nil || !check.NeedsPetClinic || check.DestinationFloor != residentAbuTrialFloor ||
			check.MaxBattles != residentAbuTrialLimit || pet.HP != oldPetHP || r.training.abuTrial != nil {
			t.Errorf("the planner should see the clinic prerequisite without changing the pet or trip: %+v", check)
		}
		pet.HP = fullPetHP

		exit := residentAbuStairs[len(residentAbuStairs)-1].up
		key := [2]int{exit.x, exit.y}
		original := game.Warps[residentAbuTrialFloor][key]
		delete(game.Warps[residentAbuTrialFloor], key)
		pet.HP = oldPetHP
		if w.residentNeedsTrainingPetClinic(e) {
			t.Error("clinic should not be selected for a trial with no return stair")
		}
		if check := w.residentReadTrainingChecks(e).ProtectedTrial; check != nil {
			t.Errorf("a missing return stair also prevents a clinic recommendation: %+v", check)
		}
		pet.HP = fullPetHP
		withoutExit := w.startResidentAbuTrial(e)
		game.Warps[residentAbuTrialFloor][key] = original
		if withoutExit {
			t.Error("trial should refuse a resident with a blocked record-point return and missing stair")
			return
		}

		e.inv[data.EquipSlots+1] = w.newItem(game.Items[fishingFreight.cargo])
		if w.startResidentAbuTrial(e) {
			t.Error("carrying freight must still block the trial")
			return
		}
		e.inv[data.EquipSlots+1] = nil
		if check := w.residentReadTrainingChecks(e).ProtectedTrial; check == nil || check.NeedsPetClinic {
			t.Errorf("a healthy pet and a verified public exit should give a ready option: %+v", check)
		}
		if !w.startResidentAbuTrial(e) {
			t.Error("resident with the answer paper and verified public exit should be able to set out")
			return
		}
		for range 100 {
			if e.floor != fishingVillage {
				break
			}
			now = now.Add(1600 * time.Millisecond)
			e.stepTokens = 2
			profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepResidentGateTransport(e, w.fishingTrainingTransport())
		}
		trial := r.training.abuTrial
		if e.floor != residentAbuTrialFloor || trial == nil || !trial.walkBack {
			t.Errorf("expected the native Abu stop with a walking return, floor %d", e.floor)
			return
		}
		now = trial.until
		visited := make(map[int]bool)
		for range 1500 {
			if r.training.abuTrial == nil {
				break
			}
			now = now.Add(1600 * time.Millisecond)
			e.stepTokens = 2
			profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			visited[e.floor] = true
			w.stepResidentAbuTrial(e)
		}
		if e.floor != fishingVillage || r.training.abuTrial != nil || !visited[10001] || !visited[fishingOutskirts] ||
			e.inv[data.EquipSlots] != paper || !e.eventNow(28) {
			t.Errorf("expected a public walking return with the original paper and quest stage, floor %d, floors %v", e.floor, visited)
		}
	})
	if w.Panics() != 0 {
		t.Error("protected return test panicked")
	}
}
