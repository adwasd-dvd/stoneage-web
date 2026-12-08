package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func marketPets(owner int64) *petBag {
	birth := [4]int{300, 300, 300, 300}
	keeper := &Pet{Name: "乌力", TempNo: 1, Owner: owner, Level: 35, HP: 100,
		Vital: 6000, Str: 5300, Tgh: 4700, Dex: 4600}
	spare := &Pet{Name: "凯比", TempNo: 20, Owner: owner, Level: 6, GetLevel: 1, HP: 30,
		Vital: 540, Str: 540, Tgh: 540, Dex: 540, Alloc: [4]int{30, 30, 30, 30}, Born: &birth}
	return &petBag{Pets: [PetSlots]*Pet{keeper, spare}, Battle: 0, Ride: -1}
}

func TestResidentPetTradeCommitsPetAndMixedPaymentTogether(t *testing.T) {
	w, db, game := setup(t)
	char := newChar(t, db, "petbuyer", fishingVillage, 67, 61)
	client := &fakeClient{}
	w.Enter(char, client)
	id := int(char.ID)
	var sellerID int
	var sellerProfile, sellerName string
	var quote, potionSlot int
	const starting = 5000
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		seller := w.placeAIActor(p, fishingVillage, 68, 61)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		sellerID, sellerProfile, sellerName = seller.id, p.key, seller.name
		offer := w.residentPetMarketOffer(seller)
		if offer == nil || offer.slot != 1 {
			t.Errorf("expected trained surplus while retaining the current main pet: %+v", offer)
			return
		}
		quote = offer.price
		player := w.players[id]
		player.char.Gold = starting
		potionSlot = w.addItem(player.inv, w.newItem(game.Items[1500]))
	})
	if quote == 0 {
		t.Fatal("no pet quote was generated")
	}
	w.Chat(id, "near", "/pettrade "+sellerName, 0, 1)
	if _, ok := find[*proto.TradePet](client.take()); !ok {
		t.Fatal("the resident did not put the pet on the native trade table")
	}
	w.Trade(id, "item", potionSlot, 0)
	w.Trade(id, "gold", 0, quote/2)
	w.Trade(id, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Do(func() {
		if w.players[id].trade == nil || w.players[sellerID].pets.Pets[1] == nil {
			t.Error("underpayment transferred the pet")
		}
	})
	cash := quote - max(1, game.Items[1500].Cost/2)
	w.Trade(id, "gold", 0, cash)
	w.Trade(id, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Trade(id, "ok", 0, 0)
	human, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
	if err != nil || human.Gold != starting-cash {
		t.Fatalf("buyer cash was not committed once: %v %d", err, human.Gold)
	}
	if !hasPetOwnedBy(parsePets(human.Pets), "凯比", char.ID) {
		t.Fatal("the pet was not saved with the buyer as owner")
	}
	raw, err := db.GetKV(t.Context(), sellerProfile)
	var saved store.Character
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.Gold != 1000+cash ||
		parsePets(saved.Pets).Pets[1] != nil || parsePets(saved.Pets).Pets[0] == nil {
		t.Fatalf("seller must retain main pet and receive payment exactly once: %v %+v", err, saved)
	}
	w.Do(func() {
		if w.countItem(w.players[id], 1500) != 0 || w.countItem(w.players[sellerID], 1500) != 1 {
			t.Error("the agreed healing item was not moved to the resident")
		}
	})
}

func TestResidentsBuySurplusPetWhenItImprovesTheirRoster(t *testing.T) {
	w, db, _ := setup(t)
	var buyerKey, sellerKey string
	var buyerID int64
	var price int
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		seller := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 68, 61)
		buyer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingVillage, 67, 61)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		buyer.char.Gold, buyer.char.Level = 4500, 20
		buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{
			{Name: "乌力", TempNo: 1, Owner: buyer.char.ID, Level: 1, GetLevel: 1, HP: 10,
				Vital: 100, Str: 100, Tgh: 100, Dex: 100},
		}}
		buyerKey, sellerKey, buyerID = buyer.aiActor.key, seller.aiActor.key, buyer.char.ID
		offer := w.residentPetMarketOffer(seller)
		if offer == nil || !w.residentPetWorthBuying(buyer, offer) {
			t.Errorf("the tested pet did not qualify as a worthwhile upgrade: %+v", offer)
			return
		}
		price = offer.price
		if !w.stepResidentPetMarket(seller) {
			t.Error("nearby residents failed to agree and settle the offer")
		}
	})
	if price <= 0 {
		t.Fatal("test pet was not listed")
	}
	for _, side := range []struct {
		key    string
		gold   int
		newPet bool
	}{{buyerKey, 4500 - price, true}, {sellerKey, 1000 + price, false}} {
		row, err := db.GetKV(t.Context(), side.key)
		var c store.Character
		if err != nil || json.Unmarshal([]byte(row), &c) != nil || c.Gold != side.gold ||
			(hasPetOwnedBy(parsePets(c.Pets), "凯比", buyerID) != side.newPet) {
			t.Errorf("resident trade was not committed on both sides: %s %v %+v", side.key, err, c)
		}
	}
}

