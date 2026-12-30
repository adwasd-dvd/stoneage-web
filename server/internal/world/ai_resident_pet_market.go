package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type residentPetOffer struct {
	commissionID int64
	slot         int
	pet          *Pet
	price        int
}

func measuredResidentGrowth(p *Pet) bool {
	return p != nil && p.Born != nil && p.Level-petGrowthStartLevel(p) >= 5
}

func (w *World) residentPetRoleValue(e *entity, p *Pet) int {
	return w.scoreResidentPetRole(e, p, false)
}

func (w *World) scoreResidentPetRole(e *entity, p *Pet, forBattle bool) int {
	return w.scoreResidentPet(e, p, forBattle, true)
}

func (w *World) scoreResidentPet(e *entity, p *Pet, forBattle, includeGrowth bool) int {
	s, _ := w.petDerive(p)
	attack, defense, speed, hp, future := 6, 3, 4, 1, 1
	switch {
	case e.char.Trans >= transMax && e.char.Level >= 100:
		attack, defense, speed, hp, future = 5, 4, 7, 1, 3
	case e.char.Level >= 30 || e.char.Trans > 0:
		attack, defense, speed, hp, future = 4, 6, 2, 2, 2
	}
	if e.aiActor != nil && e.aiActor.resident != nil {
		switch e.aiActor.resident.disposition.Style {
		case "养宠":
			future += 2
		case "冲级":
			attack += 2
		case "结伴":
			defense++
		}
	}
	value := attack*s.Atk + defense*s.Def + speed*s.Quick + hp*s.HP
	// Only battle ranking can use a forecast. Non-combat choices such as
	// stall prices and surplus selection still require measured growth.
	if measured := measuredResidentGrowth(p); includeGrowth && (measured || forBattle && p.GetLevel > 0) {
		ext := w.petExt(p)
		growth, divisor := ext.Real, 25
		if !measured {
			// Without five observed levels (including old saves without Born), use half weight.
			growth, divisor = ext.Grow, 50
		}
		if len(growth) == 4 {
			projection := future * (attack*growth[0] + defense*growth[1] + speed*growth[2] + hp*growth[3]) / divisor
			if forBattle {
				// Growth can break ties between usable pets, but does not
				// make actual power and staying alive redundant today.
				projection = min(projection, value/6)
			}
			value += projection
		}
	}
	if future > 1 && w.game.Battle != nil {
		for _, id := range p.Skills {
			if skill := w.game.Battle.Skills[id]; skill != nil &&
				(skill.Func == "PETSKILL_Guardian" || skill.Func == "PETSKILL_Refresh") {
				value += 15 * future
				break
			}
		}
	}
	if care := w.residentPetHealPower(p); care > 0 {
		value += min(value/5, care/2)
	}
	return value
}

func (w *World) residentPetRoleUsable(e *entity, p *Pet) int {
	return w.residentPetRoleValue(e, p) * (50 + w.petLoyalty(e, p)/2) / 100
}

func (w *World) residentPetSaleProtected(e *entity, slot int) bool {
	return w.residentPetSlotProtected(e, slot) || e.pets.Pets[slot].Owner != e.char.ID
}

// Active hand-ins remain unavailable to both the market and guard preparation.
// Other sale exclusions (such as a named starter) do not forbid combat.
func (w *World) residentPetQuestReserved(e *entity, slot int) bool {
	if p := e.pets.Pets[slot]; isResident(e) && p != nil && p.TempNo == 946 && e.eventNow(116) && !e.eventDone(116) {
		return true
	}
	if p := e.pets.Pets[slot]; isResident(e) && p != nil && p.KugaRecipient != 0 && p.KugaRecipient == e.char.ID && ((p.TempNo == 913 && !e.eventDone(99)) || (p.TempNo == 914 && !e.eventDone(102))) {
		return true
	}
	// Keep both pairs through practice and until the collector's last
	// exchange. This guard is also used for fusion and storage candidates.
	if p := e.pets.Pets[slot]; isResident(e) && katanProspect(p) && e.eventNow(35) && !e.eventDone(35) {
		return true
	}
	if p := e.pets.Pets[slot]; isResident(e) && p != nil && p.TempNo == 558 && w.hasItem(e, 2596) {
		return true
	}
	if isResident(e) && e.eventNow(15) && e.pets.Pets[slot] != nil && e.pets.Pets[slot].TempNo == 74 {
		return true
	}
	if isResident(e) && e.eventNow(16) && e.pets.Pets[slot] != nil && e.pets.Pets[slot].TempNo == 191 {
		return true
	}
	return false
}

