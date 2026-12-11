package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
)

func waterBreathAssistEnabled(e *entity) bool {
	if e.assist.waterBreath {
		return true
	}
	if e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	run := e.aiActor.resident.script
	return run == nil || !run.suppressWaterBreath
}

// needsRouteHerb: the route's free herb is taken when no breathing item of
// any length is in the bag.
func (w *World) needsRouteHerb(e *entity, step activities.NativeRouteStep) bool {
	return step.Item == waterBreathHerb && e.water >= 0 && waterBreathAssistEnabled(e) && w.waterBreathSlot(e) < 0
}

func (w *World) routeHerbFisher(step activities.NativeRouteStep) *entity {
	for _, npc := range w.floors[step.Floor] {
		if npc.npc != nil && !npc.hidden() && npc.npc.IsTearSeaFisher() && npc.x == step.At[0] && npc.y == step.At[1] {
			return npc
		}
	}
	return nil
}

// Accept only the original free exchange's prompts. The native NPC commits the item.
func (w *World) collectRouteHerb(e, npc *entity) bool {
	if e.busy() || e.window != nil {
		return false
	}
	w.talkNPC(e, npc)
	defer func() {
		if e.window != nil && e.window.npc == npc.id {
			e.window = nil
		}
	}()
	for range 8 {
		win := e.window
		if win == nil || win.npc != npc.id {
			break
		}
		var button int
		switch win.seq {
		case seqExAccMain:
			button = win.buttons & BtnNext
			if button == 0 {
				button = win.buttons & BtnYes
			}
		case seqExAccThankNew:
			button = win.buttons & BtnNext
			if button == 0 {
				button = win.buttons & BtnOK
			}
		}
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, npc.id, win.seq, button, "")
	}
	return w.countItem(e, waterBreathHerb) > 0
}

func (w *World) collectResidentRouteHerb(leader *entity, title string, step activities.NativeRouteStep) bool {
	resident := leader.aiActor.resident
	var buyer *entity
	if w.needsRouteHerb(leader, step) {
		buyer = leader
	} else if residentOwnTeam(leader) {
		for _, member := range leader.party.slots[1:] {
			if member != nil && w.needsRouteHerb(member, step) {
				buyer = member
				break
			}
		}
	}
	if buyer == nil {
		resident.nativeRouteStep++
		resident.nativeRouteFailures, resident.nativeRouteRetry = 0, time.Time{}
		return true
	}
	npc := w.routeHerbFisher(step)
	if npc == nil || w.freeBagSlots(buyer) == 0 {
		return w.failResidentNativeRoute(leader, title, "找不到老渔民或需要先为鱼鳃草腾出背包空间")
	}
	if residentCounter(npc).reached(buyer.x, buyer.y) && buyer.floor == npc.floor && w.collectRouteHerb(buyer, npc) {
		resident.nativeRouteFailures, resident.nativeRouteRetry = 0, time.Time{}
		w.recordAIProfile(buyer.aiActor, "路线补给", "向老渔民领取鱼鳃草")
		return true
	}
	goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
	if !goal.reached(leader.x, leader.y) && len(w.aiResidentPath(leader, goal)) > 0 {
		w.walkAIResident(leader, goal)
		return true
	}
	// A follower trails the leader's previous tile. Make a short step on the
	// shore to bring the next party member into conversation range.
	if buyer != leader && goal.reached(leader.x, leader.y) {
		for _, direction := range MOVE {
			x, y := leader.x+direction[0], leader.y+direction[1]
			if goal.reached(x, y) && w.residentWalkable(leader, x, y) {
				w.walkAIResident(leader, aiWaypoint{x: x, y: y})
				return true
			}
		}
	}
	return w.retryResidentNativeRoute(leader, title, "等队员到老渔民面前完成鱼鳃草对话")
}

// residentWaterDrainKind is the history kind of a drowning tick.
const residentWaterDrainKind = "缺氧扣血"

// The original sells no breathing item and keeps no stock for later: the
// fish of the Tear Sea drop 鱼鳃草 (30多格斯 5%, 40史比特 / 50奥特普 /
// 50伊克多 3%, 50史菲洛 1%, enemy1.txt, per mille as in ENEMY_createEnemy)
// and a dose lasts 60 minutes. A resident that arrives without one keeps
// fighting for a drop; the native drain (3.3% of max HP a minute, out of
// battle only) is weighed as part of that choice (#633).
const (
	// residentDrownLeavePercent: drowning with no item and HP below this
	// share of max HP after field recovery, the resident leaves.
	residentDrownLeavePercent = 40
	// residentDrownPatience: drowning this long without a drop, it leaves.
	residentDrownPatience = 20 * time.Minute
	// residentDrownComeBack: after leaving, water routes wait this long.
	residentDrownComeBack = 30 * time.Minute
)

