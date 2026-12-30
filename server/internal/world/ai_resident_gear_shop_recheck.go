package world

import "time"

// Session-local evidence that an ordinary supply run, a shop-floor explore
// selection and its native exit were all part of this resident's same visit.
// It can reopen scoring, but carries no training bid or spending authority.
type residentGearShopRecheck struct {
	entity          *entity
	actor           *aiActorProfile
	circuit         *aiResidentCircuit
	trans           int
	run             *residentSharedAssist // non-nil only until exact care completion
	epoch           int
	gearBought      bool
	arrival         uint64 // unchanged between the native landing and choice
	until           time.Time
	intent          residentIntent
	nextIntent      time.Time
	lastScript      string
	lastScriptUntil time.Time
	choiceAt        time.Time
	reopened        bool
	ranked          bool
	landed          bool
}

func (w *World) noteResidentGearShopSupplyStart(e *entity) {
	p, r := e.aiActor, e.aiActor.resident
	r.gearShopRecheck = nil
	run, c := r.sharedAssist, r.circuit
	if p.entity != e || c == nil || c.villageFloor != fishingVillage || residentCampaignProfile(e) ||
		run == nil || run.entity != e || run.task != e.assistTask || run.id != villageSupplyScript.ID ||
		run.task == nil || run.task.care == nil || run.task.care.supply == nil {
		return
	}
	for _, line := range run.task.care.supply.lines {
		if line.category == supplyGear && line.shop != nil && line.shop.floor == c.gearShopFloor {
			r.gearShopRecheck = &residentGearShopRecheck{entity: e, actor: p, circuit: c, trans: e.char.Trans, run: run}
			return
		}
	}
}

func noteResidentGearShopPurchase(e *entity, line supplyLine) {
	v := e.aiActor.resident.gearShopRecheck
	if v != nil && v.run != nil && e == v.entity && e.assistTask == v.run.task &&
		line.category == supplyGear && line.bought > 0 && line.shop != nil && line.shop.floor == e.floor && e.floor == v.circuit.gearShopFloor {
		v.gearBought, v.epoch = true, e.moveEpoch
	}
}

func (w *World) noteResidentGearShopSupplyEnd(e *entity, run *residentSharedAssist, state assistTaskState) {
	r := e.aiActor.resident
	v := r.gearShopRecheck
	if v == nil || v.run != run {
		return
	}
	r.gearShopRecheck = nil
	if state != assistTaskCompleted || !v.gearBought || v.epoch != e.moveEpoch ||
		e.floor != v.circuit.gearShopFloor || e.assistTask != nil || run.afterSupply != nil {
		return
	}
	v.run, v.until = nil, w.now().Add(30*time.Second)
	v.intent, v.nextIntent = r.intent, r.nextIntent
	v.lastScript, v.lastScriptUntil = r.lastScript, r.lastScriptUntil
	r.gearShopRecheck = v
}

func (w *World) checkResidentGearShopRecheck(e *entity, r *aiResident) {
	v := r.gearShopRecheck
	if v == nil {
		return
	}
	p := e.aiActor
	if v.entity != e || v.actor != p || p == nil || p.entity != e || p.resident != r || v.trans != e.char.Trans || v.circuit != r.circuit {
		r.gearShopRecheck = nil
		return
	}
	if v.run != nil {
		if r.sharedAssist != v.run || v.run.closed || (e.assistTask != nil && e.assistTask != v.run.task) ||
			v.gearBought && (e.moveEpoch != v.epoch || e.floor != v.circuit.gearShopFloor) {
			r.gearShopRecheck = nil
		}
		return
	}
	floor := v.circuit.gearShopFloor
	if v.landed {
		floor = v.circuit.villageFloor
		if e.tileArrival != v.arrival {
			r.gearShopRecheck = nil
			return
		}
	}
	if e.floor != floor || e.moveEpoch != v.epoch || !w.now().Before(v.until) ||
		r.intent != v.intent || !r.nextIntent.Equal(v.nextIntent) ||
		r.lastScript != v.lastScript || !r.lastScriptUntil.Equal(v.lastScriptUntil) || r.returning || e.busy() || e.party != nil ||
		e.assistTask != nil || r.sharedAssist != nil || r.script != nil || r.scriptCheckpoint != nil || r.afterSupply != nil ||
		r.gemRestock != nil || r.stockTrip != nil || r.shinkuSale != nil ||
		r.nativeRouteID != "" || r.trainingRoute != nil || r.intent.genou != nil || r.intent.heroFeather != nil ||
		w.residentWorkResumePending(e) || w.residentTripCommitment(e) != "" {
		r.gearShopRecheck = nil
	}
}

func (w *World) noteResidentGearShopRanking(e *entity) {
	r := e.aiActor.resident
	v := r.gearShopRecheck
	if v == nil || v.run != nil {
		return
	}
	// A later ranking is a replacement, not permission to extend the visit.
	r.gearShopRecheck = nil
	if v.ranked || e.floor != v.circuit.gearShopFloor || e.moveEpoch != v.epoch || !w.now().Before(v.until) ||
		r.intent.Goal != "explore" || r.intent.Ranking == nil || r.intent.Ranking[0].Goal != "explore" ||
		r.intent.Ranking[0].Script != "" || r.intent.Ranking[0].Quest != "" {
		return
	}
	v.intent, v.nextIntent, v.ranked = r.intent, r.nextIntent, true
	r.gearShopRecheck = v
}

func (w *World) walkResidentGearShopReturn(e *entity, goal aiWaypoint) bool {
	r := e.aiActor.resident
	w.checkResidentGearShopRecheck(e, r)
	v := r.gearShopRecheck
	if v == nil || !v.ranked || v.landed || goal != v.circuit.leaveGearShop {
		return false
	}
	warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !ok || warp.Free != "" || warp.Period != "" || warp.ToFloor != v.circuit.villageFloor {
		return false
	}
	// This callback only runs after the existing walker steps through the
	// exact configured exit, not on moving toward it or any other warp.
	w.walkAIResidentWithWarp(e, goal, func() {
		if r.gearShopRecheck == v && e.floor == warp.ToFloor && e.moveEpoch == v.epoch+1 {
			v.landed, v.epoch, v.arrival = true, e.moveEpoch, e.tileArrival
		}
	})
	return true
}

func (w *World) takeResidentGearShopRecheck(e *entity, held bool) bool {
	r := e.aiActor.resident
	w.checkResidentGearShopRecheck(e, r)
	v := r.gearShopRecheck
	if v == nil || !v.landed {
		return false
	}
	// The first natural choice either consumes the exception or leaves the
	// existing policy alone. It cannot wait for a better score on later beats.
	r.gearShopRecheck = nil
	v.choiceAt = w.now()
	if !held {
		return false
	}
	if w.residentPairPractice(e) {
		v.reopened = true
	} else {
		pets, _ := w.residentPracticeGoals(e)
		v.reopened = pets != [PetSlots]*Pet{}
	}
	return v.reopened
}
