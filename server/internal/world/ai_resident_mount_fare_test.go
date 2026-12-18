package world

import (
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentMountFare(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		r := e.aiActor.resident
		e.char.Sprite = 100000
		for _, plan := range residentActivities {
			e.setEventDone(plan.Event)
		}
		p := w.aiActors.scripts[fordMountLegs[0].id]
		ticket, price := w.residentScriptFeatherQuote(e, 5000)
		if p == nil || price <= 0 {
			t.Fatal("missing fare")
		}
		r.credit.Principal = 180
		e.char.Gold = w.residentProtectedGold(e) + price + petPoolCost(e) - 1
		cash := e.char.Gold
		if w.residentScriptReady(e, p) {
			t.Fatal("spent protected balance")
		}
		found := false
		for _, bid := range w.rankResidentActions(e, w.residentDecisionState(e)) {
			for _, factor := range bid.Factors {
				if strings.Contains(factor.Label, "格鲁西斯") && strings.Contains(factor.Label, "还差 1 石币") {
					if bid.Goal != "market" && bid.Goal != "freight" && bid.Goal != "forage" && bid.Goal != "train" {
						t.Fatal("boosted unrelated goal")
					}
					found = true
				}
			}
		}
		if !found || cash != e.char.Gold || r.captureStorage != nil || r.script != nil || r.earnGoal != nil {
			t.Fatalf("missing preview or executed: %+v", w.residentMountFare(e))
		}
		standby := e.pets.Standby
		e.pets.Standby |= 1 << 4
		if w.residentMountFare(e).Delta != 0 {
			t.Fatal("no storage candidate")
		}
		e.pets.Standby = standby
		r.earnGoal = &residentEarnGoal{For: "任务", Target: cash + 1}
		if w.residentMountFare(e).Delta != 0 {
			t.Fatal("preempted quest")
		}
		r.earnGoal = nil
		e.char.Gold++
		if w.residentMountFare(e).Delta != 0 || !w.residentScriptReady(e, p) {
			t.Fatal("still saving at budget")
		}
		e.inv[data.EquipSlots] = w.newItem(ticket)
		e.char.Gold = w.residentProtectedGold(e) + petPoolCost(e) - 1
		if f := w.residentMountFare(e); f.Delta <= 0 || !strings.Contains(f.Label, "还差 1 石币") {
			t.Fatalf("wrong storage shortfall %+v", f)
		}
		e.pets.Pets[4] = nil
		e.char.Gold = 0
		if f := w.residentMountFare(e); f.Delta != 0 {
			t.Fatalf("free trip charged treatment reserve %+v", f)
		}

	})
}
