package world

import (
	"time"

	"sa/server/internal/activities"
)

const heroBagReturnQuest = "hero-island-entry"
const heroBagReturnFeather = "feather:1000"

// An original village PC-0 quote, not a receipt or a fresh spending decision.
// None of these bindings is serialized.
type residentHeroBagFare struct {
	entity  *entity
	life    int64
	trans   int
	program *activities.Script
	until   time.Time
	offer   residentSupplyPurchase
}

type residentHeroBagReturn struct {
	ranking  *[13]residentBid
	until    time.Time
	deadline time.Time
	nextTry  time.Time
	returned bool
}

func (w *World) quoteHeroBagFare(e *entity, program *activities.Script, until time.Time, target int) *residentHeroBagFare {
	if e.floor != fishingVillage || program.ID != residentHeroIslandEntryScript.ID || len(program.Code) != 1 ||
		scriptArg(program.Code[0], 0) != "activity" || scriptArg(program.Code[0], 1) != heroBagReturnQuest ||
		w.residentQuestFeatherCount(e, heroBagReturnFeather) != 0 {
		return nil
	}
	offer := w.residentFeatherOffer(e, fishingVillage, heroBagReturnFeather, maxGold(e.char.Trans))
	plan, ok := playerAssistPlan(playerQuestPrefix + heroBagReturnQuest)
	if !ok || offer.shop == nil || offer.good.price <= 0 ||
		target != offer.good.price+w.residentProtectedGold(e)+w.residentTravelWorkingGold(e, plan)+heroStorageReserve(e, plan) {
		return nil
	}
	return &residentHeroBagFare{e, e.char.ID, e.char.Trans, program, until, offer}
}

// Arm only at the ordinary "bag full, sellable stock" retreat, never by
// observing a generic returning flag, a recovered save, or a naked quest bid.
func (w *World) beginHeroBagReturn(e *entity) {
	r := e.aiActor.resident
	l := r.workLedger
	if l == nil || l.Resume == nil || e.floor != fishingOutskirts || r.returning || l.wasReturning || !residentFullBag(e) {
		return
	}
	res := l.Resume
	if res.heroBagReturn != nil || !w.canKeepHeroBagFare(e, l, res) {
		return
	}
	res.heroBagReturn = &residentHeroBagReturn{r.intent.Ranking, r.intent.Until, res.Deadline, res.NextTry, false}
}

func (w *World) canKeepHeroBagFare(e *entity, l *residentWorkLedger, res *residentWorkResume) bool {
	r, now := e.aiActor.resident, w.now()
	fare := res.heroBagFare
	if fare == nil || fare.entity != e || fare.life != e.char.ID || fare.trans != e.char.Trans || e.aiActor.entity != e ||
		!res.fundedActivity() || res.Bid.Quest != heroBagReturnQuest || fare.program != w.aiActors.activityScripts[res.Bid.Quest] ||
		res.Tries != 1 || res.Deadline.After(fare.until) || r.intent.Until.After(res.Deadline) ||
		res.ticketPaid || res.paidFeatherID != 0 || res.ticketReturn || res.checkpoint != nil || res.marketFare != nil || res.freightFunded ||
		len(l.Stack) != 0 || len(l.ResumeNext) != 0 || l.current.Key != "" && l.current.Key != res.Key ||
		r.defeats != 0 || e.char.HP <= 0 || e.inv == nil || r.script != nil || r.scriptCheckpoint != nil || r.afterSupply != nil || r.prepTrip != nil ||
		r.sharedAssist != nil || e.assistTask != nil || e.assistOffer != nil || e.aiActor.owner != nil || e.aiActor.retiring || e.busy() ||
		e.party != nil || e.bus != nil || e.window != nil || r.trainingRoute != nil || r.nativeRouteID != "" ||
		w.residentTripCommitment(e) != "" || !r.livelihoodDue().IsZero() || r.circuit != &fishingCircuit ||
		r.intent.heroFallback != nil || r.intent.heroStorage != nil || needsHeroStorage(e) || w.fixedResidentReadyForRebirth(e) ||
		residentSelectedBid(r.intent).fundedDispatch != res || !w.validSupplyResume(e, res) {
		return false
	}
	if x := l.entry(res.Entry); x != nil && (x.Key != res.Key || residentWorkClosed(x.Status)) {
		return false
	}
	if trip := res.heroBagReturn; trip != nil && (trip.ranking != r.intent.Ranking || !trip.until.Equal(r.intent.Until) ||
		!trip.deadline.Equal(res.Deadline) || !trip.nextTry.Equal(res.NextTry) || trip.returned && r.returning) {
		return false
	}
	switch e.floor {
	case fishingOutskirts:
		if res.heroBagReturn != nil && !r.returning {
			return false // Never carry this authorization back out into the field.
		}
	case fishingVillage, fishingElderHouse, fishingCircuit.marketFloor, fishingCircuit.gearShopFloor, fishingCircuit.accessoryShopFloor:
	default:
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + heroBagReturnQuest)
	return ok && e.char.Level >= plan.Level && plan.EntryReady(e.eventDone) && w.hasItem(e, 2414) &&
		!w.nativeActivityComplete(e, plan) && !w.holdHeroEntryFare(e, plan, heroBagReturnFeather) &&
		!w.residentActivityCoolingAfterDeath(e, fare.program) && now.Before(fare.until) &&
		w.residentQuestFeatherCount(e, heroBagReturnFeather) == 0 &&
		w.residentFeatherOffer(e, fishingVillage, heroBagReturnFeather, maxGold(e.char.Trans)) == fare.offer
}

func (r *aiResident) unpaidHeroBagReturn() *residentWorkResume {
	if l := r.workLedger; l != nil && l.Resume != nil && l.Resume.heroBagReturn != nil && !l.Resume.ticketPaid {
		return l.Resume
	}
	return nil
}
