package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

const (
	testAxe = 90001 + iota
	testMeat
	testTrash
	testLocked
	testMaterial
)
const bagFirst = data.EquipSlots

func usedFixture(t *testing.T) (*World, *entity, *entity, *entity, *fakeClient) {
	t.Helper()
	g := *testWorldGame(t)
	g.Items = maps.Clone(g.Items)
	for id, d := range map[int]*data.ItemDef{
		testAxe:      {Type: data.ItemAxe, Cost: 10000, Durability: 10000, Name: "石斧"},
		testMeat:     {Type: data.ItemDish, UseFunc: "ITEM_useRecovery", Argument: "体50", Cost: 200, CanPile: true, Name: "鲜肉"},
		testTrash:    {Type: data.ItemOther, Name: "砂砾"},
		testLocked:   {Type: data.ItemOther, Cost: 123, Name: "不可转让"},
		testMaterial: {Type: data.ItemOther, Cost: 200, CanPile: true, Name: "木块"},
	} {
		d.ID = id
		d.MagicID = -1
		d.CanPetMail = id != testLocked
		g.Items[id] = d
	}
	w, db, _ := setupWithGame(t, &g)
	n := &entity{id: 9000999, floor: fishingVillage, x: 71, y: 63, name: fishingDepartmentStore, kind: "npc", npc: &data.NPC{Floor: fishingVillage, Name: fishingDepartmentStore, Function: "ItemShop", Source: "scipt_plus/test2nd/test2nd.create", Arg: "EVENT|sell_rate:0.8|LimitItemNo:19629-19632|ItemList:0"}}
	w.Do(func() {
		w.addToFloor(n)
		w.usedPrices = map[int]usedBounds{testAxe: {checked: true}, testMaterial: {checked: true}, testMeat: {checked: true}}
	})
	a, _ := besideNPC(t, w, db, "旧物卖方", n)
	b, cl := besideNPC(t, w, db, "旧物买方", n)
	var seller, buyer *entity
	w.Do(func() {
		seller, buyer = w.players[int(a.ID)], w.players[int(b.ID)]
		seller.inv, buyer.inv = &inventory{}, &inventory{}
		seller.char.Gold, buyer.char.Gold = 0, 10000
	})
	return w, n, seller, buyer, cl
}

func TestSecondhandWindowAndAtomicTrade(t *testing.T) {
	w, n, a, b, cl := usedFixture(t)
	it := Item{ID: testAxe, Name: "小斧", Dur: 5000, Crush: 1, Inlay: "红", Magic: &[2]int{12, 5}, Pile: 1, Resist: &[6]int{3}, Merged: true}
	it.Mods[data.ModAtk] = 17
	var seq, row int
	w.Do(func() {
		a.inv[bagFirst] = &it
		if !w.shopSell(a, n, strconv.Itoa(bagFirst)) || a.char.Gold != 500 || a.inv[bagFirst] != nil {
			t.Error("sale failed", a.char.Gold)
			return
		}
		cl.take()
		w.shopBuyList(b, n)
		menu, ok := find[*proto.ShopWindow](cl.take())
		if !ok || len(menu.Items) == 0 {
			t.Error("missing menu")
			return
		}
		seq, row = menu.Seq, len(menu.Items)
		last := menu.Items[row-1]
		if last.Price != 1750 || !strings.Contains(last.Name, "受损") || !strings.Contains(last.Info, "攻+17") {
			t.Error(last)
		}
	})
	if seq == 0 {
		t.FailNow()
	}
	w.NpcWindowReply(b.id, n.id, seq, 0, fmt.Sprintf("%d|1", row))
	w.NpcWindowReply(b.id, n.id, seq, 0, fmt.Sprintf("%d|1", row))
	w.Do(func() {
		if !reflect.DeepEqual(b.inv[bagFirst], &it) || b.char.Gold != 8250 {
			t.Error("instance or price", b.inv[bagFirst], b.char.Gold)
		}
		s, _, ok := w.readUsedShelf()
		if !ok || len(s.Lots) != 0 {
			t.Error("sold stock remains")
		}
		if w.buyUsed(a, n, usedQuote{1, 1750}, 1) {
			t.Error("sold twice")
		}
	})
	flushSaves(w)
	saved, err := w.db.GetCharacter(t.Context(), b.char.AccountID, b.char.ID)
	if err != nil || saved.Gold != 8250 || !reflect.DeepEqual(parseInventory(saved.Items)[bagFirst], &it) {
		t.Fatal("reload", err)
	}
	bad := saved
	bad.Gold = 1
	if err := w.db.CommitSecondhand(t.Context(), bad, "", "", "", "{}"); !errors.Is(err, store.ErrExists) {
		t.Fatal(err)
	}
	check, err := w.db.GetCharacter(t.Context(), saved.AccountID, saved.ID)
	if err != nil || check.Gold != 8250 {
		t.Fatal("stale shelf changed balance")
	}
}

