package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestArrivalOnlyCreditsLootReceivedAtDestination(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		e.inv = &inventory{}
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, p)
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		run := r.script
		area := &data.EncountArea{Index: 17, Floor: e.floor}
		run.patrolEncounter = area
		j := &arrivalJob{arrivalTarget: arrivalTarget{floor: e.floor, x: e.x, y: e.y, item: 2469, secondItem: 2470}}
		run.arrival = j
		if residentScriptCheckpointable(run) {
			t.Error("arrival must not replay on reconnect")
		}
		w.giveDrops(e, []int{2469, 2470}, nil)
		if j.done(w, e, run) {
			t.Error("unrelated items counted")
		}
		j.before, j.beforeSecond = w.countItem(e, 2469), w.countItem(e, 2470)
		w.giveDrops(e, []int{2469}, area)
		if j.done(w, e, run) {
			t.Error("one item completed a paired job")
		}
		w.giveDrops(e, []int{2470}, area)
		if !j.done(w, e, run) {
			t.Error("both target drops not credited")
		}
		w.stepResidentScript(e)
		if r.script != nil || w.aiActors.arrivals.Collected != 1 || w.aiActors.activeScriptTrials != 0 {
			t.Error("job did not finish once")
		}
	})
}
func TestArrivalTimeoutPausesUnattemptedHunt(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, p)
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		run := r.script
		run.arrival = &arrivalJob{arrivalTarget: arrivalTarget{pet: "绿龟"}}
		run.huntBattles = 8
		run.expires = now.Add(-time.Second)
		w.stepResidentScript(e)
		x := r.workLedger.find(residentTierShort, "script:"+p.ID)
		if x == nil || x.Status != residentWorkPaused || x.Failures != 0 || x.Successes != 0 || r.script != nil || w.aiActors.arrivals.CaptureBattles != 8 {
			t.Errorf("unexpected result %+v", x)
		}
	})
}

func TestArrivalDepartureAndTravelPolicy(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		p.ID, p.Category = "s2-0a4f0100af8b", "抓宠"
		w.Rules.EncounterRate = 1
		w.Rules.NoEscapeFloors = []int{100}
		if w.arrivalDeparture(e, p) == "" {
			t.Error("no-escape destination accepted")
		}
		w.Rules.NoEscapeFloors = nil
		floor, x, y, slot := e.floor, e.x, e.y, e.pets.Battle
		w.arrivalDeparture(e, p)
		if e.floor != floor || e.x != x || e.y != y || e.pets.Battle != slot {
			t.Error("projection moved resident or switched pet")
		}
		run := w.newResidentScriptRun(e, p, time.Minute)
		if !run.battleChosen || !run.escapeEncounters || run.arrival != nil {
			t.Error("unexpected travel policy")
		}
		p.Category = "交通"
		if _, ok := arrivalFor(p); ok {
			t.Error("category mismatch")
		}
		run = w.newResidentScriptRun(e, p, time.Minute)
		if run.battleChosen || run.escapeEncounters {
			t.Error("unrelated script changed")
		}
	})
}
