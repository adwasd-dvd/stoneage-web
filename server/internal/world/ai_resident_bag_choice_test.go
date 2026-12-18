package world

import (
	"sa/server/internal/data"
	"testing"
	"time"
)

func trainingBagChoice(w *World, e *entity) *residentDecisionOption {
	d := residentTrainingDiagnosis{Gaps: []residentGapCount{{Gap: residentGapBag, Spots: 1}}}
	for _, o := range w.residentDecisionOptions(e, d) {
		if o.Kind == residentOptionBag {
			return &o
		}
	}
	return nil
}
func TestResidentBagChoiceNoPetMarket(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Gold = 5000
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(game.Items[11899])
			e.inv[i].QuestReward = true
		}
		pet := w.petFromEnemy(game.Battle.Enemies[95])
		pet.Level, pet.GetLevel, pet.Owner, pet.Rare, pet.LimitLevel, pet.TempNo = 2, 2, e.char.ID, 0, 0, 95
		keep := *pet
		keep.Level = 10
		e.pets.Pets[0], e.pets.Pets[1] = &keep, pet
		e.pets.Battle, e.pets.Ride, e.pets.Standby = 0, -1, 0
		if w.residentSalePetSlot(e) != 1 {
			t.Fatal("need a sale candidate")
		}
		if trainingBagChoice(w, e) != nil {
			t.Fatal("selling a pet cannot free item space")
		}
		var partial bool
		for _, def := range game.Items {
			if !residentMeat(def) {
				continue
			}
			e.inv[data.EquipSlots] = w.newItem(def)
			e.inv[data.EquipSlots].Pile = residentMeatReserve + 1
			if offer, _ := w.residentTownItemSale(e, false); offer.shop != nil && offer.count == 1 {
				partial = true
				break
			}
		}
		if !partial || trainingBagChoice(w, e) != nil || w.walkResidentHomeMarket(e) {
			t.Fatal("partial meat sale cannot free a slot")
		}
		e.inv[data.EquipSlots+1] = w.newItem(w.itemDef(e.inv[data.EquipSlots]))
		if offer, _ := w.residentTownItemSale(e, true); offer.shop == nil || offer.slot != data.EquipSlots+1 {
			t.Fatal("partial stack masked a whole one")
		} else {
			w.placeOnFloor(e, r.circuit.marketFloor, offer.shop.x, offer.shop.y+1, 0)
			if !w.sellResidentHomeSupply(e) || w.freeBagSlots(e) != 1 || e.inv[data.EquipSlots].count() != residentMeatReserve+1 {
				t.Fatal("counter sale failed to free a slot")
			}
			w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		}
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[11899])
		e.inv[data.EquipSlots+1].QuestReward = true
		_, valuable := residentTestJunk(t, w, e)
		e.inv[data.EquipSlots] = w.newItem(valuable)
		w.warpForAny(e, fishingOutskirts, 118, 663, false)
		o := trainingBagChoice(w, e)
		if o == nil || !o.run(w, e, &r.waitCap, *now) || !residentSelectedBid(r.intent).bagOnly || e.aiActor.goal == "pet_shop" {
			t.Fatal("did not select item sale")
		}
		if !legacyBagSale(r.intent) || w.aiActorSnapshot(e, e.char).Intent != nil {
			t.Fatal("bag-only intent would reload as a generic sale")
		}
		e.inv[data.EquipSlots].QuestReward = true
		if r.returning || w.aiActorSnapshot(e, e.char).Returning {
			t.Fatal("item errand persisted a generic return")
		}
		w.warpForAny(e, fishingVillage, 91, 90, false)
		r.returning = true
		saved := r.intent
		for _, intent := range []residentIntent{saved, {Goal: "market", Reason: residentBagSaleReason, Until: now.Add(time.Minute)}, {Goal: "market", Reason: residentBagSaleReason, Until: now.Add(-time.Minute)}, {}} {
			r.intent = intent
			if w.walkResidentHomeMarket(e) {
				t.Fatal("implicit return diverted to pet shop")
			}
		}
		buyer := w.residentPetBuyer(e, r.circuit.petShopFloor, 1, false)
		if buyer == nil || w.petSellCost(e, buyer, pet) <= 0 {
			t.Fatal("need real buyer")
		}
		oldLife, oldGold := r.livelihood, e.char.Gold
		r.livelihood = &residentLivelihood{FinalSaleUntil: now.Add(time.Minute)}
		e.char.Gold = 0
		if !w.walkResidentHomeMarket(e) || e.aiActor.goal != "pet_shop" {
			t.Fatal("last livelihood sale lost buyer")
		}
		r.livelihood, e.char.Gold = oldLife, oldGold
		r.fundingTreatment = true
		if !w.walkResidentHomeMarket(e) || e.aiActor.goal != "pet_shop" {
			t.Fatal("treatment funding lost its buyer")
		}
		r.fundingTreatment = false
		r.intent = residentIntent{Goal: "market", Until: now.Add(time.Minute)}
		if !w.walkResidentHomeMarket(e) || e.aiActor.goal != "pet_shop" {
			t.Fatal("ordinary market lost buyer")
		}
		r.intent.Until = now.Add(-time.Minute)
		if w.walkResidentHomeMarket(e) || w.aiActorSnapshot(e, e.char).Intent != nil {
			t.Fatal("unstarted expired market bid authorized a pet sale")
		}
		r.intent.MarketReturn = true
		if !w.walkResidentHomeMarket(e) || e.aiActor.goal != "pet_shop" {
			t.Fatal("long ordinary market trip lost buyer")
		}
		if i := w.aiActorSnapshot(e, e.char).Intent; i == nil || !ordinaryMarketTrip(*i) || i.Ranking != nil || now.Before(i.Until) {
			t.Fatal("reload lost the trip or renewed an expired quote")
		}
		r.intent = saved
		r.returning = false
		if w.runResidentScoredAction(e, residentSelectedBid(r.intent)) || e.pets.Pets[1] != pet {
			t.Fatal("changed offer fell back to pet market")
		}
		w.warpForAny(e, fishingOutskirts, 118, 663, false)
		r.intent = residentIntent{Goal: "help", Until: now.Add(time.Minute)}
		w.runResidentScoredAction(e, residentBid{Goal: "market"})
		w.commitResidentWaitIntent(e, residentBid{Goal: "market"}, *now)
		if !r.returning || !r.intent.MarketReturn || !ordinaryMarketTrip(r.intent) {
			t.Fatal("ordinary fallback lost market purpose")
		}
	})
}

