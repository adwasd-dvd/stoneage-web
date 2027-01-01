package world

import (
	"fmt"
	"testing"

	"sa/server/internal/data"
)

func TestSecondhandReturnedInputBoundary(t *testing.T) {
	w, n, seller, _, _ := usedFixture(t)
	w.Do(func() {
		for _, c := range []struct {
			name      string
			def       data.ItemDef
			protected bool
			price     int
			accept    bool
		}{
			{"input-1540", data.ItemDef{ID: 1540, Type: data.ItemOther, Cost: 30, CanMergeFrom: true}, false, 1, true},
			{"input-1545", data.ItemDef{ID: 1545, Type: data.ItemOther, Cost: 30, CanMergeFrom: true}, false, 1, true},
			{"input-protected", data.ItemDef{ID: 1540, Type: data.ItemOther, Cost: 30, CanMergeFrom: true}, true, 0, false},
			{"same-id-output", data.ItemDef{ID: 1545, Type: data.ItemOther, Cost: 30, CanMergeFrom: true, CanMergeTo: true}, false, 0, false},
			{"same-id-not-an-input", data.ItemDef{ID: 1545, Type: data.ItemOther, Cost: 30}, false, 0, false},
			{"same-id-dish", data.ItemDef{ID: 1540, Type: data.ItemDish, Cost: 30, CanMergeFrom: true}, false, 0, false},
			{"unreviewed-input", data.ItemDef{ID: testMaterial, Type: data.ItemOther, Cost: 200, CanMergeFrom: true}, false, 0, false},
			{"dish-input-12062", data.ItemDef{ID: 12062, Type: data.ItemDish, Cost: 30, CanMergeFrom: true}, false, 0, false},
			{"dish-output-12759", data.ItemDef{ID: 12759, Type: data.ItemDish, Cost: 50000, CanMergeTo: true}, false, 0, false},
			{"non-dish-output-21098", data.ItemDef{ID: 21098, Type: data.ItemOther, Cost: 20000, CanMergeTo: true}, false, 0, false},
			{"non-dish-output-21099", data.ItemDef{ID: 21099, Type: data.ItemOther, Cost: 20000, CanMergeTo: true}, false, 0, false},
			{"crafted-gear", data.ItemDef{ID: testAxe, Type: data.ItemAxe, Cost: 10000}, false, 1000, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				def := c.def
				def.Name, def.CanPetMail, def.MagicID = c.name, true, -1
				w.game.Items[def.ID] = &def
				w.usedPrices[def.ID] = usedBounds{checked: true}
				it := &Item{ID: def.ID, Merged: true, QuestReward: c.protected}
				seller.inv[bagFirst] = it
				gold := seller.char.Gold
				_, shelf, shelfOK := w.readUsedShelf()
				if price, ok := w.instanceSalePrice(seller, n, it); price != c.price || ok != c.accept || !shelfOK {
					t.Fatalf("quote=%d/%t, want %d/%t (shelf=%t)", price, ok, c.price, c.accept, shelfOK)
				}
				if sold := w.shopSell(seller, n, fmt.Sprint(bagFirst)); sold != c.accept || seller.char.Gold-gold != c.price {
					t.Fatalf("checkout=%t net=%d, want %t/%d", sold, seller.char.Gold-gold, c.accept, c.price)
				}
				_, after, ok := w.readUsedShelf()
				if !ok || c.accept && seller.inv[bagFirst] != nil || !c.accept && (seller.inv[bagFirst] != it || shelf != after) {
					t.Fatal("unexpected item or shelf change")
				}
			})
		}
	})
	if w.Panics() != 0 {
		t.Error("World panicked")
	}
}

