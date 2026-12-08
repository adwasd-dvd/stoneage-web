package world

import (
	"fmt"
	"time"

	"sa/server/internal/proto"
)

const (
	residentRecruitmentWindow = 3 * time.Minute
	residentRecruitmentAidMax = 100
)

type residentRecruitment struct {
	purpose string
	count   int
	joined  int
	until   time.Time
	coming  map[*entity]bool
}

func (w *World) AssistPartyRecruit(charID int, command proto.AssistPartyRecruit) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.aiActor != nil {
			return
		}
		switch command.Action {
		case "start":
			if reason := w.startResidentRecruitment(e, command.Count, command.Purpose); reason != "" {
				if w.residentRecruitments[e] != nil {
					w.reportResidentRecruitment(e, "gathering", reason)
				} else {
					e.client.Send(&proto.AssistPartyRecruitStatus{State: "unavailable", Detail: reason})
				}
			}
		case "cancel":
			w.finishResidentRecruitment(e, "cancelled", "已停止召集")
		case "aid":
			peer := w.players[command.ResidentID]
			if !residentRecruiterAvailable(e) || peer == nil || peer.busy() || chebyshev(e, peer) > 1 ||
				!w.recruitmentAidAllowed(e, peer) {
				w.reportResidentRecruitment(e, "gathering", "请靠近正在集合并请求补给的居民")
				return
			}
			w.openTradeSession(e, peer, &trade{aiRecruitmentAid: true})
		}
	})
}

func (w *World) startResidentRecruitment(e *entity, count int, purpose string) string {
	switch {
	case w.aiActors == nil || !w.aiActors.adaptiveTraining:
		return "此线路未开启居民自主组队"
	case w.residentRecruitments[e] != nil:
		return "已有召集正在进行"
	case count < 2 || count > 4 || (purpose != "train" && purpose != "quest"):
		return "请选择练级或陪任务，以及 2 到 4 名居民"
	case e.floor != fishingVillage:
		return "请先到渔村集合"
	case !residentRecruiterAvailable(e):
		return "请在可组队的状态下由队长发起"
	case residentRecruitmentSlots(e) < count:
		return "当前队伍空位不足，请调整召集人数"
	}
	if w.residentRecruitments == nil {
		w.residentRecruitments = make(map[*entity]*residentRecruitment)
	}
	w.residentRecruitments[e] = &residentRecruitment{
		purpose: purpose, count: count, until: w.now().Add(residentRecruitmentWindow), coming: make(map[*entity]bool),
	}
	w.reportResidentRecruitment(e, "searching", "等候居民自行响应")
	return ""
}

func residentRecruiterAvailable(e *entity) bool {
	return residentRecruiterPresent(e) && !e.busy()
}

func residentRecruiterPresent(e *entity) bool {
	return e.floor == fishingVillage && !e.hidden() && !e.isFollower() && e.fs&fsParty != 0
}

func residentRecruitmentSlots(e *entity) int {
	n := partyMax - 1
	if e.party != nil {
		for _, peer := range e.party.slots[1:] {
			if peer != nil {
				n--
			}
		}
	}
	return n
}

func (w *World) reportResidentRecruitment(e *entity, state, detail string) {
	if req := w.residentRecruitments[e]; req != nil {
		aidResidentID := 0
		for peer := range req.coming {
			if w.recruitmentAidAllowed(e, peer) && (aidResidentID == 0 || peer.id < aidResidentID) {
				aidResidentID = peer.id
			}
		}
		e.client.Send(&proto.AssistPartyRecruitStatus{State: state, Purpose: req.purpose, Requested: req.count,
			Coming: len(req.coming), Joined: req.joined, Detail: detail, AidResidentID: aidResidentID})
	}
}

func (w *World) recruitmentAidAllowed(leader, peer *entity) bool {
	req := w.residentRecruitments[leader]
	if leader.aiActor != nil || req == nil || !req.coming[peer] || !w.now().Before(req.until) ||
		w.players[peer.id] != peer || peer.aiActor == nil || peer.aiActor.resident == nil ||
		peer.aiActor.owner != nil || peer.party != nil || peer.hidden() || peer.floor != fishingVillage ||
		!residentRecruiterPresent(leader) || w.recoveryItemSlot(peer.inv) >= 0 {
		return false
	}
	r := peer.aiActor.resident
	return r.recruitmentLeader == leader && w.now().Before(r.recruitmentFundsUntil)
}

