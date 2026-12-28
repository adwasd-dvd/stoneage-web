package world

import (
	"fmt"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentRetrieveBeforeBuying2178(t *testing.T) {
	for _, mode := range []string{"enough", "partial", "full warehouse", "full bag", "unreachable", "wrong display name"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, _, _ := ledgerResident(t, w, "on")
				clerk, _ := w.stockCounter(e)
				if clerk == nil || clerk.floor == e.floor {
					t.Fatal("expected the fishing village storage interior")
				}
				w.placeOnFloor(e, clerk.floor, clerk.x, clerk.y, 0)
				e.char.Gold, e.inv = 200000, &inventory{}
				const storedID = 1402
				// Same-floor seller makes the old, time-weighted choice buy at 100.
				// Keep both real planner paths and alter only the fixture's catalog.
				const shopID = -2178
				w.floors[e.floor][shopID] = &entity{id: shopID, floor: e.floor, x: e.x, y: e.y, name: "test shop",
					npc: &data.NPC{Function: "ItemShop", Arg: fmt.Sprintf("ItemList:%d|ChangeItemCost:100", storedID)}}
				defer delete(w.floors[e.floor], shopID)
				want := activities.ContractItem{ID: storedID, Count: 1}
				stored := w.newItem(game.Items[storedID])
				protected := &Item{ID: 2418, QuestReward: true}
				e.inv[data.EquipSlots] = protected
				switch mode {
				case "partial":
					want.Count = 2
				case "full bag":
					for slot := data.EquipSlots + 1; slot < data.ItemSlots; slot++ {
						e.inv[slot] = &Item{ID: 2418, QuestReward: true}
					}
				case "unreachable":
					clerk.x += 100
					defer func() { clerk.x -= 100 }()
				case "wrong display name":
					want.ID, want.Name = 0, game.Items[storedID].Name
					stored.Name = "different test item name"
				}
				stock := []*Item{stored}
				if mode == "full warehouse" {
					for len(stock) < itemPoolLimit(e) {
						stock = append(stock, w.newItem(game.Items[1572]))
					}
				}
				e.char.Pool = poolString(stock)
				remainingPool := poolString(stock[1:])
				p := &activities.Script{ID: "retrieve-first-2178", Title: "取回对照", Floor: e.floor,
					Contract: &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}}
				gold, pool := e.char.Gold, e.char.Pool
				s := itemShortfall(want, 0)
				if mode == "enough" {
					// Human previews still apply the original time/gold ranking.
					human, ok := w.itemRemedy(e, s, remedySource{budget: gold})
					if !ok || human.kind != remedyBuy || human.gold != 100 {
						t.Fatalf("bad purchase control: %v %s cost=%d", ok, human.kind, human.gold)
					}
				}
				order, blocked := w.residentScriptPreparation(e, p)
				if e.char.Gold != gold || e.char.Pool != pool || e.inv[data.EquipSlots] != protected {
					t.Fatal("a quote changed assets")
				}
				switch mode {
				case "full bag":
					if len(order) != 0 || blocked == nil {
						t.Fatal("no room must not start withdrawal or purchase")
					}
					return
				case "unreachable", "wrong display name":
					if blocked != nil || len(order) != 1 || order[0].kind != remedyBuy || order[0].gold != 100 {
						t.Fatalf("unusable storage must not suppress normal purchase: %+v %+v", order, blocked)
					}
					return
				}
				if blocked != nil || len(order) != 1 || order[0].kind != remedyWithdraw || order[0].gold != 0 {
					t.Fatalf("expected a free withdrawal before buying: %+v %+v", order, blocked)
				}
				if !w.prepareResidentScriptRemedies(e, p, order) || w.contractItemCount(e, want) != 1 || e.char.Pool != remainingPool || e.char.Gold != gold || e.inv[data.EquipSlots] != protected {
					t.Fatal("expected one native draw, no charge and the protected item unchanged")
				}
				again, blocked := w.residentScriptPreparation(e, p)
				if blocked != nil || mode != "partial" && len(again) != 0 ||
					mode == "partial" && (len(again) != 1 || again[0].kind != remedyBuy || again[0].count != 1 || again[0].gold != 100) {
					t.Fatalf("replanning the same script should only cover the remaining deficit: %+v %+v", again, blocked)
				}
			})
		})
	}
}
