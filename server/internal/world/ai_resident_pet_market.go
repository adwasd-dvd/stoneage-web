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
	return p != nil && p.Born != nil && p.Level-max(1, p.GetLevel) >= 5
}

func (w *World) residentPetRoleValue(e *entity, p *Pet) int {
	return w.scoreResidentPetRole(e, p, false)
}

func (w *World) scoreResidentPetRole(e *entity, p *Pet, forBattle bool) int {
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
	if measuredResidentGrowth(p) {
		if growth := w.petExt(p).Real; len(growth) == 4 {
			projection := future * (attack*growth[0] + defense*growth[1] + speed*growth[2] + hp*growth[3]) / 25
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
	p := e.pets.Pets[slot]
	return p == nil || p.CommissionID != 0 || slot == 0 || slot == e.pets.Battle || slot == e.pets.Ride ||
		e.pets.Standby&(1<<slot) != 0 || p.Owner != e.char.ID || p.HP <= 0 || p.Away || p.Guard ||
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
		return false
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
	compatibleMount := w.game.Ride != nil && w.mountSprite(e, p.Sprite) != 0 && p.Trans == 0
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
		if compatibleMount && other.Trans == 0 && w.mountSprite(e, other.Sprite) != 0 &&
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
		if commission && (p.TempNo != 1 || p.Sprite != 100250) {
			continue
		}
		// Price includes documented growth, training already done, and the
		// local shop's cash alternative when it exists.
		price := 60 + 18*max(0, p.Level-p.GetLevel) + w.residentPetRoleValue(e, p)/3
		if shop := w.residentPetBuyer(e, e.aiActor.resident.circuit.petShopFloor, slot, false); shop != nil {
			price = max(price, w.petSellCost(e, shop, p)*11/10)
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
	w.sysMsg(player, fmt.Sprintf("%s：这只%s Lv.%d已试养，报价 %d 石币。合适的升级装备、常用回复品或合成材料可按半价抵扣，最多六件。",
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
				text := fmt.Sprintf("试养过的%s Lv.%d，%d 石币或换补给。靠近我可用 /pettrade %s 看宠。",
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
	t := &trade{aiPet: o, sides: [2]*tradeSide{{e: buyer}, {e: seller}}}
	a, b := t.sides[0], t.sides[1]
	if !w.tradePut(a, b, "gold", 0, o.price) || !w.tradePut(b, a, "pet", o.slot, 0) || !w.tradeSwap(t) {
		return false
	}
	seller.aiActor.goal, buyer.aiActor.goal = "售出试养宠物", "买到更合适的战宠"
	w.sendInventory(seller)
	w.sendInventory(buyer)
	w.petsChanged(seller)
	w.petsChanged(buyer)
	return true
}

func (w *World) residentPetWorthBuying(e *entity, offer *residentPetOffer) bool {
	r := e.aiActor.resident
	free := e.pets.freeCount()
	if r == nil || r.returning || r.script != nil || e.aiActor.owner != nil || free == 0 ||
		w.residentDiscretionaryGold(e) < offer.price || e.char.Trans == 0 && offer.pet.Level > e.char.Level+20 {
		return false
	}
	if free == 1 {
		return w.residentLastSlotBattlePetUpgrade(e, offer) || w.residentPetPurchaseOpensTraining(e, offer)
	}
	best := 0
	for i, pet := range e.pets.Pets {
		if pet != nil && i != e.pets.Ride && !pet.Away && !pet.EventPet && !pet.Guard {
			best = max(best, w.residentPetRoleValue(e, pet))
		}
	}
	value := w.residentPetRoleValue(e, offer.pet)
	return value*100 >= best*120 && value > best &&
		offer.price <= 100+2*(value-best)+15*offer.pet.Level ||
		w.residentPetPurchaseOpensTraining(e, offer)
}

// A ready battle pet can justify a purchase when it solves a verified route problem.
// Forecast with the transferred pet and the balance after payment.
func (w *World) residentPetPurchaseOpensTraining(e *entity, offer *residentPetOffer) bool {
	r, pet := e.aiActor.resident, offer.pet
	if !r.training.gateLayover || e.floor != r.circuit.villageFloor || e.party != nil ||
		pet.HP*4 < w.petMaxHP(pet)*3 || pet.Level*2 < e.char.Level {
		return false
	}
	exit := r.circuit.leaveVillage[r.doorOffset]
	landing, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
	if !ok || landing.ToFloor != fishingOutskirts {
		return false
	}
	probe := *e
	probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
	if _, ready := w.residentNativeTrainingDestination(&probe); ready ||
		w.residentWalkingTrainingRoute(&probe, false, false) != nil {
		return false
	}
	best := 0
	for slot, owned := range e.pets.Pets {
		if w.residentBattlePetAvailable(e, slot) {
			best = max(best, w.residentBattlePetValue(e, owned))
		}
	}
	bag := *e.pets
	slot := bag.free()
	giveTradePets(&bag, e.char.ID, []*Pet{pet})
	bag.Battle, probe.pets = slot, &bag
	probe.char.Gold -= offer.price
	if !w.residentBattlePetAvailable(&probe, slot) {
		return false
	}
	value := w.residentBattlePetValue(&probe, bag.Pets[slot])
	if value <= best || value*100 < best*115 || offer.price > 100+2*(value-best)+15*pet.Level {
		return false
	}
	_, ready := w.residentNativeTrainingDestination(&probe)
	return ready
}

// Spend the final slot on a ready battle upgrade. Keep it open for other
// acquisitions when a new pet would still need to grow into the role.
func (w *World) residentLastSlotBattlePetUpgrade(e *entity, offer *residentPetOffer) bool {
	pet := offer.pet
	if pet.EventPet || pet.Guard || pet.Away || residentKeepsMarefia(pet) ||
		pet.HP*2 < w.petMaxHP(pet) || pet.Level*2 < e.char.Level {
		return false
	}
	best := 0
	for slot, owned := range e.pets.Pets {
		if w.residentBattlePetAvailable(e, slot) {
			best = max(best, w.residentBattlePetValue(e, owned))
		}
	}
	value := w.residentBattlePetValue(e, pet)
	return value > best && value*100 >= best*120 && offer.price <= 100+2*(value-best)+15*pet.Level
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
		s := w.aiActorSnapshot(e, c)
		action := "买入"
		if i == 1 {
			action = "售出"
		}
		points := 0
		if s.TradeMerit != nil {
			receipt := fmt.Sprintf("pet:%d/%v", quote.pet.TempNo, quote.pet.Born)
			points = s.settleContribution("经济", receipt, 3, w.now())
			s.TradeMerit.Points += points
			s.rememberResidentExchange(other.e.aiActor.key, w.now())
		}
		if w.RecordAIHistory {
			s.History = appendAIMilestone(s.History, aiActorMilestone{At: w.now().Unix(), Kind: "交易", Peer: other.e.name, Points: points,
				Text: fmt.Sprintf("%s试养宠物「%s」Lv.%d，成交 %d 石币", action, quote.pet.displayName(), quote.pet.Level, quote.price)})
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
		p.resident.behaviorScore = snapshots[i].BehaviorScore
	}
	return true
}
