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
	offer  residentShopOffer // positive bid only
	zero   residentShopOffer // independently eligible zero-price disposal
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
	if price == 0 {
		return livelihoodDepartmentQuote{
			zero:   residentShopOffer{shop: shop, slot: slot, count: it.count()},
			reason: "zero-recovery",
		}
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
	intent      residentIntent
	savings     *residentEarnGoal
	purpose     string
	savingsEnds time.Time
	stopped     bool
	zeroFailed  bool
	zeroWalkEnd time.Time
}

func (s *residentDepartmentSale) sameBlock(b *residentWorkBlock) bool {
	return b != nil && b.Key == s.key && b.At.Equal(s.at)
}

// This is a narrow reuse of the normal town discard policy, not a second
// checkout. Keep whole piles, the earliest plain exchange copy, and anything
// the pending script or intake still needs. A non-quote is not discard proof.
func (w *World) dropLivelihoodDepartmentJunk(e *entity, keep []activities.ContractItem) bool {
	need := residentForageSlots - w.freeBagSlots(e)
	if need <= 0 || e.busy() || !residentInTown(e) || residentHasFreight(e) || e.aiActor.resident.script != nil {
		return false
	}
	room := w.residentIntakeRoom(e)
	var slots []int
	for _, slot := range w.residentFieldJunk(e, true) {
		it := e.inv[slot]
		d := w.itemDef(it)
		if d == nil || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) ||
			(!residentExchangeDrop(d.ID) && w.residentProtectedItem(d)) || residentReservesQuestItem(e, d.ID) || w.residentMaterialNeeded(e, d) ||
			room.reserves(d) || slices.ContainsFunc(keep, func(k activities.ContractItem) bool { return contractItemMatches(d, k) }) {
			continue
		}
		if residentExchangeDrop(d.ID) {
			first := true
			for i := data.EquipSlots; i < slot; i++ {
				if prev := e.inv[i]; prev != nil && prev.ID == it.ID && *prev == (Item{ID: it.ID, Pile: prev.Pile}) {
					first = false
					break
				}
			}
			if first {
				continue
			}
		}
		// Protect potential department cash-out even with no live counter,
		// and explicit original quotes even when a counter is hidden. Do not
		// use a wallet-dependent offer as evidence of zero value.
		if w.usedAllowed(e, it) && usedBase(d, it) >= 20 {
			continue
		}
		payable := false
		for _, n := range w.floors[e.floor] {
			if n.npc != nil && n.npc.Function == "ItemShop" {
				if price, ok := w.npcSellPrice(n, d); ok && price > 0 {
					payable = true
					break
				}
			}
		}
		if payable {
			continue
		}
		slots = append(slots, slot)
		if len(slots) == need {
			break
		}
	}
	return len(slots) != 0 && w.recordResidentJunkDrop(e, slots, "丢掉无价余物%s，空出打猎所需的背包格")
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
	paidStopped := w.stopLivelihoodDepartment(e, now, free)
	p := r.packedForage
	if p != nil && !p.department {
		return paidStopped, false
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
		return paidStopped, false
	}
	if w.residentLedgerMode() != residentLedgerOn || r.workLedger == nil || r.workLedger.fromPreviousLife(e) {
		if p != nil {
			r.packedForage = nil
		}
		return paidStopped || p != nil, false
	}
	b := w.residentFareBlock(e)
	if b == nil || b.Key == "" || !b.blocked(now) || b.filling(now) || !w.packedForageSavings(b, r.earnGoal, now) ||
		p != nil && (b.Key != p.key || !b.At.Equal(p.at) || b.NeedGold != p.need) {
		if p != nil {
			r.packedForage = nil
		}
		return paidStopped || p != nil, false
	}
	if s := r.departmentSale; paidStopped && (s.zeroFailed || !s.sameBlock(b) || s.need != b.NeedGold ||
		s.savings != r.earnGoal || s.purpose != r.earnGoal.For || !s.savingsEnds.Equal(r.earnGoal.Until) || s.intent != r.intent) {
		return true, false
	}
	if hurt || !w.aiActors.adaptiveTraining || !dispositionReady(e) || e.aiActor.entity != e ||
		e.stall != nil || activeWalkGear(e).item != nil || !w.residentLedgerPlanReady(e, r.workLedger) || w.residentClinicBeforeMarket(e) ||
		r.bagBuffer != nil || r.petBuffer != nil || r.training.gateTransport.floor != 0 || now.Before(r.waitCap.lowerTierUntil) ||
		r.decision.active != nil || r.decision.pending != nil || !r.gateForageUntil.IsZero() || w.residentTripCommitment(e) != "" {
		return true, false
	}
	pool := parsePool(e.char.Pool)
	if len(pool) < itemPoolLimit(e) || poolString(pool) != e.char.Pool {
		return paidStopped || p != nil, false
	}
	if now.Before(r.usedCheck) || p != nil && p.saleFailed {
		return true, false
	}
	goal := r.earnGoal // the independently checked original fare binding
	keep := w.aiActors.scripts[b.Bid.Script].Requirements().Items
	newHandoff := func(department bool) *packedForage {
		until := now.Add(45 * time.Second)
		if goal.Until.Before(until) {
			until = goal.Until
		}
		return &packedForage{key: b.Key, at: b.At, until: until, need: b.NeedGold, intent: r.intent, savings: goal, department: department}
	}
	newOrder := func(p *packedForage) *residentDepartmentSale {
		return &residentDepartmentSale{
			character: e.char.ID, key: p.key, at: p.at, until: p.until, need: p.need, intent: p.intent, savings: goal,
			purpose: goal.For, savingsEnds: goal.Until,
		}
	}
	discard := func() bool {
		if !r.training.gateLayover || free >= residentForageSlots || !w.dropLivelihoodDepartmentJunk(e, keep) {
			return false
		}
		if w.freeBagSlots(e) >= residentForageSlots {
			h := newHandoff(false)
			if r.departmentSale == nil {
				r.departmentSale = newOrder(h)
			}
			r.departmentSale.stopped = true
			r.departmentSale.zeroWalkEnd = time.Time{}
			r.packedForage = h // the ordinary one-shot forage recheck; no paid quote
		}
		return true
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
		return true, discard()
	}
	var offer, zero residentShopOffer
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		q := w.quoteLivelihoodDepartmentSlot(e, shop, slot, keep)
		if !paidStopped && q.offer.shop != nil && (offer.shop == nil || q.offer.total < offer.total) {
			offer = q.offer // same ascending positive price order as bagJunkAt
		}
		if zero.shop == nil && q.zero.shop != nil {
			zero = q.zero
		}
	}
	if offer.shop == nil && r.training.gateLayover && free < residentForageSlots {
		offer = zero // no implicit permission from a refused or unknown quote
	}
	if offer.shop == nil {
		return true, discard()
	}
	counter := residentCounter(shop)
	near := counter.reached(e.x, e.y)
	if !near && len(w.aiResidentPath(e, counter)) == 0 {
		return true, discard()
	}
	if paidStopped && !r.departmentSale.zeroWalkEnd.IsZero() && !now.Before(r.departmentSale.zeroWalkEnd) {
		return true, discard() // expired walking permission never renews on a retry
	}
	if p == nil && !paidStopped {
		p = newHandoff(true)
		r.packedForage = p
		r.departmentSale = newOrder(p)
	}
	if !near {
		if paidStopped {
			s := r.departmentSale
			if s.zeroWalkEnd.IsZero() {
				s.zeroWalkEnd = newHandoff(false).until
			}
		}
		w.walkAIResident(e, counter)
		return true, true // movement is not a sale; reselect/reprice on arrival
	}
	// We priced this exact live slot at this counter in the same World call.
	// Full-slot sale only. All goods and money still go through native checkout.
	if !w.sellResidentDepartmentOffer(e, offer, now) {
		if p != nil {
			p.saleFailed = true
		}
		r.departmentSale.stopped = true
		r.departmentSale.zeroFailed = offer.total == 0
		return true, true // no alternate slot, drop, or generic replay this tick
	}
	if e.char.Gold >= b.NeedGold || w.freeBagSlots(e) >= residentForageSlots {
		r.departmentSale.stopped = true
		if paidStopped && w.freeBagSlots(e) >= residentForageSlots {
			r.departmentSale.zeroWalkEnd = time.Time{}
			// Real empty slots can request the ordinary one-shot hunt recheck.
			// No paid counter order or expired allowance is restored.
			r.packedForage = newHandoff(false)
		}
	}
	return true, true // the next decision reads real money and free slots
}
