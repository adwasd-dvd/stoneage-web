package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentGateAdviceDoesNotReplaceReturn(t *testing.T) {
	t.Run("return", func(t *testing.T) { checkGateAdvice(t, false) })
	t.Run("checkpoint", func(t *testing.T) { checkGateAdvice(t, true) })
}
func checkGateAdvice(t *testing.T, paused bool) {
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
		if paused {
			w.startResidentScript(e, checkpointScript(w))
			r.script.pc = 2
			e = pauseByRoster(w, e)
			if r.scriptCheckpoint == nil {
				t.Error("missing checkpoint")
				return
			}
			w.aiActors.activeScriptTrials = 6
		}
		for range 20 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			if !r.training.gateLayover {
				w.seekResidentTraining(e)
			} else {
				w.stepResidentGateLayover(e)
			}
			if !strings.Contains(r.training.lastAdvice, "波拉岛") {
				t.Errorf("missing remote advice: %s", r.training.lastAdvice)
				return
			}
			if paused {
				if e.floor != fishingOutskirts || e.x != 114 || e.y != 662 {
					t.Error("moved before a slot opened")
					return
				}
				continue
			}
			if e.floor == fishingVillage {
				return
			}
		}
		if paused {
			w.aiActors.activeScriptTrials = 5
			if !w.resumeResidentScript(e) || r.script.pc != 2 {
				t.Error("failed to resume after slot opened")
			}
			return
		}
		t.Errorf("still on map %d at (%d,%d) goal=%q advice=%q", e.floor, e.x, e.y, p.goal, r.training.lastAdvice)
	})
}
