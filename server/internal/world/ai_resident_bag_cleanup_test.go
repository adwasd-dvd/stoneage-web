package world

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// residentTestJunk finds two ordinary drops: one a home shop buys for at
// least the field keep value, and one no shop takes (no price, or gone when
// dropped).
func residentTestJunk(t *testing.T, w *World, e *entity) (worthless, valuable *data.ItemDef) {
	t.Helper()
	ids := make([]int, 0, len(w.game.Items))
	for id := range w.game.Items {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	saved := e.inv[data.EquipSlots]
	defer func() { e.inv[data.EquipSlots] = saved }()
	for _, id := range ids {
		def := w.game.Items[id]
		if def == nil || def.Type != data.ItemOther {
			continue
		}
		e.inv[data.EquipSlots] = w.newItem(def)
		if w.residentJunk(e, data.EquipSlots) == nil {
			continue
		}
		price := w.residentHomeJunkPrice(e, def)
		switch {
		case worthless == nil && price == 0 && def.Cost < residentFieldKeepValue && (def.Cost <= 0 || def.VanishDrop):
			worthless = def
		case valuable == nil && price >= residentFieldKeepValue && !def.VanishDrop:
			valuable = def
		}
		if worthless != nil && valuable != nil {
			return worthless, valuable
		}
	}
	t.Fatalf("no ordinary drops (worthless %v, valuable %v)", worthless != nil, valuable != nil)
	return nil, nil
}

func loadCleanupProgram(t *testing.T, w *World, path, code string) bool {
	t.Helper()
	body := fmt.Sprintf(`{"version":1,"programs":[{"ID":"field-test","Code":[%s]}]}`, code)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Error(err)
		return false
	}
	if _, err := w.LoadAIResidentScripts(path); err != nil {
		t.Error(err)
		return false
	}
	return true
}

func TestResidentSellsJunkAtHomeShopOnResupplyTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "programs.json")
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, 92, 77)
		e.char.Level, e.char.Gold = 45, 5000
		e.inv = &inventory{}
		_, valuable := residentTestJunk(t, w, e)
		const bag = data.EquipSlots
		for i := range 4 {
			e.inv[bag+i] = w.newItem(valuable)
		}
		reward := w.newItem(valuable)
		reward.QuestReward = true
		e.inv[bag+4] = reward
		p.resident.returning = true

		offer, door := w.residentBestTownSale(e)
		if offer.shop == nil || door.exitFloor != offer.shop.floor {
			t.Fatal("the resupply trip should include a shop sale for the junk")
		}
		recipe := fmt.Sprintf(`["craft_process","100","100|101","%d","%d"]`, valuable.ID, valuable.ID)
		before, balance := *e.inv, e.char.Gold
		if !loadCleanupProgram(t, w, path, recipe) {
			return
		}
		if protected, _ := w.residentBestTownSale(e); protected.shop != nil {
			t.Error("protected ingredients alone should not trigger a shop trip")
		}
		if !loadCleanupProgram(t, w, path, `["end"]`) {
			return
		}
		if restored, entry := w.residentBestTownSale(e); restored.shop != offer.shop || entry.exitFloor != door.exitFloor {
			t.Error("removing the recipe should restore the original shop route")
		}
		if *e.inv != before || e.char.Gold != balance {
			t.Error("planning a sale changed inventory slots or gold")
		}
		if !w.walkResidentTownMarket(e, 0) {
			t.Fatal("a resident in the village on its resupply trip should head to the buyer")
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x, offer.shop.y+1, 0)
		if !residentCounter(offer.shop).reached(e.x, e.y) {
			w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		}
		gold, price := e.char.Gold, w.residentHomeJunkPrice(e, valuable)
		p.resident.script = &residentScriptRun{}
		if w.sellResidentJunk(e) || e.char.Gold != gold {
			t.Fatal("automatic junk sale during a resident script")
		}
		p.resident.script = nil

		// A recipe loaded after choosing the shop must still protect its inputs.
		first := e.inv[bag]
		if !loadCleanupProgram(t, w, path, recipe) {
			return
		}
		if w.sellResidentJunk(e) || e.inv[bag] != first || e.char.Gold != gold {
			t.Error("shop sold a material required by a newly loaded recipe")
			return
		}
		if !loadCleanupProgram(t, w, path, `["end"]`) {
			return
		}
		sold := 0
		for range 10 {
			if !w.sellResidentJunk(e) {
				break
			}
			sold++
		}
		if sold != 4 || e.char.Gold != gold+4*price {
			t.Errorf("expected four native sales at %d, sold %d for %d", price, sold, e.char.Gold-gold)
		}
		if e.inv[bag+4] != reward {
			t.Error("a quest reward is never sold as junk")
		}
		if offer, _ := w.residentHomeJunkOffer(e); offer.shop != nil {
			t.Error("no junk offer should remain")
		}
	})
}

