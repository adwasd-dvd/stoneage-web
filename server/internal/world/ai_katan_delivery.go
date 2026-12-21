package world

import (
	"time"

	"sa/server/internal/data"
)

const katanDeliveryQuest = "katan-delivery"

// This authority lasts for one synchronous NPC conversation. The receipt
// and both slots must still match when the final OK is processed.
type katanDelivery struct {
	npc     *entity
	receipt *Item
	offer   exchangeOffer
}

func (w *World) planKatanDelivery(e *entity) *katanDelivery {
	if e.floor != 100 || !e.eventNow(35) {
		return nil
	}
	n := w.nearKatan(e, katanDeliveryQuest)
	if n == nil {
		return nil
	}
	return w.katanOffer(e, n)
}

func (w *World) katanReceipt(e *entity) (*Item, bool) {
	var receipt *Item
	// DelItem without a quantity removes every copy, including worn rings.
	for i, it := range e.inv {
		if it == nil || it.ID != 2607 {
			continue
		}
		if i < data.EquipSlots || receipt != nil || !it.QuestReward || it.count() != 1 || it.Inlay != "" || it.Merged || it.Name != "" || it.Magic != nil || it.InlaidDamage != nil {
			return nil, false
		}
		receipt = it
	}
	return receipt, true
}

// Checking an offer for travel does not authorize a conversation.
func (w *World) katanOffer(e, n *entity) *katanDelivery {
	k, b, _, g, ok := w.exSelect(e, n, 0)
	if !ok {
		return nil
	}
	receipt, valid := w.katanReceipt(e)
	if !valid {
		return nil
	}
	d := &katanDelivery{npc: n, offer: currentExchangeOffer(e, n, k, b, g), receipt: receipt}
	first := 223
	if d.receipt != nil {
		first = 221
		en := w.game.Battle.Enemies[93]
		if en == nil || en.TempNo != 171 || en.LvMin != 1 || en.LvMax != 1 || w.game.Battle.Temps[171] == nil {
			return nil
		}
	} else if w.freeBagSlots(e) < 1 || w.game.Items[2607] == nil {
		return nil
	}
	// Use the original slot order. Never skip a protected first match in
	// favour of another candidate or pick between duplicate eligible fish.
	var seen [2]bool
	for i, p := range e.pets.Pets {
		if p == nil {
			continue
		}
		index := p.TempNo - first
		if index < 0 || index > 1 || p.Level != 25 || p.EventPet {
			if d.offer.pets[i] != nil {
				return nil
			}
			continue
		}
		if seen[index] || d.offer.pets[i] != p || i == e.pets.Battle || !w.katanQuestPet(e, i) {
			return nil
		}
		seen[index] = true
	}
	if !seen[0] || !seen[1] {
		return nil
	}
	return d
}

func (w *World) allowResidentOffer(p, n *entity, o *exchangeOffer) bool {
	if isResident(p) && p.residentNPC != nil && p.residentNPC.handIn != nil && p.residentNPC.handIn.TempNo == 946 {
		return w.validPrincessOffer(p, n, o)
	}
	if isResident(p) && p.residentNPC != nil && p.residentNPC.kuga != nil {
		return w.validKugaVisit(p, n, o, *p.residentNPC.kuga)
	}
	if !isResident(p) || p.residentNPC == nil || p.residentNPC.katan == nil {
		return o.safeResidentHandIn(p)
	}
	d := p.residentNPC.katan
	if n != d.npc || d.offer != *o {
		return false
	}
	current := w.planKatanDelivery(p)
	return current != nil && *current == *d
}