func (w *World) residentPetSlotProtected(e *entity, slot int) bool {
	if w.residentPetQuestReserved(e, slot) {
		return true
	}
	p := e.pets.Pets[slot]
	if w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) &&
		(p == e.aiActor.mmTarget || e.aiActor.mmBinding.matches(p)) {
		return true
	}
	return p == nil || p.incubating() || p.CommissionID != 0 || slot == 0 || slot == e.pets.Battle || slot == e.pets.Ride ||
		e.pets.Standby&(1<<slot) != 0 || p.HP <= 0 || p.Away || p.Guard ||
		p.EventPet || p.MailItem != nil || len(p.Items) != 0 || p.FreeName != "" ||
		strings.HasPrefix(p.Name, "*") || p.LimitLevel > 0 || p.TempNo == transPetRebel || p.TempNo == transPetRebl2 ||
		p.TempNo == transSixPet || slices.Contains(transGuardians[:], p.TempNo) ||
		slices.Contains(transElderPets, p.TempNo)
}

func (w *World) residentPetSurplus(e *entity, slot int) bool {
	if w.residentPetSaleProtected(e, slot) {
		return false
	}
	p := e.pets.Pets[slot]
	if !measuredResidentGrowth(p) {
		return w.residentSpareCatch(e, slot)
	}
	if p.Rare > 0 && e.char.Trans >= transMax && e.char.Level >= 100 && e.aiActor.resident.index%4 == 0 {
		best := slot
		for i, other := range e.pets.Pets {
			if other != nil && (other.Rare > e.pets.Pets[best].Rare ||
				other.Rare == e.pets.Pets[best].Rare && i < best) {
				best = i
			}
		}
		if best == slot {
			return false
		}
	}
	compatibleMount := w.game.Ride != nil && w.mountSprite(e, w.petSprite(p)) != 0
	keepMount, comparable := !compatibleMount, 0
	roleValue, usable := w.residentPetRoleValue(e, p), w.residentPetRoleUsable(e, p)
	growth := w.petExt(p)
	prospective := p.GetLevel == 1 && p.Level < 25 && len(growth.Real) == 4 && len(growth.Grow) == 4 &&
		visiblePetGrowthValue(growth.Real)*100 >= visiblePetGrowthValue(growth.Grow)*105
	hasGrowthBackup := !prospective
	for i, other := range e.pets.Pets {
		if i == slot || other == nil || other.Away || other.HP <= 0 || other.Guard || other.EventPet || i == e.pets.Ride {
			continue
		}
		if w.residentPetRoleUsable(e, other) >= usable &&
			(!measuredResidentGrowth(other) || w.residentPetRoleValue(e, other) >= roleValue) {
			comparable++
		}
		// Keep the sale safeguard: having a reborn mount does not authorize selling a backup.
		if compatibleMount && other.Trans == 0 && w.mountSprite(e, w.petSprite(other)) != 0 &&
			w.residentPetRoleValue(e, other) >= roleValue {
			keepMount = true
		}
		if prospective && measuredResidentGrowth(other) {
			ext := w.petExt(other)
			if len(ext.Real) == 4 && visiblePetGrowthValue(ext.Real) >= visiblePetGrowthValue(growth.Real) {
				hasGrowthBackup = true
			}
		}
	}
	return comparable > 0 && hasGrowthBackup && (keepMount || e.pets.Ride >= 0)
}

