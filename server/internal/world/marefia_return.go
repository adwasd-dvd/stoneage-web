package world

import "fmt"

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
		return m, w.samugirPracticeTicket(e)
	}
	return m, -1
}

func (w *World) samugirPracticeTicket(e *entity) int {
	return w.marefiaSoloFeather(e, samugirSoloFeather, "0 1000 92 99")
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

const samugirSoloFeather = 13061

// This is a route suggestion, not a shop quote or permission to use an item.
type MarefiaPractice struct {
	SoloItem       int `json:"soloItem"`
	ReturnSoloItem int `json:"returnSoloItem,omitempty"`
	Floor          int `json:"floor"`
	X              int `json:"x"`
	Y              int `json:"y"`
}

func samugirPractice() MarefiaPractice {
	return MarefiaPractice{SoloItem: samugirSoloFeather, Floor: fishingOutskirts, X: residentPetTrailAnchor.x, Y: residentPetTrailAnchor.y}
}

func (r MarefiaPractice) advice(flight string) string {
	return fmt.Sprintf("一代 MM 解限后可回萨村。%s步行过愿藏桥前检查太阳神首饰和战力。可到地图 %d（%d,%d）附近练到 20 级。", flight, r.Floor, r.X, r.Y)
}

func (r MarefiaPractice) publicAdvice(next int) string {
	if r.SoloItem == 13065 || r.SoloItem == 13067 {
		if trip := practiceTripFor(next); trip != nil && trip.item == r.ReturnSoloItem {
			return trip.publicAdvice()
		}
		return ""
	}
	if r.ReturnSoloItem == jajaSoloFeather {
		return kelReturnAdvice
	}
	return r.advice(fmt.Sprintf("单人羽毛 #%d 仅限未组队时使用，带货或携带 2609、2704 时勿飞。", r.SoloItem))
}

func (w *World) katanReturnAdvice(e *entity) string {
	flight := ""
	switch {
	case e.party != nil:
		flight = "组队时不能使用单人羽毛。"
	case residentHasFreight(e) || w.automaticWarpBlocked(e):
		flight = "当前有传送风险，先检查队伍和携带物，暂勿使用羽毛。"
	case w.samugirPracticeTicket(e) >= 0:
		flight = fmt.Sprintf("可检查萨村单人羽毛（%d）的使用条件。", samugirSoloFeather)
	}
	return samugirPractice().advice(flight)
}

// Native players may raise the cap without the resident campaign prerequisites.
func katanPracticeStage(e *entity, pet *Pet) bool {
	return e.floor == 1400 && pet != nil && !pet.Away && pet.Owner == e.char.ID && pet.TempNo == transPetRebel && pet.Level >= 15 && pet.Level < 20 && pet.LimitLevel == 20
}