func TestResidentLedgerTrainingInstanceSalePreview(t *testing.T) {
	w, n, _, _, _ := usedFixture(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		circuit := fishingCircuit
		// This fixture compares the same cabinet, not specialist routing.
		circuit.marketFloor, circuit.gearShopFloor, circuit.accessoryShopFloor = -1, -1, -1
		p.resident.circuit = &circuit
		e := w.placeAIActor(p, n.floor, n.x-1, n.y)
		w.game.Items[testMaterial].Name = "台账实物报价对照"
		cap := maxGold(e.char.Trans)
		for _, c := range []struct {
			name     string
			start    int
			piles    []Item
			gain     int
			accepted bool
			buyable  int // eligible piles before the cumulative wallet check
		}{
			{"instance-fallback", 1000, []Item{{ID: testMaterial, Pile: 2}}, 20, true, 1},
			{"zero-below-cap", cap - 1, []Item{{ID: testTrash}}, 0, true, 1},
			{"zero-at-cap", cap, []Item{{ID: testTrash}}, 0, false, 0},
			{"ends-one-under-cap", cap - 21, []Item{{ID: testMaterial, Pile: 2}}, 20, true, 1},
			{"reaches-cap", cap - 20, []Item{{ID: testMaterial, Pile: 2}}, 0, false, 0},
			{"cumulative-cap", cap - 20, []Item{{ID: testMaterial}, {ID: testMaterial}}, 0, false, 2},
			{"protected-is-not-zero", 1000, []Item{{ID: testTrash, QuestReward: true}}, 0, false, 0},
			{"crafted-decline-is-not-zero", 1000, []Item{{ID: testMeat, Merged: true}}, 0, false, 0},
		} {
			t.Run(c.name, func(t *testing.T) {
				e.inv, e.char.Gold = &inventory{}, c.start
				planned := make([]*Item, len(c.piles))
				for i := range c.piles {
					planned[i] = &c.piles[i]
					e.inv[bagFirst+i] = planned[i]
				}
				keep := &Item{ID: testTrash, QuestReward: true}
				e.inv[bagFirst+len(planned)] = keep
				before := *e.inv
				if nPrice, native := w.npcSellPrice(n, w.itemDef(planned[0])); native {
					t.Fatalf("fixture accidentally has a native bid: %d", nPrice)
				}
				projected, gold, ok := w.previewTrainingSale(e, n, *e.inv, planned)
				if *e.inv != before || e.char.Gold != c.start || ok != c.accepted {
					t.Fatalf("preview=%t want %t, or item/wallet changed", ok, c.accepted)
				}
				slots := w.bagJunkAt(e, n, nil)
				if len(slots) != c.buyable {
					t.Fatalf("bag remedy quotes %v, want %d sellable piles", slots, c.buyable)
				}
				if !ok {
					return // An aggregate refusal must not dispatch a partial sale.
				}
				if gold-c.start != c.gain || projected[bagFirst+len(planned)] != keep {
					t.Fatalf("preview net=%d protected=%t", gold-c.start, projected[bagFirst+len(planned)] == keep)
				}
				sold, net := w.sellBagJunk(e, supplyLine{shop: n, sell: planned, need: w.freeBagSlots(e) + len(planned)})
				if len(sold) != len(planned) || net != c.gain || e.char.Gold != gold || *e.inv != projected {
					t.Fatalf("checkout piles=%d net=%d gold=%d, preview wants piles=%d net=%d gold=%d", len(sold), net, e.char.Gold, len(planned), c.gain, gold)
				}
			})
		}
	})
	if w.Panics() != 0 {
		t.Error("World panicked")
	}
}