func TestSecondhandDisposalAndGuards(t *testing.T) {
	w, n, a, b, _ := usedFixture(t)
	w.Do(func() {
		for _, it := range []*Item{{ID: testLocked}, {ID: testAxe, QuestReward: true}, {ID: testTrash, AngelMissionID: 3}, {ID: smartBean6Item}, {ID: 2603}} {
			a.inv[bagFirst] = it
			if w.departmentSell(a, n, bagFirst, 1) || a.inv[bagFirst] != it {
				t.Error("protected", it.ID)
			}
		}
		a.inv[bagFirst] = &Item{ID: testTrash}
		w.shopSellList(a, n)
		page := a.window.secondhand
		a.inv[bagFirst] = &Item{ID: testAxe}
		if page == nil || page.matchesSale(w, a, n, strconv.Itoa(bagFirst)) {
			t.Error("stale sell row")
		}
		a.inv[bagFirst] = &Item{ID: testTrash}
		if !w.departmentSell(a, n, bagFirst, 1) || a.char.Gold != 0 || a.inv[bagFirst] != nil {
			t.Error("zero price")
		}
		s, _, ok := w.readUsedShelf()
		if !ok || len(s.Lots) != 0 {
			t.Error("trash on shelf")
		}
		a.inv[bagFirst] = &Item{ID: testMaterial, Pile: 6}
		if !w.departmentSell(a, n, bagFirst, 4) || a.inv[bagFirst].Pile != 2 || a.char.Gold != 40 {
			t.Error("split")
			return
		}
		s, _, _ = w.readUsedShelf()
		if len(s.Lots) != 1 {
			t.Error("missing lot")
			return
		}
		lot := s.Lots[0]
		q := usedQuote{lot.ID, w.usedAsk(b, lot)}
		if w.buyUsed(b, n, q, 5) || w.buyUsed(b, n, q, 0) || w.buyUsed(b, n, usedQuote{q.ID, 1}, 1) {
			t.Error("invalid purchase")
		}
		if !w.buyUsed(b, n, q, 2) || w.countItem(b, testMaterial) != 2 {
			t.Error("partial buy")
		}
		for i := bagFirst; i < len(b.inv); i++ {
			b.inv[i] = &Item{ID: testTrash}
		}
		if w.buyUsed(b, n, q, 1) {
			t.Error("full bag")
		}
		b.inv = &inventory{}
		old := w.now
		defer func() { w.now = old }()
		w.now = func() time.Time { return time.Unix(lot.At, 0).Add(25 * time.Hour) }
		if w.usedAsk(b, lot) >= q.Price || w.buyUsed(b, n, q, 1) {
			t.Error("expired quote")
		}
		w.now = func() time.Time { return time.Unix(lot.At, 0).Add(usedLifetime) }
		s, _, ok = w.readUsedShelf()
		if !ok || len(s.Lots) != 0 {
			t.Error("expired stock")
		}
	})
}

func TestSecondhandCapacityAndArbitrage(t *testing.T) {
	w, n, a, b, _ := usedFixture(t)
	w.Do(func() {
		for range usedLimit + 1 {
			a.inv[bagFirst] = &Item{ID: testMaterial}
			if !w.departmentSell(a, n, bagFirst, 1) {
				t.Error("capacity")
				return
			}
		}
		s, _, ok := w.readUsedShelf()
		if !ok || len(s.Lots) != usedLimit || s.Lots[0].ID != 2 {
			t.Error("eviction")
			return
		}
		if w.buyUsed(b, n, usedQuote{1, 70}, 1) {
			t.Error("sold replacement")
		}
		w.usedPrices[testMaterial] = usedBounds{retail: 5, sold: true, bid: 10}
		if got, _ := w.instanceSalePrice(a, n, &Item{ID: testMaterial}); got != 4 || w.usedAsk(b, s.Lots[0]) != 0 {
			t.Error("arbitrage", got)
		}
	})
}

