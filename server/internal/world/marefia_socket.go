package world

import (
	"time"

	"sa/server/internal/data"
)

const mmSocketWalk = "mm-socket-grandma"

// The old return walk is suggested only in the late training stages.
func (w *World) mmPlayerStone(e *entity) int {
	if e.pets == nil {
		return 0
	}
	_, m, _ := journeyPet(e)
	if m == nil || m.Level < 65 {
		return 0
	}
	return w.mmSocketMaterial(e)
}

// Check the current owner's first native exchange, including preceding
// quest branches. event69_7 does not require the pet to reach level 65.
func (w *World) mmSocketMaterial(e *entity) int {
	if e.aiActor != nil || e.party != nil || e.inv == nil || e.pets == nil || !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return 0
	}
	_, m, block := journeyPet(e)
	if block != "" || m == nil || m.incubating() || m.Level >= 74 || m.Alloc == [4]int{50, 50, 50, 50} {
		return 0
	}
	n := w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
	if n == nil {
		return 0
	}
	_, b, _, _, ok := w.exSelect(e, n, 0)
	cost, _ := data.ArgField(b, "DelItem")
	id, count, valid := exFixedItem(cost)
	_, random := data.ArgField(b, "GetRandItem")
	if !ok || !random || !valid || count != 1 || id < 19625 || id > 19628 {
		return 0
	}
	return id
}

func (w *World) mmPlayerReturn(e *entity) bool {
	if w.importedAssistRoutes[mmSocketWalk].script == nil {
		return false
	}
	for _, s := range mmHunts {
		if e.floor == s.Floor && w.mmPlayerStone(e) != 0 {
			return true
		}
	}
	return false
}

// A one-shot follow-up belongs only to the actor and loot of this outing.
// No remembered title, reconnect or unrelated bag contents can start a flight.
type mmSocketTrip struct {
	actor  *entity
	hunt   stoneHunt
	until  time.Time
	landed bool
}

func (w *World) stepMMSocketTrip(e *entity) bool {
	a := e.aiActor
	r := a.resident
	trip := r.mmSocket
	if trip == nil {
		return false
	}
	r.mmSocket = nil
	if trip.actor != e || !w.now().Before(trip.until) || !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || r.script != nil || r.returning || r.sharedAssist != nil || e.assistTask != nil || e.follow != nil || e.busy() || e.window != nil || e.bus != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) {
		return false
	}
	s := trip.hunt
	if w.stoneCampaignPet(e) != nil {
		return false // Continue the batch before using the recorded return.
	}
	if !s.ready(w, e) || !s.needsGrowth(e) || !e.eventDone(69) || !e.eventDone(70) {
		return false
	}
	n := w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
	if n == nil || w.marefiaSocketStone(e, n) != s.Item {
		return false
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !trip.landed {
		if e.floor != s.Floor || e.x != s.X || e.y != s.Y || noWarpFloors[e.floor] || residentReservesQuestItem(e, 13062) {
			return false
		}
		slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
		if slot < 0 || w.freeBagSlots(e) == 0 && e.inv[slot].count() > 1 {
			return false
		}
		probe := *e
		probe.floor, probe.x, probe.y = fishingVillage, 65, 58
		if len(w.searchAIResidentPath(&probe, probe.x, probe.y, goal, 50)) == 0 {
			return false
		}
		before := w.countItem(e, 13062)
		w.itemUse(e, slot, 0)
		if e.floor == fishingVillage && e.x == 65 && e.y == 58 && w.countItem(e, 13062) == before-1 {
			trip.landed = true
			r.mmSocket = trip
			w.recordAIProfile(a, "灵石", "使用一张渔村单人羽毛，回村找祖母")
			w.saveAIActor(e)
		}
		return true
	}
	if e.floor != fishingVillage || w.freeBagSlots(e) < 1 {
		return false
	}
	if chebyshev(e, n) <= 1 {
		return w.socketResidentMarefia(e)
	}
	if len(w.searchAIResidentPath(e, e.x, e.y, goal, 50)) == 0 {
		return false
	}
	r.mmSocket = trip
	a.goal = "带" + s.Name + "找愿藏的祖母"
	w.walkAIResident(e, goal)
	return true
}
