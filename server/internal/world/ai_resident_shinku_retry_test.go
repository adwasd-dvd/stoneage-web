package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentShinkuRetry(t *testing.T) {

	for _, slots := range []int{0, 2, 3} {
		w, _, game := setup(t)
		w.Do(func() {
			e, now, _ := waitCapResident(t, w, false)
			e.setEventNow(40)
			e.setEventDone(4)
			e.char.Level, e.char.HP, e.char.Gold = 85, -1, 0
			pet := w.petAt(e, e.pets.Battle)
			pet.Level, pet.VariableAI = 80, 10000
			pet.HP = w.petMaxHP(pet)
			e.inv = &inventory{}
			e.inv[data.EquipSlots] = w.newItem(w.playerFeatherOfferAt(e, 2000, 3300).good.def)
			q, _ := w.residentQuestTravelQuote(e, activityPlanByID(t, "shinku-cave"))
			if q.goldGap == nil {
				t.Fatal("no quote")
			}
			start := q.goldGap.Need
			e.char.Gold = start
			for i := data.EquipSlots + 1; i < data.ItemSlots-slots; i++ {
				e.inv[i] = w.newItem(game.Items[1612])
			}
			r := e.aiActor.resident
			bid := residentBid{Goal: "quest", Quest: "shinku-cave"}
			if !w.setResidentIntentRanking(e, "quest", "深红洞窟", &[13]residentBid{bid}, nil) {
				t.Fatal("missing intent")
			}
			if slots < 3 {
				if r.intent.Until.Sub(*now) != 30*time.Second || w.shinkuDepartureReady(e, bid) {
					t.Fatal("insufficient space received extended priority")
				}
				return
			}
			for i := range 120 {
				*now = now.Add(time.Second)
				if now.Before(e.aiActor.nextStep) {
					continue
				}
				e.stepTokens = StepBurst
				e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				w.stepAIResident(e)
				if r.earnGoal != nil {
					t.Fatal("unexpected fundraising")
				}
				if e.floor != fishingVillage {
					t.Logf("departure tick=%d paid=%d", i, start-e.char.Gold)
					break
				}
			}
			if e.floor != 3300 || start-e.char.Gold != 8000 || w.residentQuestFeatherCount(e, "feather:3300") != 0 || w.residentQuestFeatherCount(e, "feather:30502") != 1 {
				t.Fatalf("floor=%d paid=%d goal=%s", e.floor, start-e.char.Gold, e.aiActor.goal)
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}