func TestResidentDropsCheapJunkInFieldAndKeepsValuableForResupply(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.char.Level = 45
		e.inv = &inventory{}
		cheap, valuable := residentTestJunk(t, w, e)
		const bag = data.EquipSlots
		for slot := bag; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(valuable)
		}
		e.inv[bag], e.inv[bag+1] = w.newItem(cheap), w.newItem(cheap)
		reward := w.newItem(cheap)
		reward.QuestReward = true
		e.inv[bag+2] = reward
		if !w.dropResidentFieldJunk(e) {
			t.Fatal("a resident with a full bag in the field should drop worthless junk")
		}
		if w.countItem(e, cheap.ID) != 1 || e.inv[bag+2] != reward || w.countItem(e, valuable.ID) != data.BagSlots-3 {
			t.Errorf("expected only the worthless junk dropped: worthless %d, valuable %d",
				w.countItem(e, cheap.ID), w.countItem(e, valuable.ID))
		}
		if w.dropResidentFieldJunk(e) {
			t.Error("junk worth carrying home stays for the resupply trip")
		}

		// In town the shop takes the sellable junk; only what no shop
		// takes is thrown away, until ten slots are free.
		w.placeOnFloor(e, p.resident.circuit.villageFloor, 92, 77, 0)
		if w.dropResidentFieldJunk(e) {
			t.Error("the field rule does not apply in town")
		}
		for slot := bag + 3; slot < bag+8; slot++ {
			e.inv[slot] = w.newItem(cheap)
		}
		dropped := 0
		for range 5 {
			if !w.dropResidentTownJunk(e) {
				break
			}
			dropped++
		}
		if w.countItem(e, cheap.ID) != 1 || dropped == 0 || w.countItem(e, valuable.ID) != data.BagSlots-8 {
			t.Errorf("in town only the worthless junk goes: worthless %d left, valuable %d",
				w.countItem(e, cheap.ID), w.countItem(e, valuable.ID))
		}
	})
}

func TestResidentDropStopsWhenGroundIsFull(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.inv = &inventory{}
		_, goods := residentTestJunk(t, w, e)
		var slots []int
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(goods)
			slots = append(slots, slot)
		}
		dropped := w.dropResidentItems(e, slots)
		if len(dropped) == 0 || len(dropped) >= len(slots) {
			t.Fatalf("expected the drop to stop once the ground is full, dropped %d of %d", len(dropped), len(slots))
		}
		if w.countItem(e, goods.ID) != len(slots)-len(dropped) {
			t.Error("items that found no ground stay in the bag")
		}
	})
}