func (w *World) residentPetMarketOffer(e *entity) *residentPetOffer {
	return w.selectResidentPetOffer(e, false)
}

func (w *World) selectResidentPetOffer(e *entity, commission bool) *residentPetOffer {
	for slot, p := range e.pets.Pets {
		if !w.residentPetSurplus(e, slot) {
			continue
		}
		// The first commission reward has a verified release template and client animation.
		if commission && (!measuredResidentGrowth(p) || p.TempNo != 1 || p.Sprite != 100250) {
			continue
		}
		// Price includes documented growth, training already done, and the
		// local shop's cash alternative when it exists.
		price := 60 + 18*max(0, p.Level-p.GetLevel) + w.residentPetRoleValue(e, p)/3
		if shop := w.residentPetBuyer(e, e.aiActor.resident.circuit.petShopFloor, slot, false); shop != nil {
			price = max(price, w.petSellCost(e, shop, p)*11/10)
		}
		if !measuredResidentGrowth(p) {
			// At least the existing full asking price of a capture commission.
			price = max(price, 250)
		}
		price = min(maxGold(0)/2, (price+9)/10*10)
		return &residentPetOffer{slot: slot, pet: p, price: price}
	}
	return nil
}

func (w *World) requestResidentPetTrade(player *entity, name string) {
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || player.busy() || player.party != nil {
		w.sysMsg(player, "请在空闲时靠近出售宠物的居民。", colorYellow)
		return
	}
	for _, seller := range w.floors[player.floor] {
		if seller.name != name || seller.aiActor == nil || seller.aiActor.resident == nil ||
			seller.hidden() || seller.busy() || seller.fs&fsTrade == 0 || chebyshev(player, seller) > 1 ||
			!aiTradePartners(player, seller) {
			continue
		}
		offer := w.residentPetMarketOffer(seller)
		if offer == nil {
			w.sysMsg(player, seller.name+"目前没有已经试养并愿意出售的余宠。", colorYellow)
			return
		}
		w.openTradeWithOffer(player, seller, offer)
		return
	}
	w.sysMsg(player, "请站到要交易的居民身边，输入 /pettrade 居民名。", colorYellow)
}

func (w *World) residentPetPaymentValue(buyer, seller *tradeSide) (int, bool) {
	if len(buyer.pets) != 0 || !tradeIntact(buyer) {
		return 0, false
	}
	value := buyer.gold
	units := 0
	for _, check := range buyer.items {
		item := buyer.e.inv[check[0]]
		def := w.aiTradeItem(buyer.e, check[0])
		if def == nil || def.DropAtLogout || def.Level > seller.e.char.Level && seller.e.char.Trans == 0 {
			return 0, false
		}
		needed := def.ID == 11881 || def.ID == 11841 || isBattleRecovery(def) ||
			isEnergyRecovery(def) && w.residentHasHealingSpirit(seller.e)
		if slot := residentGearSlot(seller.e, def, w.residentItemValue); slot >= 0 &&
			w.canEquip(seller.e, item, slot) == nil && w.residentItemValue(item) >= w.residentItemValue(seller.e.inv[slot])+5 {
			needed = true
		}
		units += check[1]
		if !needed || units > 6 {
			return 0, false
		}
		value += max(1, def.Cost/2) * check[1]
	}
	return value, true
}