func TestSecondhandResidentSharedStock(t *testing.T) {
	w, n, a, _, _ := usedFixture(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &fishingCircuit
		e := w.placeAIActor(p, n.floor, n.x-1, n.y)
		e.char.Gold = 10000
		e.inv = &inventory{}
		a.inv[bagFirst] = &Item{ID: testMeat, Pile: 2}
		if !w.shopSell(a, n, fmt.Sprintf("%d|2", bagFirst)) {
			t.Error("stock")
			return
		}
		if !w.visitDepartment(e) || w.countItem(e, testMeat) != 1 || e.char.Gold != 9930 {
			t.Error("resident purchase", e.char.Gold)
			return
		}
		if price, ok := p.resident.usedRecall(testMeat, true, w.now()); !ok || price != 70 {
			t.Error("lesson")
		}
		e.inv[bagFirst+1] = &Item{ID: testMaterial}
		p.resident.usedCheck = time.Time{}
		if !w.visitDepartment(e) || e.inv[bagFirst+1] != nil || e.char.Gold != 9940 {
			t.Error("resident sale", e.char.Gold)
			return
		}
		s, _, ok := w.readUsedShelf()
		if !ok || len(s.Lots) != 2 || s.Lots[0].Item.Pile != 1 {
			t.Error("stock after resident")
		}
		raw, err := w.db.GetKV(t.Context(), p.key)
		var saved aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || len(saved.UsedMemory) != 2 || saved.Gold != 9940 {
			t.Error("profile not committed", err)
		}
		e.char.Gold = w.residentProtectedGold(e)
		if q, _ := w.departmentNeed(e, w.residentIntakeRoom(e)); q.ID != 0 {
			t.Error("spent protected funds")
		}
	})
}

func TestSecondhandPack(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("requires fishing area data")
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	w, db, _ := setupWithGame(t, g)
	var n *entity
	w.Do(func() {
		for _, npc := range w.floors[fishingVillage] {
			if department(npc) {
				n = npc
			}
		}
	})
	if n == nil {
		t.Fatal("no shop")
	}
	c, _ := besideNPC(t, w, db, "百货验收", n)
	w.Do(func() {
		p := w.players[int(c.ID)]
		if len(w.buyerShopGoods(p, n))+usedLimit > maxShopItems {
			t.Error("shelf hidden by catalog")
		}
		var ordinary, original, excluded int
		for _, d := range g.Items {
			if originalPrice, ok := w.npcSellPrice(n, d); ok {
				price, allowed := w.instanceSalePrice(p, n, &Item{ID: d.ID})
				if allowed {
					original++
					if price != originalPrice {
						t.Error("original quote", d.ID)
					}
				} else {
					excluded++
				}
			} else if w.usedAllowed(p, &Item{ID: d.ID}) {
				ordinary++
			}
		}
		t.Logf("eligible templates %d, original %d, protected original %d", ordinary, original, excluded)
		if excluded != 0 || original == 0 {
			t.Error("original buybacks changed")
		}
		for id := 19629; id <= 19632; id++ {
			p.inv[bagFirst] = &Item{ID: id}
			if !w.shopSell(p, n, strconv.Itoa(bagFirst)) {
				t.Error("necklace sale", id)
			}
		}
		if s, _, ok := w.readUsedShelf(); !ok || len(s.Lots) != 0 {
			t.Error("necklace resold")
		}
		if ordinary == 0 {
			t.Error("empty fallback")
		}
	})
}

func TestSecondhandLearningLimits(t *testing.T) {
	var r aiResident
	now := time.Unix(1000000, 0)
	for i := range 30 {
		r.usedMemory = learnUsed(r.usedMemory, usedLesson{i, 10, false, now.Unix()})
	}
	r.usedMemory = learnUsed(r.usedMemory, usedLesson{29, 30, false, now.Unix()})
	if len(r.usedMemory) != 24 {
		t.Fatal("memory size", len(r.usedMemory))
	}
	if price, ok := r.usedRecall(29, false, now); !ok || price != 30 {
		t.Error("wrong latest quote")
	}
	if _, ok := r.usedRecall(29, true, now); ok {
		t.Error("mixing directions")
	}
	if _, ok := r.usedRecall(29, false, now.Add(8*24*time.Hour)); ok {
		t.Error("stale quote")
	}
}

func TestSecondhandResidentFreesSpace(t *testing.T) {
	w, n, _, _, _ := usedFixture(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		r.circuit = &fishingCircuit
		e := w.placeAIActor(p, n.floor, n.x-1, n.y)
		e.inv = &inventory{}
		e.char.Gold = 1000
		for i := bagFirst; i < len(e.inv); i++ {
			e.inv[i] = &Item{ID: testTrash, QuestReward: i >= bagFirst+2}
		}
		for range 2 {
			if !w.visitDepartment(e) {
				t.Error("no disposal")
				return
			}
			r.usedCheck = time.Time{}
		}
		if w.freeBagSlots(e) != 2 || e.char.Gold != 1000 || w.visitDepartment(e) {
			t.Error("reserve or slot count")
		}
		if price, known := r.usedRecall(testTrash, false, w.now()); !known || price != 0 {
			t.Error("zero value not learned")
		}
		if offer := w.residentItemIntake(e, &Item{ID: testTrash}, residentIntake{bag: 15}); offer.score > 0 {
			t.Error("reacquiring trash")
		}
	})
}

