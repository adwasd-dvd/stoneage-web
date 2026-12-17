package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentFollowsBestTownSaleAndPrioritizesAffordableTreatment(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, 73, 74)
		e.char.Level, e.char.Gold, e.char.HP, e.char.MP = 40, 0, -1, 100
		e.inv = &inventory{}
		gear := game.Items[1206]
		item := w.newItem(gear)
		item.QuestReward = true
		e.inv[data.EquipSlots] = item
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2} {
			e.inv[slot] = w.newItem(gear)
			e.inv[slot].Mods[data.ModDef] += 10
		}
		for i := 1; i <= 5; i++ {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
		}
		meat := w.residentMeatOffer(e, c.marketFloor, false)
		offer, door := w.residentBestTownSale(e)
		if meat.total <= 0 || offer.total <= meat.total || door != c.enterAccessoryShop {
			t.Errorf("expected a native meat quote below the accessory quote, got meat %d, best %d, door %+v", meat.total, offer.total, door)
			return
		}
		if _, reason := w.residentMarketValue(e, w.residentDecisionState(e)); !strings.Contains(reason, offer.shop.name) {
			t.Errorf("the decision should name the shop it will actually visit, got %q", reason)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 60 && e.floor == c.villageFloor; i++ {
			now = now.Add(time.Second)
			if !w.runResidentScoredAction(e, residentBid{Goal: "market"}) {
				break
			}
		}
		for i := 0; i < 60 && e.floor == c.accessoryShopFloor && e.inv[data.EquipSlots] == item; i++ {
			now = now.Add(time.Second)
			w.stepAIResident(e)
		}
		if e.floor != c.accessoryShopFloor || e.inv[data.EquipSlots] != nil || e.char.Gold != offer.total {
			t.Errorf("expected actual accessory sale for %d at the selected shop, got floor %d gold %d", offer.total, e.floor, e.char.Gold)
			return
		}
		w.placeOnFloor(e, c.villageFloor, 73, 74, 0)
		e.char.HP = 1
		p.resident.returning = true
		cost, found := w.residentHPTreatmentCost(e)
		if !found || cost <= 0 {
			t.Error("native health treatment quote was missing")
			return
		}
		e.char.Gold = cost - 1
		if w.residentClinicBeforeMarket(e) || !w.walkResidentTownMarket(e, 0) {
			t.Error("the resident should still sell stock when it cannot fund urgent treatment")
		}
		e.char.Gold = cost
		if !w.residentClinicBeforeMarket(e) || w.walkResidentTownMarket(e, 0) {
			t.Error("the resident should stop shopping once urgent treatment is affordable")
		}
	})
}

func TestResidentClearsFishingDuplicatesBeforeChoosingExpedition(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.char.Level, e.char.Gold, e.char.HP, e.char.MP = 60, 9282, -1, -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 47, 10000
		pet.HP = w.petMaxHP(pet)

		fish := game.Items[2574]
		e.inv = &inventory{}
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(fish)
		}
		reward := &Item{ID: 2418, QuestReward: true}
		e.inv[data.EquipSlots] = reward
		if route, ok := w.residentNativeTrainingDestination(e); ok {
			t.Errorf("full bag unexpectedly qualifies for %s", route.name)
		}
		for range 3 {
			w.prepareAIResident(e)
		}
		route, ok := w.residentNativeTrainingDestination(e)
		// Which native route wins depends on route data; the point here is that
		// clearing duplicates (not a recall) reopens a native route.
		if !ok || route.script == nil {
			t.Errorf("expected a native route after clearing space, got %q", route.name)
		}
		if e.inv[data.EquipSlots] != reward || w.exBagEntries(e, 2574) != data.BagSlots-4 ||
			w.freeBagSlots(e) != 3 || p.resident.returning || e.char.Gold != 9282 {
			t.Error("cleanup should leave the quest reward, cash and remaining supplies intact without recalling")
		}
	})
}

