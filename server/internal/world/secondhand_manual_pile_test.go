package world

import (
	"fmt"
	"reflect"
	"testing"

	"sa/server/internal/proto"
)

func TestSecondhandNativeCounterexamplePileDefinitions(t *testing.T) {
	g := testWorldGame(t)
	for id, want := range map[int]bool{12062: true, 12759: false} {
		d := g.Items[id]
		if d == nil || d.CanPile != want {
			t.Errorf("item %d: definition = %+v, want CanPile=%t", id, d, want)
		}
	}
}

// The World entrypoint below is the same unguarded move used for mouse drag,
// not the automatic stack operation. Rejecting a heterogeneous merge or
// exchanging the two intact stacks both preserve the accounting invariant.
func TestSecondhandPileProvenanceAcrossReload(t *testing.T) {
	for _, mark := range []string{"merged", "quest_reward", "angel_mission"} {
		t.Run(mark, func(t *testing.T) {
			for _, direction := range []string{"marked_to_plain", "plain_to_marked"} {
				t.Run(direction, func(t *testing.T) {
					reverse := direction == "plain_to_marked"
					for _, shape := range []struct {
						name     string
						src, dst int
					}{
						{"manual_whole", 1, 1}, {"manual_partial", 2, 2},
						{"checked_whole", 1, 1}, {"checked_partial", 2, 2}, {"manual_full_swap", 3, 1},
					} {
						t.Run(shape.name, func(t *testing.T) {
							checkSecondhandPileProvenance(t, mark, reverse, shape.name, shape.src, shape.dst)
						})
					}
				})
			}
		})
	}
	t.Run("same_origin", func(t *testing.T) {
		for _, mark := range []string{"plain", "merged"} {
			t.Run(mark, func(t *testing.T) {
				t.Run("same_whole", func(t *testing.T) { checkSecondhandPileProvenance(t, mark, false, "same_whole", 1, 1) })
				t.Run("same_partial", func(t *testing.T) { checkSecondhandPileProvenance(t, mark, false, "same_partial", 2, 2) })
			})
		}
	})
}

