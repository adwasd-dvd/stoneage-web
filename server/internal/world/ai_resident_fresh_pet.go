package world

import (
	"fmt"
	"time"
)

// A new catch has no measured growth yet. Only consider the most recent
// ordinary wild catch in this session, and only when space is actually needed.
// Do not infer provenance from saves, player trades or a reused slot.
func (w *World) residentSpareCatch(e *entity, slot int) bool {
	if e.aiActor == nil || e.aiActor.owner != nil {
		return false
	}
	r := e.aiActor.resident
	p := e.pets.Pets[slot]
	if r == nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || p == nil || p != r.freshCapture || e.pets.free() >= 0 || w.residentPetSaleProtected(e, slot) ||
		p == r.practicePet || p == r.abuPracticePet || p == r.previousBattlePet ||
		p.Level != 1 || p.GetLevel != 1 || p.Born == nil || p.Trans != 0 || p.Fused != 0 || p.AutoSwap || p.Rare != 0 ||
		len(captureNeeds[p.TempNo]) != 0 || p.Exp != 0 {
		return false
	}
	for _, q := range e.pets.Pets {
		if q == nil || p == q || q.Owner != e.char.ID || q.Level != 1 || q.GetLevel != 1 || q.Born == nil ||
			q.TempNo != p.TempNo || q.Sprite != p.Sprite || q.Trans != 0 || q.Fused != 0 || q.EventPet || q.Away || q.Guard ||
			q.HP <= 0 || q.CommissionID != 0 || q.LimitLevel != 0 || q.MailItem != nil || q.Slot < p.Slot || q.Skills != p.Skills {
			continue
		}
		// petExt.Init compares unmodified birth stats (attack, defence,
		// agility, HP). Never let superior growth in one stat be averaged away.
		candidate, keep := w.petExt(p), w.petExt(q)
		if len(candidate.Init) != 4 || len(keep.Init) != 4 || len(candidate.Grow) != 4 || len(keep.Grow) != 4 {
			continue
		}
		better, safe := false, true
		for i, v := range candidate.Init {
			if v > keep.Init[i] || candidate.Grow[i] > keep.Grow[i] {
				safe = false
				break
			}
			better = better || v < keep.Init[i]
		}
		if safe && better {
			return true
		}
	}
	return false
}

// Never trigger a trip or interrupt another job just to clear a pet slot.
func (w *World) storeResidentSpareCatch(e *entity) bool {
	r := e.aiActor.resident
	if r.freshCapture == nil || e.floor != r.circuit.petShopFloor || e.busy() || e.party != nil ||
		r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || residentHasFreight(e) ||
		w.now().Before(r.nextBackupStorage) || poolFree(e) < 0 || w.residentDiscretionaryGold(e) < petPoolCost(e) {
		return false
	}
	for i, p := range e.pets.Pets {
		if !w.residentSpareCatch(e, i) {
			continue
		}
		if w.residentPetStorageClerk(e) == nil {
			return false
		}
		gold := e.char.Gold
		stored, reason := w.residentPetPoolStep(e, i)
		if reason != "" {
			r.nextBackupStorage = w.now().Add(5 * time.Minute)
			return false
		}
		if stored {
			r.freshCapture = nil
			w.recordAIProfile(e.aiActor, "养宠准备", fmt.Sprintf("寄放新捕的%s，保留四维较好的同种宠，实付 %d 石币", p.displayName(), gold-e.char.Gold))
			w.saveAIActor(e)
		}
		return true
	}
	return false
}
