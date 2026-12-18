package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"strings"
	"time"
)

// honor1.arg and the Lilly exchange take one of each. The item catalog
// alone cannot distinguish an orphan duplicate from the last quest set.
func residentExchangeDrop(id int) bool {
	switch id {
	case 2006, 2007, 2008, 2010, 2011, 2012:
		return true
	}
	return false
}

func (w *World) residentMaterialNeeded(e *entity, d *data.ItemDef) bool {
	return w.materialReservedForWork(e, d, false)
}

// During a village bag sale the executing supply script is the seller,
// not another task reserving the goods. Still check every personal plan.
func (w *World) materialReservedForWork(e *entity, d *data.ItemDef, bagSale bool) bool {
	// A different data pack may reuse an ID. Never free stock based on ID alone.
	if eggIngredientID(d.ID) && eggIngredientUse(d) == "" {
		return true
	}
	r := e.aiActor.resident
	ownSale := bagSale && r.sharedAssist != nil && r.sharedAssist.care == careSupply && r.sharedAssist.id == villageSupplyScript.ID && r.sharedAssist.entity == e
	if e.party != nil || e.assistOffer != nil || e.assistTask != nil && (!ownSale || e.assistTask != r.sharedAssist.task) || residentHasFreight(e) ||
		r.nativeRouteID != "" || r.sharedAssist != nil && !ownSale || r.scriptCheckpoint != nil || r.prepTrip != nil ||
		r.stockTrip != nil || r.captureStorage != nil || r.pendingSupply != nil || r.afterSupply != nil {
		return true
	}
	return w.materialInPersonalPlans(e, d, nil)
}

// Both disposal and temporary storage must respect the same plans.
// The counter checks the departure program even before its first bid.
func (w *World) materialInPersonalPlans(e *entity, d *data.ItemDef, departure *activities.Script) bool {
	return w.checkPersonalMaterial(e, d, departure, "")
}

func (w *World) checkPersonalMaterial(e *entity, d *data.ItemDef, departure *activities.Script, consumingPlan string) bool {
	r := e.aiActor.resident
	mentions := func(p *activities.Script) bool {
		if p == nil {
			return false
		}
		for _, item := range p.Requirements().Items {
			if contractItemMatches(d, item) {
				return true
			}
		}
		if p.Contract != nil {
			for _, item := range p.Contract.Consumes.Items {
				if contractItemMatches(d, item) {
					return true
				}
			}
			for _, item := range p.Contract.Produces.Items {
				if contractItemMatches(d, item) {
					return true
				}
			}
		}
		for _, line := range p.Code {
			for _, arg := range line {
				if strings.Contains(arg, d.Name) || scriptNumber(arg) == d.ID {
					return true
				}
			}
		}
		return false
	}
	if mentions(departure) {
		return true
	}
	// The rite itself needs empty slots. Only its single native frame at
	// the hall may release a spare, and never an input or pending reserve.
	if run := r.script; run != nil && (consumingPlan == "" || run.activityID != consumingPlan) && (run.activityID != "adult-rite" || e.floor != adultRiteHall || run.script == nil || len(run.stack) != 0 || mentions(run.script)) {
		return true
	}
	uses := func(b residentBid) bool {
		// Native crafting may not have a catalog script. A material run
		// also names its target outside the script operands.
		t := arrivalTargets[b.Script]
		return b.Goal == "craft" || b.Recipe != 0 || t.item == d.ID || t.secondItem == d.ID ||
			mentions(w.aiActors.scripts[b.Script]) || mentions(w.aiActors.activityScripts[b.Quest])
	}
	if uses(residentSelectedBid(r.intent)) {
		return true
	}
	if l := r.workLedger; l != nil {
		for _, b := range l.Blocked {
			if !contractItemMatches(d, b.NeedItem) && !uses(b.Bid) {
				continue
			}
			// Released records survive for retry accounting. Only a closed
			// short task proves the owner no longer plans to use its inputs.
			// Missing entries may still resume by key after eviction.
			x := l.find(residentTierShort, b.Key)
			now := w.now()
			if b.Key == "" || b.Released.IsZero() || now.Before(b.Released) || x == nil || !residentWorkClosed(x.Status) ||
				now.Before(b.earnStartUntil) || b.Filler != nil || b.checkpoint != nil || b.materialRetry != nil || b.materialTrip != "" || r.canResumeScriptGap(b.Key, now) {
				return true
			}
		}
		for _, f := range l.Stack {
			if uses(f.Bid) {
				return true
			}
		}
		if l.Resume != nil && uses(l.Resume.Bid) {
			return true
		}
		for _, f := range l.ResumeNext {
			if uses(f.Bid) {
				return true
			}
		}
		for _, f := range l.Entries {
			if residentWorkClosed(f.Status) || f.Tier == residentTierLong && f.Status != residentWorkActive {
				continue
			}
			if f.Bid != nil && uses(*f.Bid) {
				return true
			}
		}
	}
	return false
}

// Evidence belongs to one resident and one session. Two independent
// successful loot settlements in the same area, never just a catalog hit.
type residentMaterialFind struct {
	floor, area, x, y int
	last, previous    time.Time
}

func personalMaterial(id int) bool {
	return residentExchangeDrop(id) || eggIngredientID(id) || id == 11899
}