func TestResidentCanClearOrdinarySuppliesFromFullBag(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingElderHouse, 18, 18)
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
			e.inv[i] = w.newItem(game.Items[1568])
		}
		e.inv[data.ItemSlots-1] = &Item{ID: 2418, QuestReward: true}
		for range 20 {
			if !w.clearResidentFishingOverflow(e) {
				break
			}
		}
		if w.freeBagSlots(e) == 0 {
			offer := w.residentMeatOffer(e, fishingCircuit.marketFloor, false)
			if offer.shop == nil {
				t.Error("no native way to clear the repeated material from the bag")
				return
			}
			w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
			if !w.shopSell(e, offer.shop, fmt.Sprintf("%d|%d", offer.slot, offer.count)) {
				t.Error("native shop did not accept the materials")
			}
		}
		if residentFullBag(e) || w.exBagEntries(e, 2418) != 1 || w.exBagEntries(e, 1568) < 4 {
			t.Error("resident did not keep the quest reward and reserve while clearing the full bag")
		}
	})
}

func TestResidentSellsExtraAntidotesWithoutLosingItsReserve(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, 92, 77)
		e.char.Level, e.char.Gold = 45, w.residentCashReserve(e)
		p.resident.credit = residentCredit{Principal: 60}
		const antidote = 1247
		def := game.Items[antidote]
		e.inv = &inventory{}
		for i := 0; i < 9; i++ {
			e.inv[data.EquipSlots+i] = w.newItem(def)
		}
		e.inv[data.ItemSlots-1] = &Item{ID: antidote, QuestReward: true}
		for i := 0; i < 5; i++ {
			offer := w.residentMeatOffer(e, c.marketFloor, false)
			if offer.shop == nil || e.inv[offer.slot].QuestReward {
				t.Errorf("expected native buyback of only ordinary surplus antidotes, sold %d", i)
				return
			}
			w.placeOnFloor(e, c.marketFloor, offer.shop.x, offer.shop.y+1, 0)
			before := e.char.Gold
			if !w.sellResidentMeat(e) || e.char.Gold != before+offer.total {
				t.Error("the sale did not settle at the native price")
				return
			}
			// Keep a known shortfall until the reserve boundary is exercised.
			p.resident.credit.Principal += offer.total
		}
		if n := w.countItem(e, antidote); n != residentSupplyReserve(def)+1 ||
			w.residentMeatOffer(e, c.marketFloor, false).shop != nil || !e.inv[data.ItemSlots-1].QuestReward {
			t.Errorf("reserve or protected antidote lost: %d left in the bag", n)
		}
	})
}

func TestResidentGetsQuestPetThroughNativeDialogs(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 12
		e := w.placeAIActor(p, 20401, 12, 14)
		if e == nil || !w.pursueResidentPetQuest(e) || !e.eventNow(6) {
			t.Error("the young man should give the resident the native commission")
			return
		}
		w.placeOnFloor(e, 4000, 71, 98, 0)
		p.resident.nextPetQuest = time.Time{}
		if !w.pursueResidentPetQuest(e) || w.exBagEntries(e, 2414) < 2 {
			t.Error("the merchant should give two shells through the native exchange")
			return
		}
		before := e.pets.freeCount()
		w.placeOnFloor(e, 20401, 12, 14, 0)
		p.resident.nextPetQuest = time.Time{}
		if !w.pursueResidentPetQuest(e) || !e.eventDone(6) || e.pets.freeCount() != before-1 || w.exBagEntries(e, 2414) != 1 {
			t.Error("handing in the shell should complete the quest and grant its pet")
		}
	})
}