func (w *World) settleRecruitmentAid(leader, peer *entity, amount int) {
	r := peer.aiActor.resident
	r.recruitmentFundsUntil = w.now()
	r.recruitmentAidBudget = amount
	w.reportResidentRecruitment(leader, "gathering", fmt.Sprintf("%s 已收到 %d 石币用于补给", peer.name, amount))
}

func (w *World) finishResidentRecruitment(e *entity, state, detail string) {
	req := w.residentRecruitments[e]
	if req == nil {
		return
	}
	for peer := range req.coming {
		peer.aiActor.resident.recruitmentLeader = nil
	}
	clear(req.coming)
	if w.players[e.id] == e {
		w.reportResidentRecruitment(e, state, detail)
		if e.aiActor != nil {
			w.recordAIProfile(e.aiActor, "居民召集", fmt.Sprintf("%s · 到队 %d/%d", detail, req.joined, req.count))
		}
	}
	delete(w.residentRecruitments, e)
}

func (w *World) tickResidentRecruitments(now time.Time) {
	for leader, req := range w.residentRecruitments {
		switch {
		case w.players[leader.id] != leader, !residentRecruiterPresent(leader):
			w.finishResidentRecruitment(leader, "cancelled", "召集人已离开或当前不能组队")
		case !now.Before(req.until):
			w.finishResidentRecruitment(leader, "expired", "集合时间已结束")
		case residentRecruitmentSlots(leader) == 0:
			w.finishResidentRecruitment(leader, "ready", "队伍已满")
		default:
			for peer := range req.coming {
				if w.players[peer.id] != peer || !peer.busy() && peer.window == nil && !w.availableResidentRecruit(leader, peer) {
					delete(req.coming, peer)
					peer.aiActor.resident.recruitmentLeader = nil
					w.reportResidentRecruitment(leader, "gathering", "有居民无法继续会合")
				}
			}
		}
	}
}

func (w *World) availableResidentRecruit(leader, peer *entity) bool {
	if leader == peer || peer.aiActor == nil || peer.aiActor.owner != nil || peer.aiActor.resident == nil || peer.aiActor.suspended ||
		peer.party != nil || peer.busy() || peer.hidden() || peer.window != nil || peer.assistTask != nil || residentHasFreight(peer) {
		return false
	}
	r := peer.aiActor.resident
	if r.returning || r.script != nil || r.supportAssembly != nil || r.supportGate != nil ||
		r.fordeGather != nil || r.recruitmentLeader != nil && r.recruitmentLeader != leader {
		return false
	}
	if peer.aiActor.commission.ID != 0 {
		return false
	}
	// Preserve accepted tasks and economic commitments. Human invitations are
	// more attractive during ordinary discretionary training.
	switch r.intent.Goal {
	case "quest", "market", "forage", "freight":
		return false
	case "train":
		if leader.aiActor != nil && r.disposition.Sociability < 2 && r.familiarity(leader.aiActor.key) == 0 {
			return false
		}
	}
	if abs(peer.char.Level-leader.char.Level) > max(5, min(15, leader.char.Level/10)) {
		return false
	}
	return true
}

func (w *World) recruitFishingExit(e *entity) (aiWaypoint, bool) {
	switch e.floor {
	case fishingElderHouse:
		return fishingCircuit.leaveHome[0], true
	case fishingOutskirts:
		return fishingCircuit.returnVillage[0], true
	case fishingClinic:
		return w.fishingResidentCircuit().leaveClinic[0], true
	}
	return aiWaypoint{}, false
}

func (w *World) residentRecruitCanReachVillage(e *entity) bool {
	if e.floor == fishingVillage {
		return true
	}
	if exit, ok := w.recruitFishingExit(e); ok && w.residentRecruitExitPassable(e, exit) {
		return true
	}
	record, block := w.checkReturnHome(e)
	return block == returnHomeAllowed && record.Floor != e.floor && (record.Floor == fishingVillage || record.Floor == fishingElderHouse)
}

