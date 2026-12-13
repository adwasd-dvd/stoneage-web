package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/data"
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
	var listedAt time.Time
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
		spare := w.newItem(game.Items[1206])
		seller.inv[data.EquipSlots] = spare
		listedAt = w.now().Add(-time.Hour)
		p.resident.listedSince = map[*Item]time.Time{spare: listedAt}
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
	w.Do(func() {
		seller := w.players[sellerID]
		if got := seller.aiActor.resident.listedSince[seller.inv[data.EquipSlots]]; !got.Equal(listedAt) {
			t.Errorf("direct trade lost listing time: got %v, want %v", got, listedAt)
		}
	})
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

func hasPetOwnedBy(bag *petBag, name string, owner int64) bool {
	for _, p := range bag.Pets {
		if p != nil && p.Name == name && p.Owner == owner {
			return true
		}
	}
	return false
}

func TestResidentPurchaseDoesNotPriceUnmeasuredGrowthAsCurrentPower(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 61)
		e.char.Gold, e.char.Level = 4500, 48
		reserve := *e.pets.Pets[0]
		reserve.Level, reserve.GetLevel, reserve.Rank = 25, 25, 3
		reserve.Vital, reserve.Str, reserve.Tgh, reserve.Dex = 10000, 10000, 10000, 10000
		reserve.Born = &[4]int{10000, 10000, 10000, 10000}
		e.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{&reserve}}

		var approved, rejected int
		for stat := 9500; stat <= 12500; stat += 10 {
			low := reserve
			low.Vital, low.Str, low.Tgh, low.Dex = stat, stat, stat, stat
			low.Alloc, low.Rank = [4]int{23, 20, 20, 37}, 0
			high := low
			high.Alloc, high.Rank = [4]int{25, 35, 30, 10}, 5
			gotLow := w.residentPetWorthBuying(e, &residentPetOffer{pet: &low, price: 100})
			gotHigh := w.residentPetWorthBuying(e, &residentPetOffer{pet: &high, price: 100})
			if gotLow != gotHigh {
				t.Errorf("unmeasured growth changed spending for identical current stats %d", stat)
				return
			}
			if gotLow {
				approved++
			} else {
				rejected++
			}
		}
		if approved == 0 || rejected == 0 {
			t.Error("both sides of the current-power threshold must be exercised")
		}
	})
}