func TestResidentCraftsAndSellsRetiredQuestGear(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 2002, 15, 21)
		if e == nil || e.pets.Pets[0] == nil {
			t.Error("could not place a resident with a starting pet")
			return
		}
		const bag = data.EquipSlots
		e.inv = &inventory{}
		e.inv[bag], e.inv[bag+1], e.inv[bag+2] = w.newItem(g.Items[11881]), w.newItem(g.Items[11881]), w.newItem(g.Items[11841])
		e.char.Gold = 3000
		trainer, purchase := w.residentCraftTrainer(e, fishingCircuit.petShopFloor)
		if trainer == nil {
			t.Error("the local trainer should offer native crafting when the resident has the required materials and budget")
			return
		}
		w.placeOnFloor(e, trainer.floor, trainer.x-1, trainer.y, 0)
		w.trainResidentCrafter(e, trainer, purchase)
		if w.residentCrafter(e) == nil || e.char.Gold != 1500 {
			t.Error("the trainer should charge the native price and teach the skill")
			return
		}
		fresh := false
		for i := 0; i < 24 && !fresh; i++ {
			e.inv = &inventory{}
			e.inv[bag], e.inv[bag+1], e.inv[bag+2] = w.newItem(g.Items[11881]), w.newItem(g.Items[11881]), w.newItem(g.Items[11841])
			p.resident.nextCraft, e.lastMerge = time.Time{}, 0
			if !w.craftResidentEquipment(e) || w.countItem(e, 11881) < 1 {
				t.Error("the crafter should act and leave the reserve thread intact")
				return
			}
			for _, it := range e.inv {
				if it != nil && it.Merged && data.EquipSlot(g.Items[it.ID].Type) >= 0 {
					fresh = true
				}
			}
		}
		if !fresh {
			t.Error("the native recipe never produced equipment")
		}
		experience := p.resident.craftExperience[residentCraftKey(residentClothingRecipe, w.residentCrafter(e).TempNo)]
		if experience.Attempts == 0 || experience.Successes == 0 || experience.Successes > experience.Attempts {
			t.Errorf("expected observed outcomes from the real crafting attempts, got %+v", experience)
		}
		e.inv = &inventory{}
		if ok, _ := w.exAddItems(e, "1206"); !ok || !e.inv[bag].QuestReward {
			t.Error("the native quest item must keep its source")
			return
		}
		if offer := w.residentGearOffer(e, 2002, false); offer.shop != nil {
			t.Error("the resident should keep an accessory it can use")
		}
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2} {
			e.inv[slot] = w.newItem(g.Items[1206])
			e.inv[slot].Mods[data.ModDef] += 10
		}
		w.placeOnFloor(e, 2002, 15, 21, 0)
		offer := w.residentGearOffer(e, 2002, false)
		if offer.shop == nil {
			t.Error("the native shop should buy the retired quest accessory")
			return
		}
		if len(w.searchAIResidentPath(e, e.x, e.y, residentCounter(offer.shop), 100)) == 0 {
			t.Error("could not walk from the shop door to the counter")
		}
		w.placeOnFloor(e, 2002, offer.shop.x, offer.shop.y+1, 0)
		gold := e.char.Gold
		if !w.sellResidentGear(e) || e.inv[bag] != nil || e.char.Gold != gold+offer.total {
			t.Error("the native sale must remove only the retired item and credit the actual quote")
		}
	})
}

func TestResidentChoosesImmediateNativeSaleForCashShortfall(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, 68, 61)
		e.char.Level, e.char.HP = 40, -1
		e.pets = marketPets(e.char.ID)
		reserve := w.residentCashReserve(e)
		e.char.Gold = reserve - 30
		clear(e.inv[data.EquipSlots:])
		for slot := data.EquipSlots; slot < data.EquipSlots+8; slot++ {
			e.inv[slot] = w.newItem(game.Items[1236])
		}
		if !w.canResidentOpenVendor(e) || len(w.residentVendorStock(e)) == 0 {
			t.Error("fixture must be able to open a native stall")
			return
		}
		_, reason := w.residentMarketValue(e, w.residentDecisionState(e))
		if !strings.Contains(reason, "获 2 行为分") || p.resident.tradeMerit.Points != 0 {
			t.Errorf("expected the actual resale reward to be visible without settling it: %s", reason)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for range 100 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if e.floor == c.marketFloor || !w.runResidentScoredAction(e, residentBid{Goal: "market"}) {
				break
			}
		}
		if e.floor != c.marketFloor || e.stall != nil {
			t.Errorf("resident should take the guaranteed native quote before opening a stall: floor=%d goal=%s", e.floor, p.goal)
			return
		}
		// With reserves covered the shop still comes first (#646): the meat
		// has no player market. With nothing left for the shop, the pet
		// goes on the stall.
		w.placeOnFloor(e, c.villageFloor, 68, 61, 0)
		e.char.Gold = reserve
		if !w.runResidentScoredAction(e, residentBid{Goal: "market"}) || e.stall != nil || p.goal != "market" {
			t.Errorf("with meat to sell the resident should head to the shop first: goal=%s", p.goal)
		}
		// 摆摊要站在居民允许摆摊的空地上（#658）。
		sx, sy := nearestResidentStallSpot(w, c.villageFloor, 68, 61)
		if sx < 0 {
			t.Error("no open stall spot near the fixture")
			return
		}
		w.placeOnFloor(e, c.villageFloor, sx, sy, 0)
		clear(e.inv[data.EquipSlots+residentMeatReserve:])
		if !w.runResidentScoredAction(e, residentBid{Goal: "market"}) || e.stall == nil {
			t.Error("with nothing for the shop the resident should still be able to choose the stall")
		}
	})
}

