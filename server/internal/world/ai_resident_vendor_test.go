package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestHumanBuysFromResidentStall(t *testing.T) {
	w, db, g := setup(t)
	var listedAt time.Time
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
		// 夹具要站在 residentStallSpotOK 认可的空地上（#658）；68,61 离传送点或 NPC 太近。
		sx, sy := nearestResidentStallSpot(w, fishingVillage, 68, 61)
		if sx < 0 {
			t.Error("no open stall spot near the fixture")
			return
		}
		seller := w.placeAIActor(p, fishingVillage, sx, sy)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		player := w.players[buyerID]
		player.char.Gold = funds
		w.Rules.VendorTax = 10
		// 摆摊前居民可能先走到合适的空地（#658），所以等它开张后再让买家站到旁边。
		for i := 0; i < 80 && seller.stall == nil; i++ {
			seller.aiActor.resident.nextVendorOpen = time.Time{}
			seller.stepTokens = StepBurst // 每次迈步消耗一个步数配额，测试里不走时钟，要自己补满
			if !w.openResidentVendor(seller) {
				break
			}
		}
		if seller.stall == nil {
			t.Error("resident did not open a native stall")
			return
		}
		for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, 1}, {0, -1}} {
			if w.aiWalkable(seller.floor, seller.x+d[0], seller.y+d[1]) {
				w.warpTo(player, seller.floor, seller.x+d[0], seller.y+d[1])
				break
			}
		}
		w.face(player, seller)
		// A previously listed spare remains in the bag during the pet sale.
		spare := w.newItem(g.Items[1206])
		seller.inv[data.EquipSlots] = spare
		listedAt = w.now().Add(-time.Hour)
		p.resident.listedSince = map[*Item]time.Time{spare: listedAt}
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
		if got := seller.aiActor.resident.listedSince[seller.inv[data.EquipSlots]]; !got.Equal(listedAt) {
			t.Errorf("pet sale lost gear listing time: got %v, want %v", got, listedAt)
		}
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

func TestResidentBuysMeasuredGrowthProspectAtNativeStall(t *testing.T) {
	w, db, game := setup(t)
	char := newChar(t, db, "prospectseller", fishingVillage, 68, 61)
	w.Enter(char, &fakeClient{})
	const funds, price = 3000, 150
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
		seller.char.Gold = 1000
		prospect := w.petFromEnemy(game.Battle.Enemies[983])
		prospect.Owner, prospect.Level, prospect.GetLevel = char.ID, 6, 1
		prospect.Vital, prospect.Str, prospect.Tgh, prospect.Dex = 1300, 1300, 1300, 1300
		prospect.Born = &[4]int{300, 300, 300, 300}
		prospect.HP = w.petMaxHP(prospect)
		seller.pets = &petBag{Battle: -1, Ride: -1, Pets: [PetSlots]*Pet{prospect}}
		w.vendorSet(seller, "试养宠摊", []int{1}, []int{0}, []int{price})
		if seller.stall == nil {
			t.Error("native stall did not accept the prospect")
			return
		}

		buyer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 61)
		buyerKey, buyerID = buyer.aiActor.key, buyer.char.ID
		buyer.char.Gold, buyer.char.Level, buyer.char.Charm = funds, 48, 100
		veteran := w.petFromEnemy(game.Battle.Enemies[983])
		veteran.Owner, veteran.Level, veteran.GetLevel = buyerID, 40, 1
		veteran.Vital, veteran.Str, veteran.Tgh, veteran.Dex = 5000, 5000, 5000, 5000
		veteran.Born = &[4]int{4500, 4500, 4500, 4500}
		veteran.HP, veteran.VariableAI = w.petMaxHP(veteran), 10000
		buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{veteran}}
		if w.residentPetRoleValue(buyer, prospect) >= w.residentPetRoleValue(buyer, veteran) {
			t.Error("prospect must not qualify as an immediate upgrade")
		}

		offer := &residentPetOffer{pet: prospect, price: price}
		born := prospect.Born
		prospect.Born = nil
		if w.residentPetWorthBuying(buyer, offer) {
			t.Error("an unmeasured prospect earned the growth purchase")
		}
		prospect.Born = born
		prospect.LimitLevel = 110
		if w.residentPetWorthBuying(buyer, offer) {
			t.Error("comparison mixed projected stats at grown levels 110 and 120")
		}
		prospect.LimitLevel = 120
		if !w.residentPetWorthBuying(buyer, offer) {
			t.Error("both pets can be compared at level 120")
		}
		offer.price = 200
		if !strings.Contains(w.residentPetPurchaseBlock(buyer, offer), "培养预算") {
			t.Error("the long-term forecast must not increase the purchase budget")
		}
		offer.price = price
		if !w.shopResidentVendors(buyer) || buyer.char.Gold != funds-price || buyer.pets.Pets[1] == nil {
			t.Error("resident failed to purchase the young prospect through the real stall")
		}
		w.improveResidentBattlePet(buyer)
		if buyer.pets.Battle != 0 || buyer.pets.Pets[0] != veteran {
			t.Error("the growth purchase displaced the active veteran")
		}
	})

	raw, err := db.GetKV(t.Context(), buyerKey)
	var buyer store.Character
	if err != nil || json.Unmarshal([]byte(raw), &buyer) != nil || buyer.Gold != funds-price {
		t.Fatal("purchase was not persisted with the quoted payment")
	}
	bag := parsePets(buyer.Pets)
	if bag.Pets[1] == nil || bag.Pets[1].Owner != buyerID || bag.Pets[1].Level != 6 {
		t.Error("resident did not retain ownership of the new prospect")
	}
	human, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
	if err != nil || human.Gold != 1000+price || parsePets(human.Pets).Pets[0] != nil {
		t.Error("seller did not receive the payment once")
	}
}