func checkSecondhandPileProvenance(t *testing.T, mark string, reverse bool, shape string, srcN, dstN int) {
	t.Helper()
	w, n, _, _, _ := usedFixture(t)
	c, cl := besideNPC(t, w, w.db, "pile origin seller", n)
	id := int(c.ID)
	from, to := bagFirst, bagFirst+1
	if reverse {
		from, to = to, from
	}
	plain := Item{ID: testMaterial}
	marked := plain
	switch mark {
	case "merged":
		marked.Merged = true
	case "quest_reward":
		marked.QuestReward = true
	case "angel_mission":
		marked.AngelMissionID = 42
	}
	src, dst := marked, plain
	same := shape == "same_whole" || shape == "same_partial"
	if same {
		dst = marked
	} else if reverse {
		src, dst = plain, marked
	}
	src.Pile, dst.Pile = srcN, dstN
	plainKey, markedKey := plain.dropGuard(), marked.dropGuard()
	type counts struct{ plain, marked, other int }
	countOrigin := func(inv *inventory) (out counts) {
		for _, it := range inv[bagFirst:] {
			if it == nil {
				continue
			}
			switch it.dropGuard() {
			case plainKey:
				out.plain += it.count()
			case markedKey:
				out.marked += it.count()
			default:
				out.other += it.count()
			}
		}
		return
	}
	initial := &inventory{}
	initial[from], initial[to] = &src, &dst
	want := countOrigin(initial)
	limit := -1
	w.Do(func() {
		e := w.players[id]
		a, b := src, dst
		e.inv = &inventory{}
		e.inv[from], e.inv[to] = &a, &b
		e.char.Gold = 0
		limit = w.inventoryPileLimit(e)
		w.itemsChanged(e)
	})
	if limit != 3 {
		t.Fatalf("fixture stack limit=%d want 3", limit)
	}
	if shape == "checked_whole" || shape == "checked_partial" {
		w.CheckedItemMove(id, from, to, fmt.Sprintf("%s:stack:%d:%d", src.dropGuard(), srcN, dstN))
	} else {
		w.ItemMove(id, from, to)
	}
	snapshot := func(inv *inventory) *inventory {
		bag := &inventory{}
		for i, it := range inv {
			if it != nil {
				copy := *it
				bag[i] = &copy
			}
		}
		return bag
	}
	var moved *inventory
	w.Do(func() { moved = snapshot(w.players[id].inv) })
	if got := countOrigin(moved); got != want {
		t.Errorf("drag: origin/count got %+v want %+v", got, want)
	}
	switch shape {
	case "checked_whole", "checked_partial":
		if !reflect.DeepEqual(moved, initial) {
			t.Error("checked stack must reject mismatch, not merge or swap")
		}
	case "manual_whole", "manual_partial":
		if !reflect.DeepEqual(moved[from], &dst) || !reflect.DeepEqual(moved[to], &src) {
			t.Error("manual heterogeneous drag must exchange both intact stacks, not leave them in place")
		}
	case "manual_full_swap":
		if !reflect.DeepEqual(moved[from], &dst) || !reflect.DeepEqual(moved[to], &src) {
			t.Error("full source must exchange both intact stacks")
		}
	case "same_whole", "same_partial":
		wantFrom := max(0, srcN+dstN-3)
		if (wantFrom == 0 && moved[from] != nil) || (wantFrom > 0 && (moved[from] == nil || moved[from].count() != wantFrom)) ||
			moved[to] == nil || moved[to].count() != min(srcN+dstN, 3) {
			t.Error("same origin should still merge up to the limit")
		}
	}
	flushSaves(w)
	read := func() string {
		t.Helper()
		saved, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return saved.Items
	}
	if !reflect.DeepEqual(parseInventory(read()), moved) {
		t.Error("move persistence differs from the immediate bag (before logout)")
	}
	<-w.Leave(id, cl)
	saved, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parseInventory(saved.Items), moved) {
		t.Error("logout persistence differs from the immediate bag")
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	var reloaded *inventory
	w.Do(func() {
		if e := w.players[id]; e != nil && e.floor == n.floor && chebyshev(e, n) <= 3 {
			reloaded = snapshot(e.inv)
		}
	})
	if reloaded == nil || !reflect.DeepEqual(reloaded, moved) {
		t.Fatal("re-enter did not restore the saved bag at the counter")
	}

	// Native quote, then answer that exact window (including an attempt on a
	// sealed row). A new quote for each slot avoids implicitly trusting stale UI.
	quoted := 0
	const unitPrice = 10 // fixture Cost 200, unlisted fallback / 20
	for _, slot := range []int{bagFirst, bagFirst + 1} {
		cl.take()
		w.Do(func() { w.shopSellList(w.players[id], n) })
		page, ok := find[*proto.ShopWindow](cl.take())
		if !ok || page.Mode != "sell" || page.Seq == 0 {
			t.Fatal("missing native sell quote")
		}
		it := reloaded[slot]
		seen := false
		for _, row := range page.Items {
			if row.Slot != slot {
				continue
			}
			if seen || it == nil || row.Pile != it.count() {
				t.Fatalf("quote row at %d differs from the reloaded stack", slot)
			}
			seen = true
			plainRow := it.dropGuard() == plainKey
			if row.Sealed == plainRow || (plainRow && row.Price != unitPrice) {
				t.Errorf("quote for slot %d: sealed=%t price=%d; normal=%t", slot, row.Sealed, row.Price, plainRow)
			}
			if !row.Sealed {
				quoted += row.Price * row.Pile
			}
			w.NpcWindowReply(id, n.id, page.Seq, 0, fmt.Sprintf("%d|%d", slot, row.Pile))
		}
		if seen != (it != nil) {
			t.Errorf("quote missing reloaded slot %d", slot)
		}
	}
	wantGold := unitPrice * want.plain
	if quoted != wantGold {
		t.Errorf("counter quote total=%d want %d from the pre-drag ordinary units", quoted, wantGold)
	}
	wantLeft := counts{marked: want.marked}
	w.Do(func() {
		e := w.players[id]
		if got := countOrigin(e.inv); got != wantLeft || e.char.Gold != wantGold {
			t.Errorf("settlement bag %+v gold=%d, want %+v gold=%d", got, e.char.Gold, wantLeft, wantGold)
		}
		shelf, _, ok := w.readUsedShelf()
		shelfUnits := 0
		for _, lot := range shelf.Lots {
			if lot.Item.dropGuard() != plainKey || lot.Paid != unitPrice {
				t.Error("nonordinary stock or wrong paid unit price")
			}
			shelfUnits += lot.Item.count()
		}
		if !ok || shelfUnits != want.plain {
			t.Errorf("stock units=%d want %d, readable=%t", shelfUnits, want.plain, ok)
		}
	})
	flushSaves(w)
	after, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || after.Gold != wantGold || countOrigin(parseInventory(after.Items)) != wantLeft {
		t.Errorf("persisted settlement did not match expected net assets: gold=%d err=%v", after.Gold, err)
	}
}