func TestResidentBuysReadyBattlePetForBlockedSeaRoute(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		buyer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 61)
		seller := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingVillage, 68, 61)
		buyer.char.Level, buyer.char.HP, buyer.char.Charm = 53, -1, 100
		buyer.char.Str, buyer.char.Tgh, buyer.char.Vital, buyer.char.Dex = 150, 120, 100, 100
		current := *buyer.pets.Pets[0]
		current.Level, current.Vital, current.Str, current.Tgh, current.Dex = 45, 15000, 11000, 10000, 10500
		current.HP, current.VariableAI = w.petMaxHP(&current), -6000
		prospect := current
		prospect.Owner, prospect.VariableAI = seller.char.ID, 10000
		buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{&current}}
		seller.pets = &petBag{Battle: -1, Ride: -1, Pets: [PetSlots]*Pet{&prospect}}
		clear(buyer.inv[:])
		buyer.setEventDone(4)
		r := buyer.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		r.training.gateLayover = true
		r.training.known = make(map[int]residentTrainingSample)
		for _, area := range game.Battle.Areas {
			if area.Floor >= 10001 && area.Floor <= 10006 || area.Floor == 31401 {
				r.training.known[area.Index] = residentTrainingSample{Level: 53, Avoid: true, Until: now.Add(time.Hour)}
			}
		}
		for _, destination := range residentTrainingDestinations {
			if route := destination.script; route != nil && route.Approach != "giiru-sea" {
				r.training.known[route.Destination.Encounter] = residentTrainingSample{Level: 53, Avoid: true, Until: now.Add(time.Hour)}
			}
		}

		const price = 160
		seller.stall = &vendorStall{title: "练级战宠", entries: []vendorEntry{{kind: 1, slot: 0, price: price, pet: &prospect}}}
		buyer.char.Gold = w.residentCashReserve(buyer) + price + 299
		if w.shopResidentVendors(buyer) || seller.pets.Pets[0] == nil {
			t.Fatal("the resident spent the original passage budget on the pet")
		}
		const algae = 1583
		for range 3 {
			w.addItem(buyer.inv, w.newItem(game.Items[algae]))
		}
		offer := w.residentMeatOffer(buyer, r.circuit.marketFloor, false)
		if offer.shop == nil || offer.count != 1 || offer.total != 75 {
			t.Fatalf("expected a native quote for one surplus algae: %+v", offer)
		}
		counter := residentCounter(offer.shop)
		w.placeOnFloor(buyer, offer.shop.floor, counter.x, counter.y, 0)
		fundedGold := buyer.char.Gold + offer.total
		if !w.sellResidentMeat(buyer) || buyer.char.Gold != fundedGold || w.exBagEntries(buyer, algae) != 2 {
			t.Fatal("the native sale did not fund passage while keeping the material reserve")
		}
		w.placeOnFloor(buyer, fishingVillage, 67, 61, 0)
		sellerGold := seller.char.Gold
		now = now.Add(16 * time.Second)
		if !w.shopResidentVendors(buyer) || buyer.char.Gold != fundedGold-price ||
			seller.char.Gold != sellerGold+price || seller.pets.Pets[0] != nil ||
			buyer.pets.Pets[1] == nil || buyer.pets.Pets[1].Owner != buyer.char.ID {
			t.Fatal("the native stall did not settle the route-ready pet purchase")
		}
		w.improveResidentBattlePet(buyer)
		if buyer.pets.Battle != 1 {
			t.Fatal("the buyer never equipped the purchased route-ready pet")
		}
		exit := r.circuit.leaveVillage[r.doorOffset]
		landing, _ := game.WarpAt(buyer.floor, exit.x, exit.y)
		probe := *buyer
		probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
		if route, ok := w.residentNativeTrainingDestination(&probe); !ok || route.script.Approach != "giiru-sea" {
			t.Fatal("the new battle pet did not open the quoted native sea route")
		}
		purchased := buyer.pets.Pets[1]
		startLevel, startXP := purchased.Level, purchased.Exp
		buyer.noenemy = 1
		for range 240 {
			if buyer.floor != fishingVillage {
				break
			}
			now = now.Add(2 * time.Second)
			w.walkAIResident(buyer, exit)
		}
		for range 1800 {
			now = now.Add(2 * time.Second)
			if buyer.fight != nil {
				w.aiBattleCommands(buyer)
				w.tryResolve(buyer.fight.room)
				continue
			}
			if buyer.floor == 300 && buyer.aiActor.goal == "train" {
				break
			}
			if !w.travelAIResident(buyer) || r.returning {
				break
			}
		}
		if buyer.floor != 300 || buyer.aiActor.goal != "train" || buyer.char.Gold != fundedGold-price-300 {
			t.Fatalf("did not reach the paid native route: floor=%d action=%q gold=%d", buyer.floor, buyer.aiActor.goal, buyer.char.Gold)
		}
		buyer.noenemy = 0
		for range 400 {
			now = now.Add(2 * time.Second)
			if buyer.fight != nil {
				w.aiBattleCommands(buyer)
				w.tryResolve(buyer.fight.room)
			} else if purchased.Level > startLevel || purchased.Exp > startXP {
				return
			} else {
				w.travelAIResident(buyer)
			}
		}
		t.Fatal("the purchased pet did not earn experience at the native encounter")
	})
}

func hasPetOwnedBy(bag *petBag, name string, owner int64) bool {
	for _, p := range bag.Pets {
		if p != nil && p.Name == name && p.Owner == owner {
			return true
		}
	}
	return false
}