// 居民不在传送点附近、NPC 前面或窄道里摆摊，要先走到合适的空地（#658）。
func TestResidentStallAvoidsWarpAndWalksToOpenSpot(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		floor := w.game.Floors[fishingVillage]
		var wx, wy int
		for pos := range w.game.Warps[fishingVillage] {
			wx, wy = pos[0], pos[1]
			break
		}
		if floor == nil || wx == 0 {
			t.Skip("no warp on the test floor")
		}
		var sx, sy int
		found := false
		for dy := -2; dy <= 2 && !found; dy++ {
			for dx := -2; dx <= 2 && !found; dx++ {
				if _, warp := w.game.WarpAt(fishingVillage, wx+dx, wy+dy); !warp && w.aiWalkable(fishingVillage, wx+dx, wy+dy) {
					sx, sy, found = wx+dx, wy+dy, true
				}
			}
		}
		if !found {
			t.Skip("no walkable tile beside the warp")
		}
		if w.residentStallSpotOK(fishingVillage, sx, sy) {
			t.Fatalf("tile %d,%d next to a warp was accepted", sx, sy)
		}
		seller := w.placeAIActor(p, fishingVillage, sx, sy)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		opened := false
		for i := 0; i < 80; i++ {
			seller.aiActor.resident.nextVendorOpen = time.Time{}
			seller.stepTokens = StepBurst // 每次迈步消耗一个步数配额，测试里不走时钟，要自己补满
			if !w.openResidentVendor(seller) {
				break
			}
			if seller.stall != nil {
				opened = true
				break
			}
		}
		if !opened {
			t.Fatalf("resident never opened a stall; ended at %d,%d", seller.x, seller.y)
		}
		// 自己的摊位占着这格，先摘下来再按规则判断。
		st := seller.stall
		seller.stall = nil
		if !w.residentStallSpotOK(seller.floor, seller.x, seller.y) {
			t.Errorf("stall opened at %d,%d, which is not an allowed spot", seller.x, seller.y)
		}
		seller.stall = st
		if _, warp := w.game.WarpAt(seller.floor, seller.x, seller.y); warp {
			t.Errorf("stall opened on a warp")
		}
	})
}

func TestResidentStallSpotRejectsNPCAndNarrowTiles(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		floor := w.game.Floors[fishingVillage]
		goodSeen, npcSeen := false, false
		for y := 1; y < floor.H-1 && !(goodSeen && npcSeen); y++ {
			for x := 1; x < floor.W-1 && !(goodSeen && npcSeen); x++ {
				if !w.residentStallSpotOK(fishingVillage, x, y) {
					continue
				}
				goodSeen = true
				n := &entity{id: 9100000, kind: "npc", floor: fishingVillage, x: x + 1, y: y}
				w.floors[fishingVillage][n.id] = n
				if w.residentStallSpotOK(fishingVillage, x, y) {
					t.Errorf("tile %d,%d beside an NPC was accepted", x, y)
				}
				npcSeen = true
				delete(w.floors[fishingVillage], n.id)
			}
		}
		if !goodSeen {
			t.Skip("no open tile on the test floor")
		}
		if w.residentStallSpotOK(fishingVillage, -5, -5) {
			t.Error("a tile outside the map was accepted")
		}
	})
}

