package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"
)

// Only completed trades teach prices. Keep one most recent quote per item
// and direction. An old observation cannot authorize a sale or a purchase.
type usedLesson struct {
	Item, Price int
	Bought      bool
	At          int64
}

func learnUsed(old []usedLesson, next usedLesson) []usedLesson {
	out := []usedLesson{next}
	for _, l := range old {
		if l.Item == next.Item && l.Bought == next.Bought || next.At-l.At > 7*86400 {
			continue
		}
		out = append(out, l)
		if len(out) == 24 {
			break
		}
	}
	return out
}

func (r *aiResident) usedRecall(id int, bought bool, now time.Time) (int, bool) {
	for _, l := range r.usedMemory {
		if l.Item == id && l.Bought == bought && now.Unix() >= l.At && now.Unix()-l.At < 7*86400 {
			return l.Price, true
		}
	}
	return 0, false
}

// The script planner and checkout may run many steps apart. Check
// personal reservations, transfer rules and specialist prices both times.
func (w *World) departmentJunkPrice(e, n *entity, slot int, d *data.ItemDef) (int, bool) {
	it := e.inv[slot]
	if it == nil || it.Merged || it.Inlay != "" || it.Magic != nil || it.Name != "" || usedEquipment(d) || residentExchangeDrop(d.ID) || personalMaterial(d.ID) || w.residentProtectedItem(d) {
		return 0, false
	}
	gold, ceiling := e.char.Gold, maxGold(e.char.Trans)
	if gold >= ceiling {
		return 0, false // A negative remainder rounds to zero for multi-item piles.
	}
	price, ok := w.instanceSalePrice(e, n, it)
	if !ok || price > (ceiling-1-gold)/it.count() || price < w.residentBuybackQuote(e, d) {
		return 0, false
	}
	if price == 0 && (d.Cost >= residentFieldKeepValue || d.CanMergeFrom) {
		return 0, false
	}
	return price, true
}

// Local fallback only. Do not route a resident across villages for junk or
// displace a specialist who pays more. A transaction uses the same instance
// quote, proximity, wallet and inventory checks as a human.
func (w *World) departmentOffer(e, n *entity, room residentIntake) residentShopOffer {
	var best residentShopOffer
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it == nil || it.QuestReward || it.Merged || it.Inlay != "" || it.Magic != nil || it.Name != "" {
			continue
		}
		d := w.residentJunk(e, slot)
		var price int
		var ok bool
		if d != nil {
			price, ok = w.departmentJunkPrice(e, n, slot, d)
			if !ok || price == 0 && w.freeBagSlots(e) >= residentTownJunkFree {
				continue
			}
		} else {
			d = w.residentSpareGear(e, slot)
			if d == nil || w.residentListingHeld(e, slot) || w.residentProtectedItem(d) {
				continue
			}
			price, ok = w.instanceSalePrice(e, n, it)
			if !ok || price <= 0 || price > (maxGold(e.char.Trans)-1-e.char.Gold)/it.count() || price < w.residentBuybackQuote(e, d) {
				continue
			}
		}
		if room.reserves(d) {
			continue
		}
		total := price * it.count()
		if best.shop == nil || total > best.total {
			best = residentShopOffer{shop: n, slot: slot, count: it.count(), total: total}
		}
	}
	return best
}

func (w *World) departmentNeed(e *entity, room residentIntake) (usedQuote, string) {
	r := e.aiActor.resident
	if room.bag <= residentBagBufferSlots || r.returning || w.residentCashShortfall(e) > 0 || w.savingResidentQuestFare(e) || r.earnGoal != nil && w.now().Before(r.earnGoal.Until) {
		return usedQuote{}, ""
	}
	budget := w.residentDiscretionaryGold(e) / 3
	if budget < 1 {
		return usedQuote{}, ""
	}
	s, _, ok := w.readUsedShelf()
	if !ok {
		return usedQuote{}, ""
	}
	var best usedQuote
	var reason string
	score := 0
	for _, lot := range s.Lots {
		it := lot.Item
		it.Pile = 1
		price := w.usedAsk(e, lot)
		if price <= 0 || price > budget || it.Crush > 0 {
			continue
		}
		need := w.residentItemIntake(e, &it, room)
		if need.score == 0 || need.use == "商店可回收" {
			continue
		}
		if data.EquipSlot(w.itemDef(&it).Type) >= 0 {
			if slot, _, _ := w.residentLootUpgrade(e, &it); slot < 0 {
				continue
			}
		} else if prev, ok := r.usedRecall(it.ID, true, w.now()); ok && price > prev && need.score < 90 {
			continue
		}
		if need.score > score || need.score == score && price < best.Price {
			best, reason, score = usedQuote{lot.ID, price}, need.use, need.score
		}
	}
	return best, reason
}

