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

// residentRecruitment is one party summon (#495). The requester asks for
// count slots; tiers widen the level range over time (see ai_resident_summon.go).
type residentRecruitment struct {
	aidPosts map[*entity]recruitmentAidPost
	purpose  string
	count    int
	joined   int
	started  time.Time
	until    time.Time
	tier     int
	// coming maps each responding resident to its arrival deadline.
	coming map[*entity]time.Time
	// waking reserves slots for paused residents brought online for this
	// summon until they respond or their deadline passes.
	waking map[*aiActorProfile]time.Time
	// refused residents dropped out once and are not asked again.
	refused  map[*aiActorProfile]bool
	woken    int
	sparring int
	// wakeBlocked notes that a paused resident could not be woken because the
	// active roster was full and nobody could yield; it limits panel updates.
	wakeBlocked bool
	joinedBy    [summonTierExtreme + 1]int
	// status is the latest response sent to the requester. It stays readable
	// on the handle after the summon has finished.
	status proto.AssistPartyRecruitStatus
}

func (w *World) AssistPartyRecruit(charID int, command proto.AssistPartyRecruit) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.aiActor != nil {
			return
		}
		switch command.Action {
		case "start":
			if _, reason := w.startPartySummon(e, command.Count, command.Purpose); reason != "" {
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

// startPartySummon is the shared summon entry (#495): the assist panel uses it
// for humans, and resident scripts or planners use it for residents. The
// request is (requester, purpose train|quest, slots 2–4); the level range and
// tier follow from the requester's level and elapsed time. The returned handle
// keeps its latest status after the summon ends.
func (w *World) startPartySummon(e *entity, slots int, purpose string) (*residentRecruitment, string) {
	if reason := w.startResidentRecruitment(e, slots, purpose); reason != "" {
		return nil, reason
	}
	return w.residentRecruitments[e], ""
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
	now := w.now()
	w.residentRecruitments[e] = &residentRecruitment{
		purpose: purpose, count: count, started: now, until: now.Add(residentRecruitmentWindow), tier: summonTierSameLevel,
		coming: make(map[*entity]time.Time), waking: make(map[*aiActorProfile]time.Time), refused: make(map[*aiActorProfile]bool),
	}
	w.aiActors.summons.Requests++
	w.reportResidentRecruitment(e, "searching", "等候同级居民自行响应")
	w.rebindLingeringSparring(e, w.residentRecruitments[e])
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
		// The button and its caption must name the same responder even
		// when a different responder just reported progress.
		var target *entity
		gap := 0
		for peer := range req.coming {
			if need := w.recruitmentAidGap(e, peer); need > 0 && (target == nil || peer.id < target.id) {
				target, gap = peer, need
			}
		}
		aidResidentID := 0
		if target != nil {
			aidResidentID = target.id
			hint := target.name + " · " + w.recruitmentAidHint(target, gap)
			if detail != "" {
				hint += " · " + detail
			}
			detail = hint
		}
		low, high := summonLevelRange(e, req.tier)
		req.status = proto.AssistPartyRecruitStatus{State: state, Purpose: req.purpose, Requested: req.count,
			Coming: len(req.coming) + len(req.waking), Joined: req.joined, Detail: detail, AidResidentID: aidResidentID,
			Tier: req.tier, LevelMin: low, LevelMax: high, Woken: req.woken, Sparring: req.sparring}
		status := req.status
		e.client.Send(&status)
	}
}

// A funded purchase still needs one free slot. Recheck the individual
// arrival deadline and capacity at the request, trade lock and settlement.
func (w *World) canRequestRecruitmentMedicine(leader, peer *entity) bool {
	req := w.residentRecruitments[leader]
	now := w.now()
	return req != nil && leader.aiActor == nil && now.Before(req.until) &&
		now.Before(req.coming[peer]) && w.freeBagSlots(peer) > 0
}

func (w *World) recruitmentAidAllowed(leader, peer *entity) bool {
	return w.recruitmentAidGap(leader, peer) > 0
}

func (w *World) recruitmentAidHint(peer *entity, gap int) string {
	hint := fmt.Sprintf("回复药还差 %d 石币，支援由你决定。", gap)
	if w.recentRecruitmentAid(peer) {
		hint += "同村同级的伙伴曾受助买药后入队。"
	}
	return hint
}

func (w *World) recruitmentAidGap(leader, peer *entity) int {
	if !w.canRequestRecruitmentMedicine(leader, peer) ||
		w.players[peer.id] != peer || peer.aiActor == nil || peer.aiActor.resident == nil ||
		peer.aiActor.owner != nil || peer.party != nil || peer.hidden() || peer.floor != fishingVillage ||
		activeWalkGear(peer).item != nil || !residentRecruiterPresent(leader) || w.recoveryItemSlot(peer) >= 0 {
		return 0
	}
	r := peer.aiActor.resident
	if r.recruitmentLeader != leader || !w.now().Before(r.recruitmentFundsUntil) {
		return 0
	}
	return w.recruitmentMedicineGap(peer)
}

func (w *World) settleRecruitmentAid(leader, peer *entity, amount int) {
	r := peer.aiActor.resident
	if amount > 0 {
		w.noteRecruitmentAid(leader, peer, aidFunded)
	}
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
		w.closeRecruitmentAid(req, peer)
		peer.aiActor.resident.recruitmentLeader = nil
	}
	clear(req.coming)
	clear(req.waking)
	switch state {
	case "expired":
		w.aiActors.summons.Expired++
		if req.joined < req.count {
			detail += " · " + w.summonShortfall(e, req)
		}
	case "ready":
		w.aiActors.summons.Filled++
	}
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
			for peer, deadline := range req.coming {
				switch {
				case w.players[peer.id] != peer || !peer.busy() && peer.window == nil && !w.availableResidentRecruit(leader, peer):
					w.dropSummonResponder(leader, req, peer, "有居民无法继续会合")
				case !now.Before(deadline):
					// Release the slot even if the responder is still in a battle or
					// another interaction; that interaction continues untouched and the
					// responder is not asked again.
					w.dropSummonResponder(leader, req, peer, peer.name+" 未能按时会合，空出名额继续召集")
				}
			}
			w.advanceSummon(leader, req, now)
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
	req := w.residentRecruitments[leader]
	if req != nil && req.refused[peer.aiActor] {
		return false
	}
	if peer.aiActor.sparring {
		// Sparring residents answer only the summon that created them.
		return r.recruitmentLeader == leader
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
	tier := summonTierSameLevel
	if req != nil {
		tier = req.tier
	}
	return summonLevelAccepts(leader, peer, tier, req != nil && req.purpose == "train")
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
		if req.openFor(peer.aiActor) <= 0 || residentRecruitmentSlots(leader) <= len(req.coming) ||
			!residentRecruiterAvailable(leader) || !w.availableResidentRecruit(leader, peer) {
			continue
		}
		if _, woke := req.waking[peer.aiActor]; woke {
			// A paused resident brought online for this summon answers it first.
			return leader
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
		w.bindSummonResponder(leader, w.residentRecruitments[leader], peer)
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
		w.dropSummonResponder(leader, req, peer, "一名居民找不到合规的会合路线")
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
	w.noteRecruitmentAid(leader, peer, aidJoined)
	w.closeRecruitmentAid(req, peer)
	r.recruitmentLeader = nil
	delete(req.coming, peer)
	req.joined++
	req.joinedBy[req.tier]++
	w.aiActors.summons.JoinedByTier[req.tier]++
	// Only a confirmed native join can identify a human summon. Keep
	// the older ambiguous wording out of the human cooperation rollup.
	milestone := fmt.Sprintf("响应第 %d 级召集并在渔村入队", req.tier)
	if leader.aiActor == nil && peer.party != nil && peer.party == leader.party && peer.aiActor.owner == leader && leader.isLeader() {
		milestone = fmt.Sprintf("响应真人第 %d 级召集并在渔村入队", req.tier)
	}
	w.recordAIProfile(peer.aiActor, "组队", milestone)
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
	if peer.aiActor.medic && w.recoveryItemSlot(peer) < 0 &&
		chebyshev(peer, leader) <= 3 && w.canRequestRecruitmentMedicine(leader, peer) {
		if !r.recruitmentFundsUntil.IsZero() {
			if !w.now().Before(r.recruitmentFundsUntil) {
				return false
			}
			// Asking is allowed at three tiles, but the volunteer can only
			// open a trade at one. Stay within speaking distance and never
			// restart the aid clock or open a trade on the player's behalf.
			if chebyshev(peer, leader) > 1 && w.recruitmentAidAllowed(leader, peer) {
				goal := aiWaypoint{x: leader.x, y: leader.y, radius: 1}
				nearby := func(x, y int) bool { return max(abs(x-leader.x), abs(y-leader.y)) <= 3 }
				if path := w.findAIPathWithin(peer, peer.x, peer.y, goal, 8, true, nil, nearby); len(path) > 0 {
					r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, peer.floor, peer.x, peer.y
					w.walkAIResident(peer, goal)
				}
			}
			return true
		}
		if w.recruitmentMedicineGap(peer) == 0 {
			return false
		}
		r.recruitmentFundsUntil = w.now().Add(30 * time.Second)
		w.residentTell(peer, leader, "我的回复药用完了。能在辅助的队伍页支援一点补给吗？")
		w.reportResidentRecruitment(leader, "gathering", "")
		w.postRecruitmentAid(peer, leader)
		return true
	}
	return false
}

func (w *World) stepRecruitmentMedicineShop(peer *entity) bool {
	if !peer.aiActor.medic || w.recoveryItemSlot(peer) >= 0 || w.freeBagSlots(peer) == 0 {
		return false
	}
	shops := w.recruitmentMedicineShops(peer)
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

func (w *World) recruitmentMedicineShops(peer *entity) []*entity {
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
	return shops
}

// Quote one dose without treating a voluntary gift as paid. The actual
// purchase still checks inventory, funds, and the seller at the counter.
func (w *World) recruitmentMedicinePrice(peer *entity) int {
	if !peer.aiActor.medic || peer.floor != fishingVillage || w.freeBagSlots(peer) == 0 || w.recoveryItemSlot(peer) >= 0 {
		return 0
	}
	_, best := w.aiMedicineOfferWithin(peer, w.recruitmentMedicineShops(peer), residentRecruitmentAidMax)
	door := w.fishingResidentCircuit().enterClinic[0]
	if w.residentRecruitExitPassable(peer, door) {
		if in, ok := w.gateArrival(peer, door, fishingClinic); ok {
			_, clinic := w.aiMedicineOfferWithin(in, w.recruitmentMedicineShops(in), residentRecruitmentAidMax)
			if clinic.price > 0 && (best.price == 0 || clinic.price < best.price) {
				return clinic.price
			}
		}
	}
	return best.price
}

// Match aiMedicineOffer before a voluntary transfer. A confirmed gift is
// already included in Gold and must never be counted a second time.
func (w *World) recruitmentMedicineGap(peer *entity) int {
	return max(0, w.recruitmentMedicinePrice(peer)-w.recruitmentMedicineFunds(peer))
}

func (w *World) recruitmentMedicineFunds(peer *entity) int {
	if w.aiActors.adaptiveTraining {
		return w.residentDiscretionaryGold(peer)
	}
	return peer.char.Gold
}
