package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"strings"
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

func (w *World) exchangeDropNeeded(e *entity, d *data.ItemDef) bool {
	r := e.aiActor.resident
	if e.party != nil || e.assistOffer != nil || e.assistTask != nil || residentHasFreight(e) ||
		r.script != nil || r.sharedAssist != nil || r.scriptCheckpoint != nil || r.prepTrip != nil ||
		r.stockTrip != nil || r.captureStorage != nil || r.pendingSupply != nil || r.afterSupply != nil {
		return true
	}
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
	uses := func(b residentBid) bool {
		return mentions(w.aiActors.scripts[b.Script]) || mentions(w.aiActors.activityScripts[b.Quest])
	}
	if uses(residentSelectedBid(r.intent)) {
		return true
	}
	if l := r.workLedger; l != nil {
		for _, b := range l.Blocked {
			if contractItemMatches(d, b.NeedItem) || uses(b.Bid) {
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
			if f.Bid != nil && uses(*f.Bid) {
				return true
			}
		}
	}
	return false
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
	var slots []int
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || !residentExchangeDrop(it.ID) || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) {
			continue
		}
		if allowed, ok := seen[it.ID]; !ok {
			d := w.itemDef(it)
			seen[it.ID] = d != nil && d.VanishDrop && !d.DropAtLogout && d.Cost == 0 && d.UseFunc == "" && !poolable(d) && data.EquipSlot(d.Type) < 0 &&
				!w.exchangeDropNeeded(e, d) && w.residentHomeJunkPrice(e, d) == 0
			continue
		} else if !allowed {
			continue
		}
		slots = append(slots, i)
		if len(slots) == need {
			break
		}
	}
	return slots
}
