package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AIOfferPolicy is authored by the server owner for the configured NPC.
type AIOfferPolicy struct {
	Bulk *AIBulkPolicy `json:"bulk,omitempty"`
	Pass *AIPassPolicy `json:"pass,omitempty"`
}

type AIBulkPolicy struct {
	Minimum     int `json:"minimum"`
	MaxDiscount int `json:"maxDiscount"`
}

type AIPassPolicy struct {
	Gold      int          `json:"gold,omitempty"`
	ItemID    int          `json:"itemId,omitempty"`
	ItemCount int          `json:"itemCount,omitempty"`
	Items     []AIPassItem `json:"items,omitempty"`
	Event     int          `json:"event"`
	To        [3]int       `json:"to"`
}

type AIPassItem struct {
	ItemID int `json:"itemId"`
	Count  int `json:"count"`
}

func (g *AIPassPolicy) itemPayments() []AIPassItem {
	if g.ItemCount > 0 {
		return append([]AIPassItem{{ItemID: g.ItemID, Count: g.ItemCount}}, g.Items...)
	}
	return g.Items
}

func (g *AIPassPolicy) itemPayment(id int) AIPassItem {
	items := g.itemPayments()
	if id == 0 && len(items) == 1 {
		return items[0]
	}
	for _, item := range items {
		if item.ItemID == id {
			return item
		}
	}
	return AIPassItem{}
}

func (d *AIDialogue) SetOfferPolicy(policy AIOfferPolicy) error {
	if b := policy.Bulk; b != nil && (b.Minimum < 2 || b.Minimum > 20 || b.MaxDiscount < 1 || b.MaxDiscount > 40) {
		return errors.New("bulk policy: minimum must be 2–20 and maxDiscount must be 1–40")
	}
	if g := policy.Pass; g != nil {
		if g.Event < 1 || g.Event >= maxEventFlag || g.To[0] <= 0 || g.To[1] < 0 || g.To[2] < 0 ||
			g.Gold < 0 || g.Gold > 100000000 || g.ItemID < 0 || g.ItemCount < 0 ||
			(g.ItemID == 0) != (g.ItemCount == 0) || (g.Gold == 0 && g.ItemID == 0 && len(g.Items) == 0) {
			return errors.New("pass policy: specify a quest event, destination and at least one valid payment method")
		}
		items := g.itemPayments()
		if len(items) > 8 {
			return errors.New("pass policy: specify no more than eight item alternatives")
		}
		seen := map[int]bool{}
		for _, item := range items {
			if item.ItemID <= 0 || item.Count < 1 || item.Count > 20 || seen[item.ItemID] {
				return errors.New("pass policy: each item alternative needs a unique positive item ID and a count of 1–20")
			}
			seen[item.ItemID] = true
		}
	}
	d.offers = policy
	return nil
}

