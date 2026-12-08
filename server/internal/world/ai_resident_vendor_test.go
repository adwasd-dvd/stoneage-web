package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestHumanBuysFromResidentStall(t *testing.T) {
	w, db, _ := setup(t)
	char := newChar(t, db, "stallbuyer", fishingVillage, 67, 61)
	client := &fakeClient{}
	w.Enter(char, client)
	buyerID := int(char.ID)
	const funds = 3000
	var price, sellerID int
	var key string
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		seller := w.placeAIActor(p, fishingVillage, 68, 61)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		player := w.players[buyerID]
		player.char.Gold = funds
		w.face(player, seller)
		w.Rules.VendorTax = 10
		if !w.openResidentVendor(seller) {
			t.Error("resident did not open a native stall")
			return
		}
		price, sellerID, key = seller.stall.entries[0].price, seller.id, p.key
	})
	if price <= 0 {
		t.Fatal("native resident stall had no priced item")
	}
	w.Vendor(buyerID, "open", "", nil, nil, nil)
	if list, ok := find[*proto.VendorList](client.take()); !ok || len(list.Entries) != 1 || list.Entries[0].Kind != 1 {
		t.Fatal("the human client did not receive the resident pet listing")
	}
	w.Vendor(buyerID, "buy", "", nil, []int{0, 0}, nil)
	human, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
	if err != nil || human.Gold != funds-price || !hasPetOwnedBy(parsePets(human.Pets), "凯比", char.ID) {
		t.Fatalf("buyer payment and pet ownership failed: %v", err)
	}
	raw, err := db.GetKV(t.Context(), key)
	var saved aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
		t.Fatalf("seller record unavailable: %v", err)
	}
	expected := 1000 + price - max(1, price/10)
	var account store.Character
	if err := json.Unmarshal([]byte(raw), &account); err != nil || account.Gold != expected ||
		parsePets(account.Pets).Pets[1] != nil || parsePets(account.Pets).Pets[0] == nil {
		t.Errorf("seller's saved gold or retained pet is wrong: %v; balance %d", err, account.Gold)
	}
	w.Do(func() {
		seller := w.players[sellerID]
		var count int
		for _, entry := range seller.aiActor.history {
			if entry.Kind == "摊位售出" && entry.GoldDelta == expected-1000 {
				count++
			}
		}
		if count != 1 {
			t.Error("expected exactly one durable market record")
		}
		w.stepAIActors(w.now(), false, false, false)
		if seller.stall != nil || w.players[buyerID].buying != nil {
			t.Error("a sold-out resident stall should close")
		}
	})
}

func TestResidentBuysFromHumanStallWithinBudget(t *testing.T) {
	w, db, _ := setup(t)
	char := newChar(t, db, "stallseller", fishingVillage, 68, 61)
	w.Enter(char, &fakeClient{})
	var buyerKey string
	var buyerID int64
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		seller := w.players[int(char.ID)]
		seller.char.Gold, seller.pets = 1000, marketPets(char.ID)
		w.vendorSet(seller, "角色摊位", []int{1}, []int{1}, []int{450})
		buyer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 61)
		buyer.char.Gold, buyer.char.Level = 200, 20
		buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{
			{Name: "乌力", TempNo: 1, Owner: buyer.char.ID, Level: 1, HP: 10, Vital: 100, Str: 100, Tgh: 100, Dex: 100},
		}}
		buyerKey, buyerID = buyer.aiActor.key, buyer.char.ID
		report := w.residentReadTrainingChecks(buyer).PetAcquisition
		if report.FreePetSlots != 4 || report.MarketBlocked != "" || len(report.NearbyOffers) != 1 ||
			!strings.Contains(report.NearbyOffers[0].Blocked, "石币不足") {
			t.Errorf("expected the real stall and its affordability rejection: %+v", report)
		}
		if buyer.char.Gold != 200 || buyer.buying != nil || seller.stall.who != nil ||
			!buyer.aiActor.resident.nextVendorBuy.IsZero() || w.aiActors.modelDecisions != 0 {
			t.Error("reading the market should not commit a purchase, open the stall, or start a cooldown")
		}
		if w.shopResidentVendors(buyer) {
			t.Error("resident spent more than its free budget")
		}
		buyer.char.Gold = 3000
		buyer.aiActor.resident.nextVendorBuy = time.Time{}
		for slot := 1; slot <= 3; slot++ {
			reserve := *buyer.pets.Pets[0]
			buyer.pets.Pets[slot] = &reserve
		}
		report = w.residentReadPetAcquisition(buyer)
		if report.FreePetSlots != 1 || len(report.NearbyOffers) != 1 ||
			!strings.Contains(report.NearbyOffers[0].Blocked, "两格空位") {
			t.Errorf("expected the native reservation rule to explain a missed purchase: %+v", report)
		}
		for slot := 1; slot <= 3; slot++ {
			buyer.pets.Pets[slot] = nil
		}
		report = w.residentReadPetAcquisition(buyer)
		if len(report.NearbyOffers) != 1 || report.NearbyOffers[0].Blocked != "" {
			t.Errorf("the funded resident with sufficient slots should see an actionable offer: %+v", report)
		}
		if !w.shopResidentVendors(buyer) || buyer.buying != nil {
			t.Error("resident did not complete and leave the native stall")
		}
	})
	raw, err := db.GetKV(t.Context(), buyerKey)
	var buyer store.Character
	if err != nil || json.Unmarshal([]byte(raw), &buyer) != nil || buyer.Gold != 2550 ||
		!hasPetOwnedBy(parsePets(buyer.Pets), "凯比", buyerID) {
		t.Errorf("resident purchase did not persist: %v; balance %d", err, buyer.Gold)
	}
	human, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
	if err != nil || human.Gold != 1450 || parsePets(human.Pets).Pets[1] != nil {
		t.Errorf("human seller did not receive the stone payment once: %v; balance %d", err, human.Gold)
	}
}