func TestSecondhandStaleRowDoesNotBuyReplacement(t *testing.T) {
	w, n, a, b, _ := usedFixture(t)
	w.Do(func() {
		a.inv[bagFirst] = &Item{ID: testMaterial}
		if !w.shopSell(a, n, strconv.Itoa(bagFirst)) {
			t.Error("sale")
			return
		}
		w.shopBuyList(b, n)
		page := b.window.secondhand
		if page == nil {
			t.Error("no used page")
			return
		}
		a.char.Gold = 500
		if !w.buyUsed(a, n, page.quotes[0], 1) || !w.shopSell(a, n, strconv.Itoa(bagFirst)) {
			t.Error("replacement")
			return
		}
		if !page.buy(w, b, n, fmt.Sprintf("%d|1", page.first)) || b.char.Gold != 10000 || b.inv[bagFirst] != nil {
			t.Error("stale replacement purchased")
		}
	})
}

func TestSecondhandScriptBagFallback(t *testing.T) {
	w, n, _, _, _ := usedFixture(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &fishingCircuit
		e := w.placeAIActor(p, n.floor, n.x-1, n.y)
		e.inv = &inventory{}
		e.char.Gold = 1000
		for i := bagFirst; i < len(e.inv); i++ {
			e.inv[i] = &Item{ID: testTrash, QuestReward: i >= bagFirst+2}
		}
		if slots := w.bagJunkAt(e, n, []activities.ContractItem{{ID: testTrash}}); len(slots) != 0 {
			t.Error("goal item in sale")
		}
		if !w.startResidentBagRemedy(e, 2, "打猎前腾格") {
			t.Error("no department remedy")
			return
		}
		runResidentSupply(t, w, e)
		if w.freeBagSlots(e) != 2 || e.char.Gold != 1000 || e.inv[bagFirst+2] == nil {
			t.Error("unexpected script result", w.freeBagSlots(e), e.char.Gold)
		}
	})
}

func TestSecondhandCraftedDishCannotCashOut(t *testing.T) {
	w, n, seller, _, _ := usedFixture(t)
	w.Do(func() {
		const dish = 12759
		def := &data.ItemDef{ID: dish, Type: data.ItemDish, Name: "俄式宠物食物1", Cost: 50000, CanPetMail: true, UseFunc: "ITEM_useRecovery"}
		w.game.Items[dish] = def
		w.usedPrices[dish] = usedBounds{checked: true}
		_, raw, ok := w.readUsedShelf()
		if !ok || seller.aiActor != nil {
			t.Error("fixture requires a live shelf and the human checkout")
			return
		}
		for i := 0; i < 2; i++ {
			it := &Item{ID: dish, Merged: true}
			seller.inv[bagFirst] = it
			if w.shopSell(seller, n, strconv.Itoa(bagFirst)) || seller.char.Gold != 0 || seller.inv[bagFirst] != it {
				t.Errorf("crafted dish %d changed the bag or paid out: gold %d", i, seller.char.Gold)
				return
			}
		}
		if _, after, ok := w.readUsedShelf(); !ok || after != raw {
			t.Error("refused dish changed the shelf")
		}
		// An unmarked instance still uses the ordinary fallback quote.
		if got, ok := w.instanceSalePrice(seller, n, &Item{ID: dish}); !ok || got != 2500 {
			t.Errorf("ordinary fallback changed: %d, %t", got, ok)
		}
		// A synthetic explicitly listed rate models c_can_mm precedence;
		// this is not evidence that the real 26 entries include 12759.
		n.npc.Arg = "EVENT|sell_rate:0.8|LimitItemNo:19629-19632,12759|ItemList:0"
		listed, ok := w.npcSellPrice(n, def)
		if got, accepted := w.instanceSalePrice(seller, n, seller.inv[bagFirst]); !ok || listed <= 0 || !accepted || got != listed {
			t.Errorf("explicit native bid not preserved: got %d/%t native %d/%t", got, accepted, listed, ok)
		}
	})
	if w.Panics() != 0 {
		t.Error("World panicked")
	}
}
