package world

import (
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// A quote describes this slot and this counter for the current World decision.
// Even an empty offer is not evidence that the resident may drop the item.
type livelihoodDepartmentQuote struct {
	offer  residentShopOffer
	reason string
}

func (w *World) quoteLivelihoodDepartmentSlot(e, shop *entity, slot int, keep []activities.ContractItem) livelihoodDepartmentQuote {
	if e == nil || !isResident(e) || e.aiActor.entity != e || e.aiActor.owner != nil || w.aiActors == nil || e.inv == nil || e.pets == nil || slot < data.EquipSlots || slot >= len(e.inv) {
		return livelihoodDepartmentQuote{reason: "invalid-slot"}
	}
	if e.floor != fishingVillage || !department(shop) {
		return livelihoodDepartmentQuote{reason: "not-local-department"}
	}
	if shop.hidden() {
		return livelihoodDepartmentQuote{reason: "not-visible"}
	}
	it := e.inv[slot]
	d := w.residentJunk(e, slot)
	if d == nil || !plainPoolItem(it, d) || usedEquipment(d) || residentExchangeDrop(d.ID) || personalMaterial(d.ID) ||
		residentReservesQuestItem(e, d.ID) || w.residentProtectedItem(d) || w.residentMaterialNeeded(e, d) ||
		w.residentIntakeRoom(e).reserves(d) || slices.ContainsFunc(keep, func(k activities.ContractItem) bool { return contractItemMatches(d, k) }) {
		return livelihoodDepartmentQuote{reason: "keep-or-protected"}
	}
	price, ok := w.departmentJunkPrice(e, shop, slot, d)
	if !ok {
		// Preserve the rejected positive quote, not just departmentJunkPrice's
		// collapsed bool. The instance predicate is not a checkout probe.
		raw, accepted := w.instanceSalePrice(e, shop, it)
		switch {
		case !accepted:
			return livelihoodDepartmentQuote{reason: "instance-refused"}
		case raw > (maxGold(e.char.Trans)-1-e.char.Gold)/it.count() || e.char.Gold >= maxGold(e.char.Trans):
			return livelihoodDepartmentQuote{reason: "wallet-room"}
		case raw < w.residentBuybackQuote(e, d):
			return livelihoodDepartmentQuote{reason: "specialist-first"}
		case raw == 0:
			return livelihoodDepartmentQuote{reason: "zero-recovery"}
		default:
			return livelihoodDepartmentQuote{reason: "unresolved-refusal"}
		}
	}
	if price <= 0 {
		return livelihoodDepartmentQuote{reason: "zero-recovery"}
	}
	return livelihoodDepartmentQuote{
		offer:  residentShopOffer{shop: shop, slot: slot, count: it.count(), total: price * it.count()},
		reason: "paying-quote-only",
	}
}

// An in-memory counter order, not a forage handoff or a spending permission.
// Retain the terminal decision while the same ledger episode is still visible.
type residentDepartmentSale struct {
	character   int64
	key         string
	at, until   time.Time
	need        int
	savings     *residentEarnGoal
	purpose     string
	savingsEnds time.Time
	stopped     bool
}

func (s *residentDepartmentSale) sameBlock(b *residentWorkBlock) bool {
	return b != nil && b.Key == s.key && b.At.Equal(s.at)
}

// Called before the limited and ordinary village sale/drop branches. A nil
// handoff (including after a failed hunt) cannot reopen the same counter order.
func (w *World) stopLivelihoodDepartment(e *entity, now time.Time, free int) bool {
	r := e.aiActor.resident
	s := r.departmentSale
	if s == nil {
		return false
	}
	endHandoff := func() {
		if p := r.packedForage; p != nil && p.department {
			r.packedForage = nil
		}
	}
	l, g := r.workLedger, r.earnGoal
	if s.character != e.char.ID || l != nil && l.fromPreviousLife(e) {
		r.departmentSale = nil
		endHandoff()
		return false
	}
	b := w.residentFareBlock(e)
	if b != nil && g != s.savings && (g.For != s.purpose || g.Target != s.need || !g.Until.Equal(s.savingsEnds)) &&
		!s.sameBlock(b) && (b.Key != s.key || b.At.After(s.at)) && b.blocked(now) && !b.filling(now) && w.packedForageSavings(b, g, now) {
		// An independently admitted ledger episode, not a replacement pointer
		// or an in-place edit of the old amount, may obtain a fresh quote.
		r.departmentSale = nil
		endHandoff()
		return false
	}
	if l != nil && g != s.savings && (g == nil || g.For != s.purpose || !g.Until.Equal(s.savingsEnds)) &&
		!slices.ContainsFunc(l.Blocked, func(b residentWorkBlock) bool { return s.sameBlock(&b) }) {
		// Both old bindings have gone; do not restrict unrelated ordinary work.
		r.departmentSale = nil
		endHandoff()
		return false
	}
	p := r.packedForage
	usableHandoff := p != nil && p.department && !p.saleFailed && now.Before(s.until) &&
		r.intent == p.intent && g == s.savings && p.savings == g && g.For == s.purpose && g.Target == s.need && g.Until.Equal(s.savingsEnds) &&
		p.key == s.key && p.at.Equal(s.at) && p.need == s.need
	enough := e.char.Gold >= s.need || free >= residentForageSlots
	if s.stopped || !usableHandoff || enough || !s.sameBlock(b) || b.NeedGold != s.need ||
		!b.blocked(now) || b.filling(now) || !w.packedForageSavings(b, g, now) {
		s.stopped = true
		if !usableHandoff || !enough {
			endHandoff() // no pending sale or reusable handoff after refusal/expiry
		}
		// A usable, enough handoff is left only for the existing :562 one-shot
		// recheck. It is neither kept alive here nor evidence of task progress.
		return true
	}
	return false
}

// stepLivelihoodDepartment runs at the original department decision, after
// packing and care. claimed also covers a quote refusal or a handoff ready
// for recheck; a false checkout must not fall through to generic cleanup.
func (w *World) stepLivelihoodDepartment(e *entity, hurt bool) (claimed, acted bool) {
	r, now := e.aiActor.resident, w.now()
	if e.floor != fishingVillage {
		return false, false
	}
	free := w.freeBagSlots(e)
	if w.stopLivelihoodDepartment(e, now, free) {
		return true, false
	}
	p := r.packedForage
	if p != nil && !p.department {
		return false, false
	}
	if p != nil {
		if !now.Before(p.until) || r.intent != p.intent || p.savings != r.earnGoal {
			r.packedForage = nil
			return true, false
		}
		if e.char.Gold >= p.need || free >= residentForageSlots {
			return true, false // do not sell again; ordinary work/hunt rechecks next
		}
	} else if !r.training.gateLayover || free >= residentForageSlots {
		return false, false
	}
	if w.residentLedgerMode() != residentLedgerOn || r.workLedger == nil || r.workLedger.fromPreviousLife(e) {
		if p != nil {
			r.packedForage = nil
		}
		return p != nil, false
	}
	b := w.residentFareBlock(e)
	if b == nil || b.Key == "" || !b.blocked(now) || b.filling(now) || !w.packedForageSavings(b, r.earnGoal, now) ||
		p != nil && (b.Key != p.key || !b.At.Equal(p.at) || b.NeedGold != p.need) {
		if p != nil {
			r.packedForage = nil
		}
		return p != nil, false
	}
	if hurt || !w.aiActors.adaptiveTraining || !dispositionReady(e) || e.aiActor.entity != e ||
		e.stall != nil || activeWalkGear(e).item != nil || !w.residentLedgerPlanReady(e, r.workLedger) || w.residentClinicBeforeMarket(e) ||
		r.bagBuffer != nil || r.petBuffer != nil || r.training.gateTransport.floor != 0 || now.Before(r.waitCap.lowerTierUntil) ||
		r.decision.active != nil || r.decision.pending != nil || !r.gateForageUntil.IsZero() || w.residentTripCommitment(e) != "" {
		return true, false
	}
	pool := parsePool(e.char.Pool)
	if len(pool) < itemPoolLimit(e) || poolString(pool) != e.char.Pool {
		return p != nil, false
	}
	if now.Before(r.usedCheck) || p != nil && p.saleFailed {
		return true, false
	}
	// Use the live village entity and native walker. Do not run the ordinary
	// department visit as a probe: it can commit a sale or purchase.
	var shop *entity
	for _, n := range w.floors[e.floor] {
		if department(n) && !n.hidden() && (shop == nil || n.id < shop.id) {
			shop = n
		}
	}
	if shop == nil {
		return true, false
	}
	keep := w.aiActors.scripts[b.Bid.Script].Requirements().Items // bound by packedForageSavings above
	var offer residentShopOffer
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		q := w.quoteLivelihoodDepartmentSlot(e, shop, slot, keep)
		if q.offer.shop != nil && (offer.shop == nil || q.offer.total < offer.total) {
			offer = q.offer // same ascending positive price order as bagJunkAt
		}
	}
	if offer.shop == nil {
		return true, false // no eligible offer here, not evidence of no outlet
	}
	counter := residentCounter(shop)
	near := counter.reached(e.x, e.y)
	if !near && len(w.aiResidentPath(e, counter)) == 0 {
		return true, false
	}
	if p == nil {
		until := now.Add(45 * time.Second)
		if r.earnGoal.Until.Before(until) {
			until = r.earnGoal.Until
		}
		p = &packedForage{key: b.Key, at: b.At, until: until, need: b.NeedGold, intent: r.intent, savings: r.earnGoal, department: true}
		r.packedForage = p
		r.departmentSale = &residentDepartmentSale{
			character: e.char.ID, key: b.Key, at: b.At, until: until, need: b.NeedGold, savings: r.earnGoal,
			purpose: r.earnGoal.For, savingsEnds: r.earnGoal.Until,
		}
	}
	if !near {
		w.walkAIResident(e, counter)
		return true, true // movement is not a sale; reselect/reprice on arrival
	}
	// We priced this exact live slot at this counter in the same World call.
	// Full-slot sale only. All goods and money still go through native checkout.
	if !w.sellResidentDepartmentOffer(e, offer, now) {
		p.saleFailed = true
		r.departmentSale.stopped = true
		return true, true // no alternate slot, drop, or generic replay this tick
	}
	if e.char.Gold >= p.need || w.freeBagSlots(e) >= residentForageSlots {
		r.departmentSale.stopped = true
	}
	return true, true // the next decision reads real money and free slots
}
