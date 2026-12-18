package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentShinkuRetry(t *testing.T) {

	for _, auto := range []bool{false, true} {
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
				reward := e.inv[data.EquipSlots+1]
				reward.QuestReward = true
				if slots < 3 {
					before := e.inv.String()
					if offer, _, ok := w.shinkuMarket(e); !ok || offer.shop == nil || offer.slot == data.EquipSlots+1 || before != e.inv.String() || e.char.Gold != start {
						t.Fatal("invalid market preview")
					}
					for i := data.EquipSlots + 6; i < data.ItemSlots-slots; i++ {
						e.inv[i].QuestReward = true
					}
					if _, _, ok := w.shinkuMarket(e); ok {
						t.Fatal("selling into food reserve")
					}
					for i := data.EquipSlots + 6; i < data.ItemSlots-slots; i++ {
						e.inv[i].QuestReward = false
					}
				}
				bid := residentBid{Goal: "quest", Quest: "shinku-cave"}
				if !auto && !w.setResidentIntentRanking(e, "quest", "深红洞窟", &[13]residentBid{bid}, nil) {
					t.Fatal("missing intent")
				}
				for i := range 360 {
					*now = now.Add(time.Second)
					if now.Before(e.aiActor.nextStep) {
						continue
					}
					e.stepTokens = StepBurst
					e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					w.stepAIResident(e)
					if i == 0 {
						t.Logf("auto=%v slots=%d bid=%s/%s act=%s", auto, slots, r.intent.Goal, residentSelectedBid(r.intent).Quest, e.aiActor.goal)
					}
					if auto && i == 0 && residentSelectedBid(r.intent).Quest != "shinku-cave" {
						t.Fatalf("accepted main quest was not selected: %s", r.intent.Reason)
					}
					if r.earnGoal != nil {
						t.Fatal("unexpected fundraising")
					}
					if e.floor == 3300 {
						t.Logf("departure tick=%d paid=%d", i, start-e.char.Gold)
						break
					}
				}
				if e.inv[data.EquipSlots+1] != reward || w.freeBagSlots(e) != 3 || e.floor != 3300 || start-e.char.Gold != 8000-10*(3-slots) || w.residentQuestFeatherCount(e, "feather:3300") != 0 || w.residentQuestFeatherCount(e, "feather:30502") != 1 {
					t.Fatalf("floor=%d paid=%d goal=%s", e.floor, start-e.char.Gold, e.aiActor.goal)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		}
	}
}
