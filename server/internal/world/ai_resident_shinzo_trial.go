package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Restrict the pair tactics to the two actual independent bead holders.
func (w *World) shinzoFightPartner(e *entity, player *battle.Fighter) *battle.Fighter {
	ft := e.fight
	if e.floor != 30605 || w.aiActors == nil || !w.aiActors.petFirstCampaign || ft == nil || ft.room.pvp || len(ft.room.members) != 2 || ft.room.npc == nil || ft.room.npc != w.shinzoNPC(30605) ||
		!player.Alive() {
		return nil
	}
	leader, peer := ft.room.members[0], ft.room.members[1]
	if e != leader && e != peer || !w.shinzoParticipant(leader) || !w.shinzoParticipant(peer) ||
		leader.party == nil || !shinzoPairAvailable(leader, peer) || !leader.eventNow(69) || !peer.eventNow(69) ||
		!w.hasItem(leader, 19622) || !w.hasItem(peer, 19622) {
		return nil
	}
	if e == peer {
		peer = leader
	}
	other := peer.fight
	if other == nil || other.room != ft.room || other.b != ft.b || other.rescuePending {
		return nil
	}
	ally := ft.b.F[other.slot]
	if !ally.Alive() || ally.Side() != player.Side() {
		return nil
	}
	return ally
}

// Both pets and players can reach a dangerous front-row foe right
// away. Do not leave it attacking through an entire wave of helpers.
func (w *World) shinzoThreat(e *entity, player *battle.Fighter, target int) int {
	if w.shinzoFightPartner(e, player) == nil {
		return target
	}
	var best *battle.Fighter
	for _, foe := range e.fight.b.F {
		if foe.Alive() && foe.Enemy() && foe.Slot%battle.SideOffset >= battle.SideOffset/2 &&
			(best == nil || foe.Atk > best.Atk) {
			best = foe
		}
	}
	if best != nil && best.Atk*4 > e.fight.b.F[target].Atk*5 {
		return best.Slot
	}
	return target
}

// A pair can exhaust the wounded resident's MP while the other still
// has several casts. Check the partner's queued recovery first. This
// never issues an order to the partner or spends their supplies.
func (w *World) shinzoPairAid(e *entity, player *battle.Fighter) *battle.Command {
	ft := e.fight
	if player.HP*3 < player.MaxHP*2 || player.Status() == battle.StNocast {
		return nil
	}
	ally := w.shinzoFightPartner(e, player)
	if ally == nil || ally.HP*5 >= ally.MaxHP*3 {
		return nil
	}
	hp, _, missing := residentBattleHealthAfterAid(ft.room, ally)
	if missing <= 0 || hp*5 >= ally.MaxHP*3 {
		return nil
	}
	_, cost, spell := w.residentHealingSpirit(e, missing, player.MP, true, true)
	if spell == nil || spell.Target != data.MagicTargetOther || cost < 0 || cost > player.MP {
		return nil
	}
	return &battle.Command{Kind: battle.Magic, Target: ally.Slot, Magic: spell, MP: cost}
}

// Plan the walk only if another participant can make the same trip.
// Both must still arrive independently with their own beads. Never ask a
// player or an unrelated helper to join an experimental run.
func (w *World) shinzoPartner(e *entity) *entity {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !w.shinzoParticipant(e) {
		return nil
	}
	for _, p := range w.aiActors.profiles {
		if o := p.entity; o != e && w.shinzoParticipant(o) && shinzoPairAvailable(e, o) {
			return o
		}
	}
	return nil
}

// A departing third member may leave a gap in the roster. Never take
// control of a delegated team or disband a party with another member.
func shinzoPairAvailable(e, o *entity) bool {
	if e.party == nil {
		return o.party == nil
	}
	p := e.party
	if p != o.party || p.delegator != nil || !e.isLeader() || p.slots[1] != o {
		return false
	}
	for _, m := range p.slots[2:] {
		if m != nil {
			return false
		}
	}
	return true
}

func (w *World) shinzoParticipant(e *entity) bool {
	return residentCampaignProfile(e) && e.aiActor.owner == nil && e.aiActor.commission.State != "accepted" && e.char.Level == MaxLevel && e.char.Trans == 0 && e.eventDone(4) && !kingGateIncomplete(e) && !e.eventDone(69) && !e.eventDone(70) && !residentHasFreight(e)
}

func (w *World) shinzoFormationReady(e, n *entity) bool {
	if w.guardAttackRisk(e, n, n.name) == "" {
		return true
	}
	o := w.shinzoPartner(e)
	if o == nil || n != w.shinzoNPC(30605) {
		return false
	}
	if e.floor == fishingVillage {
		return e.party == nil
	}
	return e.floor == 30605 && e.isLeader() && e.party.slots[1] == o && o.party == e.party &&
		o.floor == e.floor && w.hasItem(o, 19622) && w.hasItem(e, 19622) && !w.belowEncounterHP(o, 75) && !w.belowEncounterHP(e, 75)
}