func (w *World) stepKatanDelivery(e *entity) bool {
	d := w.planKatanDelivery(e)
	if d == nil {
		return false
	}
	n := d.npc
	at := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !at.reached(e.x, e.y) {
		w.walkAIResident(e, at)
		return true
	}
	result := e.captureResidentNPC()
	result.katan = d
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.talkNPC(e, n)
	for _, reply := range [][2]int{{seqExAccMain, BtnYes}, {seqExAccThankNew, BtnOK}} {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id || win.seq != reply[0] || win.exchange == nil || *win.exchange != d.offer {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, reply[1], "")
	}
	if d.receipt == nil && w.countItem(e, 2607) == 1 {
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordAIProfile(e.aiActor, "卡坦委托", "交付加格和邦恩吉，收好捕获证明")
		return true
	}
	if d.receipt != nil && e.eventDone(35) && !w.hasItem(e, 2607) {
		w.recordAIProfile(e.aiActor, "卡坦委托", "交付克邦凯斯、加克拉和捕获证明，领到修宝")
		return true
	}
	e.aiActor.resident.nextPetQuest = w.now().Add(time.Minute)
	return false
}

// Follow either pair out of Abu. Recheck the mobile collector and both
// slots on every step. Only the ordinary local plan may start the exchange.
func (w *World) stepKatanReturn(e *entity) bool {
	r := e.aiActor.resident
	// A clinic detour or a last level earned outside Abu can leave
	// a ready pair in the fishing village without an outbound road.
	village := e.floor == fishingVillage && r.circuit.villageFloor == fishingVillage && e.eventNow(35) &&
		!e.eventNow(4) && r.nativeRouteID == "" && r.defeats == 0 && !w.residentReturnNeedsClinic(e)
	if !village && e.floor != 10001 && len(r.katanRoad) == 0 {
		return false
	}
	road := r.katanRoad
	r.katanRoad = nil
	if (!village && e.floor != 10001 && e.floor != 100) || !e.eventNow(35) || e.eventDone(35) || w.residentTripCommitment(e) != "" {
		return false
	}
	if e.floor == 10001 {
		if slot, plan := w.katanRelay(e); slot >= 0 {
			if e.pets.Battle != slot && (w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) || !w.requestPetState(e, slot, "battle")) {
				return false
			}
			return w.stepResidentAbuTraining(e, plan, false)
		}
	}
	n := w.katanContact(e, katanDeliveryQuest)
	if n == nil {
		return false
	}
	d := w.katanOffer(e, n)
	if d == nil {
		return false
	}
	if village || e.floor == 10001 {
		exit, goal := aiWaypoint{x: 40, y: 3, exitFloor: 100}, "带达标的两只鱼离开阿布洞窟"
		if village {
			exit, goal = r.circuit.leaveVillage[r.doorOffset], "带达标的两只鱼离开渔村"
			if exit.exitFloor != 100 {
				return false
			}
		}
		if !w.walkPublicResidentExitWithin(e, exit, goal, 0) {
			return false
		}
		if e.floor == 100 {
			r.katanRoad, _ = w.residentFieldRouteTo(100, e.x, e.y, []aiWaypoint{{x: n.x, y: n.y}}, 0)
		}
		return true
	}
	if chebyshev(e, n) <= 12 {
		if !w.stepKatanDelivery(e) {
			return false
		}
		if e.eventNow(35) && !e.eventDone(35) && w.hasItem(e, 2607) == (d.receipt != nil) {
			r.katanRoad = road
		}
		return true
	}
	for len(road) > 1 && road[0].reached(e.x, e.y) {
		road = road[1:]
	}
	if len(road) == 1 {
		road[0] = aiWaypoint{x: n.x, y: n.y, radius: 1}
	}
	goal := road[0]
	if r.destination != goal || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y || len(r.path) == 0 {
		path := w.aiResidentPath(e, goal)
		if len(path) == 0 {
			// Only the native bridge guard can interrupt a field leg for combat.
			if r.defeats > 0 || w.blockingBridgeGuard(e.floor, 472, 297) == nil || !w.residentReadyForSea(e) || !w.residentSeaPetRouteReady(e, e.pets.Battle) || !w.tryResidentSeaBridge(e) {
				return false
			}
			r.katanRoad = road
			return true
		}
		if w.residentPathCrossesDownBlock(e, e.x, e.y, path) {
			return false
		}
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
	}
	r.katanRoad = road
	e.aiActor.goal = "带两只达标的鱼去找卡坦"
	w.walkAIResident(e, goal)
	return true
}
