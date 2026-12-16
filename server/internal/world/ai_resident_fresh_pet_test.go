package world

import (
	"slices"
	"testing"
	"time"
)

// The two level-one pets have identical growth, but different rolled stats.
func freshMarketSeller(t *testing.T, w *World) *entity {
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return nil
	}
	w.EnableAIResidentExpeditions()
	w.aiActors.nextTick = w.now().Add(time.Hour)
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 68, 61)
	e.char.Gold, e.char.Level = 5000, 35
	e.pets = &petBag{Battle: 0, Ride: -1}
	for i := range e.pets.Pets {
		p := &Pet{Name: "凯比", TempNo: 20, Owner: e.char.ID, Level: 1, GetLevel: 1, HP: 25, Alloc: [4]int{25, 25, 25, 25}, Vital: 500, Str: 500, Tgh: 500, Dex: 500}
		if i == 1 {
			p.Str = 300
		}
		p.Born = &[4]int{p.Vital, p.Str, p.Tgh, p.Dex}
		e.pets.Pets[i] = p
	}
	e.aiActor.resident.freshCapture = e.pets.Pets[1]
	return e
}

func TestResidentFreshCatchMarket(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := freshMarketSeller(t, w)
		if e == nil {
			return
		}
		r := e.aiActor.resident
		p := e.pets.Pets[1]
		if o := w.residentPetMarketOffer(e); o == nil || o.pet != p || o.price < 250 {
			t.Errorf("missing full price offer: %+v", o)
		}
		if w.stepResidentPetMarket(e) || w.residentSalePetSlot(e) >= 0 || e.pets.Pets[1] != p {
			t.Error("no buyer should leave catch in hand")
		}
		for name, change := range map[string]func(){
			"tie":           func() { p.Born = e.pets.Pets[0].Born },
			"better speed":  func() { p.Born = &[4]int{500, 300, 500, 700} },
			"better growth": func() { p.Alloc[0]++ },
			"rare":          func() { p.Rare = 1 },
			"commission":    func() { p.CommissionID = 1 },
			"quest":         func() { p.EventPet = true },
			"fusion":        func() { p.Fused = 1 },
			"ride":          func() { e.pets.Ride = 1 },
			"standby":       func() { e.pets.Standby = 2 },
			"practice":      func() { r.practicePet = p },
			"old slot":      func() { r.freshCapture = nil },
			"another owner": func() { p.Owner++ },
			"free slot":     func() { e.pets.Pets[3] = nil },
			"no copy":       func() { p.TempNo = 1 },
		} {
			pet, bag := *p, *e.pets
			change()
			if w.residentPetMarketOffer(e) != nil {
				t.Errorf("%s: must keep pet", name)
			}
			*p, *e.pets = pet, bag
			r.freshCapture, r.practicePet = p, nil
		}
	})
}

func TestResidentFreshCatchPool(t *testing.T) {
	w, _, _ := setup(t)
	n := findNPC(t, w, "PetShop", "ps_1003_12_13")
	w.Do(func() {
		e := freshMarketSeller(t, w)
		if e == nil {
			return
		}
		p := e.pets.Pets[1]
		e.aiActor.resident.circuit = &samugirCircuit
		w.placeOnFloor(e, n.floor, n.x, n.y+1, 0)
		e.char.Gold = 0
		if w.storeResidentSpareCatch(e) || e.pets.Pets[1] != p {
			t.Error("should not spend reserved gold")
		}
		e.char.Gold = 5000
		if !w.storeResidentSpareCatch(e) || !slices.Contains(e.pets.Pool, p) || e.pets.Pets[1] != nil || e.char.Gold != 5000-petPoolCost(e) {
			t.Errorf("native storage not settled: slots=%d pool=%d remaining=%d", e.pets.freeCount(), len(e.pets.Pool), e.char.Gold)
		}
	})
}

func TestResidentFreshCatchExchange(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "sparebuyer", fishingVillage, 67, 61)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var seller *entity
	var price, item int
	w.Do(func() {
		seller = freshMarketSeller(t, w)
		if seller == nil {
			return
		}
		o := w.residentPetMarketOffer(seller)
		if o == nil {
			return
		}
		price = o.price
		buyer := w.players[id]
		buyer.char.Gold = 5000
		item = w.addItem(buyer.inv, w.newItem(game.Items[1500]))
	})
	if price < 250 {
		t.Fatal("missing market offer")
	}
	w.Chat(id, "near", "/pettrade "+seller.name, 0, 1)
	w.Trade(id, "item", item, 0)
	cash := price - max(1, game.Items[1500].Cost/2)
	w.Trade(id, "gold", 0, cash)
	w.Trade(id, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Do(func() {
		if seller.pets.Pets[1] != nil || seller.pets.Pets[0] == nil || seller.char.Gold != 5000+cash || w.countItem(seller, 1500) != 1 || !hasPetOwnedBy(w.players[id].pets, "凯比", c.ID) {
			t.Error("expected one weaker catch for payment and supplies")
		}
	})
}
