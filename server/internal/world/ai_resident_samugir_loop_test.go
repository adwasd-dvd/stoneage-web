package world

import (
	"testing"
	"time"
)

// The free gate reports a successful trip even while the accepted rescue
// cannot run. An empty reward slot alone does not clear the ledger hold.
func TestSamugirBlockedRescue(t *testing.T) {
	for _, mode := range []string{"training", "decision", "accelerated", "supply", "pet-xp", "training-proof"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := samugirRescueResident(t, w, false)
				r := e.aiActor.resident
				e.pets.Pets[3], e.pets.Pets[4] = nil, nil
				w.residentPace.hostLimit = ResidentMaxIdleSpeed
				w.observeResidentWorkLedger(e)
				b := w.blockResidentWork(e, "quest:"+heroIslandRescuePlan, residentBlockPetWeak, "", residentWorkNeed{})
				if b == nil || needsHeroStorage(e) {
					t.Error("missing rescue hold or spare reward slot")
					return
				}
				until := b.RetryAfter
				before := samugirEntryBid(w, e)
				bag, pets, gold := *e.inv, e.pets.Pets, e.char.Gold
				if before.Goal != "quest" || !w.runResidentScoredAction(e, before) || e.floor != 500 {
					t.Errorf("first crossing failed at %d", e.floor)
					return
				}
				*now = now.Add(3 * time.Second)
				if r.script != nil {
					w.stepResidentScript(e)
				}
				if r.script != nil || !r.scriptExperience[residentHeroIslandEntryScript.ID].Useful {
					t.Error("entry script did not finish successfully")
					return
				}
				*now = now.Add(time.Minute)
				x, y := e.x, e.y
				switch mode {
				case "decision":
					runResidentHubTravel(w, e, nil, *now)
				case "supply":
					w.resetResidentAtRecordPoint(e, "回记录点补给")
				default:
					if mode == "pet-xp" {
						w.petAt(e, e.pets.Battle).Exp++
					}
					w.returnResidentForTraining(e)
				}
				if e.floor != 1006 {
					t.Errorf("missing training recall at %d", e.floor)
					return
				}
				if mode == "training-proof" {
					r.training.known = map[int]residentTrainingSample{1: {
						Floor: 500, Level: e.char.Level, MeasuredAt: *now, Until: now.Add(time.Hour),
						Spot: &residentPracticeSpot{X: x, Y: y, PartySize: 1, XPPerMinute: 500},
						Base: &residentPracticeBase{Score: 3, Pace: w.residentIdleSpeed(*now)},
					}}
				}
				if mode == "training-proof" || mode == "pet-xp" || mode == "supply" {
					if samugirEntryBid(w, e).Goal != "quest" {
						t.Error("lost an independent trip")
					}
					return
				}
				if mode == "accelerated" {
					start := w.residentPace.actions
					repeats := 0
					for end := now.Add(3 * time.Minute); now.Before(end); {
						*now = now.Add(residentPulse)
						floor := e.floor
						w.stepAIActors(*now, true, true, false)
						if floor == 1000 && e.floor == 500 {
							repeats++
						}
					}
					t.Logf("actions=%d repeat crossings=%d", w.residentPace.actions-start, repeats)
					if w.residentPace.actions == start || repeats != 0 || !e.eventNow(63) || !w.hasItem(e, 2414) {
						t.Error("idle, repeated entry or lost quest")
					}
					return
				}
				for _, floor := range []int{1006, 1000} {
					if floor == 1000 {
						w.placeOnFloor(e, 1000, 70, 48, 0)
					}
					if samugirEntryBid(w, e).Goal != "" {
						t.Errorf("reselected an empty trip from %d", floor)
					}
				}
				if w.runResidentScoredAction(e, before) || e.floor != 1000 || r.script != nil {
					t.Error("stale bid restarted entry")
					return
				}
				if *e.inv != bag || e.pets.Pets != pets || e.char.Gold != gold || !e.eventNow(63) || b.RetryAfter != until {
					t.Error("changed assets, mission or retry deadline")
				}
				*now = until
				if !w.runResidentScoredAction(e, samugirEntryBid(w, e)) || e.floor != 500 {
					t.Error("entry did not recover when the rescue hold expired")
				}
			})
		})
	}
}