func TestResidentKeepsTrainingInsteadOfReturningForSmallSale(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 300, 264, 417)
		e.char.Level, e.char.HP = 44, -1
		e.char.Gold = w.residentCashReserve(e)
		e.inv = &inventory{}
		for i := range 5 {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if !w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("fixture must be a usable native training area")
		}
		offer, _ := w.residentBestTownSale(e)
		if offer.shop == nil || offer.total >= 2*w.residentCashReserve(e) {
			t.Fatalf("fixture needs a real low-value sale, got %+v", offer)
		}
		trial := &profile.resident.training
		trial.floor, trial.area, trial.assigned = e.floor, area.Index, true
		trial.start = w.now()
		gold := e.char.Gold
		if value, _ := w.residentMarketValue(e, w.residentDecisionState(e)); value != 0 ||
			w.runResidentScoredAction(e, residentBid{Goal: "market"}) || e.floor != area.Floor || e.char.Gold != gold {
			t.Fatal("a small sale should not interrupt a viable training session or a stale market bid")
		}
		e.char.Gold--
		if value, _ := w.residentMarketValue(e, w.residentDecisionState(e)); value <= 0 {
			t.Fatal("the same native sale should still compete when the resident actually needs cash")
		}
	})
}

func TestResidentEarnsBehaviorPointsForRestoringSupplyReserve(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.resident.circuit.marketFloor, 15, 21)
		e.char.Level, e.char.HP = 40, -1
		def := game.Items[1236]
		clear(e.inv[:])
		for slot := data.EquipSlots; slot < data.EquipSlots+7; slot++ {
			e.inv[slot] = w.newItem(def)
		}
		reserve := w.residentCashReserve(e)
		e.char.Gold = reserve - 2
		offer := w.residentMeatOffer(e, e.floor, false)
		if offer.shop == nil || offer.total < reserve/2 {
			t.Error("fixture needs a native quote large enough to restore the reserve")
			return
		}
		for _, delta := range MOVE {
			x, y := offer.shop.x+delta[0], offer.shop.y+delta[1]
			if w.aiWalkable(offer.shop.floor, x, y) {
				w.placeOnFloor(e, offer.shop.floor, x, y, 0)
				break
			}
		}
		if !w.sellResidentMeat(e) || p.resident.tradeMerit.Points != 0 {
			t.Error("toggling two stones below the reserve should not produce points")
		}
		e.char.Gold = reserve - reserve/2
		before := w.aiActorSnapshot(e, e.char).behaviorTotal()
		if !w.sellResidentMeat(e) || e.char.Gold != reserve-reserve/2+offer.total ||
			w.aiActorSnapshot(e, e.char).behaviorTotal() != before+2 {
			t.Errorf("expected a native sale to clear the shortage and add 2 unified points, got gold=%d points=%d",
				e.char.Gold, p.resident.tradeMerit.Points)
		}
		e.char.Gold = reserve - reserve/2
		if !w.sellResidentMeat(e) || p.resident.tradeMerit.Points != 2 {
			t.Error("another sale should still pay cash while the hourly scoring cap applies")
		}
		if snapshot := w.aiActorSnapshot(e, e.char); len(snapshot.Contributions) != 1 ||
			snapshot.Contributions[0].Kind != "物资周转" || snapshot.Contributions[0].Points != 2 {
			t.Error("the bounded receipt should be persisted with the resident")
		}
	})
}

