package world

const katanDeparture = "katan-second-flight"
const katanSecondValue = 6.5

// Reuse the personal feather kept by the first Qika walk. Quote the
// next hunt after spending it; the walk may need to buy a replacement.
func (w *World) katanFlightSlot(e *entity) int {
	if e.floor != 100 || !e.eventNow(35) || e.eventDone(35) || e.pets.freeCount() < 2 || !w.hasItem(e, 2607) || w.nearKatan(e, katanDeparture) == nil || e.aiActor.resident.scriptCheckpoint != nil || w.residentTripCommitment(e) != "" || w.automaticWarpBlocked(e) {
		return -1
	}
	if w.belowEncounterHP(e, 65) || e.aiActor.resident.defeats >= 2 {
		return -1
	}
	receipt, valid := w.katanReceipt(e)
	slot := residentFreightFeatherItemSlot(e, 13066)
	if !valid || receipt == nil || slot < 0 || !w.janFeatherValid(13066) || !w.Rules.ShareExp {
		return -1
	}
	p := w.aiActors.scripts[airlineFishPrepared]
	if w.katanTarget(e, p) == nil || w.katanTarget(e, w.aiActors.scripts[airlineFishSam]) == nil || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
		return -1
	}
	probe, bag := *e, *e.inv
	previewFeatherUse(&bag, slot)
	probe.inv, probe.floor, probe.x, probe.y = &bag, 3400, 63, 48
	if _, ok := w.residentScriptStart(&probe, p); !ok || !w.residentScriptReady(&probe, p) {
		return -1
	}
	orders, gap := w.residentScriptPreparation(&probe, p)
	if gap != nil {
		return -1
	}
	budget := w.residentRemedySource(&probe).budget
	for _, order := range orders {
		if order.kind != remedyBuy || order.npc == nil || order.npc.floor != probe.floor || order.gold > budget {
			return -1
		}
		budget -= order.gold
	}
	return slot
}

func (w *World) takeKatanFlight(e *entity) bool {
	slot := w.katanFlightSlot(e)
	if slot < 0 {
		return false
	}
	w.useWarp(e, slot, w.itemDef(e.inv[slot]))
	if e.floor != 3400 {
		return false
	}
	r := e.aiActor.resident
	r.intent.Until, r.nextIntent = w.now(), w.now()
	w.saveAIActor(e)
	return true
}