// drowning reports a character on a water floor with no breath left and
// nothing to eat, whose HP the native drain is taking.
func (w *World) drowning(e *entity) bool {
	return waterFloors[e.floor] && e.water == 0 && waterBreathAssistEnabled(e) && w.waterBreathSlot(e) < 0
}

// residentWaterParty is the resident and every resident in its party.
func residentWaterParty(e *entity) []*entity {
	members := []*entity{e}
	if e.isLeader() {
		for _, member := range e.party.slots[1:] {
			if member != nil && member.aiActor != nil && member.aiActor.resident != nil {
				members = append(members, member)
			}
		}
	}
	return members
}

// residentDrownRisk is why a drowning party should leave the water, or "".
// Field recovery (prepareAIResident) has already had its turn this step.
func (w *World) residentDrownRisk(e *entity) string {
	r := e.aiActor.resident
	var drowning *entity
	for _, member := range residentWaterParty(e) {
		if w.drowning(member) {
			drowning = member
			break
		}
	}
	if drowning == nil {
		r.drownSince = time.Time{}
		return ""
	}
	now := w.now()
	if r.drownSince.IsZero() {
		r.drownSince = now
		w.recordAIProfile(e.aiActor, "水下呼吸", "水中呼吸用完且身上没有鱼鳃草，继续打怪等掉落，耐久见低就离开")
	}
	maxHP, _ := w.maxHPMP(drowning)
	if hp := drowning.char.HP; hp >= 0 && hp*100 < maxHP*residentDrownLeavePercent {
		return fmt.Sprintf("没有鱼鳃草，缺氧扣血后耐久低于%d%%且补不回来", residentDrownLeavePercent)
	}
	if now.Sub(r.drownSince) >= residentDrownPatience {
		return fmt.Sprintf("缺氧 %d 分钟仍没打到鱼鳃草", int(residentDrownPatience/time.Minute))
	}
	return ""
}

// stepResidentWaterBreath: underwater without breath or grass, a resident
// keeps training for a drop while its HP holds; when the drain wins it
// leaves by the native return and water routes wait a while.
func (w *World) stepResidentWaterBreath(e *entity) bool {
	r := e.aiActor.resident
	if e.isFollower() || e.busy() || r.returning || !waterFloors[e.floor] {
		if !waterFloors[e.floor] {
			r.drownSince = time.Time{}
		}
		return false
	}
	reason := w.residentDrownRisk(e)
	if reason == "" {
		return false
	}
	r.drownSince = time.Time{}
	r.waterComeBack = w.now().Add(residentDrownComeBack)
	r.returning, r.clinicVisited = true, false
	w.pauseResidentTraining(e)
	r.training.assigned = false
	w.recordAIProfile(e.aiActor, "水下呼吸", reason+fmt.Sprintf("，先离开水下，%d 分钟后再考虑回来", int(residentDrownComeBack/time.Minute)))
	return false
}

// residentWaterRouteWait reports a water route the resident left for lack
// of breath a short while ago.
func (w *World) residentWaterRouteWait(e *entity, destinationFloor int) bool {
	return waterFloors[destinationFloor] && w.now().Before(e.aiActor.resident.waterComeBack)
}

// residentWaterTransportBlocked keeps the training transport from dropping
// residents straight into the water without a breathing item or during the
// hold after a drowning retreat. Without one the native route goes by the
// old fisher on the shore instead.
func (w *World) residentWaterTransportBlocked(e *entity, stop trainingTransportStop) bool {
	if !waterFloors[stop.floor] {
		return false
	}
	if w.residentWaterRouteWait(e, stop.floor) {
		return true
	}
	for _, member := range residentWaterParty(e) {
		if waterBreathAssistEnabled(member) && member.water <= 0 && w.waterBreathSlot(member) < 0 {
			return true
		}
	}
	return false
}

// stepPlayerWaterBreath is the same rule inside an assist training task.
func (w *World) stepPlayerWaterBreath(e *entity, task *playerAssistTask) bool {
	if !w.drowning(e) {
		return false
	}
	maxHP, _ := w.maxHPMP(e)
	if hp := e.char.HP; hp < 0 || hp*100 >= maxHP*residentDrownLeavePercent {
		task.sendStatus(e, "running", "水中呼吸已用完：鱼鳃草进入后打怪会掉落，记得及时吃", false)
		return false
	}
	w.pausePlayerAssistTask(e, "没有鱼鳃草，缺氧扣血后耐久过低，请先离开水下；鱼鳃草进入后打怪会掉落，记得及时吃")
	return true
}