func TestResidentEconomyUsesNativeMarketAndPetShop(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		var market, petShop *entity
		meat := game.Items[1612] // 乌力斯坦的肉
		for _, shop := range w.floors[fishingCircuit.marketFloor] {
			if shop.npc != nil && ordinaryAIShop(shop) {
				if _, ok := w.sellPrice(shop.npc.Arg, meat); ok {
					market = shop
					break
				}
			}
		}
		for _, shop := range w.floors[fishingCircuit.petShopFloor] {
			if shop.npc != nil && shop.npc.Function == "PetShop" {
				petShop = shop
				break
			}
		}
		if market == nil || petShop == nil {
			t.Error("the release must have a meat buyer and pet buyer")
			return
		}
		near := func(shop *entity) (int, int, bool) {
			for _, step := range MOVE {
				x, y := shop.x+step[0], shop.y+step[1]
				if w.aiWalkable(shop.floor, x, y) {
					return x, y, true
				}
			}
			return 0, 0, false
		}
		x, y, ok := near(market)
		if !ok {
			t.Error("meat buyer has no reachable counter")
			return
		}
		e := w.placeAIActor(p, market.floor, x, y)
		if e == nil {
			t.Error("could not place resident beside market")
			return
		}
		if path := w.searchAIResidentPath(e, 15, 21, residentCounter(market), 100); len(path) == 0 {
			t.Error("resident cannot reach the lawful counter from its normal entry tile")
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(meat)
		}
		e.char.HP = 1
		if !w.prepareAIResident(e) || e.char.HP <= 1 || residentFullBag(e) {
			t.Errorf("raw meat did not heal and free one slot: HP=%d", e.char.HP)
			return
		}
		gold := e.char.Gold
		sales := 0
		for sales < data.BagSlots && w.sellResidentMeat(e) {
			sales++
		}
		unitPrice, _ := w.sellPrice(market.npc.Arg, meat)
		expectedSales := data.BagSlots - 1 - residentMeatReserve
		if sales != expectedSales || w.countItem(e, meat.ID) != residentMeatReserve ||
			e.char.Gold != gold+expectedSales*unitPrice || residentFullBag(e) {
			t.Errorf("bad sale: sales=%d remaining=%d gold=%d", sales, w.countItem(e, meat.ID), e.char.Gold)
		}
		x, y, ok = near(petShop)
		if !ok {
			t.Error("pet buyer has no reachable counter")
			return
		}
		w.placeOnFloor(e, petShop.floor, x, y, 0)
		keeper := &Pet{Name: "乌力", TempNo: 1, Owner: e.char.ID, Level: 4, GetLevel: 1, HP: 20}
		spare := &Pet{Name: "乌力", TempNo: 1, Owner: e.char.ID, Level: 2, GetLevel: 2, HP: 20}
		quest := &Pet{Name: "任务宠", TempNo: 1, Owner: e.char.ID, Level: 1, GetLevel: 1, HP: 20, EventPet: true}
		e.pets = &petBag{Pets: [PetSlots]*Pet{keeper, spare, quest}, Battle: 0, Ride: -1}
		gold = e.char.Gold
		quote := w.petSellCost(e, petShop, spare)
		e.pets.Standby = 1 << 1
		if w.sellResidentPet(e) || e.char.Gold != gold {
			t.Error("standby pet must stay")
		}
		e.pets.Standby = 0
		if quote <= 0 || !w.sellResidentPet(e) || e.char.Gold != gold+quote ||
			e.pets.Pets[0] != keeper || e.pets.Pets[1] != nil || e.pets.Pets[2] != quest {
			t.Errorf("unexpected pet sale: quote=%d result=%d", quote, e.char.Gold-gold)
		}
	})
}

func wildCaptureTarget(t *testing.T, w *World, game *data.Game) *battle.Fighter {
	t.Helper()
	var candidate *data.Enemy
	for _, enemy := range game.Battle.Enemies {
		if enemy.PetFlag != 0 && enemy.LvMin <= 5 && len(captureNeeds[enemy.TempNo]) == 0 {
			if candidate == nil || enemy.ID < candidate.ID {
				candidate = enemy
			}
		}
	}
	if candidate == nil {
		t.Error("release must contain a native capturable enemy")
		return nil
	}
	target := enemyFighter(w, candidate, 2, battle.EnemySlot(0))
	target.HP, target.Seed.Capture, target.Seed.Get, target.Seed.LimitLevel = 1, true, 90, 0
	return target
}

