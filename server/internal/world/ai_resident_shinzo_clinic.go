package world

// Travel receipts carry zero points. Each change of quest item permits one
// emergency return and, if necessary, one replacement outbound ticket.
const (
	shinzoBeadCare = "travel:shinzo-bead-clinic"
	shinzoJadeCare = "travel:shinzo-jade-clinic"
)

func (w *World) shinzoCareKey(e *entity) string {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !w.aiActors.adaptiveTraining || !w.shinzoParticipant(e) ||
		e.aiActor.entity != e || e.party != nil || !e.eventNow(69) || e.eventNow(70) ||
		e.inv == nil || e.pets == nil || e.bus != nil || e.follow != nil || w.residentTripCommitment(e) != "" {
		return ""
	}
	r := e.aiActor.resident
	if _, ok := r.milestones[shinzoPrepared]; !ok || r.scriptCheckpoint != nil || r.pendingSupply != nil ||
		r.prepTrip != nil || r.afterSupply != nil || r.returning {
		return ""
	}
	switch bead, jade := w.countItem(e, 19622), w.countItem(e, 19623); {
	case bead == 1 && jade == 0:
		return shinzoBeadCare
	case bead == 0 && jade == 1:
		return shinzoJadeCare
	}
	return ""
}

func (w *World) shinzoReentry(e *entity) string {
	key := w.shinzoCareKey(e)
	if _, returned := e.aiActor.resident.milestones[key]; !returned {
		return ""
	}
	return key
}

// Exchange the bead before leaving the victory room. Returning with the
// jade allows the holder to go straight to Shinzo after re-entering.
func (w *World) recallShinzoPatient(e *entity) bool {
	key := w.shinzoCareKey(e)
	if key == "" || key == shinzoBeadCare && e.floor != 30605 || key == shinzoJadeCare && e.floor != 30607 ||
		!w.belowEncounterHP(e, 75) || e.busy() || e.assistTask != nil || e.window != nil {
		return false
	}
	a := e.aiActor
	if _, used := a.resident.milestones[key]; used {
		a.goal = "新藏任务暂停 · 回诊后仍无法继续，保留任务物品"
		return true
	}
	home, why := w.checkReturnHome(e)
	if why != returnHomeAllowed || home.Floor != fishingVillage && home.Floor != fishingElderHouse ||
		w.hasItem(e, 19621) || w.automaticWarpBlocked(e) || !w.shinzoReentryFunded(e) {
		a.goal = "新藏任务暂停 · 核对记录点、诊费及往返羽毛，保留任务物品"
		return true
	}
	a.goal = "新藏任务 · 保留任务物品回渔村治疗"
	// returnHome saves the arrival. Include its receipt in that same save.
	if w.awardResidentMilestone(e, key, 0) && !w.returnHome(e) {
		delete(a.resident.milestones, key)
	}
	return true
}

// A ticket left behind, an unrelated legacy acceptance or cash alone
// cannot authorize a second trip. Keep the original return ticket intact.
func (w *World) shinzoReentryFunded(e *entity) bool {
	if _, back := w.playerHeldFeather(e, fishingVillage); back == nil {
		return false
	}
	n := w.careNurse(w.fishingResidentCircuit())
	if n == nil {
		return false
	}
	hp, mp := w.maxHPMP(e)
	cash := w.residentDiscretionaryGold(e) - healerCost(e, n, e.char.HP >= 0 && e.char.HP < hp, e.char.MP < mp)
	if _, out := w.playerHeldFeather(e, 5000); out != nil {
		return cash >= 0
	}
	o := w.playerFeatherOfferAt(e, fishingVillage, 5000)
	return o.shop != nil && o.good.price <= cash && w.freeBagSlots(e) > 6
}

func (w *World) shinzoNeedsClinic(e *entity) bool {
	_, mp := w.maxHPMP(e)
	return w.belowEncounterHP(e, 95) || e.char.MP >= 0 && e.char.MP*4 < mp*3
}