func TestResidentListsOnlyValuableGearUntilDeadlineThenSellsToShop(t *testing.T) {
	w, _, g := setup(t)
	now := time.Unix(1_800_000_000, 0)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 2002, 15, 21)
		e.char.Gold = 5000
		e.inv = &inventory{}
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2} {
			e.inv[slot] = w.newItem(g.Items[1206])
			e.inv[slot].Mods[data.ModDef] += 60
		}
		const bag = data.EquipSlots
		spare := w.newItem(g.Items[1206])
		spare.Mods[data.ModDef] += 30
		e.inv[bag] = spare
		if _, _, ok := w.residentListable(e, bag); !ok {
			t.Fatal("well-rolled spare gear should be worth listing")
		}
		stock := w.residentVendorStock(e)
		if !slices.ContainsFunc(stock, func(v vendorEntry) bool { return v.kind == 0 && v.slot == bag }) {
			t.Error("valuable spare gear should be listed at the stall")
		}
		if offer := w.residentGearOffer(e, 2002, false); offer.shop != nil {
			t.Error("gear inside its listing window should not go to the shop")
		}
		now = now.Add(residentListingDeadline + time.Minute)
		if !w.residentListingHeld(e, bag) {
			t.Error("stock preview must not start the listing clock")
		}
		list := func() {
			w.vendorSet(e, "装备", []int{0}, []int{bag}, []int{w.residentListingPrice(e, bag, g.Items[1206])})
			if e.stall == nil {
				t.Error("expected a real gear listing")
				return
			}
			w.vendorEnd(e)
		}
		list()
		now = now.Add(residentListingDeadline - time.Second)
		if !w.residentListingHeld(e, bag) {
			t.Error("gear should be held until two hours after first listing")
		}
		list() // Relisting must not extend the original deadline.
		now = now.Add(time.Second)
		stock = w.residentVendorStock(e)
		if slices.ContainsFunc(stock, func(v vendorEntry) bool { return v.kind == 0 && v.slot == bag }) {
			t.Error("gear past its listing deadline should leave the stall")
		}
		offer := w.residentGearOffer(e, 2002, false)
		if offer.shop == nil || offer.slot != bag {
			t.Fatal("gear past its listing deadline should go to the shop")
		}

		// Plain spare gear the shop pays nearly as much for is never listed.
		e.inv[bag] = w.newItem(g.Items[1206])
		if _, price, ok := w.residentListable(e, bag); ok {
			npc := w.residentListingNPCPrice(e, g.Items[1206])
			if price*2 < npc*3 || price-npc < residentListingMinPremium {
				t.Errorf("listed at %d against a shop price of %d", price, npc)
			}
		} else if slices.ContainsFunc(w.residentVendorStock(e), func(v vendorEntry) bool { return v.kind == 0 }) {
			t.Error("gear without a real market value should not be listed")
		}
	})
}

func TestResidentProgramItemsReload(t *testing.T) {
	w, _, _ := setup(t)
	path := filepath.Join(t.TempDir(), "programs.json")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.resident.circuit.villageFloor, 92, 77)
		e.inv = &inventory{}
		first, second := residentTestJunk(t, w, e)
		const slot = data.EquipSlots
		for _, pair := range [][2]*data.ItemDef{{first, second}, {second, first}} {
			body := fmt.Sprintf(`{"version":1,"programs":[{"ID":"keep-test","required_items":[%d],"Code":[["end"]]}]}`, pair[0].ID)
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Error(err)
				return
			}
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
				return
			}
			e.inv[slot] = w.newItem(pair[0])
			if w.residentJunk(e, slot) != nil {
				t.Errorf("current requirement %d classified as junk", pair[0].ID)
			}
			e.inv[slot] = w.newItem(pair[1])
			if w.residentJunk(e, slot) == nil {
				t.Errorf("unneeded item %d still protected", pair[1].ID)
			}
		}
	})
}

func TestResidentProgramItemsCraftIDs(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.resident.circuit.villageFloor, 92, 77)
		e.inv = &inventory{}
		target, material := residentTestJunk(t, w, e)
		const slot = data.EquipSlots
		for _, op := range []string{"craft_ready", "craft_process"} {
			line := []string{op, fmt.Sprint(target.ID), "100|101", fmt.Sprint(material.ID), fmt.Sprint(material.ID)}
			w.aiActors.scripts["craft-id-test"] = &activities.Script{Code: [][]string{line}}
			w.aiActors.bagKeep = nil
			for _, def := range []*data.ItemDef{target, material} {
				e.inv[slot] = w.newItem(def)
				if w.residentJunk(e, slot) != nil {
					t.Errorf("%s classified item %d as junk", op, def.ID)
				}
			}
		}
		w.aiActors.scripts["craft-id-test"] = &activities.Script{Code: [][]string{
			{"delay", fmt.Sprint(material.ID)},
			{"craft_ready", fmt.Sprint(target.ID), fmt.Sprint(material.ID), fmt.Sprint(target.ID), fmt.Sprint(target.ID)},
		}}
		w.aiActors.bagKeep = nil
		e.inv[slot] = w.newItem(material)
		if w.residentJunk(e, slot) == nil {
			t.Error("delay or crafter misread as item ID")
		}
	})
}

