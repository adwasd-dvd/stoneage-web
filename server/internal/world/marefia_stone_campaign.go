package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The explicit simulation campaign parks its only MM at 70. A normal
// resident still reserves its last stone and keeps every rejected necklace.
func (w *World) stoneCampaignPet(e *entity) *Pet {
	if w.aiActors == nil || !isResident(e) || !w.aiActors.petFirstCampaign || !w.aiActors.adaptiveTraining || !residentCampaignProfile(e) ||
		e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.pets == nil || e.inv == nil ||
		e.party != nil || e.bus != nil || e.follow != nil || e.window != nil || e.busy() || e.assistTask != nil ||
		residentHasFreight(e) || e.char.Trans != 0 || e.eventNow(71) || !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) ||
		kingGateIncomplete(e) || !w.hasItem(e, 19624) {
		return nil
	}
	_, m, why := journeyPet(e)
	if why != "" || m == nil || m.TempNo != transPetRebel || m.incubating() || m.Level < 70 || m.Level >= 74 || !w.needsCampaignStones(e, m) {
		return nil
	}
	return m
}

// Only the reward of this exact exchange may be discarded. Native mixed
// necklaces vanish on drop, cannot be pooled, and block the next exchange.
// Never infer authorization from an existing item ID or a saved inventory.
func (w *World) rejectStoneRoll(e *entity, m *Pet, stone int, before inventory) {
	first := 19672 + (stone-19625)*4
	for i := data.EquipSlots; i < len(before); i++ {
		it := e.inv[i]
		if it == nil || it.ID < first || it.ID >= first+4 || it.QuestReward || it.Merged || it.count() != 1 || necklaceChange(m, it).safeGain() > 0 {
			continue
		}
		for _, old := range before {
			if old == it {
				return
			}
		}
		d := w.itemDef(it)
		if d == nil || d.UseFunc != "ITEM_useOtherEditBase" || !d.VanishDrop || poolable(d) || w.residentProtectedItem(d) {
			return
		}
		w.dropItem(e, i)
		if e.inv[i] == nil {
			w.recordAIProfile(e.aiActor, "灵石", "清理本次镶嵌中会降低成长或没有增益的混合项链")
		}
		return
	}
}

// Prefer later colors first. When one growth stat reaches 50, leftover
// stones of that color cannot preempt the next (earlier) native exchange.
func (w *World) stoneCampaignTarget(e *entity, m *Pet) stoneHunt {
	facts := MarefiaStoneReferences()
	var next stoneHunt
	for _, f := range facts {
		h := mmHunts[f.Script]
		if m.Alloc[h.stat] >= 50 {
			continue
		}
		if w.hasItem(e, h.Item) || e.floor == h.Floor || e.floor == h.start {
			return h
		}
		next = h
	}
	return next
}

func (w *World) stoneCampaignRecall(e *entity) bool {
	home, why := w.checkReturnHome(e)
	if why != returnHomeAllowed || home.Floor != fishingVillage && home.Floor != fishingElderHouse || w.kelFlightBlocked(e) {
		return false
	}
	e.aiActor.goal = "满石专训 · 回渔村补给和镶嵌"
	return w.returnHome(e)
}

func (w *World) stoneCampaignField(e *entity, m *Pet, h stoneHunt) bool {
	if e.x != h.X || e.y != h.Y || !h.ready(w, e) || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return false
	}
	// Fill a batch per paid departure, tapering near the cap. Keep space
	// for the next real drop and the grandmother's reward.
	want := min(12, max(2, 2*(50-m.Alloc[h.stat])))
	if w.countItem(e, h.Item) >= want {
		return w.stoneCampaignRecall(e)
	}
	if w.freeBagSlots(e) < 3 {
		if w.packMarefiaSupplies(e, 5) || w.discardResidentOverflow(e, true) {
			return true
		}
		// Native combat assigns up to three loot items to a player.
		if w.freeBagSlots(e) < 3 {
			return w.stoneCampaignRecall(e)
		}
	}
	if w.belowEncounterHP(e, 75) {
		care := basicResidentFieldRecovery()
		care.healHP, care.petHP = 75, 75
		return w.recoverWithAssist(e, care) || w.stoneCampaignRecall(e)
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.ProbMax <= 0 || w.residentDownBlocked(e, area.Index) {
		return false
	}
	if !w.now().Before(e.assist.nextEncounter) && !w.residentCaptureTripReady(e, aiWaypoint{x: e.x, y: e.y}) {
		return w.stoneCampaignRecall(e)
	}
	e.aiActor.goal = fmt.Sprintf("满石专训 · %s %d/%d", h.Name, w.countItem(e, h.Item), want)
	w.assistStationary(e, &e.assist.nextEncounter)
	return true
}

