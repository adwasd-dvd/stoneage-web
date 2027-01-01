package world

import (
	"fmt"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSecondhandSaleRowsIdentifyBagItems(t *testing.T) {
	w, n, _, seller, cl := usedFixture(t)
	plain := Item{ID: testAxe}
	worked := Item{ID: testAxe, Dur: 5000, Crush: 1, Inlay: "raw-socket", Memo: "private-memo", Arg: "private-argument"}
	worked.Mods[data.ModAtk] = 17
	cl.take()
	w.Do(func() {
		seller.inv[bagFirst], seller.inv[bagFirst+1] = &plain, &worked
		seller.inv[bagFirst+2] = &Item{ID: testTrash, Pile: 2}
		seller.inv[bagFirst+3] = &Item{ID: testTrash, QuestReward: true}
		w.shopSellList(seller, n)
	})
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok || menu.Mode != "sell" || len(menu.Items) != 4 {
		t.Fatal("missing four sale rows")
	}
	// The quantity window prints Name, not Info. Keep differentiation in
	// the name and leave the actual slot, piece count and seal untouched.
	wants := []struct {
		name, detail string
		price, pile  int
		sealed       bool
	}{
		{"[格1]石斧", "100%", 1000, 1, false},
		{"[格2镶损]石斧", "攻+17 50%", 500, 1, false},
		{"[无偿][格3]砂砾", "无偿回收，不返还石币。", 0, 2, false},
		{"[拒收][格4]砂砾", "此物拒收。", 0, 1, true},
	}
	for i, want := range wants {
		row := menu.Items[i]
		if row.Name != want.name || !strings.HasPrefix(row.Info, want.detail) || row.Sealed != want.sealed ||
			row.Slot != bagFirst+i || row.Pile != want.pile || row.Price != want.price {
			t.Errorf("sale row %d: presentation or original quote/slot differs", i)
		}
		if strings.Contains(row.Name+row.Info, "private-") || strings.Contains(row.Name+row.Info, "raw-socket") {
			t.Errorf("sale row %d disclosed an instance parameter", i)
		}
	}
}

func TestSecondhandBuyRowsSeparateStockAndCharges(t *testing.T) {
	w, n, seller, buyer, cl := usedFixture(t)
	const warpID, magicID, deathID, ringID = 90006, 90007, 90008, 90009
	cases := []struct {
		name, use, want string
		uses            int
		item            Item
	}{
		{"存点羽毛", "ITEM_useWarpForNum", "可用余2次", 5, Item{ID: warpID, Pile: 1, Arg: "0 1000 39 55", Uses: 2, Used: 1}},
		{"施法石", "ITEM_useMagic", "可用余4次", 5, Item{ID: magicID, Pile: 1, Uses: 1, Used: 2}},
		{"遇敌石", "ITEM_useDeathcounter", "可用余3次", 5, Item{ID: deathID, Pile: 1, Used: 2}},
		{"传送戒指", "ITEM_LoverSelectUser", "可用余3次", 5, Item{ID: ringID, Pile: 1, Arg: "987654321", Uses: 3, Name: "private-recipient", Memo: "private-memo"}},
		{"木块", "", "", 0, Item{ID: testMaterial, Pile: 2}},
	}
	cl.take()
	w.Do(func() {
		for i := range cases {
			c := &cases[i]
			if c.use != "" {
				w.game.Items[c.item.ID] = &data.ItemDef{ID: c.item.ID, Name: c.name, Type: data.ItemOther,
					Cost: 200, CanPetMail: true, UseFunc: c.use, Uses: c.uses, MagicID: -1}
				w.usedPrices[c.item.ID] = usedBounds{checked: true}
			}
			seller.inv[bagFirst] = &c.item
			if !w.departmentSell(seller, n, bagFirst, c.item.count()) {
				t.Errorf("failed to stock fixture row %d", i)
				return
			}
		}
		w.shopBuyList(buyer, n)
	})
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok || menu.Mode != "buy" || len(menu.Items) < len(cases) {
		t.Fatal("missing used shelf rows")
	}
	for i, c := range cases {
		row := menu.Items[len(menu.Items)-len(cases)+i]
		lines := strings.Split(row.Info, "\n")
		if row.Name != "[二手]"+c.name || row.Price != 70 || lines[0] != fmt.Sprintf("大黑屋余%d件 单价70", c.item.count()) {
			t.Errorf("used row %d: name, stock or original price differs", i)
		}
		wantLines := 2
		if c.want != "" {
			wantLines = 3
		}
		if len(lines) != wantLines || c.want != "" && lines[1] != c.want {
			t.Errorf("used row %d: charge line missing or incorrectly advertised", i)
		}
		for _, private := range []string{"0 1000 39 55", "987654321", "private-"} {
			if strings.Contains(row.Name+row.Info, private) {
				t.Errorf("used row %d disclosed an instance parameter", i)
			}
		}
	}
}

func TestSecondhandChargeDisplayBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, use, want string
		cap             int
		item            Item
	}{
		{"unrecorded_warp", "ITEM_useWarpForNum", "可用余5次", 5, Item{}},
		{"exhausted_record", "ITEM_useWarpForNum", "可用余0次", 5, Item{Arg: "recorded"}},
		{"last_magic_cast", "ITEM_useMagic", "可用余1次", 5, Item{Used: 5}},
		{"last_encounter", "ITEM_useDeathcounter", "可用余1次", 5, Item{Used: 4}},
		{"unbound_ring", "ITEM_LoverSelectUser", "设定对象后可用5次", 5, Item{}},
		{"no_persistent_magic_counter", "ITEM_useMagic", "", 0, Item{}},
		{"one_shot_sentinel", "ITEM_useDeathcounter", "", -1, Item{}},
		{"irrelevant_template_counter", "ITEM_useRecovery", "", 5, Item{Uses: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := usedChargeInfo(&data.ItemDef{UseFunc: tc.use, Uses: tc.cap}, &tc.item); got != tc.want {
				t.Errorf("charge display = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSecondhandDetailLeavesOrdinaryShopRowsAlone(t *testing.T) {
	w, n, _, buyer, cl := usedFixture(t)
	ordinary := *n
	def := *n.npc
	def.Source = "ordinary-shop"
	ordinary.npc = &def
	want := proto.ShopItem{Name: "石斧", Info: "普通说明", Price: 1000, Slot: bagFirst, Pile: 1}
	cl.take()
	w.Do(func() {
		w.sendDepartmentPage(buyer, &ordinary, &proto.ShopWindow{Mode: "sell", Items: []proto.ShopItem{want}})
	})
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok || len(menu.Items) != 1 || menu.Items[0] != want {
		t.Fatal("ordinary shop row must not acquire department formatting")
	}
}
