package world

import (
	"testing"
	"time"
)

// Unlike a rescue that is still waiting for a reward slot, the same
// four-stone stage is already active at both ends of this round trip.
func TestSamugirStoneReentry(t *testing.T) {
	for _, mode := range []string{"repeat", "autonomous", "progress", "training", "next-stage", "recovered", "new-hold", "native", "stronger"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := samugirRescueResident(t, w, false)
				e.clearEventNow(63)
				e.setEventDone(63)
				e.setEventNow(64)
				r := e.aiActor.resident
				w.residentPace.hostLimit = ResidentMaxIdleSpeed
				*now = now.Add(residentIdleDelay)
				// An executable stone task wins the quest slot. Keep only that
				// task on hold, leaving the gate and its outcome untouched.
				w.observeResidentWorkLedger(e)
				block := w.blockResidentWork(e, "quest:"+heroWaterStonePlan, residentBlockRoute, "", residentWorkNeed{})
				if block == nil {
					t.Error("missing stone route hold")
					return
				}
				// Run the scheduler's usual selection before the first crossing.
				// Otherwise the first tick at home can improve the loadout.
				if mode == "autonomous" {
					w.maintainAIActorMount(e)
					w.improveResidentBattlePet(e)
				}
				gold, bag, pets := e.char.Gold, *e.inv, e.pets.Pets
				bid := samugirEntryBid(w, e)
				if bid.Goal != "quest" || !w.runResidentScoredAction(e, bid) || e.floor != 500 {
					t.Errorf("missing first free crossing: goal=%q floor=%d best=%q", bid.Goal, e.floor, w.rankResidentActions(e, w.residentDecisionState(e))[0].Quest)
					return
				}
				x, y := e.x, e.y
				*now = now.Add(3 * time.Second)
				if r.script != nil {
					w.stepResidentScript(e)
				}
				if r.script != nil || !r.scriptExperience[residentHeroIslandEntryScript.ID].Useful {
					t.Error("first crossing did not settle")
					return
				}
				*now = now.Add(time.Minute)
				if mode == "progress" {
					w.petAt(e, e.pets.Battle).Exp++
				}
				w.returnResidentForTraining(e)
				if e.floor != samugirCircuit.homeFloor || w.residentIdleSpeed(*now) != ResidentMaxIdleSpeed {
					t.Error("missing accelerated training recall")
					return
				}
				switch mode {
				case "repeat":
					if samugirEntryBid(w, e).Goal != "" {
						t.Error("ranked another empty trip at home")
					}
					w.placeOnFloor(e, 1000, 70, 48, 0)
					if samugirEntryBid(w, e).Goal != "" {
						t.Error("ranked another empty trip at the gate")
					}
					if w.runResidentScoredAction(e, bid) || e.floor != 1000 {
						t.Error("repeat entry at the village gate")
					}
				case "native":
					w.placeOnFloor(e, 1000, 70, 48, 0)
					if !w.pursueResidentActivity(e, samugirEntry) || e.floor != 500 {
						t.Error("independent gate use was blocked")
					}
				case "autonomous":
					start, repeats := w.residentPace.actions, 0
					loadout, began := w.residentTrainingLoadout(e), *now
					for end := now.Add(2 * time.Minute); now.Before(end); {
						*now = now.Add(residentPulse)
						floor := e.floor
						w.stepAIActors(*now, true, true, false)
						if now.Sub(began) == residentPulse && w.residentTrainingLoadout(e).improvesOn(loadout) {
							t.Error("combat strength improved on the first tick")
						}
						if floor != 500 && e.floor == 500 {
							repeats++
						}
					}
					t.Logf("actions=%d repeats=%d gold delta=%d", w.residentPace.actions-start, repeats, e.char.Gold-gold)
					if w.residentPace.actions == start || repeats != 0 {
						t.Error("idle or repeated crossing")
					}
				default:
					switch mode {
					case "training":
						r.training.known = map[int]residentTrainingSample{1: {
							Floor: 500, Level: e.char.Level, MeasuredAt: *now, Until: now.Add(time.Hour),
							Spot: &residentPracticeSpot{X: x, Y: y, PartySize: 1, XPPerMinute: 500},
							Base: &residentPracticeBase{Score: 3, Pace: w.residentIdleSpeed(*now)},
						}}
					case "next-stage":
						e.setEventNow(55)
					case "stronger":
						before := w.residentTrainingLoadout(e)
						e.char.Str += 500
						if !w.residentTrainingLoadout(e).improvesOn(before) {
							t.Error("expected stronger loadout")
							return
						}
					case "new-hold":
						*now = block.RetryAfter
						if w.blockResidentWork(e, "quest:"+heroWaterStonePlan, residentBlockRoute, "", residentWorkNeed{}) == nil {
							t.Error("missing second hold")
							return
						}
					case "recovered":
						*now = block.RetryAfter
						if top := w.rankResidentActions(e, w.residentDecisionState(e))[0]; top.Quest != heroWaterStonePlan || w.deferSamugirRescue(e) {
							t.Errorf("stone quest did not recover: %q", top.Quest)
						}
						return
					}
					if samugirEntryBid(w, e).Goal != "quest" {
						t.Errorf("lost a valid new trip: best=%q", w.rankResidentActions(e, w.residentDecisionState(e))[0].Quest)
					}
				}
				if !e.eventDone(63) || !e.eventNow(64) || *e.inv != bag || e.pets.Pets != pets || e.char.Gold != gold {
					t.Error("changed quest, bag, pet roster or funds")
				}
			})
		})
	}
}