func (w *World) stoneCampaignDeparture(e *entity, h stoneHunt) bool {
	p := w.aiActors.scripts[h.Script]
	if p == nil || p.Floor != h.start || w.importedAssistRoutes[h.Script].script == nil || w.kelFlightBlocked(e) {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	if now.Before(r.nextScriptTrial) || r.lastScript == h.Script && now.Before(r.lastScriptUntil) {
		e.aiActor.goal = "满石专训 · 等待猎场路线冷却"
		return true
	}
	bid := residentBid{Goal: "script", Script: h.Script}
	if w.residentWorkBlocked(e, bid) {
		return false
	}
	if e.floor == h.start {
		if _, ok := w.residentScriptStart(e, p); !ok {
			return false
		}
		if !w.runResidentScoredAction(e, bid) {
			return false
		}
		// The regular world clock can spend several seconds per walkpos.
		// Account for this long approach on the current campaign run only.
		// beginArrival still sets its own normal encounter window.
		if run := r.script; run != nil && run.script == p && run.arrival == nil {
			travel := min(45*time.Minute, time.Duration(len(p.Code))*10*time.Second)
			if until := run.entryAt.Add(travel); run.expires.Before(until) {
				run.expires = until
			}
		}
		return true
	}
	if e.floor != fishingVillage {
		return false
	}
	id := []int{13071, 13066, 13067, 13070}[h.Item-19625]
	arrival := []activities.Point{{69, 51}, {63, 48}, {20, 36}, {74, 104}}[h.Item-19625]
	if !w.aiWalkable(h.start, arrival[0], arrival[1]) {
		return false
	}
	slot := -1
	for _, group := range []int{0, 1} {
		ticket := id - group*20
		arg := fmt.Sprintf("%d %d %d %d", group, h.start, arrival[0], arrival[1])
		if i := w.exactMarefiaFeather(e, ticket, arg); i >= 0 && !residentReservesQuestItem(e, ticket) {
			slot = i
			break
		}
		if w.hasItem(e, ticket) || w.poolItemCount(e, activities.ContractItem{ID: ticket}) > 0 {
			return false
		}
	}
	at := *e
	at.floor, at.x, at.y = h.start, arrival[0], arrival[1]
	if slot >= 0 {
		at = afterPracticeFlight(e, slot, h.start, arrival[0], arrival[1])
	}
	if _, ok := w.residentScriptStart(&at, p); !ok || w.arrivalDeparture(&at, p) != "" {
		return false
	}
	if slot < 0 {
		o := w.playerFeatherOffer(e, h.start)
		if o.shop == nil || o.good.def.ID != id && o.good.def.ID != id-20 || o.good.price <= 0 || o.good.price > min(7500, w.residentDiscretionaryGold(e)) || w.freeBagSlots(e) < 3 {
			return false
		}
		e.aiActor.goal = "满石专训 · 购买" + h.Gate.Village + "羽毛"
		return w.stepSouthPurchase(e, o)
	}
	w.itemUse(e, slot, 0)
	if e.floor != h.start {
		return false
	}
	w.saveAIActor(e)
	return true
}

func (w *World) stepMarefiaStoneCampaign(e *entity, m *Pet) bool {
	if m == nil || w.stoneCampaignPet(e) != m {
		return false
	}
	r := e.aiActor.resident
	if r.script != nil || r.sharedAssist != nil || r.returning || r.scriptCheckpoint != nil || r.defeats > 0 || w.residentTripCommitment(e) != "" {
		return false
	}
	if w.petAt(e, e.pets.Battle) == m {
		if r.petChoiceRoom != nil || w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) {
			return false
		}
		escort := w.fordVeteran(e, m)
		e.pets.Battle = -1
		for i, p := range e.pets.Pets {
			if escort != nil && p == escort {
				e.pets.Battle = i
			}
		}
		r.practicePet, r.previousBattlePet = nil, nil
		w.petsChanged(e)
	}
	h := w.stoneCampaignTarget(e, m)
	if h.Item == 0 || w.shinzoContactAt(fishingVillage, shinzoGrandmaContact) == nil {
		return false
	}
	c := w.fishingResidentCircuit()
	_, mp := w.maxHPMP(e)
	needCare := w.belowEncounterHP(e, 75) || e.char.MP*2 < mp
	switch e.floor {
	case h.Floor:
		return w.stoneCampaignField(e, m, h)
	case h.start:
		return w.stoneCampaignDeparture(e, h)
	case fishingElderHouse:
		w.walkAIResident(e, c.leaveHome[r.doorOffset])
		return true
	case c.marketFloor:
		offer := w.residentMeatOffer(e, c.marketFloor, false)
		if offer.shop == nil {
			w.walkAIResident(e, c.leaveMarket[r.doorOffset])
			return true
		}
		if goal := residentCounter(offer.shop); !goal.reached(e.x, e.y) {
			w.walkAIResident(e, goal)
			return true
		}
		return w.sellResidentSupplyOffer(e, offer)
	case fishingClinic:
		if !needCare {
			w.walkAIResident(e, c.leaveClinic[r.doorOffset])
		} else if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
		} else {
			n := w.careNurse(c)
			if n == nil || w.residentDiscretionaryGold(e) < healerCost(e, n, true, true) {
				return false
			}
			w.residentClinicAt(e, n, true, true)
		}
		return true
	case fishingVillage:
		if w.packMarefiaSupplies(e, 6) {
			return true
		}
		if w.hasItem(e, h.Item) {
			n := w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
			if w.marefiaSocketStone(e, n) != h.Item || w.freeBagSlots(e) < 1 {
				return false
			}
			if chebyshev(e, n) <= 1 {
				return w.socketResidentMarefia(e)
			}
			e.aiActor.goal = "满石专训 · 找祖母镶嵌" + h.Name
			w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
			return true
		}
		if needCare {
			w.walkAIResident(e, c.enterClinic[r.doorOffset])
			return true
		}
		if w.freeBagSlots(e) < 14 && w.residentMeatOffer(e, c.marketFloor, false).shop != nil {
			w.walkAIResident(e, c.enterMarket[r.doorOffset])
			return true
		}
		return w.stoneCampaignDeparture(e, h)
	case 31705, 31201, 30003:
		return w.stoneCampaignRecall(e)
	}
	return false
}