func (w *World) residentPetTradeValid(t *trade, buyer, seller *tradeSide) bool {
	o := t.aiPet
	if o != nil && o.commissionID != 0 {
		c := seller.e.aiActor.commission
		payment := len(buyer.items) == 0 && buyer.gold == c.Gold && c.Kind == "capture"
		if c.Kind == "request" && buyer.gold == 0 && len(buyer.items) == 1 && buyer.items[0][1] == 1 {
			def := w.aiTradeItem(buyer.e, buyer.items[0][0])
			payment = def != nil && def.ID == c.Target
		}
		return payment && c.ID == o.commissionID && c.State == "ready" && c.Player == buyer.e.char.ID &&
			len(seller.pets) == 1 && seller.pets[0] == o.slot && seller.e.pets.Pets[o.slot] == o.pet && o.pet.CommissionID == c.ID &&
			len(buyer.pets) == 0 && len(seller.items) == 0 && seller.gold == 0
	}
	if o == nil || len(seller.pets) != 1 || seller.pets[0] != o.slot || len(seller.items) != 0 || seller.gold != 0 ||
		seller.e.pets.Pets[o.slot] != o.pet || !w.residentPetSurplus(seller.e, o.slot) || !tradeIntact(seller) {
		return false
	}
	value, ok := w.residentPetPaymentValue(buyer, seller)
	if len(buyer.items) == 0 {
		return ok && value == o.price
	}
	return ok && value >= o.price && value <= o.price+max(10, o.price/10)
}

func (w *World) tellResidentPetOffer(player *entity, actor *tradeSide, o *residentPetOffer) {
	if o.commissionID != 0 {
		if c := actor.e.aiActor.commission; c.Kind == "request" && w.game.Items[c.Target] != nil {
			w.sysMsg(player, "请放入一件"+w.game.Items[c.Target].Name+"，即可换取约好的宠物。", colorYellow)
			return
		}
		w.sysMsg(player, fmt.Sprintf("这就是约好的%s，交货价%d石币。", o.pet.displayName(), o.price), colorYellow)
		return
	}
	w.sysMsg(player, fmt.Sprintf("%s：这只%s Lv.%d，报价 %d 石币。合适的升级装备、常用回复品或合成材料可按半价抵扣，最多六件。",
		actor.e.name, o.pet.displayName(), o.pet.Level, o.price), colorYellow)
}

func (w *World) stepResidentPetMarket(seller *entity) bool {
	r, now := seller.aiActor.resident, w.now()
	if seller.floor != r.circuit.villageFloor || seller.party != nil || r.returning || r.script != nil ||
		now.Before(r.nextPetMarket) || seller.fs&fsTrade == 0 {
		return false
	}
	r.nextPetMarket = now.Add(3 * time.Minute)
	o := w.residentPetMarketOffer(seller)
	if o == nil {
		return false
	}
	var buyer *entity
	for _, other := range w.floors[seller.floor] {
		if other == seller || other.kind != "player" || other.hidden() || other.busy() ||
			other.party != nil || other.fs&fsTrade == 0 || chebyshev(other, seller) > 2 {
			continue
		}
		if other.aiActor == nil {
			if !now.Before(w.aiActors.nextPublicResidentChat) {
				w.aiActors.nextPublicResidentChat = now.Add(75 * time.Second)
				text := fmt.Sprintf("%s Lv.%d，%d 石币或换补给。靠近我可用 /pettrade %s 看宠。",
					o.pet.displayName(), o.pet.Level, o.price, seller.name)
				if seller.aiActor.commission.ID == 0 && other.residentConversation.until.Before(now) {
					if q := w.residentRequestTerms(seller); q != nil {
						text = fmt.Sprintf("%s，能帮我找一件%s吗？我愿意拿%s（%d级）交换。答应的话，靠近我说「接下委托」。", other.name, w.game.Items[q.item].Name, q.offer.pet.displayName(), q.offer.pet.Level)
						other.residentConversation = nearbyResidentConversation{actor: seller, until: now.Add(90 * time.Second), request: q}
					}
				}
				w.chatLocked(seller.id, "near", text, 0, 4)
				w.recordResidentMessage(seller, nil, "公开喊话", text)
			}
			return false
		}
		if chebyshev(other, seller) > 1 || !w.residentPetWorthBuying(other, o) {
			continue
		}
		if buyer == nil || w.residentDiscretionaryGold(other) > w.residentDiscretionaryGold(buyer) ||
			w.residentDiscretionaryGold(other) == w.residentDiscretionaryGold(buyer) && other.id < buyer.id {
			buyer = other
		}
	}
	if buyer == nil {
		return false
	}
	if !w.tradeResidentPetOffer(buyer, seller, o) {
		return false
	}
	seller.aiActor.goal, buyer.aiActor.goal = "售出闲置宠物", "买到更合适的战宠"
	return true
}