func (w *World) assembleShinzo(e, n *entity) bool {
	o := w.shinzoPartner(e)
	if o == nil || e.floor != 30605 || n == nil || w.guardAttackRisk(e, n, n.name) == "" {
		return false
	}
	e.aiActor.goal = "等持金珠的同伴一起挑战里昂蛙王"
	if e.party != nil || o.party != nil || o.floor != e.floor || o.busy() || o.window != nil || o.assistTask != nil || o.aiActor.resident.sharedAssist != nil || o.aiActor.resident.script != nil || !w.hasItem(o, 19622) || !w.hasItem(e, 19622) || chebyshev(o, n) > 1 || w.npcEnemyBusy(n) {
		return true
	}
	if w.belowEncounterHP(e, 75) {
		e.aiActor.goal = "保留金珠 · 自己或宠物耐久不足，暂缓挑战里昂蛙王"
		return true
	}
	if w.belowEncounterHP(o, 75) {
		e.aiActor.goal = "保留金珠 · 等同伴恢复耐久再挑战里昂蛙王"
		return true
	}
	if w.partyCandidate(o, e) != e {
		if chebyshev(e, o) > 1 {
			w.walkAIResident(e, aiWaypoint{x: o.x, y: o.y, radius: 1})
		}
		return true
	}
	w.joinPartyMain(o, e)
	if !w.talkShinzo(e, n) || e.fight == nil {
		if e.party != nil && e.fight == nil {
			w.leaveParty(e, false)
		}
	}
	return true
}

// The two independent participants do not own each other. After a defeat
// neither is scheduled for solo decisions until the leader releases the pair.
func (w *World) releaseShinzoParty(e *entity) bool {
	if e.floor != 30605 || !e.isLeader() || e.busy() {
		return false
	}
	o := w.shinzoPartner(e)
	if o == nil || e.aiActor.key == o.aiActor.key || o.floor != e.floor || o.busy() {
		return false
	}
	for _, m := range []*entity{e, o} {
		if !m.eventNow(69) || m.eventNow(70) || m.inv == nil || !w.hasItem(m, 19622) || w.hasItem(m, 19623) ||
			m.window != nil || m.assistTask != nil || m.bus != nil || m.follow != nil || w.residentTripCommitment(m) != "" {
			return false
		}
	}
	w.leaveParty(e, false)
	return true
}