type aiDecision struct {
	Reply    string `json:"reply"`
	Action   string `json:"action,omitempty"`
	ItemID   int    `json:"itemId,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
	Discount int    `json:"discount,omitempty"`
}

type aiOffer struct {
	decision     aiDecision
	price        int
	fame         int
	barter       AIPassItem
	expires      time.Time
	fromDialogue bool
}

type aiShopFact struct {
	ID    int    `json:"itemId"`
	Name  string `json:"name"`
	Price int    `json:"unitPrice"`
}

func ordinaryAIShop(n *entity) bool {
	arg := n.npc.Arg
	return n.npc.Function == "ItemShop" && !strings.Contains(arg, "LIMITSHOP") &&
		!strings.Contains(arg, "EVENT") && !strings.Contains(arg, "EXPRESS")
}

func (w *World) aiTradeContext(p, n *entity) string {
	policy := w.aiProfile(n).offers
	var facts strings.Builder
	if w.isAITrailGuard(n) {
		facts.WriteString(w.trailAidContext(p, n))
	}
	if b := policy.Bulk; b != nil && ordinaryAIShop(n) {
		var stock []aiShopFact
		for _, g := range w.shopGoods(n.npc.Arg) {
			if g.price > 0 && g.fame <= 0 && (p.char.Trans > 0 || p.char.Level >= g.def.Level) {
				stock = append(stock, aiShopFact{g.def.ID, g.def.Name, g.price})
			}
		}
		if len(stock) > 0 {
			data, _ := json.Marshal(stock)
			fmt.Fprintf(&facts, "\n批购能力：可报价 %d 到 20 件，优惠 1 到 %d 个百分点。货单：%s。玩家确实要购买时才提议 bulk。\n", b.Minimum, b.MaxDiscount, data)
		}
	}
	if g := w.aiPassPolicy(n); g != nil && w.canAIPass(p, n, g) {
		if g.Gold > 0 {
			fmt.Fprintf(&facts, "当前可提议 passGold，通行定价为 %d 石币。\n", g.Gold)
		}
		for _, payment := range g.itemPayments() {
			if item := w.game.Items[payment.ItemID]; item != nil {
				fmt.Fprintf(&facts, "当前可提议 passItem，用 %d 个%s（itemId=%d）换取通行。\n", payment.Count, item.Name, payment.ItemID)
			}
		}
	}
	if facts.Len() == 0 {
		return ""
	}
	return facts.String() + "输出一个 JSON 对象：reply 为角色台词；action 为空，或选择上面明确可用的一项能力。bulk 需要 itemId、quantity、discount 三个整数。passItem 需要填写玩家选中的 itemId，数量按上面的通行定价。passGold 不需要金额。只有玩家明确提出交易时才给交易动作；对方还没选定支付物品时，先请对方选择。玩家求助时，可以结合真实状况给建议；如果有上面可用的免费补给，按需要自行选择一件，用 giftAid 和 itemId 提议赠送，并在台词里说出理由。每个角色只领一次免费新人补给。本轮的报价或赠送须经服务器确认。"
}

func (w *World) canAIPass(p, n *entity, g *AIPassPolicy) bool {
	if w.isAITrailGuard(n) {
		return p.party == nil && p.char.TrailPermit == trailActive &&
			w.validPoint(g.To[0], g.To[1], g.To[2]) &&
			w.game.Tiles.Walkable(w.game.Floors[g.To[0]], g.To[1], g.To[2])
	}
	return n.npc.Function == "NPCEnemy" && p.party == nil &&
		w.npcEnemyValid(n) && w.npcEnemyCheck(p, n.npc.Arg) &&
		p.eventNow(g.Event) && !p.eventDone(g.Event) &&
		w.validPoint(g.To[0], g.To[1], g.To[2]) &&
		w.game.Tiles.Walkable(w.game.Floors[g.To[0]], g.To[1], g.To[2])
}

func (w *World) aiPassPolicy(n *entity) *AIPassPolicy {
	if w.isAITrailGuard(n) {
		return &w.aiTrail.policy
	}
	if d := w.aiProfile(n); d != nil {
		return d.offers.Pass
	}
	return nil
}

func (w *World) aiBulkGood(p, n *entity, d aiDecision) (shopGood, int, bool) {
	b := w.aiProfile(n).offers.Bulk
	if b == nil || !ordinaryAIShop(n) || d.Quantity < b.Minimum || d.Quantity > 20 ||
		d.Discount < 1 || d.Discount > b.MaxDiscount {
		return shopGood{}, 0, false
	}
	for _, g := range w.shopGoods(n.npc.Arg) {
		if g.def.ID == d.ItemID && g.price > 1 && g.price <= 100000000 && g.fame <= 0 &&
			(p.char.Trans > 0 || p.char.Level >= g.def.Level) {
			return g, max(1, int(int64(g.price)*int64(100-d.Discount)/100)), true
		}
	}
	return shopGood{}, 0, false
}

func (w *World) quoteAIOffer(p, n *entity, d aiDecision) (*aiOffer, string) {
	if !nearDialogueNPC(p, n) || (w.aiProfile(n) == nil && !w.isAITrailGuard(n)) {
		return nil, ""
	}
	offer := &aiOffer{decision: d, expires: w.now().Add(45 * time.Second)}
	switch d.Action {
	case "giftAid":
		if item := w.trailAidItem(p, n, d.ItemID); item != nil {
			return offer, fmt.Sprintf("免费领取 1 件%s？", item.Name)
		}
	case "bulk":
		if w.aiProfile(n) == nil {
			break
		}
		g, price, ok := w.aiBulkGood(p, n, d)
		if ok {
			offer.price, offer.fame = price, g.fame
			return offer, fmt.Sprintf("支付 %d 石币，购买 %d 个%s？\n每件 %d 石币，原价 %d 石币。", price*d.Quantity, d.Quantity, g.def.Name, price, g.price)
		}
	case "passGold", "passItem":
		g := w.aiPassPolicy(n)
		if g == nil || !w.canAIPass(p, n, g) {
			break
		}
		if d.Action == "passGold" && g.Gold > 0 {
			offer.price = g.Gold
			return offer, fmt.Sprintf("支付 %d 石币，免战通行并完成当前任务步骤？", g.Gold)
		}
		payment := g.itemPayment(d.ItemID)
		if item := w.game.Items[payment.ItemID]; d.Action == "passItem" && payment.Count > 0 && item != nil {
			offer.barter = payment
			return offer, fmt.Sprintf("交付 %d 个%s，免战通行并完成当前任务步骤？", payment.Count, item.Name)
		}
	}
	return nil, ""
}

func (w *World) presentAIOffer(p, n *entity, offer *aiOffer, confirmation string) {
	// Every offer has a separate sequence to prevent duplicate clicks or replies to old offers.
	w.sendWindow(p, n, "widemessage", BtnYesNo, w.nextAIWindowSeq(), n.name+"\n\n"+confirmation)
	p.window.aiOffer = offer
}

func (w *World) settleAIOffer(p, n *entity, offer *aiOffer) {
	var response string
	switch d := offer.decision; d.Action {
	case "giftAid":
		if item := w.trailAidItem(p, n, d.ItemID); item != nil && w.addItem(p.inv, w.newItem(item)) >= 0 {
			p.char.AITrailAidClaimed = true
			response = fmt.Sprintf("已免费领取 1 件%s。", item.Name)
			w.recordAINPCReceipt(p, n, response)
			w.itemsChanged(p)
		}
	case "bulk":
		g, price, ok := w.aiBulkGood(p, n, d)
		if ok && price == offer.price && g.fame == offer.fame && w.shopBuyUnits(p, n, g, d.Quantity, price, true) {
			response = fmt.Sprintf("已支付 %d 石币，购得 %d 个%s。", price*d.Quantity, d.Quantity, g.def.Name)
			w.recordAINPCReceipt(p, n, response)
			w.itemsChanged(p)
		}
	case "passGold", "passItem":
		g := w.aiPassPolicy(n)
		if g != nil && w.canAIPass(p, n, g) && w.payAIPass(p, n, g, offer) {
			w.warpTo(p, g.To[0], g.To[1], g.To[2])
			response = "已完成交易，守卫允许你免战通行。"
		}
	}
	if response == "" {
		w.showAIOfferResult(p, n, offer, "这次交易未成立。请检查余额、背包或任务条件后重试。", colorRed)
		return
	}
	w.showAIOfferResult(p, n, offer, response, colorYellow)
}

func (w *World) showAIOfferResult(p, n *entity, offer *aiOffer, text string, color int) {
	switch {
	case offer.fromDialogue && w.aiNPC(p, n):
		w.showAIReply(p, n, text)
	case w.isAITrailGuard(n) && nearDialogueNPC(p, n):
		w.sendWindow(p, n, "widemessage", BtnOK|BtnCancel, aiTrailReturnSeq, n.name+"\n\n"+text+"\n\n按确定返回巡路菜单")
	default:
		w.sysMsg(p, text, color)
	}
}

func (w *World) payAIPass(p, n *entity, g *AIPassPolicy, offer *aiOffer) bool {
	if offer.decision.Action == "passGold" {
		if g.Gold <= 0 || g.Gold != offer.price || p.char.Gold < g.Gold {
			return false
		}
		p.char.Gold -= g.Gold
		w.completeAIPass(p, n, g)
		w.recordAINPCReceipt(p, n, fmt.Sprintf("已支付 %d 石币，免战通行并完成当时的任务步骤。", g.Gold))
		w.itemsChanged(p)
		return true
	}
	payment := offer.barter
	def := w.game.Items[payment.ItemID]
	if payment.Count <= 0 || payment != g.itemPayment(payment.ItemID) || def == nil || w.countItem(p, payment.ItemID) < payment.Count {
		return false
	}
	// The inventory notification persists the task flags together with the payment.
	w.completeAIPass(p, n, g)
	w.recordAINPCReceipt(p, n, fmt.Sprintf("已交付 %d 个%s，免战通行并完成当时的任务步骤。", payment.Count, def.Name))
	return w.takeItems(p, []itemNeed{{ID: payment.ItemID, N: payment.Count}}, false)
}

func (w *World) completeAIPass(p, n *entity, g *AIPassPolicy) {
	if w.isAITrailGuard(n) {
		p.char.TrailPermit = trailComplete
		return
	}
	p.clearEventNow(g.Event)
	p.setEventDone(g.Event)
}