func (w *World) residentPetWorthBuying(e *entity, offer *residentPetOffer) bool {
	return w.residentPetPurchaseBlock(e, offer) == ""
}

func (w *World) residentPetPurchaseBlock(e *entity, offer *residentPetOffer) string {
	r := e.aiActor.resident
	fusion := r != nil && w.residentFusionWantsParent(e, offer.pet)
	switch {
	case r == nil || r.returning || r.script != nil || e.aiActor.owner != nil:
		return "角色正在返程、执行脚本或跟队"
	case w.rescueNeedsLastSlot(e):
		return "留出最后一个宠位领取龙王奖励"
	case w.shinzoNeedsLastSlot(e):
		return "留出最后一个宠位领取玛蕾菲雅"
	case !w.residentPetBufferAllows(e) && !(fusion && e.pets.freeCount() >= 1 && e.pets.Following == nil):
		return "自动买宠后须保留两格空位"
	case w.residentDiscretionaryGold(e) < offer.price:
		return "预留补给与债务后石币不足"
	case !w.canCareForPet(e, offer.pet):
		return "未满足原生照顾宠物条件"
	}
	if fusion {
		// A fusion parent is worth the egg it makes, not its battle power (#584).
		return ""
	}
	best := 0
	var prospects []*Pet
	for i, pet := range e.pets.Pets {
		if pet != nil && i != e.pets.Ride && !pet.Away && !pet.EventPet && !pet.Guard {
			best = max(best, w.scoreResidentPet(e, pet, false, false))
			prospects = append(prospects, pet)
		}
	}
	value := w.scoreResidentPet(e, offer.pet, false, false)
	priceLimit := 100 + 15*offer.pet.Level
	if value > best && value*100 >= best*120 {
		// Keep the existing premium for measured growth once the pet
		// already qualifies by current power. Template growth carries no premium.
		bestMeasured := 0
		for _, pet := range prospects {
			bestMeasured = max(bestMeasured, w.scoreResidentPet(e, pet, false, measuredResidentGrowth(pet)))
		}
		measured := w.scoreResidentPet(e, offer.pet, false, measuredResidentGrowth(offer.pet))
		priceLimit += 2 * max(0, measured-bestMeasured)
	} else if !w.residentPetInvestmentUpgrade(offer.pet, prospects) {
		return "当前战力和同等级成长预测都未达到采购收益门槛"
	}
	if offer.price > priceLimit {
		return "摊价超过可用战力或培养预算的报价"
	}
	return ""
}

func (w *World) residentPetInvestmentUpgrade(pet *Pet, owned []*Pet) bool {
	forecast := w.residentPetForecast(pet)
	if !forecast.measured || len(owned) == 0 {
		return false
	}
	for _, other := range owned {
		current := w.residentPetForecast(other)
		candidateAt, currentAt := forecast.At140, current.At140
		if candidateAt == nil || currentAt == nil || candidateAt.Level != MaxLevel || currentAt.Level != MaxLevel {
			candidateAt, currentAt = forecast.At120, current.At120
			if candidateAt == nil || currentAt == nil || candidateAt.Level != 120 || currentAt.Level != 120 {
				return false
			}
		}
		candidateValue, currentValue := candidateAt.trainingValue(), currentAt.trainingValue()
		if candidateValue <= currentValue || candidateValue*100 < currentValue*residentPetInvestmentPercent {
			return false
		}
	}
	return true
}

