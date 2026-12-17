package world

import (
	"fmt"
	"slices"
	"strings"
)

// MaterialFact describes a reviewed source, never an instruction to buy.
type MaterialFact struct {
	Source      string `json:"source"`
	ItemID      int    `json:"itemId"`
	Name        string `json:"name"`
	Memo        string `json:"memo"`
	ShopFloor   int    `json:"shopFloor"`
	ShopX       int    `json:"shopX"`
	ShopY       int    `json:"shopY"`
	UnitGold    int    `json:"unitGold"`
	Route       string `json:"route"`
	ReturnRoute string `json:"returnRoute"`
}

func wellHerb() MaterialFact {
	return MaterialFact{Source: "8801-reference", ItemID: 11950, Name: "双子草", Memo: "混乱的成分 1", ShopFloor: 10408, ShopX: 28, ShopY: 24, UnitGold: 26, Route: wellRouteID, ReturnRoute: wellReturnID}
}

func MaterialReferences() []MaterialFact { return []MaterialFact{wellHerb()} }

func publicGameGuide(question string) (residentGuideExcerpt, bool) {
	q := strings.TrimRight(strings.Join(strings.Fields(question), ""), "？?。！!")
	switch q {
	case "#11950", "双子草", "双子草在哪买", "双子草哪里买", "双子草多少钱", "双子草有什么用", "迷幻洞窟怎么去":
		f := wellHerb()
		return residentGuideExcerpt{Title: "迷幻洞窟 · 双子草", Text: fmt.Sprintf("从卡坦村走水井免费入洞，商人（地图 %d，%d,%d）出售%s #%d，说明「%s」，参考单价 %d 石币。送斧后可跳过。需要才买，留一格，商人旁可步行回卡坦。", f.ShopFloor, f.ShopX, f.ShopY, f.Name, f.ItemID, f.Memo, f.UnitGold)}, true
	}
	return travelGuide(question)
}

// The well walk stops outside the shop. Inspect the live counter without
// opening a window, reserving funds, or turning shopping into a route gate.
func (w *World) wellHint(e *entity) string {
	f := wellHerb()
	const skip = "双子草可跳过，商人旁可步行返回卡坦。"
	if w.hasItem(e, f.ItemID) {
		return "已有双子草，保留即可，无需重复购买。商人旁可步行返回卡坦。"
	}
	for _, n := range w.floors[f.ShopFloor] {
		if n.npc == nil || n.hidden() || n.x != f.ShopX || n.y != f.ShopY || n.npc.Function != "ItemShop" || !slices.Contains(n.npc.Args, "file:genout/ss_10408_28_24") {
			continue
		}
		for _, g := range w.buyerShopGoods(e, n) {
			if g.def == nil || g.def.ID != f.ItemID || g.def.Name != f.Name || g.price <= 0 || g.fame > 0 {
				continue
			}
			hint := fmt.Sprintf("双子草当前单价 %d 石币，按需手动购买，需一格。", g.price)
			if w.freeBagSlots(e) == 0 {
				hint += "背包已满。"
			}
			if e.char.Gold < g.price {
				hint += "石币不足。"
			}
			return hint + skip
		}
	}
	return "未确认柜台报价。" + skip
}
