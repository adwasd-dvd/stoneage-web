package world

import (
	"testing"
	"time"
)

func TestResidentTrainingRideCashReturn(t *testing.T) {
	for _, tc := range []string{"battle", "expired", "offtarget", "disabled"} {
		t.Run(tc, func(t *testing.T) {
			withTrainingRide(t, func(w *World, e *entity, _ func() int) {
				r := e.aiActor.resident
				r.livelihood = &residentLivelihood{CashWarning: true, Generation: 1}
				var selected trainingTransportStop
				for _, s := range trainingTransportStops {
					if s.floor == 7402 && s.encounter == 855 {
						selected = s
						break
					}
				}
				if selected.name == "" {
					t.Error("missing transport")
					return
				}
				for i := 0; i < 100 && e.floor == fishingVillage; i++ {
					e.stepTokens = StepBurst
					w.stepResidentTrainingTransport(e, w.fishingTrainingTransport(), selected)
				}
				if e.floor != 7402 || w.residentCashShortfall(e) <= 0 {
					t.Errorf("not a cash-short landing: %d", e.floor)
					return
				}
				stop := r.trainingRide.stops[selected.name]
				if stop == nil {
					t.Error("missing ride")
					return
				}
				at := stop.at
				for _, dt := range []time.Duration{0, time.Second, 29 * time.Second} {
					stop.at = at.Add(-dt)
					if !w.residentAwaitingFirstEncounter(e) || w.stepResidentCashReturn(e) || e.floor != 7402 || stop.fought || !r.nextCashReturn.IsZero() {
						t.Errorf("cash review displaced arrival at %v", dt)
						return
					}
				}
				switch tc {
				case "battle":
					noteResidentTrainingRideBattle([]*entity{e})
				case "expired":
					stop.at = at.Add(-30 * time.Second)
				case "offtarget":
					w.placeOnFloor(e, 300, 498, 168, 0)
				case "disabled":
					w.Rules.EncounterRate = 0
				}
				if w.residentAwaitingFirstEncounter(e) || !w.stepResidentCashReturn(e) || e.floor != w.elderPos(e).Floor {
					t.Errorf("did not release ordinary cash return: %d", e.floor)
				}
			})
		})
	}
}
