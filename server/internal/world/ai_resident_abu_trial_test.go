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
		for range 4 {
			now = now.Add(45 * time.Second)
			w.stepResidentGateLayover(e)
		}
		if training.abuTrial != nil || e.floor != fishingVillage || e.inv[data.EquipSlots] != blocker {
			t.Error("trial must keep the resident and its protected item in the village")
			return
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
			t.Errorf("an eligible waiting resident should reach Abu through the shared NPC, floor %d", e.floor)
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