func (w *World) visitDepartment(e *entity) bool {
	if e.floor != fishingVillage || !w.aiActors.adaptiveTraining || e.aiActor.entity != e || e.busy() || e.party != nil || e.assistTask != nil || e.bus != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	if r.circuit == nil || r.circuit.villageFloor != fishingVillage || activeWalkGear(e).item != nil || r.script != nil || r.sharedAssist != nil || r.nativeRouteID != "" || r.prepTrip != nil || r.stockTrip != nil || r.scriptCheckpoint != nil || now.Before(r.usedCheck) || w.residentClinicBeforeMarket(e) {
		return false
	}
	var shop *entity
	for _, n := range w.floors[e.floor] {
		if department(n) && !n.hidden() {
			shop = n
			break
		}
	}
	if shop == nil {
		return false
	}
	near := residentCounter(shop).reached(e.x, e.y)
	deadline := r.usedWalkUntil
	walking := !deadline.IsZero()
	r.usedCheck = now.Add(time.Minute)
	r.usedWalkUntil = time.Time{}
	browse := chebyshev(e, shop) <= 8 && !r.returning && w.freeBagSlots(e) >= residentTownJunkFree && w.residentCashShortfall(e) == 0
	if !near && !walking && !browse && !r.returning && w.freeBagSlots(e) >= residentTownJunkFree && w.residentCashShortfall(e) == 0 {
		return false
	}
	room := w.residentIntakeRoom(e)
	offer := w.departmentOffer(e, shop, room)
	if !near {
		if walking && !now.Before(deadline) {
			return false
		}
		if offer.shop == nil || offer.total == 0 {
			if !browse {
				return false
			}
			if q, _ := w.departmentNeed(e, room); q.ID == 0 {
				return false
			}
		}
		if !walking && len(w.aiResidentPath(e, residentCounter(shop))) == 0 {
			return false
		}

		if !walking {
			deadline = now.Add(45 * time.Second)
		}
		x, y := e.x, e.y
		w.walkAIResident(e, residentCounter(shop))
		if e.x == x && e.y == y {
			return true
		}
		r.usedWalkUntil, r.usedCheck = deadline, time.Time{}
		return true
	}
	if offer.shop != nil {
		return w.sellResidentDepartmentOffer(e, offer, now)
	}
	if q, why := w.departmentNeed(e, room); q.ID != 0 {
		w.face(e, shop)
		if w.buyUsed(e, shop, q, 1) {
			w.recordAIProfile(e.aiActor, "购买", fmt.Sprintf("大黑屋花%d石币%s", q.Price, why))
			w.saveAIActor(e)
			return true
		}
	}
	return false
}

// The shared resident checkout does not look for other slots or buy stock.
func (w *World) sellResidentDepartmentOffer(e *entity, offer residentShopOffer, now time.Time) bool {
	name := w.itemName(e.inv[offer.slot])
	w.face(e, offer.shop)
	if !w.shopSell(e, offer.shop, fmt.Sprintf("%d|%d", offer.slot, offer.count)) {
		return false
	}
	w.recordAIProfile(e.aiActor, "出售", fmt.Sprintf("百货店回收%s ×%d，收入%d石币", name, offer.count, offer.total))
	e.aiActor.resident.usedCheck = now.Add(time.Second)
	w.saveAIActor(e)
	return true
}
