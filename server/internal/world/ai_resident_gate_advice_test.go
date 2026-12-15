package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentGateAdviceDoesNotReplaceReturn(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 85, -1, 3000, 1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 500, 500, 500, 500
		r := p.resident
		r.circuit, r.doorOffset = &fishingCircuit, 0
		for i := data.EquipSlots; i < len(e.inv); i++ {
			e.inv[i] = w.newItem(game.Items[2517])
		}
		if _, ok := w.inspectResidentNativeTraining(e, nil); ok {
			t.Error("expected no usable native route")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for range 20 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			if !r.training.gateLayover {
				w.seekResidentTraining(e)
			} else {
				w.stepResidentGateLayover(e)
			}
			if e.floor == fishingVillage {
				return
			}
		}
		t.Errorf("still on map %d at (%d,%d) goal=%q advice=%q", e.floor, e.x, e.y, p.goal, r.training.lastAdvice)
	})
}
