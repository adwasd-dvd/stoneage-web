package world

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"sa/server/internal/data"
)

func isResidentVendorActor(e *entity) bool {
	return e.aiActor != nil && e.aiActor.resident != nil
}

func vendorSaleCopy(e *entity) *entity {
	copy := *e
	copy.inv = cloneInventory(e.inv)
	bag := *e.pets
	copy.pets = &bag
	return &copy
}

// Commit both players' wallets and inventory together whenever an AI
// resident takes part. Human-to-human stalls keep their native save path.
func (w *World) commitResidentVendorSale(buyer, seller, buyerAfter, sellerAfter *entity, entry *vendorEntry, name string, fee int) bool {
	before, after := [2]*entity{buyer, seller}, [2]*entity{buyerAfter, sellerAfter}
	var raw [2]string
	var snapshots [2]aiActorSave
	for i, e := range before {
		next := after[i]
		next.char.Items, next.char.Pets = next.inv.String(), next.pets.String()
		if !isResidentVendorActor(e) {
			continue
		}
		c := next.char
		c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
		s := w.aiActorSnapshot(e, c)
		other := before[1-i]
		kind, receipt := "摊位买入", fmt.Sprintf("摊位:%d:%d:%d", other.char.ID, entry.kind, entry.itemID)
		if entry.pet != nil {
			receipt = fmt.Sprintf("摊位宠物:%d:%d", other.char.ID, entry.pet.TempNo)
		}
		points := 0
		if i == 1 {
			kind = "摊位售出"
			if s.TradeMerit != nil && entry.price > fee {
				points = s.settleContribution("经济", receipt, 2, w.now())
				s.TradeMerit.Points += points
			}
		}
		if w.RecordAIHistory {
			delta, balance := c.Gold-e.char.Gold, c.Gold
			s.History = appendAIMilestone(s.History, aiActorMilestone{
				At: w.now().Unix(), Kind: kind, Peer: other.name, Points: points,
				GoldDelta: delta, GoldBalance: &balance,
				Text: fmt.Sprintf("%s，成交 %d 石币，税 %d", name, entry.price, fee),
			})
		}
		s.settleBehaviorScore(w.now())
		data, err := json.Marshal(s)
		if err != nil {
			return false
		}
		snapshots[i], raw[i] = s, string(data)
	}
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		switch {
		case raw[0] != "" && raw[1] != "":
			done <- w.db.CommitResidentExchange(ctx, buyer.aiActor.key, raw[0], seller.aiActor.key, raw[1])
		case raw[0] != "":
			c := sellerAfter.char
			done <- w.db.CommitAITrade(ctx, c.ID, c.Gold, c.Items, c.Pets, buyer.aiActor.key, raw[0])
		default:
			c := buyerAfter.char
			done <- w.db.CommitAITrade(ctx, c.ID, c.Gold, c.Items, c.Pets, seller.aiActor.key, raw[1])
		}
	}
	if err := <-done; err != nil {
		w.log.Warn("摊位结算存档失败", "error", err)
		return false
	}
	for i, e := range before {
		e.char, e.inv, e.pets = after[i].char, after[i].inv, after[i].pets
		if p := e.aiActor; raw[i] != "" {
			s := snapshots[i]
			p.history, p.resident.behaviorScore = s.History, s.BehaviorScore
			p.char.Gold = e.char.Gold // The settlement already records this exact delta.
			p.resident.contributions = s.Contributions
			if s.TradeMerit != nil {
				p.resident.tradeMerit = *s.TradeMerit
			}
		}
	}
	return true
}

func (w *World) canResidentOpenVendor(e *entity) bool {
	r := e.aiActor.resident
	return e.floor == r.circuit.villageFloor && !e.busy() && e.party == nil && r.script == nil && !r.returning &&
		!residentHasFreight(e) && e.fs&fsTrade != 0 && !w.now().Before(r.nextVendorOpen)
}

func (w *World) residentVendorStock(e *entity) []vendorEntry {
	entries := make([]vendorEntry, 0, 3)
	if offer := w.residentPetMarketOffer(e); offer != nil {
		entries = append(entries, vendorEntry{kind: 1, slot: offer.slot, price: offer.price})
	}
	for slot := data.EquipSlots; slot < data.ItemSlots && len(entries) < 3; slot++ {
		if def := w.residentSpareGear(e, slot); def != nil && !def.VanishDrop && !e.inv[slot].QuestReward {
			price := clamp(max(def.Cost/2, 25+4*w.residentItemValue(e.inv[slot])), 30, vendorPriceMax)
			entries = append(entries, vendorEntry{kind: 0, slot: slot, price: price})
		}
	}
	return entries
}

