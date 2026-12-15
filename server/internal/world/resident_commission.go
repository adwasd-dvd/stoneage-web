package world

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sa/server/internal/store"
)

// A quote belongs only to the current visitor and their current conversation partner.
func (w *World) residentCommissionReply(player, actor *entity, conversation *nearbyResidentConversation, text string) string {
	text = strings.TrimSpace(text)
	switch text {
	case "有活干吗", "有什么需要帮忙的吗":
		conversation.request = nil
		conversation.quoteGold = 0
		if actor.aiActor.commission.ID != 0 {
			return "手里的委托还没交付，等我忙完再来。"
		}
		q := w.residentRequestTerms(actor)
		if q == nil {
			return "眼下没有想拿宠物交换的补给。"
		}
		conversation.request = q
		return fmt.Sprintf("我需要一件%s。你帮我找来，我拿自己养的%s（%d级）交换。愿意就说「接下委托」。", w.game.Items[q.item].Name, q.offer.pet.displayName(), q.offer.pet.Level)
	case "接下委托":
		q := conversation.request
		if q == nil {
			return ""
		}
		if chebyshev(player, actor) > 1 {
			return "靠近点，咱们当面约好。"
		}
		offer := q.offer
		if actor.pets.Pets[offer.slot] != offer.pet || !w.residentPetSurplus(actor, offer.slot) {
			conversation.request = nil
			return "这只宠现在交付不了，先别替我找。"
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		c := store.Commission{Player: player.char.ID, Resident: actor.aiActor.key, Kind: "request", Target: q.item}
		id, err := w.db.AcceptCommission(ctx, c)
		if err != nil {
			return "这笔委托现在没法接下。"
		}
		c.ID, c.State = id, "accepted"
		actor.aiActor.commission = c
		offer.pet.CommissionID = id
		conversation.request = nil
		card := w.offerResidentCard(player, actor)
		w.saveAIActor(actor)
		return fmt.Sprintf("我把%s留给你了。带一件%s来换吧。%s", offer.pet.displayName(), w.game.Items[q.item].Name, card)
	case "约见":
		return w.arrangeCommissionMeeting(player, actor)
	case "交货", "领取委托":
		c := actor.aiActor.commission
		if c.Player != player.char.ID || c.ID == 0 || c.State != "ready" {
			return "我这里还没有给你备好的货。"
		}
		if player.busy() || actor.busy() || player.fs&fsTrade == 0 || !aiTradePartners(player, actor) || actor.floor != player.floor || chebyshev(actor, player) > 1 {
			return "靠近我，离队并开启交易后再来领取。"
		}
		for slot, pet := range actor.pets.Pets {
			if pet != nil && pet.CommissionID == c.ID {
				w.openTradeWithOffer(player, actor, &residentPetOffer{commissionID: c.ID, slot: slot, pet: pet, price: c.Gold})
				return "咱们当面验货。"
			}
		}
		return "我得先核对一下这笔委托的宠物。"
	case "查询委托", "取消委托":
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		order, err := w.db.ActiveCommission(ctx, actor.aiActor.key)
		if err != nil {
			return "我暂时查不到记录，等会儿再问我。"
		}
		if order.ID == 0 || order.Player != player.char.ID {
			return "我这里没有你的委托。"
		}
		if text == "查询委托" {
			if order.Kind == "request" && w.game.Items[order.Target] != nil {
				return fmt.Sprintf("我等你带一件%s来换宠。", w.game.Items[order.Target].Name)
			}
			if order.State == "ready" {
				return fmt.Sprintf("你的委托已备好，约定交货价是%d石币。", order.Gold)
			}
			return "你的委托还在进行，交货时再付钱。"
		}
		changed, err := w.db.AdvanceCommission(ctx, order.ID, order.State, "cancelled")
		if err != nil {
			w.log.Warn("取消居民委托存档失败", "order", order.ID, "error", err)
			return "暂时没能取消委托，请稍后再试。"
		}
		if !changed {
			return "委托状态有变，再查一下吧。"
		}
		actor.aiActor.commission = store.Commission{}
		for _, pet := range actor.pets.Pets {
			if pet != nil && pet.CommissionID == order.ID {
				pet.CommissionID = 0
			}
		}
		w.saveAIActor(actor)
		return "这笔委托取消了，没有收取石币。"

	case "帮我抓乌力", "帮我抓一只乌力":
		conversation.request = nil
		conversation.quoteGold = 250
		return "一只乌力，交货时收250石币。愿意就说「成交」，也可以还价。"
	case "便宜点", "能便宜点吗":
		if conversation.quoteGold == 0 {
			return ""
		}
		conversation.quoteGold = 200
		return "最低200石币，拿到宠再付。合适就说「成交」。"
	case "算了":
		if conversation.quoteGold == 0 && conversation.request == nil {
			return ""
		}
		conversation.request = nil
		conversation.quoteGold = 0
		return "好，这次先不接。"
	case "成交":
		if conversation.quoteGold == 0 {
			return ""
		}
		if chebyshev(player, actor) > 1 {
			return "走到我旁边，我们把条件定下来。"
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		terms := store.Commission{Player: player.char.ID, Resident: actor.aiActor.key, Kind: "capture", Target: 1, Gold: conversation.quoteGold}
		id, err := w.db.AcceptCommission(ctx, terms)
		if err != nil {
			active, readErr := w.db.ActiveCommission(ctx, terms.Resident)
			if readErr == nil && active.ID != 0 {
				conversation.quoteGold = 0
				if active.Player == terms.Player {
					return "你的上一笔委托还在我这里。"
				}
				return "我手里还有一笔委托，做完再接。"
			}
			return "这笔委托没记下来，稍后再试。"
		}
		terms.ID, terms.State = id, "accepted"
		actor.aiActor.commission = terms
		conversation.quoteGold = 0
		return fmt.Sprintf("说定了，一只乌力，交货时收%d石币。%s", terms.Gold, w.offerResidentCard(player, actor))
	}
	return ""
}

func (b *petBag) hasCommissionPet(id int64) bool {
	if id == 0 {
		return false
	}
	for _, p := range b.Pets {
		if p != nil && p.CommissionID == id {
			return true
		}
	}
	return false
}

// Appointments expire independently of the paid-on-delivery agreement.
type commissionMeeting struct {
	order int64
	floor int
	at    aiWaypoint
	until time.Time
}

func (w *World) arrangeCommissionMeeting(player, actor *entity) string {
	c := actor.aiActor.commission
	if c.ID == 0 || c.Player != player.char.ID || c.State != "ready" {
		return "我这里还没有给你备好的货。"
	}
	// A shared walk runs ahead of the meeting controller and may leave
	// this map on its next step. A parked walk has released the actor.
	if actor.busy() || actor.party != nil || actor.assistTask != nil {
		return "我暂时走不开，稍后再约吧。"
	}
	at := aiWaypoint{x: actor.x, y: actor.y, radius: 1}
	place := fmt.Sprintf("地图%d", actor.floor)
	if f := w.game.Floors[actor.floor]; f != nil && f.Name != "" {
		place = f.Name
	}
	if actor.floor == fishingVillage {
		at = aiWaypoint{x: 70, y: 64, radius: 1}
		place = "渔村练级传送员旁"
	}
	actor.aiActor.meeting = &commissionMeeting{order: c.ID, floor: actor.floor, at: at, until: w.now().Add(10 * time.Minute)}
	return fmt.Sprintf("来%s（%d，%d）找我，我等十分钟。开启交易，到了我就把货给你看。错过了可以再约。", place, at.x, at.y)
}

func (w *World) stepCommissionMeeting(actor *entity) bool {
	p := actor.aiActor
	m := p.meeting
	if m == nil {
		return false
	}
	if p.commission.ID != m.order || p.commission.State != "ready" || m.floor != actor.floor || !w.now().Before(m.until) {
		p.meeting = nil
		return false
	}
	if actor.busy() || actor.party != nil {
		return false
	}
	player := w.players[int(p.commission.Player)]
	if !m.at.reached(actor.x, actor.y) {
		w.walkAIResident(actor, m.at)
		return true
	}
	if player != nil && player.floor == actor.floor && m.at.reached(player.x, player.y) && !player.busy() && player.party == nil && player.fs&fsTrade != 0 {
		if chebyshev(actor, player) > 1 {
			w.walkAIResident(actor, aiWaypoint{x: player.x, y: player.y, radius: 1})
			return true
		}
		w.residentCommissionReply(player, actor, nil, "交货")
		p.meeting = nil
	}
	return true
}

type residentRequestQuote struct {
	item  int
	offer *residentPetOffer
}

func (w *World) residentRequestTerms(actor *entity) *residentRequestQuote {
	r := actor.aiActor.resident
	if r == nil {
		return nil
	}
	for _, energy := range []bool{true, false} {
		floor := r.circuit.gearShopFloor
		if energy {
			floor = r.circuit.clinicFloor
		}
		purchase := w.residentSupplyAt(actor, floor, energy)
		if purchase.good.def == nil {
			continue
		}
		offer := w.selectResidentPetOffer(actor, true)
		// The resident accepts a lower shop price because the player sources a needed good.
		if offer != nil && purchase.good.price*10 >= offer.price*7 {
			return &residentRequestQuote{item: purchase.good.def.ID, offer: offer}
		}
	}
	return nil
}

// commissionHuntOpen reports an accepted capture commission the resident
// is fit to pursue now.
func (w *World) commissionHuntOpen(actor *entity) bool {
	c, r := actor.aiActor.commission, actor.aiActor.resident
	if c.Kind != "capture" || c.State != "accepted" || actor.pets.hasCommissionPet(c.ID) || actor.busy() || actor.party != nil || r.returning || r.script != nil || actor.pets.freeCount() < residentCaptureMinimumSlots(r) || w.Rules.EncounterRate <= 0 || w.game.Battle == nil {
		return false
	}
	maxHP, _ := w.maxHPMP(actor)
	return actor.char.HP < 0 || actor.char.HP*2 >= maxHP
}

// commissionHuntAdvances reports an accepted capture commission whose
// meadow area outside the village gate offers the target now, so a walk out
// for it is not a trip to an empty map (#647).
func (w *World) commissionHuntAdvances(actor *entity) bool {
	if !w.commissionHuntOpen(actor) {
		return false
	}
	area := w.game.Battle.AreaAt(fishingOutskirts, residentCommissionHuntAnchor.x, residentCommissionHuntAnchor.y)
	return area != nil && w.residentAreaOffersCapture(actor, *area, actor.aiActor.commission.Target, false) && w.residentCaptureAreaReady(actor, *area)
}

var residentCommissionHuntAnchor = aiWaypoint{x: 145, y: 632, radius: 1}

// Reach the fishing meadow through the village gate and roll ordinary walking encounters.
func (w *World) stepCommissionHunt(actor *entity) bool {
	c, r := actor.aiActor.commission, actor.aiActor.resident
	if !w.commissionHuntOpen(actor) {
		return false
	}
	if actor.floor == fishingVillage {
		w.walkAIResident(actor, w.fishingResidentCircuit().leaveVillage[r.doorOffset])
		return true
	}
	if actor.floor != fishingOutskirts {
		return false
	}
	if here := w.game.Battle.AreaAt(actor.floor, actor.x, actor.y); here != nil && w.residentAreaOffersCapture(actor, *here, c.Target, false) && w.residentCaptureAreaReady(actor, *here) {
		return w.walkResidentEncounterArea(actor, aiWaypoint{x: actor.x, y: actor.y}, here.Index)
	}
	anchor := residentCommissionHuntAnchor
	area := w.game.Battle.AreaAt(actor.floor, anchor.x, anchor.y)
	if area == nil || !w.residentAreaOffersCapture(actor, *area, c.Target, false) || !w.residentCaptureAreaReady(actor, *area) {
		return false
	}
	w.walkAIResident(actor, anchor)
	return true
}