func (w *World) prepareShinzoParty(e *entity) bool {
	if !w.aiActors.petFirstCampaign || !w.shinzoParticipant(e) || e.busy() || e.window != nil || e.assistTask != nil || e.aiActor.resident.sharedAssist != nil || e.aiActor.resident.script != nil || e.follow != nil || e.bus != nil {
		return false
	}
	// The fight releases the pair. Before a training recall can strand
	// either jade back in the village, keep the native exchange, return
	// walk and both Shinzo conversations together for each participant.
	if e.eventNow(69) && e.party == nil && e.inv != nil && e.pets != nil &&
		(e.floor == 30607 || e.floor >= 30602 && e.floor <= 30604) &&
		w.residentTripCommitment(e) == "" && w.shinzoLeg(e) == shinzoJade &&
		w.residentSharedAssistProgram(w.importedAssistRoutes[shinzoJade].program) && w.shinzoNPC(30602) != nil {
		if w.recoverWithAssist(e, basicResidentFieldRecovery()) {
			return true
		}
		if e.floor == 30607 && w.hasItem(e, 19623) && w.belowEncounterHP(e, 75) {
			if w.recoverWithAssist(e, fieldRecovery{healHP: 75, petHP: 75, medicine: true, spirits: true}) || w.recallShinzoPatient(e) {
				return true
			}
		}
		e.aiActor.goal = "找新藏 · " + shinzoJade
		if w.advanceShinzo(e, shinzoJade) {
			return true
		}
		// A rejected departure keeps its normal retry delay. Re-evaluate
		// route, quest and inventory every tick without starting other work.
		r := e.aiActor.resident
		return e.floor == 30607 && w.hasItem(e, 19623) && r.lastScript == shinzoJade && w.now().Before(r.lastScriptUntil)
	}
	if e.floor == 30605 && e.party == nil && w.hasItem(e, 19622) {
		care := basicResidentFieldRecovery()
		care.healHP, care.petHP = 95, 90
		if w.recoverWithAssist(e, care) {
			return true
		}
		// Ordinary care keeps a quarter of MP in reserve. If neither
		// medicine nor a cast above that reserve can make this pair fit
		// to fight, allow one affordable field heal and reassess.
		if e.eventNow(69) && !e.eventNow(70) && e.char.HP != 0 && !e.toxicated &&
			w.belowEncounterHP(e, 75) && w.shinzoPartner(e) != nil {
			care.healHP, care.petHP, care.mp, care.medicine = 75, 75, 0, false
			if w.recoverWithAssist(e, care) {
				return true
			}
		}
		if w.recallShinzoPatient(e) {
			return true
		}
	}
	if e.party != nil || e.aiActor.resident.returning {
		return false
	}
	key := w.shinzoReentry(e)
	// A knockout can send just one bead holder home before the pair
	// issues its usual clinical recall. Require an actual waiting partner,
	// the original preparation receipt and the untouched return fare.
	if key == "" && (e.floor == fishingElderHouse || e.floor == fishingVillage || e.floor == fishingClinic) && w.shinzoCareKey(e) == shinzoBeadCare && !w.hasItem(e, 19621) {
		if o := w.shinzoPartner(e); o != nil && o.floor == 30605 && w.shinzoCareKey(o) == shinzoBeadCare && w.shinzoReentryFunded(e) {
			if w.awardResidentMilestone(e, shinzoBeadCare, 0) {
				w.saveAIActor(e)
			}
			key = w.shinzoReentry(e)
		}
	}
	if e.eventNow(69) && key == "" {
		return false
	}
	c := w.fishingResidentCircuit()
	need := w.shinzoNeedsClinic(e)
	switch e.floor {
	case 5000, 300, 30600, 30606, 30601:
		if key == "" {
			return false
		}
		// Keep the paid journey on the existing scripted walks. The first
		// room leads to Shinzo, where the actual item determines the next leg.
		switch id := w.shinzoLeg(e); id {
		case shinzoFord, shinzoGate, shinzoFirst, shinzoExit:
			e.aiActor.goal = "回诊后重返新藏 · " + id
			w.advanceShinzo(e, id)
			return true
		}
		return false
	case fishingElderHouse:
		if key == "" {
			return false
		}
		w.walkAIResident(e, c.leaveHome[e.aiActor.resident.doorOffset])
	case fishingVillage:
		if key != "" && !need {
			if _, paid := e.aiActor.resident.milestones[key+":ticket"]; paid {
				if _, held := w.playerHeldFeather(e, 5000); held == nil {
					e.aiActor.goal = "新藏任务暂停 · 回诊补票已用或缺失，保留任务物品，不再扣费"
					return true
				}
			}
		}
		if key != "" && !need && w.shinzoRecoveryStock(e).shop == nil {
			r := e.aiActor.resident
			if r.lastScript == shinzoFlight && w.now().Before(r.lastScriptUntil) || !w.advanceShinzo(e, shinzoFlight) {
				e.aiActor.goal = "新藏任务 · 等待回诊后的出发条件"
			}
			return true
		}
		if key == "" && (w.shinzoPartner(e) == nil || !need && w.shinzoRecoveryStock(e).shop == nil) {
			return false
		}
		w.walkAIResident(e, c.enterClinic[e.aiActor.resident.doorOffset])
	case fishingClinic:
		if !need {
			if offer := w.shinzoRecoveryStock(e); offer.shop != nil {
				if goal := residentCounter(offer.shop); !goal.reached(e.x, e.y) {
					w.walkAIResident(e, goal)
					return true
				}
				if w.buyActivityShopItem(e, offer) {
					w.saveAIActor(e)
					return true
				}
			}
			w.walkAIResident(e, c.leaveClinic[e.aiActor.resident.doorOffset])
		} else if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
		} else if n := w.careNurse(c); n != nil && (key != "" && w.shinzoReentryFunded(e) ||
			key == "" && w.residentDiscretionaryGold(e) >= healerCost(e, n, true, true)) {
			w.residentClinicAt(e, n, true, true)
		} else {
			return false
		}
	default:
		return false
	}
	return true
}

// Keep energy for healing after the guardian fight. Price both village
// tickets first and leave room for quest items and the return journey.
func (w *World) shinzoRecoveryStock(e *entity) residentSupplyPurchase {
	if e.inv == nil || e.pets == nil || e.pets.freeCount() < 1 ||
		w.residentTripCommitment(e) != "" || e.eventNow(69) && w.shinzoReentry(e) == "" ||
		w.shinzoPartner(e) == nil && w.shinzoReentry(e) != shinzoJadeCare {
		return residentSupplyPurchase{}
	}
	cash, keepFree := w.residentDiscretionaryGold(e), 6
	for _, floor := range []int{fishingVillage, 5000} {
		if _, held := w.playerHeldFeather(e, floor); held == nil {
			offer := w.playerFeatherOfferAt(e, fishingVillage, floor)
			if offer.shop == nil {
				return residentSupplyPurchase{}
			}
			cash -= offer.good.price
			keepFree++
		}
	}
	if w.residentHasHealingSpirit(e) {
		short := w.energyShortfall(e, 80)
		// In a drawn-out paired fight, a second course can cover a
		// partner's depleted MP. Reprice after each actual bottle.
		if !w.hasItem(e, 19623) && w.shinzoPartner(e) != nil && cash > 19000 {
			short += 80
		}
		if o := w.energySupplyOffer(e, fishingClinic, cash/8, short, keepFree); o.shop != nil {
			return w.mmTravelBottles(e, o, cash/8, o.count)
		}
	}
	// Carry a second round of field rations for a retry after a loss.
	// A resident without a healing spirit needs the same provision.
	if w.kelDoses(e) < 8 {
		if o := w.campSupplyReserve(e, w.petAt(e, e.pets.Battle), keepFree); o.shop != nil && o.good.price <= cash/8 {
			o.count = 1
			return o
		}
	}
	return residentSupplyPurchase{}
}