func TestResidentTakesSafeWildCaptureOpportunity(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		target := wildCaptureTarget(t, w, game)
		if target == nil {
			return
		}
		e.char.Charm = 100
		w.startBattleWith(e, []*battle.Fighter{target}, nil, nil)
		ft := e.fight
		player := ft.b.F[ft.slot]
		before := p.resident.nextCapture
		player.HP = (player.MaxHP+1)/2 - 1
		if cmd := w.residentCaptureCommand(e, player); cmd != nil || p.resident.nextCapture != before {
			t.Errorf("one HP below half: command=%+v, cooldown changed=%t", cmd, p.resident.nextCapture != before)
			return
		}
		player.HP++
		w.aiBattleCommands(e)
		if e.fight.cmd == nil || e.fight.cmd.Kind != battle.Capture || e.fight.cmd.Target != target.Slot ||
			e.fight.petCmd == nil || e.fight.petCmd.Kind != battle.Guard {
			t.Errorf("expected capture and guarding pet, got %+v and %+v", e.fight.cmd, e.fight.petCmd)
		}
	})
}

func TestResidentDefersWildCaptureForThreatenedPet(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		target := wildCaptureTarget(t, w, game)
		if target == nil {
			return
		}
		e.char.Charm, e.char.Gold = 100, 0
		w.startBattleWith(e, []*battle.Fighter{target}, nil, nil)
		ft := e.fight
		pet := ft.b.F[ft.slot+5]
		if !pet.Alive() {
			t.Error("missing battle pet")
			return
		}
		pet.HP, pet.MaxHP, pet.Def = 100, 100, 30
		target.Atk = 230
		if !residentBattlePetMayFall(ft, pet) {
			t.Error("expected lethal pressure")
			return
		}
		before := p.resident.nextCapture
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind == battle.Capture || p.resident.nextCapture != before {
			t.Errorf("dangerous capture: %+v, cooldown changed=%t", ft.cmd, p.resident.nextCapture != before)
			return
		}
		// Compare decisions before resolving the turn. Only the enemy attack changes.
		ft.cmd, ft.petCmd = nil, nil
		target.Atk = 5
		if residentBattlePetMayFall(ft, pet) {
			t.Error("threat still lethal")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != target.Slot || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard || !p.resident.nextCapture.After(w.now()) {
			t.Errorf("safe choice: %+v pet=%+v cooldown=%v", ft.cmd, ft.petCmd, p.resident.nextCapture)
		}
	})
}

func TestResidentChinuiAftercareRejectsUnreachableOptionalSale(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 6000, 43, 67)
		e.char.Level, e.char.Gold, e.char.HP = 56, 80000, -1
		e.setEventNow(28)
		clear(e.inv[:])
		questItem := w.newItem(game.Items[2507])
		e.inv[data.EquipSlots] = questItem
		for slot := data.EquipSlots + 1; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(game.Items[1612])
		}
		if w.returnHome(e) || w.residentSeaReturnReady(e) {
			t.Error("fixture must be unable to reach the home market by a return item")
			return
		}
		if sale, _ := w.residentBestTownSale(e); sale.shop == nil || w.residentCashShortfall(e) > 0 {
			t.Error("fixture must have saleable stock and enough stone coins to continue")
			return
		}
		if value, reason := w.residentMarketValue(e, w.residentDecisionState(e)); value != 0 {
			t.Errorf("an unreachable optional sale should not score: %g (%s)", value, reason)
		}
		if w.runResidentScoredAction(e, residentBid{Goal: "market"}) || p.resident.returning {
			t.Error("an old market bid should not put the resident back into a blocked return")
		}
		p.resident.returning = true
		p.resident.intent.Goal = "market"
		if !w.travelAIResident(e) || p.resident.returning || p.resident.intent.Goal != "" {
			t.Error("a recovered resident with a saved market return should resume normal play")
		}
		if e.inv[data.EquipSlots] != questItem || !e.eventNow(28) {
			t.Error("the answer paper and its quest event should be preserved")
		}
		e.inv[data.EquipSlots] = nil
		if value, _ := w.residentMarketValue(e, w.residentDecisionState(e)); value <= 0 {
			t.Error("ordinary sales should remain available when recall is possible")
		}
	})
}
