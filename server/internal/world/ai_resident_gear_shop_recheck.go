package world

import (
	"time"

	"sa/server/internal/activities"
)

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

// Called only after taking the same visit's recheck, before a new bid is
// installed. The visit already excludes running/checkpointed work and resumes.
func (w *World) residentGearReturnOwnLevelGap(e *entity) bool {
	p, r := e.aiActor, e.aiActor.resident
	if l := r.workLedger; w.residentLedgerMode() == residentLedgerOn && l != nil && !l.fromPreviousLife(e) {
		for _, resume := range l.ResumeNext {
			if w.now().Before(resume.Deadline) {
				return false // queued live work is not a new offer
			}
		}
	}
	return w.aiActors.petFirstCampaign && w.aiActors.adaptiveTraining && !residentCampaignProfile(e) &&
		e.floor == fishingVillage && residentShinzoOwnLevelGap(e) && !e.eventDone(71) &&
		p.commission.State != "accepted" && e.window == nil && e.follow == nil && e.assistOffer == nil && e.bus == nil &&
		r.defeats == 0 && r.prepTrip == nil && r.pendingSupply == nil && r.supportRoute == "" && r.shinzoStorage == nil &&
		r.intent.heroTakeoff == nil && r.intent.heroDeparture == nil && r.intent.heroRescue == nil && r.intent.heroReload == nil &&
		r.intent.genouReload == nil && r.dispatchReceipt == nil &&
		!w.hasItem(e, 19621) && !w.hasItem(e, 19622) && !w.hasItem(e, 19623) && !w.hasItem(e, 19624)
}

// An unstarted local accept with no prerequisite remedy is a quote, not
// committed work. Synthetic travel, hand-ins and unknown event state are not.
func freshGearReturnQuestOffer(e *entity, plan activities.Plan, step activities.Step, ready bool) bool {
	return ready && step.Blocked == "" && plan.Event > 0 && !e.eventNow(plan.Event) && !e.eventDone(plan.Event) &&
		!residentRebirthCavePlan(plan.ID) && step.Phase == "accept" && !step.ProtectedHandIn &&
		step.Target.Floor == e.floor && (step.Target.Action == "talk" || step.Target.Action == "exchange")
}

const residentChoiceNearTie = 0.5

func freshGearReturnQuestScoreWithinMargin(rawQuest, practiceRate float64) bool {
	return rawQuest >= practiceRate && rawQuest <= practiceRate+residentChoiceNearTie
}

// The native ranking may make room only for the immediately following,
// eligible practice bid. A third bid must keep its original place even if
// the lower-level deferral helper could move the quest past it.
func (w *World) compareAdjacentGearReturnBids(e *entity, ranking *[13]residentBid, quest, practiceID string) bool {
	first, second := ranking[0], ranking[1]
	if quest == "" || first.Goal != "quest" || first.Quest != quest ||
		second.Goal != "pet" || second.Script != practiceID ||
		(practiceID != trainingCampaignID && practiceID != trioTrainingID) ||
		!(second.Rate >= first.Rate-residentChoiceNearTie) {
		return false
	}
	// Keep the original ledger veto; a deferred/blocked bid cannot re-enter.
	if w.residentWorkBlocked(e, residentBid{Goal: "pet", Script: practiceID}) || w.residentWorkBlocked(e, first) {
		return false
	}
	return deferFreshGearReturnQuest(ranking, quest)
}

// Only the new quest gives way in a near tie with existing, legal own-level
// practice. Keep all scores and all other bids in their original order, so
// a stronger or safety bid can still win. This does not dispatch practice.
func deferFreshGearReturnQuest(ranking *[13]residentBid, quest string) bool {
	if quest == "" || ranking[0].Goal != "quest" || ranking[0].Quest != quest {
		return false
	}
	for i, bid := range ranking[1:] {
		if bid.Goal == "" {
			break
		}
		if bid.Goal == "pet" && (bid.Script == trioTrainingID || bid.Script == trainingCampaignID) &&
			bid.Rate >= ranking[0].Rate-residentChoiceNearTie {
			i++
			fresh := ranking[0]
			copy(ranking[:i], ranking[1:i+1])
			ranking[i] = fresh
			return true
		}
	}
	return false
}
