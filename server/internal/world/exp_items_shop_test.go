package world

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Issue #531: the fishing-village 百货店 sells 聪明的豆子6 to human players at
// 450,000 stone, after its unchanged data-driven goods; residents neither see
// nor buy it, and do not receive the new-character 新手豆.
func TestFishingDepartmentStoreSellsSmartBeanToHumansOnly(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set original and fishing area data directories")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()

	shopper := newChar(t, db, "bean-shopper", 2000, 70, 64)
	shopper.Gold = smartBean6Price
	client := &fakeClient{}
	w.Enter(shopper, client)
	w.Do(func() {
		p := w.players[int(shopper.ID)]
		var shop *entity
		for _, n := range w.floors[2000] {
			if n.npc != nil && n.npc.Function == "ItemShop" && n.npc.Name == fishingDepartmentStore {
				if shop != nil {
					t.Fatal("more than one fishing-village department store")
				}
				shop = n
			}
		}
		if shop == nil {
			t.Fatal("fishing-village department store not found")
		}
		base := w.npcShopGoods(shop)
		for _, g := range base {
			if g.def.ID == smartBean6Item {
				t.Fatal("the shared catalog lists 聪明的豆子6; residents could buy it")
			}
		}
		w.placeOnFloor(p, 2000, shop.x-1, shop.y, 0)
		client.take()
		w.shopBuyList(p, shop)
		list, ok := find[*proto.ShopWindow](client.take())
		if !ok || list.Mode != "buy" || len(list.Items) != len(base)+1 {
			t.Fatalf("human buy list: %+v", list)
		}
		for i, g := range base {
			if it := list.Items[i]; it.Name != g.def.Name || it.Price != g.price {
				t.Errorf("entry %d changed: %+v", i+1, it)
			}
		}
		last := list.Items[len(base)]
		if last.Name != game.Items[smartBean6Item].Name || last.Price != 450000 {
			t.Fatalf("last entry is %+v, want 聪明的豆子6 at 450000", last)
		}
		if !w.shopBuy(p, shop, strconv.Itoa(len(base)+1)+"|1") || p.char.Gold != 0 || countItem(p, smartBean6Item) != 1 {
			t.Errorf("human purchase failed: gold %d, beans %d", p.char.Gold, countItem(p, smartBean6Item))
		}

		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Fatal(err)
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 2000, shop.x-1, shop.y)
		if e == nil {
			t.Fatal("could not place a resident")
		}
		if countItem(e, NewcomerBeanItem) != 0 {
			t.Error("a resident received the new-character 新手豆")
		}
		e.char.Gold = 10 * smartBean6Price
		if got := w.buyerShopGoods(e, shop); len(got) != len(base) {
			t.Errorf("resident sees %d goods, want %d", len(got), len(base))
		}
		if w.shopBuy(e, shop, strconv.Itoa(len(base)+1)+"|1") || countItem(e, smartBean6Item) != 0 {
			t.Error("a resident bought 聪明的豆子6")
		}
		for _, npcs := range w.floors {
			for _, n := range npcs {
				if n.npc == nil || n.npc.Function != "ItemShop" {
					continue
				}
				for _, g := range w.buyerShopGoods(e, n) {
					if g.def.ID == smartBean6Item || g.def.ID == NewcomerBeanItem {
						t.Errorf("%s offers item %d to residents", n.name, g.def.ID)
					}
				}
			}
		}
	})
}

func TestStarterItemsHoldOneNewcomerBean(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set STONEAGE_TEST_DATA")
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	inv := parseInventory(w.StarterItems())
	beans, others := 0, 0
	for _, it := range inv {
		switch {
		case it == nil:
		case it.ID == NewcomerBeanItem:
			beans += it.Pile
		default:
			others++
		}
	}
	if beans != 1 || others != 0 || inv[data.EquipSlots] == nil {
		t.Fatalf("starter bag has %d beans and %d other items", beans, others)
	}
}

func countItem(e *entity, id int) int {
	n := 0
	for _, it := range e.inv {
		if it != nil && it.ID == id {
			n += max(1, it.Pile)
		}
	}
	return n
}