func (w *World) noteResidentMaterial(e *entity, a *data.EncountArea, id int) {
	if e.aiActor.resident == nil || w.game.Battle == nil ||
		w.residentLedgerMode() != residentLedgerOn || e.party != nil || a.Floor != e.floor || a.ProbMax <= 0 ||
		w.game.Battle.AreaAt(e.floor, e.x, e.y) != a {
		return
	}
	r := e.aiActor.resident
	if r.materialFinds == nil {
		r.materialFinds = make(map[int]residentMaterialFind)
	}
	old := r.materialFinds[id]
	now := w.now()
	if old.last.Equal(now) {
		return
	}
	f := residentMaterialFind{floor: a.Floor, area: a.Index, x: e.x, y: e.y, last: now}
	if old.floor == a.Floor && old.area == a.Index {
		f.previous = old.last
	}
	r.materialFinds[id] = f
}

func (w *World) canReplaceMaterial(e *entity, id int) bool {
	return w.localMaterialReceipt(e, id) || w.nearbyMaterialReturn(e, id)
}

func (w *World) recentMaterialReceipt(e *entity, id int) bool {
	r := e.aiActor.resident
	f, ok := r.materialFinds[id]
	if !ok || w.game.Battle == nil || f.previous.IsZero() || w.now().Before(f.last) || !f.last.After(f.previous) || w.now().Sub(f.previous) > 30*time.Minute ||
		w.Rules.EncounterRate <= 0 || w.Rules.DropRate <= 0 || w.residentDownBlocked(e, f.area) {
		return false
	}
	// Equipment can suppress encounters at the source but not in town.
	target := *e
	target.floor, target.x, target.y = f.floor, f.x, f.y
	return !w.encounterBlocked(&target) && target.eqRand < 100
}

func (w *World) localMaterialReceipt(e *entity, id int) bool {
	f := e.aiActor.resident.materialFinds[id]
	if e.floor != f.floor || !w.recentMaterialReceipt(e, id) {
		return false
	}
	a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	return a != nil && a.Index == f.area && a.ProbMax > 0
}

// Even legacy sale and urgent rite cleanup must respect the same
// personal commitments. Only plain copies count towards a reserve.
func (w *World) protectedPersonalMaterial(e *entity, slot int) bool {
	it := e.inv[slot]
	if it == nil || !personalMaterial(it.ID) || w.residentLedgerMode() != residentLedgerOn {
		return false
	}
	d := w.itemDef(it)
	return d == nil || *it != (Item{ID: it.ID, Pile: it.Pile}) || w.residentMaterialNeeded(e, d)
}

func (w *World) riteMaterialReserved(e *entity, slot int) bool {
	it := e.inv[slot]
	if it == nil || !personalMaterial(it.ID) || w.residentLedgerMode() != residentLedgerOn {
		return false
	}
	return w.protectedPersonalMaterial(e, slot) || !w.hasSpareMaterial(e, slot)
}

func (w *World) hasSpareMaterial(e *entity, slot int) bool {
	it := e.inv[slot]
	if w.canReplaceMaterial(e, it.ID) {
		return true
	}
	// Never treat a reward or custom instance as a substitute. Keep the
	// first plain slot, including any full stack, when far from the source.
	for i := data.EquipSlots; i < slot; i++ {
		other := e.inv[i]
		if other != nil && other.ID == it.ID && *other == (Item{ID: it.ID, Pile: other.Pile}) {
			return true
		}
	}
	return false
}

// Repeated, replaceable gathering supplies can be sold even if some
// unrelated script uses them. Valuable flowers are never discarded.
func (w *World) spareGatheringMaterial(e *entity, slot int) bool {
	return w.spareMaterialForSale(e, slot, false)
}

func (w *World) spareMaterialForSale(e *entity, slot int, bagSale bool) bool {
	it := e.inv[slot]
	if it == nil || !personalMaterial(it.ID) || residentExchangeDrop(it.ID) || it.count() != 1 ||
		*it != (Item{ID: it.ID, Pile: it.Pile}) || w.residentLedgerMode() != residentLedgerOn ||
		!bagSale && w.freeBagSlots(e) >= residentFieldJunkFree {
		return false
	}
	d := w.itemDef(it)
	if d == nil || d.UseFunc != "" || d.DropAtLogout || !plainPoolItem(it, d) || w.materialReservedForWork(e, d, bagSale) {
		return false
	}
	return w.hasSpareMaterial(e, slot)
}

// Eligible only under bag pressure. No stacking, custom rolls, quest
// rewards, equipment, saleable items or storage candidates are consumed.
func (w *World) surplusExchangeSlots(e *entity) []int {
	if w.residentLedgerMode() != residentLedgerOn {
		return nil
	}
	need := residentFieldJunkFree - w.freeBagSlots(e)
	if need <= 0 {
		return nil
	}
	seen := map[int]bool{}
	var slots, last []int
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || !residentExchangeDrop(it.ID) || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) {
			continue
		}
		if allowed, ok := seen[it.ID]; !ok {
			d := w.itemDef(it)
			seen[it.ID] = d != nil && d.VanishDrop && !d.DropAtLogout && d.Cost == 0 && d.UseFunc == "" && !poolable(d) && data.EquipSlot(d.Type) < 0 &&
				!w.residentMaterialNeeded(e, d) && w.residentHomeJunkPrice(e, d) == 0
			if seen[it.ID] && w.canReplaceMaterial(e, it.ID) {
				last = append(last, i)
			}
			continue
		} else if !allowed {
			continue
		}
		slots = append(slots, i)
		if len(slots) == need {
			break
		}
	}
	return append(slots, last[:min(len(last), need-len(slots))]...)
}
