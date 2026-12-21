package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func stallAdFixture(t *testing.T, w *World) (*entity, *entity, *time.Time) {
	t.Helper()
	residents, now := bbsResidents(t, w, 2, true)
	w.EnableAIResidentExpeditions()
	seller, buyer := residents[0], residents[1]
	x, y := nearestResidentStallSpot(w, fishingVillage, 68, 61)
	w.warpTo(seller, fishingVillage, x, y)
	seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
	if !w.openResidentVendor(seller) || seller.stall == nil || seller.stall.ad == nil || len(seller.stall.entries) != 1 {
		t.Fatal("expected a real pet stall")
	}
	buyer.char.Gold, buyer.char.Level = 3000, 20
	buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{
		{Name: "乌力", TempNo: 1, Owner: buyer.char.ID, Level: 1, HP: 10, Vital: 100, Str: 100, Tgh: 100, Dex: 100},
	}}
	buyer.aiActor.resident.circuit = w.fishingResidentCircuit()
	for dx := -7; dx <= 7; dx++ {
		for dy := -7; dy <= 7; dy++ {
			if max(abs(dx), abs(dy)) != 7 || !w.aiWalkable(fishingVillage, x+dx, y+dy) {
				continue
			}
			w.warpTo(buyer, fishingVillage, x+dx, y+dy)
			if len(w.searchAIResidentPath(buyer, buyer.x, buyer.y, aiWaypoint{x: x, y: y, radius: 1}, 10)) > 0 {
				return seller, buyer, now
			}
		}
	}
	t.Fatal("no route from outside the five-tile browsing radius")
	return nil, nil, nil
}

func TestResidentStallAdWalkAndSettle(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		s, b, now := stallAdFixture(t, w)
		*now = now.Add(14 * time.Second)
		w.advertiseResidentStall(s, *now)
		if len(w.aiActors.bbs.posts) != 0 || w.shopResidentVendors(b) {
			t.Fatal("distant stall visible before ad")
		}
		*now = now.Add(time.Second)
		s.aiActor.nextStep, b.aiActor.nextStep = now.Add(time.Hour), now.Add(time.Hour)
		w.stepAIActors(*now, false, false, false)
		p := w.liveResidentStallPost(s)
		if p == nil || !p.Event.Advertised || len(p.Event.Items) != 1 || !p.Event.Items[0].Pet || p.Event.Items[0].Quantity != 1 || p.Event.Until != now.Add(75*time.Second).Unix() {
			t.Fatal("wrong stall ad or expiry")
		}
		price := p.Event.Items[0].Price
		*now = now.Add(15 * time.Second)
		for i := 0; i < residentAdSteps && !w.vendorSoldOut(s); i++ {
			d := chebyshev(b, s)
			b.stepTokens = StepBurst
			if !w.shopResidentVendors(b) {
				t.Fatalf("visit failed at step %d, distance %d, price %d", i, d, price)
			}
			if d > 1 && (b.char.Gold != 3000 || s.char.Gold != 1000 || d-chebyshev(b, s) > 1) {
				t.Fatal("remote settlement or teleport")
			}
			*now = now.Add(time.Second)
		}
		if b.buying != nil || s.stall.who != nil || b.char.Gold != 3000-price || s.char.Gold != 1000+price || !hasPetOwnedBy(b.pets, "凯比", b.char.ID) || s.pets.Pets[1] != nil ||
			!p.Event.Items[0].Sold || p.Event.StallState != "sold" {
			t.Fatalf("settlement mismatch, balances %d/%d ad %+v", b.char.Gold, s.char.Gold, p.Event)
		}
		*now = now.Add(16 * time.Second)
		if w.shopResidentVendors(b) {
			t.Fatal("bought twice")
		}
		w.vendorEnd(s)
		if p.Event.StallState != "sold" || len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("lost sold receipt")
		}
	})
}

func TestResidentStallAdRefusesUnsafeVisit(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		s, b, now := stallAdFixture(t, w)
		*now = now.Add(15 * time.Second)
		w.advertiseResidentStall(s, *now)
		p := w.liveResidentStallPost(s)
		if p == nil {
			t.Fatal("missing ad")
		}
		r := b.aiActor.resident
		check := func(why string) {
			r.nextVendorBuy = time.Time{}
			x, y, g := b.x, b.y, b.char.Gold
			if w.shopResidentVendors(b) || x != b.x || y != b.y || b.char.Gold != g || b.buying != nil || s.char.Gold != 1000 {
				t.Errorf("unsafe visit: %s", why)
			}
		}
		b.char.Gold = p.Event.Items[0].Price
		check("clinic reserve")
		b.char.Gold = 3000
		r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute)}
		check("quest")
		r.intent = residentIntent{heroFeather: &Item{}}
		check("paid departure")
		r.intent = residentIntent{}
		r.earnGoal = &residentEarnGoal{Target: 4000, Until: now.Add(time.Minute)}
		check("fundraising")
		r.earnGoal = nil
		weak := b.pets
		b.pets = marketPets(b.char.ID)
		check("no improvement")
		b.pets = weak
		for i := 1; i < PetSlots-1; i++ {
			b.pets.Pets[i] = weak.Pets[0]
		}
		check("pet slot reserve")
		for i := 1; i < PetSlots-1; i++ {
			b.pets.Pets[i] = nil
		}
		s.stall.who = s
		check("occupied vendor")
		s.stall.who = nil
		s.stall.entries[0].price++
		check("price changed")
		s.stall.entries[0].price--
		pet := s.pets.Pets[1]
		s.pets.Pets[1] = nil
		check("lost goods")
		s.pets.Pets[1] = pet
		*now = time.Unix(p.Event.Until, 0)
		check("expired")
		w.vendorEnd(s)
		if p.Event.StallState != "closed" {
			t.Fatal("ad not withdrawn")
		}
	})
}

