package world

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const aiTradeLifetime = 60 * time.Second

type residentTradeMerit struct {
	Points int                             `json:"points"`
	Recent map[string]residentTradeReceipt `json:"recent,omitempty"`
}

type residentTradeReceipt struct {
	Last      int64 `json:"last,omitempty"`
	Direction bool  `json:"direction,omitempty"`
	Reversals int   `json:"reversals,omitempty"`
}

func (m *residentTradeMerit) settled(receipt string, direction bool, now time.Time) int {
	if m.Recent == nil {
		m.Recent = make(map[string]residentTradeReceipt)
	}
	for key, entry := range m.Recent {
		if now.Unix()-entry.Last >= 300 {
			delete(m.Recent, key)
		}
	}
	entry, seen := m.Recent[receipt]
	if !seen && len(m.Recent) >= 48 {
		return 0
	}
	delta := 2
	if seen {
		delta = 0
		if entry.Direction != direction {
			entry.Reversals++
			if entry.Reversals >= 2 {
				delta = -4
			}
		}
	}
	m.Points += delta
	entry.Direction, entry.Last = direction, now.Unix()
	m.Recent[receipt] = entry
	return delta
}

func aiTradePartners(player, actor *entity) bool {
	if activeWalkGear(player).item != nil || activeWalkGear(actor).item != nil {
		return false
	}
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
	if isResident(e) && (reservedZooItem(e, e.inv[slot].ID) || mailHandIn(e.inv[slot].ID) || e.inv[slot].ID == 2603 || antelopeReserved(e, e.inv[slot].ID) || mengReserved(e, e.inv[slot].ID) || mineReserved(e.inv[slot].ID) || cedarReserved(e.inv[slot].ID) || dragonReserved(e.inv[slot].ID) || gemReserved(e.inv[slot].ID) || compassGem(e.inv[slot].ID) || sadonReserved(e, e.inv[slot].ID) || rexReserved(e.inv[slot].ID) || garunaReserved(e, e.inv[slot])) {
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
	if t.aiRecruitmentAid {
		t.aiDeadline = actor.aiActor.resident.recruitmentFundsUntil
		hint := "暂未查到可用药价。"
		if price := w.recruitmentMedicinePrice(actor); price > 0 {
			hint = fmt.Sprintf("当前可到达的商店里，一份回复药最低 %d 石币。", price)
			if own := w.recruitmentMedicineFunds(actor); own > 0 && own < price {
				hint += fmt.Sprintf("还差 %d 石币。", price-own)
			}
			if w.recentRecruitmentAid(actor) {
				hint += "近6小时论坛有同村同级居民受助购药后入队的记录。"
			}
		}
		w.sysMsg(player, hint+fmt.Sprintf("支援自愿，可放入 1–%d 石币并确认。", residentRecruitmentAidMax), colorYellow)
		return
	}
	if offer := t.aiPet; offer != nil {
		seller, buyer := t.side(actor)
		if !w.tradePut(seller, buyer, "pet", offer.slot, 0) {
			w.rejectAITrade(player, "这只宠物目前不能给你。")
			return
		}
		w.tellResidentPetOffer(player, seller, offer)
		return
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		d := w.aiTradeItem(actor, slot)
		if d == nil || (player.char.Trans <= 0 && player.char.Level < d.Level) {
			continue
		}
		if actor.aiActor.resident != nil && w.aiActors.adaptiveTraining &&
			(data.EquipSlot(d.Type) >= 0 && w.residentSpareGear(actor, slot) == nil || d.ID == 2414 ||
				residentMeat(d) || d.ID == 11881 || d.ID == 11841 || residentTravelFeather(d)) {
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
	if t.aiRecruitmentAid {
		if !w.recruitmentAidAllowed(player.e, actor.e) || len(player.items) != 0 || len(player.pets) != 0 ||
			player.gold > residentRecruitmentAidMax {
			w.rejectAITrade(player.e, "补给支援只接受请求有效期内的少量石币。")
		}
		return
	}
	if t.aiPet != nil {
		if len(player.pets) > 0 {
			w.rejectAITrade(player.e, "这只宠物接受石币和有用道具，当前报价没有以宠换宠。")
		}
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
	if player.e.floor != actor.e.floor || chebyshev(player.e, actor.e) > 1 ||
		!tradeIntact(player) || !tradeIntact(actor) {
		return false
	}
	if t.aiRecruitmentAid {
		return w.recruitmentAidAllowed(player.e, actor.e) && player.gold > 0 && player.gold <= residentRecruitmentAidMax &&
			actor.gold == 0 && len(player.items)+len(player.pets)+len(actor.items)+len(actor.pets) == 0
	}
	if !aiTradePartners(player.e, actor.e) {
		return false
	}
	if t.aiPet != nil {
		return w.residentPetTradeValid(t, player, actor)
	}
	if len(player.pets) != 0 || len(actor.pets) != 0 {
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
		if offer := t.aiPet; offer != nil {
			if offer.commissionID != 0 {
				w.sysMsg(player.e, "和委托说好的条件不一样，请按约定调整交易内容。", colorYellow)
				return false
			}
			value, ok := w.residentPetPaymentValue(player, actor)
			if ok {
				w.sysMsg(player.e, fmt.Sprintf("这桌折算 %d 石币，宠物报价 %d 石币。请调整后再锁定。", value, offer.price), colorYellow)
			} else {
				w.sysMsg(player.e, "这桌有居民用不到的道具或数量超出报价范围，请重新发起交易调整。", colorYellow)
				w.tradeCancel(player.e)
			}
			return false
		}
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

func (w *World) persistAITrade(player, actor *tradeSide, playerInv, actorInv *inventory, playerPets, actorPets *petBag) bool {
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
	var orderID int64
	if t.aiPet != nil {
		orderID = t.aiPet.commissionID
	}
	if orderID != 0 {
		for _, pet := range playerPets.Pets {
			if pet != nil && pet.CommissionID == orderID {
				pet.CommissionID = 0
			}
		}
	}
	pc.Pets, ac.Pets = playerPets.String(), actorPets.String()
	profile := actor.e.aiActor.key
	state := w.aiActorSnapshotWithPets(actor.e, ac, actorPets)
	tradePoints := 0
	useful := ""
	beforePoints := 0
	if state.TradeMerit != nil {
		beforePoints = state.TradeMerit.Points
	}
	receipt := ""
	if offer := t.aiPet; offer != nil {
		useful = fmt.Sprintf(" · 出售闲置宠物「%s」Lv.%d", offer.pet.displayName(), offer.pet.Level)
		if state.TradeMerit != nil && w.aiActors.adaptiveTraining {
			receipt = fmt.Sprintf("pet:%d/%v", offer.pet.TempNo, offer.pet.Born)
			tradePoints = state.TradeMerit.settled(receipt, true, w.now())
		}
	} else if !t.aiRecruitmentAid && state.TradeMerit != nil && w.aiActors.adaptiveTraining {
		goods := player
		selling := player.gold > 0
		if selling {
			goods = actor
		}
		lines := make([]string, 0, len(goods.items))
		for _, offer := range goods.items {
			lines = append(lines, fmt.Sprintf("%d:%d", goods.e.inv[offer[0]].ID, offer[1]))
		}
		sort.Strings(lines)
		receipt = fmt.Sprintf("%d/%s", p.char.ID, strings.Join(lines, ","))
		tradePoints = state.TradeMerit.settled(receipt, selling, w.now())
		if tradePoints > 0 {
			for _, offer := range goods.items {
				it := goods.e.inv[offer[0]]
				def := w.itemDef(it)
				if selling {
					if w.residentSpareGear(actor.e, offer[0]) != nil {
						useful = " · 出售闲置装备「" + def.Name + "」"
					}
				} else if slot := residentGearSlot(actor.e, def, w.residentItemValue); slot >= 0 &&
					w.residentItemValue(it)-w.residentItemValue(actor.e.inv[slot]) >= 5 && w.canEquip(actor.e, it, slot) == nil {
					useful = " · 换到可立即使用的升级「" + def.Name + "」"
				}
				if useful != "" {
					state.TradeMerit.Points += 2
					tradePoints += 2
					break
				}
			}
		}
	}
	if receipt != "" {
		// v2 (#552): a deal with a human is +5; reversing the same deal again
		// is reneging.
		goods := receipt
		if _, rest, ok := strings.Cut(receipt, "/"); ok && t.aiPet == nil {
			goods = "goods:" + rest
		}
		if tradePoints < 0 {
			state.scoreSnapshot(w.now(), residentScoreEvent{Kind: scoreRenege, Points: residentRenegePenalty})
		} else {
			state.scoreSnapshot(w.now(), residentScoreEvent{Kind: scoreTrade, Points: 5, Peer: residentHumanPeer(p), Item: goods})
		}
	}
	if state.TradeMerit != nil && tradePoints != 0 {
		if tradePoints > 0 && useful == "" {
			tradePoints = 0
		}
		tradePoints = state.settleContribution("经济", receipt, tradePoints, w.now())
		state.TradeMerit.Points = beforePoints + tradePoints
	}
	if w.RecordAIHistory {
		state.History = appendAIMilestone(state.History, aiActorMilestone{At: w.now().Unix(), Kind: "交易",
			Peer: p.name, Points: tradePoints,
			Text: fmt.Sprintf("与 %s 成交 · 付出 %d 种道具和 %d 石币，收到 %d 种道具和 %d 石币%s",
				p.name, len(actor.items), actor.gold, len(player.items), player.gold, useful)})
	}
	state.settleBehaviorScore(w.now())
	raw, err := json.Marshal(state)
	if err != nil {
		return false
	}
	finished := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if orderID != 0 {
			finished <- w.db.CommitCommissionTrade(ctx, orderID, pc.ID, pc.Gold, pc.Items, pc.Pets, profile, string(raw))
			return
		}
		finished <- w.db.CommitAITrade(ctx, pc.ID, pc.Gold, pc.Items, pc.Pets, profile, string(raw))
	}
	if err := <-finished; err != nil {
		w.log.Warn("保存 AI 交易失败", "profile", profile, "error", err)
		return false
	}
	if orderID != 0 {
		actor.e.aiActor.commission.ID = 0
		actor.e.aiActor.commission.State = "completed"
	}
	actor.e.aiActor.history = state.History
	if state.TradeMerit != nil {
		actor.e.aiActor.resident.tradeMerit = *state.TradeMerit
		actor.e.aiActor.resident.contributions = state.Contributions
		actor.e.aiActor.resident.behaviorScore = state.BehaviorScore
		actor.e.aiActor.resident.installScoreBook(state)
	}
	if t.aiPet != nil && t.aiPet.pet.Fused > 0 {
		w.noteResidentFusionEvent(actor.e, fusionEventSold)
	}
	return true
}
