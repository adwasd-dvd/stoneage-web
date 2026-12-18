package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentShinkuReturnFare(t *testing.T) {
	w, _, game := setup(t)
	done := false
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		plan := activityPlanByID(t, "shinku-cave")
		e.setEventNow(40)
		e.setEventDone(4)
		e.char.Level, e.char.HP, e.char.Gold = 85, -1, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 80, 10000
		pet.HP = w.petMaxHP(pet)
		for _, tc := range []struct {
			held    int
			phoenix bool
			cost    int
		}{{0, false, 15500}, {30502, false, 7500}, {0, true, 8000}, {3300, false, 8000}} {
			e.inv = &inventory{}
			w.placeOnFloor(e, fishingVillage, 91, 90, 0)
			if tc.held != 0 {
				e.inv[data.EquipSlots] = w.newItem(w.playerFeatherOfferAt(e, 2000, tc.held).good.def)
			}
			if tc.phoenix {
				e.inv[data.EquipSlots+1] = w.newItem(game.Items[2706])
			}
			q, ready := w.residentQuestTravelQuote(e, plan)
			step, ok := w.residentActivityStep(e, plan)
			if ready || q.goldGap == nil || q.cost != tc.cost || !ok {
				t.Errorf("street %+v quote=%+v step=%+v", tc, q, step)
				continue
			}
			if tc.held != 3300 {
				continue
			}
			if step.Target.To != 3300 || step.Blocked == "" || step.Lack == nil || step.Lack.Name != "feather:30502" {
				t.Errorf("missing hand-in ticket not recognized: %+v", step)
			}
			target := q.goldGap.Need
			e.char.Gold = target - 1
			before := e.inv.String()
			e.stepTokens = StepBurst
			w.pursueResidentActivity(e, plan.ID)
			r := e.aiActor.resident
			if e.floor != fishingVillage || e.inv.String() != before || e.char.Gold != target-1 || r.earnGoal == nil || r.earnGoal.Target != target {
				t.Errorf("left without second ticket: floor=%d gold=%d target=%d goal=%+v", e.floor, e.char.Gold, target, r.earnGoal)
				return
			}
			e.char.Gold = target
			for range 160 {
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.pursueResidentActivity(e, plan.ID)
				if e.floor != fishingVillage {
					break
				}
			}
			t.Logf("floor=%d paid=%d", e.floor, target-e.char.Gold)
			if e.floor != 3300 || e.char.Gold != target-8000 || w.residentQuestFeatherCount(e, "feather:30502") != 1 || w.residentQuestFeatherCount(e, "feather:3300") != 0 {
				t.Error("expected one purchase, one flight and the hand-in ticket")
			}
		}
		done = true
	})
	if !done || w.Panics() != 0 {
		t.Fatal("incomplete check")
	}
}