// nearestResidentStallSpot 返回离 (x,y) 最近、居民允许摆摊的格子；找不到返回 -1,-1。
func nearestResidentStallSpot(w *World, floor, x, y int) (int, int) {
	for r := 0; r <= 20; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if max(abs(dx), abs(dy)) == r && w.residentStallSpotOK(floor, x+dx, y+dy) && w.aiWalkable(floor, x+dx, y+dy) {
					return x + dx, y + dy
				}
			}
		}
	}
	return -1, -1
}

// 只有一格宽的可走通道不能摆摊（#658）：南北通、东西堵。
func TestResidentStallSpotRejectsOneTileLane(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		f := w.game.Floors[fishingVillage]
		walk := func(x, y int) bool { return w.game.Tiles.Walkable(f, x, y) }
		found := false
		for y := 1; y < f.H-1 && !found; y++ {
			for x := 1; x < f.W-1 && !found; x++ {
				if walk(x, y) && walk(x, y-1) && walk(x, y+1) && !walk(x-1, y) && !walk(x+1, y) {
					found = true
					if w.residentStallSpotOK(fishingVillage, x, y) {
						t.Errorf("one-tile lane at %d,%d was accepted", x, y)
					}
				}
			}
		}
		if !found {
			t.Skip("no one-tile lane on the test floor")
		}
	})
}

// 最近的合格格已有居民摊位时，居民走到旁边另一个空格开张，不是走过去再被拒绝进冷却（#658）。
func TestResidentStallSkipsOccupiedSpot(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		sx, sy := nearestResidentStallSpot(w, fishingVillage, 68, 61)
		if sx < 0 {
			t.Skip("no open stall spot near the fixture")
		}
		// 摊主站在最近的合格格上；居民从不合格的 68,61 出发。
		other := &entity{id: 9100001, kind: "player", floor: fishingVillage, x: sx, y: sy, stall: &vendorStall{}}
		w.floors[fishingVillage][other.id] = other
		if w.residentStallSpotOK(fishingVillage, sx, sy) {
			t.Fatalf("tile %d,%d already holds a stall but was accepted", sx, sy)
		}
		seller := w.placeAIActor(p, fishingVillage, 68, 61)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		for i := 0; i < 120 && seller.stall == nil; i++ {
			seller.aiActor.resident.nextVendorOpen = time.Time{}
			seller.stepTokens = StepBurst // 每次迈步消耗一个步数配额，测试里不走时钟，要自己补满
			if !w.openResidentVendor(seller) {
				break
			}
		}
		if seller.stall == nil {
			t.Fatalf("resident never opened a stall; ended at %d,%d", seller.x, seller.y)
		}
		if seller.x == sx && seller.y == sy {
			t.Errorf("resident opened on the tile %d,%d that already holds a stall", sx, sy)
		}
	})
}

// 四个居民摊位已满时，站在不合格格子的居民不该为摆摊走动（#658）。
func TestResidentStallDoesNotWalkWhenCapReached(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		for i := range 4 {
			w.floors[fishingVillage][9100010+i] = &entity{id: 9100010 + i, kind: "player", floor: fishingVillage,
				x: 20 + i, y: 20, stall: &vendorStall{}, aiActor: &aiActorProfile{resident: &aiResident{}}}
		}
		seller := w.placeAIActor(p, fishingVillage, 68, 61)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		if w.residentStallSpotOK(fishingVillage, seller.x, seller.y) {
			t.Skip("fixture tile is already a valid spot")
		}
		x0, y0 := seller.x, seller.y
		for range 10 {
			seller.aiActor.resident.nextVendorOpen = time.Time{}
			seller.stepTokens = StepBurst // 每次迈步消耗一个步数配额，测试里不走时钟，要自己补满
			w.openResidentVendor(seller)
		}
		if seller.x != x0 || seller.y != y0 || seller.stall != nil {
			t.Errorf("resident moved or opened with the cap reached: %d,%d stall=%v", seller.x, seller.y, seller.stall != nil)
		}
	})
}