// A valid zero-value pile is not a sale candidate when checkout rejects a
// full wallet. Compare the actual pile and the same native counter both ways.
func TestResidentDepartmentZeroPileWalletBoundary(t *testing.T) {
	w, n, _, _, _ := usedFixture(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		circuit := fishingCircuit
		circuit.marketFloor, circuit.gearShopFloor, circuit.accessoryShopFloor = -1, -1, -1
		p.resident.circuit = &circuit
		e := w.placeAIActor(p, n.floor, n.x-1, n.y)
		w.game.Items[testTrash].CanPile = true // a transferable stack with a real zero quote
		w.game.Items[testLocked].CanPile = true
		cap := maxGold(e.char.Trans)
		for _, tc := range []struct {
			name    string
			item    Item
			room    int
			quoteOK bool
			chosen  bool
			reason  string
		}{
			{"full-single", Item{ID: testTrash, Pile: 1}, 0, true, false, "wallet-room"},
			{"full-pair", Item{ID: testTrash, Pile: 2}, 0, true, false, "wallet-room"},
			{"one-under-pair", Item{ID: testTrash, Pile: 2}, 1, true, true, "zero-recovery"},
			{"protected-pair", Item{ID: testTrash, Pile: 2, QuestReward: true}, 1, false, false, "keep-or-protected"},
			{"refused-pair", Item{ID: testLocked, Pile: 2}, 1, false, false, "keep-or-protected"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				start := cap - tc.room
				e.inv, e.char.Gold = &inventory{}, start
				for slot := bagFirst; slot < len(e.inv); slot++ {
					e.inv[slot] = &Item{ID: testTrash, QuestReward: true}
				}
				it := tc.item
				e.inv[bagFirst] = &it
				before := *e.inv
				if w.freeBagSlots(e) != 0 || it.count() != tc.item.Pile {
					t.Fatal("fixture needs one actual pile in a full bag")
				}
				if price, accepted := w.instanceSalePrice(e, n, &it); price != 0 || accepted != tc.quoteOK {
					t.Fatalf("instance quote=%d/%t, want 0/%t", price, accepted, tc.quoteOK)
				}
				q := w.quoteLivelihoodDepartmentSlot(e, n, bagFirst, nil)
				if q.offer.shop != nil || (q.zero.shop != nil) != tc.chosen || q.reason != tc.reason {
					t.Errorf("livelihood zero=%t reason=%q, want %t/%q and no paying bid", q.zero.shop == n, q.reason, tc.chosen, tc.reason)
				}
				offer := w.departmentOffer(e, n, w.residentIntakeRoom(e))
				if (offer.shop != nil) != tc.chosen || tc.chosen && (offer.shop != n || offer.slot != bagFirst || offer.count != it.count() || offer.total != 0 ||
					q.zero.shop != n || q.zero.slot != bagFirst || q.zero.count != it.count() || q.zero.total != 0) {
					t.Errorf("ordinary offer=%+v, livelihood zero=%+v", offer, q.zero)
				}
				slots := w.bagJunkAt(e, n, nil)
				if tc.chosen && (len(slots) != 1 || slots[0] != bagFirst) || !tc.chosen && len(slots) != 0 {
					t.Errorf("remedy slots=%v, want candidate=%t", slots, tc.chosen)
				}
				projected, gold, ok := w.previewTrainingSale(e, n, before, []*Item{&it})
				if ok != tc.chosen || ok && (gold != start || projected[bagFirst] != nil) || *e.inv != before || it != tc.item || e.char.Gold != start {
					t.Fatal("preview disagreed with the wallet boundary or mutated live goods")
				}
				shelf, raw, ok := w.readUsedShelf()
				if !ok {
					t.Fatal("cannot read counter ledger before settlement")
				}
				if sold := w.shopSell(e, n, fmt.Sprintf("%d|%d", bagFirst, it.count())); sold != tc.chosen {
					t.Fatalf("native checkout=%t, want %t", sold, tc.chosen)
				}
				after, afterRaw, ok := w.readUsedShelf()
				wantBag, wantFree, wantSerial := before, 0, shelf.Serial
				if tc.chosen {
					wantBag[bagFirst], wantFree, wantSerial = nil, 1, shelf.Serial+1
				}
				if !ok || after.Serial != wantSerial || len(after.Lots) != len(shelf.Lots) || !tc.chosen && raw != afterRaw ||
					e.char.Gold != start || *e.inv != wantBag || it != tc.item || w.freeBagSlots(e) != wantFree {
					t.Error("checkout did not preserve wallet, protected items and zero-price shelf boundary")
				}
				for slot := bagFirst + 1; slot < len(e.inv); slot++ {
					if keep := e.inv[slot]; keep == nil || *keep != (Item{ID: testTrash, QuestReward: true}) {
						t.Errorf("protected slot %d changed", slot)
					}
				}
			})
		}
	})
	if w.Panics() != 0 {
		t.Error("World panicked")
	}
}