func (w *World) persistResidentPetTrade(t *trade, buyer, seller *tradeSide, buyerInv, sellerInv *inventory, buyerBag, sellerBag *petBag) bool {
	if buyer.e.floor != seller.e.floor || chebyshev(buyer.e, seller.e) > 1 || !aiTradePartners(buyer.e, seller.e) ||
		!w.residentPetWorthBuying(buyer.e, t.aiPet) || !w.residentPetTradeValid(t, buyer, seller) {
		return false
	}
	quote := t.aiPet
	sides := []*tradeSide{buyer, seller}
	inventories := []*inventory{buyerInv, sellerInv}
	bags := []*petBag{buyerBag, sellerBag}
	snapshots := make([]aiActorSave, 2)
	raw := make([]string, 2)
	for i, side := range sides {
		other := sides[1-i]
		e := side.e
		c := e.char
		c.Gold, c.Items, c.Pets = c.Gold+other.gold-side.gold, inventories[i].String(), bags[i].String()
		c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
		s := w.aiActorSnapshotWithPets(e, c, bags[i])
		points := 0
		if quote.price == 0 {
			if w.RecordAIHistory {
				action := "收到"
				if i == 1 {
					action = "赠出"
				}
				s.History = appendAIMilestone(s.History, aiActorMilestone{At: w.now().Unix(), Kind: "赠送", Peer: other.e.name,
					Text: fmt.Sprintf("%s闲置幼宠「%s」Lv.%d", action, quote.pet.displayName(), quote.pet.Level)})
			}
		} else {
			action := "买入"
			if i == 1 {
				action = "售出"
			}
			s.scoreSnapshot(w.now(), residentScoreEvent{Kind: scoreTrade, Points: 3, Peer: other.e.aiActor.key,
				Item: fmt.Sprintf("pet:%d/%v", quote.pet.TempNo, quote.pet.Born)})
			if s.TradeMerit != nil {
				receipt := fmt.Sprintf("pet:%d/%v", quote.pet.TempNo, quote.pet.Born)
				points = s.settleContribution("经济", receipt, 3, w.now())
				s.TradeMerit.Points += points
				s.rememberResidentExchange(other.e.aiActor.key, w.now())
			}
			if w.RecordAIHistory {
				s.History = appendAIMilestone(s.History, aiActorMilestone{At: w.now().Unix(), Kind: "交易", Peer: other.e.name, Points: points,
					Text: fmt.Sprintf("%s闲置宠物「%s」Lv.%d，成交 %d 石币", action, quote.pet.displayName(), quote.pet.Level, quote.price)})
			}
		}
		s.settleBehaviorScore(w.now())
		data, err := json.Marshal(s)
		if err != nil {
			return false
		}
		snapshots[i], raw[i] = s, string(data)
	}
	buyerKey, sellerKey := buyer.e.aiActor.key, seller.e.aiActor.key
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		done <- w.db.CommitResidentExchange(ctx, buyerKey, raw[0], sellerKey, raw[1])
	}
	if err := <-done; err != nil {
		w.log.Warn("保存居民宠物交易失败", "error", err)
		return false
	}
	for i, side := range sides {
		p := side.e.aiActor
		p.history = snapshots[i].History
		if merit := snapshots[i].TradeMerit; merit != nil {
			p.resident.tradeMerit = *merit
		}
		p.resident.contacts, p.resident.contributions = snapshots[i].Contacts, snapshots[i].Contributions
		p.resident.installScoreBook(snapshots[i])
		p.resident.behaviorScore = snapshots[i].BehaviorScore
	}
	if quote.pet.Fused > 0 {
		w.noteResidentFusionEvent(seller.e, fusionEventSold)
	}
	return true
}