func (w *World) openResidentVendor(e *entity) bool {
	if !w.canResidentOpenVendor(e) {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	r.nextVendorOpen = now.Add(8 * time.Minute)
	active := 0
	for _, other := range w.floors[e.floor] {
		if other.stall == nil {
			continue
		}
		if other.x == e.x && other.y == e.y {
			return false
		}
		if isResidentVendorActor(other) {
			active++
		}
	}
	if active >= 4 {
		return false
	}
	if _, warp := w.game.WarpAt(e.floor, e.x, e.y); warp {
		return false
	}
	var kinds, slots, prices []int
	for _, v := range w.residentVendorStock(e) {
		kinds, slots, prices = append(kinds, v.kind), append(slots, v.slot), append(prices, v.price)
	}
	if len(kinds) == 0 {
		return false
	}
	w.vendorSet(e, "闲置宠装", kinds, slots, prices)
	if e.stall == nil {
		return false
	}
	r.vendorUntil = now.Add(90 * time.Second)
	e.aiActor.goal = "摆摊出售闲置宠物和装备"
	w.recordAIProfile(e.aiActor, "摆摊", fmt.Sprintf("开张，挂出 %d 项商品", len(e.stall.entries)))
	w.saveAIActor(e)
	return true
}

func (w *World) shopResidentVendors(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if e.busy() || e.party != nil || r.returning || r.script != nil ||
		now.Before(r.nextVendorBuy) || residentHasFreight(e) {
		return false
	}
	switch e.floor {
	case 1000, 2000, 3000, 4000, r.circuit.villageFloor, r.circuit.marketFloor:
	default:
		return false
	}
	r.nextVendorBuy = now.Add(15 * time.Second)
	budget := w.residentDiscretionaryGold(e)
	if budget <= 0 {
		return false
	}
	var seller *entity
	buyIndex, bestDist, bestPrice := -1, 0, 0
	for _, other := range w.floors[e.floor] {
		if other == e || other.stall == nil || other.stall.who != nil || other.hidden() {
			continue
		}
		distance := chebyshev(e, other)
		if distance == 0 || distance > ViewRadius {
			continue
		}
		for i, entry := range other.stall.entries {
			if entry.sold || entry.price <= 0 || entry.price > budget ||
				seller != nil && (distance > bestDist || distance == bestDist &&
					(entry.price > bestPrice || entry.price == bestPrice && other.id >= seller.id)) {
				continue
			}
			if !w.residentVendorWorthBuying(e, other, entry) {
				continue
			}
			if distance > 1 {
				goal := aiWaypoint{x: other.x, y: other.y, radius: 1}
				if len(w.searchAIResidentPath(e, e.x, e.y, goal, ViewRadius+4)) == 0 {
					break
				}
			}
			seller, buyIndex, bestDist, bestPrice = other, i, distance, entry.price
		}
	}
	if seller == nil {
		return false
	}
	e.aiActor.goal = "逛摊比较装备、战宠和骑宠"
	if bestDist > 1 {
		goal := aiWaypoint{x: seller.x, y: seller.y, radius: 1}
		r.nextVendorBuy = now
		w.walkAIResident(e, goal)
		return true
	}
	w.face(e, seller)
	w.vendorOpen(e)
	if e.buying != seller {
		w.vendorLeave(e)
		return false
	}
	gold := e.char.Gold
	w.vendorBuy(e, []int{buyIndex})
	w.vendorLeave(e)
	return e.char.Gold < gold
}

func (w *World) residentVendorWorthBuying(buyer, seller *entity, entry vendorEntry) bool {
	if entry.kind == 1 {
		pet := seller.pets.Pets[entry.slot]
		return pet != nil && pet == entry.pet && pet.HP > 0 && !pet.Away && !pet.Guard &&
			(w.residentPetWorthBuying(buyer, &residentPetOffer{slot: entry.slot, pet: pet, price: entry.price}) ||
				w.residentMountWorthBuying(buyer, pet, entry.price))
	}
	item := seller.inv[entry.slot]
	def := w.itemDef(item)
	if def == nil || w.freeBagSlots(buyer) < 2 || item.ID != entry.itemID || item.count() != entry.pile ||
		def.DropAtLogout || def.VanishDrop || item.QuestReward {
		return false
	}
	slot := residentGearSlot(buyer, def, w.residentItemValue)
	if slot < 0 || w.canEquip(buyer, item, slot) != nil {
		return false
	}
	gain := w.residentItemValue(item) - w.residentItemValue(buyer.inv[slot])
	return gain >= 5 && entry.price <= max(def.Cost, 60+8*gain)
}

func (w *World) residentMountWorthBuying(buyer *entity, pet *Pet, price int) bool {
	if w.game.Ride == nil || buyer.char.Pig > 0 || buyer.pets.freeCount() == 0 ||
		residentKeepsMarefia(pet) || pet.HP*10 < w.petMaxHP(pet)*3 ||
		w.rideInfo(buyer, pet) != "ok" || !w.residentBattlePetAvailable(buyer, buyer.pets.Battle) {
		return false
	}
	best := w.residentMountValue(buyer, nil)
	for slot, owned := range buyer.pets.Pets {
		if slot != buyer.pets.Battle && owned != nil && !owned.Away && !owned.Guard &&
			!residentKeepsMarefia(owned) && owned.HP*10 >= w.petMaxHP(owned)*3 && w.rideInfo(buyer, owned) == "ok" {
			best = max(best, w.residentMountValue(buyer, owned))
		}
	}
	value := w.residentMountValue(buyer, pet)
	return value > best && value*100 >= best*108 && price <= 100+2*(value-best)+15*pet.Level
}