func (w *World) residentRecruitExitPassable(e *entity, exit aiWaypoint) bool {
	warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
	return ok && warp.Free == "" && warp.ToFloor == exit.exitFloor &&
		(exit.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, exit, 96)) > 0)
}

func (w *World) chooseResidentRecruitment(peer *entity) *entity {
	var best *entity
	for leader, req := range w.residentRecruitments {
		if req.count-req.joined <= len(req.coming) || residentRecruitmentSlots(leader) <= len(req.coming) ||
			!residentRecruiterAvailable(leader) || !w.availableResidentRecruit(leader, peer) {
			continue
		}
		if best == nil || leader.aiActor == nil && best.aiActor != nil ||
			(leader.aiActor == nil) == (best.aiActor == nil) && leader.id < best.id {
			best = leader
		}
	}
	return best
}

func (w *World) stepResidentRecruitment(peer *entity) bool {
	r := peer.aiActor.resident
	if len(w.residentRecruitments) == 0 {
		return false
	}
	leader := r.recruitmentLeader
	if leader == nil {
		leader = w.chooseResidentRecruitment(peer)
		if leader == nil || !w.residentRecruitCanReachVillage(peer) {
			return false
		}
		r.recruitmentLeader, r.recruitmentFundsUntil = leader, time.Time{}
		r.recruitmentAidBudget = 0
		w.residentRecruitments[leader].coming[peer] = true
		w.reportResidentRecruitment(leader, "gathering", peer.name+" 已响应，正在准备会合")
	}
	req := w.residentRecruitments[leader]
	if req == nil || !residentRecruiterPresent(leader) || !w.availableResidentRecruit(leader, peer) {
		return false
	}
	if leader.busy() {
		return true
	}
	peer.aiActor.goal = "前往渔村会合"
	if peer.floor != fishingVillage {
		if peer.floor == fishingClinic && (w.shopAIActor(peer) || w.stepRecruitmentMedicineShop(peer)) {
			return true
		}
		if exit, ok := w.recruitFishingExit(peer); ok && w.residentRecruitExitPassable(peer, exit) {
			w.walkAIResident(peer, exit)
			return true
		}
		if w.residentRecruitCanReachVillage(peer) {
			w.returnHome(peer)
			return true
		}
		delete(req.coming, peer)
		r.recruitmentLeader = nil
		w.reportResidentRecruitment(leader, "gathering", "一名居民找不到合规的会合路线")
		return false
	}
	if w.prepareResidentRecruitment(peer, leader) {
		return true
	}
	if chebyshev(peer, leader) > 1 {
		w.walkAIResident(peer, aiWaypoint{x: leader.x, y: leader.y, radius: 1})
		return true
	}
	if !w.canRecruitResident(leader, peer) {
		return false
	}
	if leader.aiActor != nil && leader.aiActor.resident != nil {
		leader.aiActor.resident.residentTeamUntil = w.now().Add(10 * time.Minute)
	}
	w.attachCompanion(leader, peer.aiActor)
	r.recruitmentLearning = leader.aiActor == nil
	r.recruitmentTrace = nil
	r.recruitmentLeader = nil
	delete(req.coming, peer)
	req.joined++
	w.recordAIProfile(peer.aiActor, "组队", "自主响应召集并在渔村入队")
	w.saveAIActor(peer)
	if req.joined >= req.count || residentRecruitmentSlots(leader) == 0 {
		w.finishResidentRecruitment(leader, "ready", "已完成集合")
	} else {
		w.reportResidentRecruitment(leader, "gathering", peer.name+" 已入队")
	}
	return true
}