func TestResidentBagChoiceStocksBeforeHunting(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.setEventDone(4)
		e.char.Gold, e.char.Level, e.char.HP = 2000, 102, -1
		w.Rules.DropRate = 1
		w.aiActors.workLedger = residentLedgerOn
		r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:stock", Reason: residentBlockGold, NeedGold: 8102, RetryAfter: now.Add(time.Hour)}}}
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(game.Items[11899])
			e.inv[i].Pile = w.inventoryPileLimit(e)
			e.inv[i].QuestReward = i >= data.EquipSlots+5
		}
		// Simulate a village where the carried surplus has no buyer.
		for _, floor := range []int{r.circuit.marketFloor, r.circuit.gearShopFloor, r.circuit.accessoryShopFloor} {
			for id, n := range w.floors[floor] {
				if n.npc != nil && ordinaryAIShop(n) {
					delete(w.floors[floor], id)
				}
			}
		}
		gold := e.char.Gold
		plan, ok := w.planResidentStock(e, nil)
		if !ok {
			t.Fatal("no warehouse plan")
		}
		o := trainingBagChoice(w, e)
		if o == nil || !o.run(w, e, &r.waitCap, *now) || r.stockTrip == nil {
			t.Fatalf("no stock visit: %+v", o)
		}
		for range 180 {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if r.stockTrip == nil && e.floor == fishingOutskirts {
				break
			}
		}
		if r.stockTrip != nil || e.floor != fishingOutskirts || len(parsePool(e.char.Pool)) != 2 || w.freeBagSlots(e) != 2 || e.char.Gold != gold-plan.fee {
			t.Fatal("failed to resume hunt after storing materials")
		}
	})
}
