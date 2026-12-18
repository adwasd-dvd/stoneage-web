package world

import (
	"testing"
	"time"
)

func TestResidentBoraAdviceDoesNotBlockVillageReturn(t *testing.T) {
	t.Run("route cooldown", func(t *testing.T) { checkBoraReturn(t, false) })
	t.Run("full bag", func(t *testing.T) { checkBoraReturn(t, true) })
}
func checkBoraReturn(t *testing.T, full bool) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.placeOnFloor(e, fishingOutskirts, 114, 663, 0)
		r := e.aiActor.resident
		r.training.gateLayover = false
		e.char.Level, e.char.Gold, e.char.Charm = 85, 2000, 100
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.LimitLevel = 85, 85
		pet.HP = w.petMaxHP(pet)
		if full {
			fillResidentBag(t, w, e, 3)
			if w.freeBagSlots(e) != 0 {
				t.Error("fixture requires full bag")
				return
			}
		} else {
			r.retryTrainingRoute = now.Add(time.Minute)
		}
		var bora bool
		for _, d := range residentTrainingDestinations {
			if d.name == "波拉岛普通区" {
				_, bora = w.residentTrainingAnchor(e, d)
			}
		}
		if !bora {
			t.Error("fixture must have a remote suggestion")
			return
		}
		if _, ok := w.residentNativeTrainingDestination(e); ok {
			t.Error("unexpected travel route")
			return
		}
		if !w.seekResidentTraining(e) || !r.training.gateLayover {
			t.Errorf("stayed outside with goal %q", e.aiActor.goal)
			return
		}
		for range 12 {
			if e.floor == fishingVillage {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentGateLayover(e)
		}
		if e.floor != fishingVillage || !r.training.gateRecheck.After(*now) {
			t.Errorf("no native return or recheck, floor %d", e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Error("panic during village return")
	}
}
