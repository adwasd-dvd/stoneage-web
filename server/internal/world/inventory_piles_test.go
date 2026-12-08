package world

import (
	"strings"
	"testing"

	"sa/server/internal/data"
)

const stackTestMeat = 1234 // 小块肉

func TestNativePileLimitAndInventoryMoves(t *testing.T) {
	w, db, g := setup(t)
	meat, belt := g.Items[stackTestMeat], g.Items[2071]
	if meat == nil || !meat.CanPile || meat.InitialPile != 0 || belt == nil || belt.AttachPile != 2 ||
		g.Items[1510] == nil || g.Items[1510].CanPile {
		t.Fatalf("unexpected stacking data for real meat, belt and medicine: %+v %+v %+v", meat, belt, g.Items[1510])
	}
	c, _ := petOwner(t, w, db, "stack owner", 80, 60)
	id, first := int(c.ID), data.EquipSlots
	w.Do(func() {
		e := w.players[id]
		if n := w.inventoryPileLimit(e); n != 3 {
			t.Errorf("new character stack limit = %d, want 3", n)
		}
		e.char.Trans = 5
		e.inv[data.SlotBelt] = &Item{ID: belt.ID}
		if n := w.inventoryPileLimit(e); n != 12 {
			t.Errorf("five-rebirth character plus belt limit = %d, want 12", n)
		}
		e.char.ProfessionSkills = `[{"ID":65,"Proficiency":5000}]`
		for _, tc := range []struct{ class, want int }{{professionFighter, 14}, {professionWizard, 14}, {professionHunter, 18}} {
			e.char.Profession = tc.class
			if n := w.inventoryPileLimit(e); n != tc.want {
				t.Errorf("profession %d stack limit = %d, want %d", tc.class, n, tc.want)
			}
		}
		e.char.Profession, e.char.Trans = professionNone, 0
		e.inv[data.SlotBelt] = nil
		w.addItem(e.inv, w.newItem(meat))
		w.addItem(e.inv, w.newItem(meat))
		if e.inv[first].count() != 1 || e.inv[first+1].count() != 1 {
			t.Fatal("acquiring loose items should create separate inventory entries")
		}
		e.inv[first].Pile, e.inv[first+1].Pile = 2, 2
	})
	w.ItemMove(id, first, first+1)
	w.Do(func() {
		e := w.players[id]
		if e.inv[first].count() != 1 || e.inv[first+1].count() != 3 {
			t.Errorf("partial merge did not keep remainder: %+v %+v", e.inv[first], e.inv[first+1])
		}
	})
	w.ItemMove(id, first+1, first)
	w.Do(func() {
		e := w.players[id]
		if e.inv[first].count() != 3 || e.inv[first+1].count() != 1 {
			t.Error("a full source stack should swap with the destination as on GMSV")
		}
	})
}

func TestNativeTradeSplitsForReceiverAndKeepsFailedTradeIntact(t *testing.T) {
	w, db, _ := setup(t)
	ca, _ := petOwner(t, w, db, "pile sender", 80, 60)
	cb, _ := petOwner(t, w, db, "pile recipient", 80, 60)
	w.Do(func() {
		a, b := w.players[int(ca.ID)], w.players[int(cb.ID)]
		a.char.Trans, a.char.Gold, b.char.Gold = 6, 100, 100
		first := data.EquipSlots
		a.inv[first] = &Item{ID: stackTestMeat, Pile: 9, Arg: "retained metadata"}
		b.inv[first] = &Item{ID: stackTestMeat, Pile: 1}
		for i := first + 2; i < data.ItemSlots; i++ {
			b.inv[i] = &Item{ID: 1510}
		}
		sa, sb := &tradeSide{e: a, gold: 17}, &tradeSide{e: b}
		txn := &trade{sides: [2]*tradeSide{sa, sb}}
		for range 8 {
			if !w.tradePut(sa, sb, "item", first, 0) {
				t.Error("sender should be able to offer eight items in one stack")
				return
			}
		}
		if w.tradeSwap(txn) || a.inv[first].count() != 9 || a.char.Gold != 100 || b.char.Gold != 100 || b.inv[first+1] != nil {
			t.Error("insufficient space changed the actual transaction state")
		}
		b.inv[first+2], b.inv[first+3] = nil, nil
		if !w.tradeSwap(txn) {
			t.Error("receiver could fit a split stack after clearing three slots")
			return
		}
		for i, want := range []int{3, 3, 2} {
			it := b.inv[first+1+i]
			if it == nil || it.count() != want || it.Arg != "retained metadata" {
				t.Errorf("unexpected received entry %d: %+v", i, it)
			}
		}
		if b.inv[first].count() != 1 || a.inv[first].count() != 1 || a.char.Gold != 83 || b.char.Gold != 117 {
			t.Error("transaction altered the loose stack or transferred the wrong net balance")
		}
	})
}

func TestNativeVendorRejectsOversizedItemAndContinuesBatch(t *testing.T) {
	w, db, _ := setup(t)
	ca, _ := petOwner(t, w, db, "large stall", 80, 60)
	cb, buyerClient := petOwner(t, w, db, "pile customer", 80, 60)
	w.Do(func() {
		seller, buyer := w.players[int(ca.ID)], w.players[int(cb.ID)]
		first := data.EquipSlots
		seller.inv[first], seller.inv[first+1] = &Item{ID: stackTestMeat, Pile: 4}, &Item{ID: stackTestMeat, Pile: 2}
		buyer.inv[first] = &Item{ID: stackTestMeat, Pile: 1}
		buyer.char.Gold, seller.char.Gold = 100, 0
		w.vendorSet(seller, "叠放测试", []int{0, 0}, []int{first, first + 1}, []int{21, 12})
		buyer.buying = seller
		w.vendorBuy(buyer, []int{0, 1})
		if seller.inv[first] == nil || seller.inv[first].count() != 4 || seller.inv[first+1] != nil ||
			buyer.inv[first+1] == nil || buyer.inv[first+1].count() != 2 || buyer.inv[first].count() != 1 ||
			buyer.char.Gold != 88 || seller.char.Gold != 12 {
			t.Error("stall must refuse the first stack and charge only for the second one")
		}
	})
	if !strings.Contains(fmtMsgs(buyerClient.take()), "身上堆叠数上限不足") {
		t.Fatal("oversized stack did not generate the original rejection message")
	}
}