func TestResidentTownJunkKeepsBlockingItem(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.resident.circuit.villageFloor, 92, 77)
		e.char.Level = 45
		e.inv = &inventory{}
		cheap, valuable := residentTestJunk(t, w, e)
		const bag = data.EquipSlots
		for slot := bag; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(valuable)
		}
		def := w.game.Items[2844]
		if def == nil || !def.BlocksWalk || def.VanishDrop {
			t.Fatal("expected persistent blocking item 2844")
		}
		blocker := w.newItem(def)
		e.inv[bag], e.inv[bag+1] = blocker, w.newItem(cheap)
		if !slices.Contains(w.residentFieldJunk(e, false), bag) || w.residentHomeJunkPrice(e, def) != 0 {
			t.Fatal("expected cheap unsold field junk")
		}
		if !w.dropResidentTownJunk(e) || e.inv[bag] != blocker || e.inv[bag+1] != nil {
			t.Error("town cleanup should keep 2844 and drop ordinary junk")
		}
	})
}

func TestResidentProgramItemsFieldDropAfterReload(t *testing.T) {
	w, _, _ := setup(t)
	path := filepath.Join(t.TempDir(), "programs.json")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.char.Level = 45
		e.inv = &inventory{}
		material, valuable := residentTestJunk(t, w, e)
		if !loadCleanupProgram(t, w, path, fmt.Sprintf(`["craft_process","%d","100|101","%d","%d"]`, valuable.ID, material.ID, material.ID)) {
			return
		}
		// Find another discardable item while the recipe is loaded.
		junk, filler := residentTestJunk(t, w, e)
		const bag = data.EquipSlots
		for slot := bag; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(filler)
		}
		kept := w.newItem(material)
		e.inv[bag], e.inv[bag+1] = kept, w.newItem(junk)
		if !w.dropResidentFieldJunk(e) || e.inv[bag] != kept || e.inv[bag+1] != nil {
			t.Error("field cleanup should discard only the non-recipe junk")
			return
		}
		if !loadCleanupProgram(t, w, path, `["end"]`) {
			return
		}
		e.inv[bag+1] = w.newItem(filler)
		if !w.dropResidentFieldJunk(e) || e.inv[bag] != nil {
			t.Error("former material should be discarded after recipe removal")
		}
	})
}

func TestResidentDeliveryItemsBetweenGoals(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3400, 59, 65)
		for _, id := range []int{2415, 2424, 2425, 2426, 2486, 2487, 2488} {
			def := g.Items[id]
			if def == nil {
				t.Errorf("missing delivery item %d", id)
				continue
			}
			slot := w.addItem(e.inv, w.newItem(def))
			if slot < 0 {
				t.Error("full fixture")
				return
			}
			if !residentReservesQuestItem(e, id) || !w.residentProtectedItem(def) || w.residentJunk(e, slot) != nil {
				t.Errorf("delivery item %d unprotected between goals", id)
			}
			if w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil {
				t.Errorf("delivery item %d can be offered or sold for space", id)
			}
			if id == 2424 {
				player := &entity{inv: e.inv}
				if w.aiTradeItem(player, slot) == nil {
					t.Error("ordinary player policy changed for moonflower")
				}
			}
			e.inv[slot] = nil
		}
		for _, id := range []int{1206, 2489, 2490, 2491, 2492, 2493, 2494} {
			if deliveryQuestItem(id) {
				t.Errorf("final reward %d reserved for hand-in", id)
			}
		}
	})
}