func TestResidentStallAdPartialSaleAndWithdrawal(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		s, b, now := stallAdFixture(t, w)
		// A second native entry leaves something for the next buyer.
		w.vendorEnd(s)
		*now = now.Add(8 * time.Minute)
		s.inv = &inventory{}
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2} {
			s.inv[slot] = w.newItem(g.Items[1206])
			s.inv[slot].Mods[data.ModDef] += 60
		}
		s.inv[data.EquipSlots] = w.newItem(g.Items[1206])
		s.inv[data.EquipSlots].Mods[data.ModDef] += 30
		if !w.openResidentVendor(s) || s.stall == nil {
			t.Fatal("could not open mixed stall")
		}
		*now = now.Add(15 * time.Second)
		w.advertiseResidentStall(s, *now)
		p := w.liveResidentStallPost(s)
		if p == nil || len(p.Event.Items) != 2 {
			t.Fatal("missing split inventory")
		}
		for _, m := range MOVE {
			if w.aiWalkable(s.floor, s.x+m[0], s.y+m[1]) {
				w.warpTo(b, s.floor, s.x+m[0], s.y+m[1])
				break
			}
		}
		price := p.Event.Items[0].Price
		w.face(b, s)
		w.vendorOpen(b)
		w.vendorBuy(b, []int{0, 0})
		w.vendorLeave(b)
		if p.Event.StallState != "open" || !p.Event.Items[0].Sold || p.Event.Items[1].Sold || b.char.Gold != 3000-price || s.char.Gold != 1000+price {
			t.Fatal("partial sale did not update original ad exactly once")
		}
		w.vendorEnd(s)
		if p.Event.StallState != "closed" || p.Event.Items[1].Sold || len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("withdrawn item sold or reposted")
		}
	})
}

func TestResidentStallAdRefreshAndEviction(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		s, b, now := stallAdFixture(t, w)
		*now = now.Add(15 * time.Second)
		w.advertiseResidentStall(s, *now)
		first := w.liveResidentStallPost(s)
		if first == nil {
			t.Fatal("missing first ad")
		}
		created, deadline := first.Created, first.Event.Until
		w.vendorEnd(s)
		if w.openResidentVendor(s) {
			t.Fatal("ad bypassed natural stall cooldown")
		}
		*now = now.Add(8 * time.Minute)
		if !w.openResidentVendor(s) || s.stall == nil {
			t.Fatal("could not reopen after cooldown")
		}
		*now = now.Add(15 * time.Second)
		w.advertiseResidentStall(s, *now)
		w.advertiseResidentStall(s, *now)
		if w.liveResidentStallPost(s) != first || first.Created != created || first.Event.Until <= deadline || len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("expected one refreshed notice without a bump")
		}
		if len(w.residentReadPetAcquisition(b).NearbyOffers) != 1 || s.stall.ad.steps != nil {
			t.Fatal("preview missing or committed a visit")
		}
		w.aiActors.bbs.nextSeq[residentBBSBoardTrade] = first.Seq + residentBBSRing
		next := &ResidentBBSPost{Board: residentBBSBoardTrade, Author: "other", Created: now.Unix(), Event: stallEvent(s)}
		w.publishResidentBBS(next)
		if w.shopResidentVendors(b) {
			t.Fatal("walked to recycled notice")
		}
		w.vendorEnd(s)
		if len(w.aiActors.bbs.posts) != 1 || w.aiActors.bbs.posts[0] != next || next.Event.StallState != "" {
			t.Fatal("old stall touched a recycled board slot")
		}
	})
}

func TestResidentStallAdRejectsEmptyStock(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		s, b, now := stallAdFixture(t, w)
		s.pets.Pets[1] = nil
		*now = now.Add(15 * time.Second)
		w.advertiseResidentStall(s, *now)
		if len(w.aiActors.bbs.posts) != 0 || w.shopResidentVendors(b) {
			t.Fatal("missing stock prompted a notice or visit")
		}
	})
}