func (w *World) prepareResidentRecruitment(peer, leader *entity) bool {
	r := peer.aiActor.resident
	hp, mp := w.maxHPMP(peer)
	if w.prepareResidentFieldRecovery(peer, hp, peer.char.HP >= 0 && peer.char.HP*4 < hp*3, peer.char.MP*3 < mp, true) ||
		w.recoverResidentFieldPet(peer) || w.equipResidentLoot(peer) || w.shopAIActor(peer) ||
		w.freeBagSlots(peer) == 0 && w.discardResidentOverflow(peer, true) {
		return true
	}
	w.improveResidentBattlePet(peer)
	w.maintainAIActorMount(peer)
	if w.stepRecruitmentMedicineShop(peer) {
		return true
	}
	if peer.aiActor.medic && w.recoveryItemSlot(peer.inv) < 0 &&
		w.residentDiscretionaryGold(peer) == 0 && leader.aiActor == nil && chebyshev(peer, leader) <= 3 {
		if r.recruitmentFundsUntil.IsZero() {
			r.recruitmentFundsUntil = w.now().Add(30 * time.Second)
			w.residentTell(peer, leader, "我的回复药用完了。能在辅助的队伍页支援一点补给吗？")
			w.reportResidentRecruitment(leader, "gathering", peer.name+" 请求补给支援")
		}
		return w.now().Before(r.recruitmentFundsUntil)
	}
	return false
}

func (w *World) stepRecruitmentMedicineShop(peer *entity) bool {
	if !peer.aiActor.medic || w.recoveryItemSlot(peer.inv) >= 0 || w.freeBagSlots(peer) == 0 {
		return false
	}
	var shops []*entity
	for _, shop := range w.floors[peer.floor] {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		counter := residentCounter(shop)
		if counter.reached(peer.x, peer.y) || len(w.searchAIResidentPath(peer, peer.x, peer.y, counter, 48)) != 0 {
			shops = append(shops, shop)
		}
	}
	if shop, _ := w.aiMedicineOffer(peer, shops); shop != nil {
		counter := residentCounter(shop)
		if counter.reached(peer.x, peer.y) {
			return w.restockAIMedicine(peer, []*entity{shop})
		}
		w.walkAIResident(peer, counter)
		return true
	}
	door := w.fishingResidentCircuit().enterClinic[0]
	if peer.floor != fishingVillage || !w.residentRecruitExitPassable(peer, door) {
		return false
	}
	shops = shops[:0]
	for _, shop := range w.floors[fishingClinic] {
		if shop.npc != nil && !shop.hidden() && ordinaryAIShop(shop) {
			shops = append(shops, shop)
		}
	}
	if shop, _ := w.aiMedicineOffer(peer, shops); shop == nil {
		return false
	}
	w.walkAIResident(peer, door)
	return true
}

func (w *World) observeHumanRecruitmentMove(leader *entity, move assistRouteMove, fixed bool) {
	if leader.aiActor != nil || !leader.isLeader() {
		return
	}
	for _, peer := range leader.party.slots[1:] {
		if peer == nil || peer.aiActor == nil || peer.aiActor.owner != leader || peer.aiActor.resident == nil {
			continue
		}
		r := peer.aiActor.resident
		if !r.recruitmentLearning || chebyshev(leader, peer) > ViewRadius {
			continue
		}
		trace := r.recruitmentTrace
		if !fixed || len(trace) == assistTraceLimit || len(trace) > 0 && trace[len(trace)-1].To != move.From {
			trace = nil
		}
		if fixed {
			trace = append(trace, move)
		}
		r.recruitmentTrace = trace
	}
}

func (w *World) settleHumanRecruitmentPractice(e *entity, room *battleRoom, xp int) {
	r := e.aiActor.resident
	owner := e.aiActor.owner
	if !r.recruitmentLearning || owner == nil || owner.aiActor != nil || room.practiceArea == nil || xp <= 0 ||
		len(room.members) == 0 || room.members[0] != owner {
		return
	}
	trace := optimizeAssistTrace(r.recruitmentTrace)
	r.recruitmentTrace = nil
	if w.publishAssistJourney(e, "跟随真人实战", trace) {
		w.publishResidentAssistFragments(e, "跟随真人实战", trace)
		w.recordAIProfile(e.aiActor, "学习", "跟随真人走过原生公共路线，获胜并得到经验后记入共用路线")
	}
}
