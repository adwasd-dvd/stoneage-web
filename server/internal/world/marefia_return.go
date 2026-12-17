package world

import "sa/server/internal/data"

const katanSamugirWalk = "s2-5cf6e5eadf82"
const katanPracticeTrip = "mm-katan-practice-20"

// Project only the landing, so the nursery applies its normal admission,
// injury, encounter and campaign checks without moving or reserving a pet.
func (w *World) katanPracticeReturn(e *entity) (trainee *Pet, ticket int) {
	if e == nil || e.aiActor == nil || e.aiActor.resident == nil || e.floor != 1400 || !w.aiActors.expeditions || e.aiActor.owner != nil ||
		e.assistTask != nil || e.aiActor.resident.sharedAssist != nil || e.follow != nil || e.bus != nil || e.party != nil || e.busy() || e.window != nil ||
		!e.eventDone(70) || !w.hasItem(e, 19624) || w.residentTripCommitment(e) != "" || w.residentWorkBlocked(e, residentBid{Goal: "pet"}) {
		return nil, -1
	}
	at := *e
	at.floor, at.x, at.y = 1000, 92, 99
	slot := w.residentPetPracticeOffer(&at)
	if slot < 0 {
		return nil, -1
	}
	m := e.pets.Pets[slot]
	if m.LimitLevel != 20 || !w.residentMarefiaTrainee(&at, m) {
		return nil, -1
	}
	// Use only a carried single-person ticket; no purchases, group tickets
	// or recording feathers. Never automatically discard guarded cargo.
	if !noWarpFloors[e.floor] && !w.automaticWarpBlocked(e) && w.aiWalkable(1000, 92, 99) {
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			item := e.inv[i]
			if item == nil || item.ID != 13061 || item.QuestReward || item.Merged {
				continue
			}
			if d := w.itemDef(item); d != nil && d.UseFunc == "ITEM_useWarp" && d.Argument == "0 1000 92 99" && d.Field != 1 {
				return m, i
			}
		}
	}
	return m, -1
}

func (w *World) flyToPractice(e *entity, bid residentBid) bool {
	m, slot := w.katanPracticeReturn(e)
	if slot < 0 || m != bid.trainee || e.inv[slot] != bid.practiceFeather {
		return false
	}
	w.itemUse(e, slot, 0)
	if e.floor != 1000 {
		return false
	}
	w.recordResidentTravel(e, "卡坦解限后使用萨村单人羽毛，回村重新核对练宠条件")
	return true
}
