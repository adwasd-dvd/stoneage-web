package world

import "time"

// Pin the pair while walking. Never substitute a different pet at the counter.
type followStorageTrip struct {
	follower, spare *Pet
	fee             int
	until           time.Time
}

func (w *World) stepFollowStorage(e *entity) bool {
	a, r := e.aiActor, e.aiActor.resident
	o, p := e.follow, e.pets.Following
	if !w.aiActors.adaptiveTraining || o == nil || p == nil || o.floor != e.floor || o.ground == nil || !o.ground.follow ||
		o.ground.pet != p || o.ground.owner != e.char.ID || p.Owner != e.char.ID || w.floors[e.floor][o.id] != o ||
		a.owner != nil || e.busy() || e.party != nil || e.bus != nil || e.window != nil || e.assistTask != nil ||
		r.script != nil || r.returning || r.sharedAssist != nil || !w.canCareForPet(e, p) {
		return false
	}
	// A free slot may have appeared along the route. Reclaim before opening a box.
	if e.pets.free() >= 0 {
		if chebyshev(e, o) <= 1 {
			r.followStorage = nil
			return w.pickupFollowPet(e, o)
		}
		if t := r.followStorage; t != nil && t.follower == p && w.now().Before(t.until) && w.residentTripCommitment(e) == "" {
			goal := aiWaypoint{x: o.x, y: o.y, radius: 1}
			if len(w.aiResidentPath(e, goal)) != 0 {
				a.goal = "走回跟宠身边收回"
				w.walkAIResident(e, goal)
				return true
			}
		}
		r.followStorage = nil
		return false
	}
	c, now := r.circuit, w.now()
	if c == nil || (e.floor != c.villageFloor && e.floor != c.petShopFloor) ||
		r.rescueStorage != nil || r.shinzoStorage != nil || r.marlonPrep != nil || r.captureStorage != nil ||
		r.stockTrip != nil || r.pendingSupply != nil || r.spendRoom != nil || r.scriptCheckpoint != nil ||
		w.residentTripCommitment(e) != "" || now.Before(r.nextBackupStorage) ||
		poolFree(e) < 0 || w.residentDiscretionaryGold(e) < petPoolCost(e) {
		return false
	}
	slot := w.residentRewardStorageSlot(e)
	shop := w.residentPetStorageClerk(e)
	if slot < 0 || shop == nil {
		return false
	}
	t := r.followStorage
	if t == nil || t.follower != p {
		t = &followStorageTrip{p, e.pets.Pets[slot], petPoolCost(e), now.Add(2 * time.Minute)}
		r.followStorage = t
	}
	if t.spare != e.pets.Pets[slot] || t.fee != petPoolCost(e) || !now.Before(t.until) {
		r.followStorage = nil
		r.nextBackupStorage = now.Add(5 * time.Minute)
		return false
	}
	// Do not pay if a stuck follower cannot be picked up at this counter.
	if e.floor == c.petShopFloor && residentCounter(shop).reached(e.x, e.y) && chebyshev(e, o) > 1 &&
		len(w.aiResidentPath(e, aiWaypoint{x: o.x, y: o.y, radius: 1})) == 0 {
		return false
	}
	a.goal = "去宠物店寄放闲置宠物，收回跟宠"
	stored, reason := w.residentPetPoolStep(e, slot)
	if reason != "" {
		r.followStorage = nil
		r.nextBackupStorage = now.Add(5 * time.Minute)
		a.goal = reason
		return false
	}
	if stored {
		r.nextBackupStorage = now.Add(2 * time.Hour)
		w.recordAIProfile(a, "寄放宠物", "已寄放闲置宠物，为跟宠留出空位")
		if chebyshev(e, o) <= 1 && w.pickupFollowPet(e, o) {
			r.followStorage = nil
		} else {
			w.saveAIActor(e)
		}
	}
	return true
}
