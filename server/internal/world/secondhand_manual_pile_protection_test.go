package world

import (
	"fmt"
	"reflect"
	"testing"

	"sa/server/internal/proto"
)

func TestSecondhandManualPileProtectsFullMissionID(t *testing.T) {
	const first int64 = 42
	const second int64 = (1 << 32) + first // same nonzero status and low 32 bits
	const from, to = bagFirst, bagFirst + 1
	for _, tc := range []struct {
		name     string
		a, b     int64
		checked  bool
		wantSwap bool
	}{
		{"distinct_missions", first, second, false, true},
		{"distinct_missions_reverse", second, first, false, true},
		{"checked_distinct_missions", first, second, true, false},
		{"same_mission", second, second, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, n, _, _, _ := usedFixture(t)
			c, _ := besideNPC(t, w, w.db, "mission pile seller", n)
			id := int(c.ID)
			src := Item{ID: testMaterial, Pile: 5, AngelMissionID: tc.a}
			dst := Item{ID: testMaterial, Pile: 10, AngelMissionID: tc.b}
			limit := 0
			w.Do(func() {
				e := w.players[id]
				e.char.Trans = 7 // 3 + 7 + 2*(7/5), no equipment or profession bonus
				left, right := src, dst
				e.inv = &inventory{}
				e.inv[from], e.inv[to] = &left, &right
				limit = w.inventoryPileLimit(e)
				w.itemsChanged(e)
			})
			if limit != 12 {
				t.Fatalf("fixture pile limit = %d, want 12", limit)
			}
			wantFrom, wantTo := src, dst
			switch {
			case tc.checked:
				w.CheckedItemMove(id, from, to, src.dropGuard()+":stack:5:10")
			case tc.wantSwap:
				w.ItemMove(id, from, to)
				wantFrom, wantTo = dst, src
			default:
				w.ItemMove(id, from, to)
				wantFrom.Pile, wantTo.Pile = 3, 12
			}
			w.Do(func() {
				bag := w.players[id].inv
				if !reflect.DeepEqual(bag[from], &wantFrom) || !reflect.DeepEqual(bag[to], &wantTo) {
					t.Errorf("move: from=%+v to=%+v, want %+v / %+v", bag[from], bag[to], wantFrom, wantTo)
				}
			})
			flushSaves(w)
			saved, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			bag := parseInventory(saved.Items)
			if !reflect.DeepEqual(bag[from], &wantFrom) || !reflect.DeepEqual(bag[to], &wantTo) {
				t.Errorf("saved piles: from=%+v to=%+v, want %+v / %+v", bag[from], bag[to], wantFrom, wantTo)
			}
		})
	}
}

func TestSecondhandManualPileSwapInvalidatesPriorSale(t *testing.T) {
	w, n, _, _, _ := usedFixture(t)
	c, cl := besideNPC(t, w, w.db, "stale pile quote seller", n)
	id := int(c.ID)
	const markedSlot, ordinarySlot = bagFirst, bagFirst + 1
	protected := Item{ID: testMaterial, Pile: 2, QuestReward: true}
	ordinary := Item{ID: testMaterial, Pile: 2}
	var beforeShelf string
	var beforeOK bool
	w.Do(func() {
		e := w.players[id]
		left, right := protected, ordinary
		e.inv = &inventory{}
		e.inv[markedSlot], e.inv[ordinarySlot] = &left, &right
		e.char.Gold = 0
		w.itemsChanged(e)
		_, beforeShelf, beforeOK = w.readUsedShelf()
	})
	if !beforeOK {
		t.Fatal("missing before-shelf state")
	}
	quote := func() *proto.ShopWindow {
		t.Helper()
		cl.take()
		w.Do(func() { w.shopSellList(w.players[id], n) })
		p, ok := find[*proto.ShopWindow](cl.take())
		if !ok || p.Mode != "sell" || p.Seq == 0 {
			t.Fatal("missing secondhand sale window")
		}
		return p
	}
	const unitPrice = 10
	wantQuote := func(p *proto.ShopWindow, payable, sealed int) {
		t.Helper()
		if len(p.Items) != 2 {
			t.Fatalf("sale rows=%+v", p.Items)
		}
		var gotPayable, gotSealed bool
		for _, row := range p.Items {
			gotPayable = gotPayable || row.Slot == payable && !row.Sealed && row.Pile == 2 && row.Price == unitPrice
			gotSealed = gotSealed || row.Slot == sealed && row.Sealed && row.Pile == 2
		}
		if !gotPayable || !gotSealed {
			t.Fatalf("rows after quote: %+v; want slot %d payable, %d sealed", p.Items, payable, sealed)
		}
	}
	old := quote()
	wantQuote(old, ordinarySlot, markedSlot)
	w.ItemMove(id, markedSlot, ordinarySlot)
	// Submit the original payable row to the same live NPC before re-quoting.
	w.NpcWindowReply(id, n.id, old.Seq, 0, fmt.Sprintf("%d|2", ordinarySlot))
	w.Do(func() {
		e := w.players[id]
		_, raw, ok := w.readUsedShelf()
		if !ok || raw != beforeShelf || e.char.Gold != 0 ||
			!reflect.DeepEqual(e.inv[markedSlot], &ordinary) || !reflect.DeepEqual(e.inv[ordinarySlot], &protected) {
			t.Errorf("old quote altered assets or did not leave both swapped stacks intact: gold=%d", e.char.Gold)
		}
	})
	fresh := quote()
	if fresh.Seq == old.Seq {
		t.Fatal("requote reused the old window sequence")
	}
	wantQuote(fresh, markedSlot, ordinarySlot)
	w.NpcWindowReply(id, n.id, fresh.Seq, 0, fmt.Sprintf("%d|2", markedSlot))
	w.Do(func() {
		e := w.players[id]
		shelf, _, ok := w.readUsedShelf()
		if e.char.Gold != 2*unitPrice || e.inv[markedSlot] != nil || !reflect.DeepEqual(e.inv[ordinarySlot], &protected) {
			t.Errorf("fresh quote did not sell just the original ordinary units: gold=%d", e.char.Gold)
		}
		if !ok || len(shelf.Lots) != 1 || shelf.Lots[0].Paid != unitPrice || !reflect.DeepEqual(shelf.Lots[0].Item, ordinary) {
			t.Error("fresh quote must stock just the two ordinary units at the quoted price")
		}
	})
}
