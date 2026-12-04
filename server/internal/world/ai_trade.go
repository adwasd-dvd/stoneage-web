package world

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const aiTradeLifetime = 60 * time.Second

func aiTradePartners(player, actor *entity) bool {
	if p := actor.aiActor; p.owner != nil {
		return p.owner == player && player.isLeader() && actor.party == player.party
	}
	return player.party == nil && actor.party == nil
}

func (w *World) requestCompanionTrade(player *entity) {
	if player.isLeader() && !player.busy() {
		for _, actor := range player.party.slots[1:] {
			if actor != nil && actor.aiActor != nil && actor.aiActor.owner == player &&
				!actor.busy() && !actor.hidden() && chebyshev(player, actor) <= 1 {
				w.openTrade(player, actor)
				return
			}
		}
	}
	w.sysMsg(player, "请在空闲时靠近自己的陪玩再发起交易。", colorYellow)
}

func (w *World) aiTradeItem(e *entity, slot int) *data.ItemDef {
	if slot < data.EquipSlots || slot >= data.ItemSlots || e.inv[slot] == nil {
		return nil
	}
	d := w.itemDef(e.inv[slot])
	if d == nil || d.Cost <= 0 || d.Cost > maxGold(0) || d.VanishDrop || strings.HasPrefix(d.Name, "*") {
		return nil
	}
	return d
}

func (w *World) startAITrade(t *trade, player, actor *entity) {
	t.aiSaleSlot = -1
	t.aiDeadline = w.now().Add(aiTradeLifetime)
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		d := w.aiTradeItem(actor, slot)
		if d == nil || (player.char.Trans <= 0 && player.char.Level < d.Level) {
			continue
		}
		t.aiSaleSlot = slot
		w.sysMsg(player, fmt.Sprintf("%s：我有一个%s，放入 %d 石币就可以买。", actor.name, d.Name, d.Cost), colorYellow)
		break
	}
	w.sysMsg(player, actor.name+"：也可以放入想卖的道具，一次只选买或卖。", colorYellow)
}

func (w *World) aiTradePayout(side *tradeSide) (int, bool) {
	if len(side.items) == 0 || len(side.pets) != 0 || side.gold != 0 || !tradeIntact(side) {
		return 0, false
	}
	var total int64
	for _, item := range side.items {
		d := w.aiTradeItem(side.e, item[0])
		if d == nil {
			return 0, false
		}
		total += int64(max(1, d.Cost/3)) * int64(item[1])
		if total > int64(maxGold(0)) {
			return 0, false
		}
	}
	return int(total), true
}

func (w *World) updateAITrade(t *trade, player, actor *tradeSide) {
	if !w.now().Before(t.aiDeadline) {
		w.expireAITrade(player.e)
		return
	}
	if len(player.pets) != 0 || (player.gold > 0 && len(player.items) > 0) {
		w.rejectAITrade(player.e, "这次只换普通道具，一次只能买或卖。")
		return
	}
	if len(player.items) > 0 {
		if len(actor.items) != 0 {
			w.rejectAITrade(player.e, "已选购买，请重新发起交易再出售。")
			return
		}
		price, ok := w.aiTradePayout(player)
		if !ok || !w.tradePut(actor, player, "gold", 0, price) {
			w.rejectAITrade(player.e, "这批道具超出我的收购范围或预算。")
		}
		return
	}
	if player.gold == 0 {
		return
	}
	d := w.aiTradeItem(actor.e, t.aiSaleSlot)
	if d == nil || player.gold != d.Cost || (player.e.char.Trans <= 0 && player.e.char.Level < d.Level) {
		w.rejectAITrade(player.e, "请按我报出的价格放入石币。")
		return
	}
	if len(actor.items) == 0 && !w.tradePut(actor, player, "item", t.aiSaleSlot, 0) {
		w.rejectAITrade(player.e, "这件道具现在不能出售。")
	}
}

func (w *World) aiTradeValid(t *trade, player, actor *tradeSide) bool {
	if chebyshev(player.e, actor.e) > 1 || !aiTradePartners(player.e, actor.e) || !tradeIntact(player) || !tradeIntact(actor) ||
		len(player.pets) != 0 || len(actor.pets) != 0 {
		return false
	}
	if player.gold > 0 {
		d := w.aiTradeItem(actor.e, t.aiSaleSlot)
		return d != nil && d.Cost == player.gold &&
			(player.e.char.Trans > 0 || player.e.char.Level >= d.Level) &&
			len(player.items) == 0 && actor.gold == 0 &&
			len(actor.items) == 1 && actor.items[0] == [2]int{t.aiSaleSlot, 1}
	}
	price, ok := w.aiTradePayout(player)
	return ok && len(actor.items) == 0 && actor.gold == price
}

func (w *World) lockAITrade(t *trade, player, actor *tradeSide) bool {
	if !w.now().Before(t.aiDeadline) {
		w.expireAITrade(player.e)
		return false
	}
	if !w.aiTradeValid(t, player, actor) {
		w.rejectAITrade(player.e, "这笔交换的条件不完整。")
		return false
	}
	actor.confirm = true
	player.e.client.Send(&proto.TradeState{State: "locked"})
	return true
}

func (w *World) rejectAITrade(player *entity, reason string) {
	w.sysMsg(player, reason, colorYellow)
	w.tradeCancel(player)
}

func (w *World) expireAITrade(e *entity) {
	if e.trade == nil {
		return
	}
	if e.aiActor != nil {
		_, player := e.trade.side(e)
		e = player.e
	}
	w.rejectAITrade(e, "交易已超时，重新发起即可。")
}

func (w *World) persistAITrade(player, actor *tradeSide, playerInv, actorInv *inventory) bool {
	p := player.e
	t := p.trade
	if !w.aiTradeValid(t, player, actor) {
		return false
	}
	// Snapshot both sides before changing the live trade. The save worker orders this
	// transaction after older snapshots. The world applies the swap only after commit.
	pc, ac := p.char, actor.e.char
	pc.Gold, pc.Items = pc.Gold+actor.gold-player.gold, playerInv.String()
	ac.Gold, ac.Items = ac.Gold+player.gold-actor.gold, actorInv.String()
	ac.Floor, ac.X, ac.Y, ac.Dir = actor.e.floor, actor.e.x, actor.e.y, actor.e.dir
	ac.Pets = actor.e.pets.String()
	profile := actor.e.aiActor.key
	raw, err := json.Marshal(aiActorSave{Character: ac, Goal: actor.e.aiActor.goal})
	if err != nil {
		return false
	}
	finished := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		finished <- w.db.CommitAITrade(ctx, pc.ID, pc.Gold, pc.Items, profile, string(raw))
	}
	if err := <-finished; err != nil {
		w.log.Warn("保存 AI 交易失败", "profile", profile, "error", err)
		return false
	}
	return true
}
