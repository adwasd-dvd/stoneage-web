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

// waterBreathMargin is how many minutes of breath are left when a character
// without another breathing item turns back to the shore (#633). Underwater
// the native drain (CHAR_CheckWaterStatus) takes 3.3% of max HP each minute
// out of battle once the time is used up.
const waterBreathMargin = 10

// residentWaterDrainKind is the history kind of a drowning tick.
const residentWaterDrainKind = "缺氧扣血"

// waterBreathShort reports a character on a water floor whose breath is
// about to end, or has ended, with nothing left to eat.
func (w *World) waterBreathShort(e *entity) bool {
	return waterFloors[e.floor] && e.water >= 0 && e.water <= waterBreathMargin &&
		waterBreathAssistEnabled(e) && w.waterBreathSlot(e) < 0
}

// tearSeaHerbStep is the reviewed route's stop at the old fisher on the shore.
func tearSeaHerbStep() (activities.NativeRouteStep, bool) {
	if route := residentNativeRouteByID("jaruga-namida-training"); route != nil {
		for _, step := range route.Steps {
			if step.Action == activities.RouteCollect && step.Item == waterBreathHerb {
				return step, true
			}
		}
	}
	return activities.NativeRouteStep{}, false
}

// waterBreathExit is the next public exit toward the Tear Sea shore that the
// character can walk to from here: the shore warp first, then the reverse
// gates between the sections. Other water floors have no reviewed exit.
func (w *World) waterBreathExit(e *entity) (aiWaypoint, bool) {
	if e.floor != tearSeaFloor {
		return aiWaypoint{}, false
	}
	for _, exit := range residentTearSeaExits {
		if warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y); !ok || warp.ToFloor != exit.exitFloor || warp.Free != "" {
			continue
		}
		if exit.reached(e.x, e.y) || len(w.aiResidentPath(e, exit)) > 0 {
			return exit, true
		}
	}
	return aiWaypoint{}, false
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

// stepResidentWaterBreath keeps a resident (and the residents it leads)
// breathing underwater: with breath running out and no breathing item left,
// it walks up to the shore, takes a herb from the old fisher, and lets the
// plan continue; without a walkable exit or fisher it goes home (#633).
func (w *World) stepResidentWaterBreath(e *entity) bool {
	r := e.aiActor.resident
	if e.isFollower() || e.busy() || e.window != nil {
		return false
	}
	if r.waterResupply && !waterFloors[e.floor] {
		return w.stepResidentWaterResupply(e)
	}
	if r.returning || !waterFloors[e.floor] {
		r.waterResupply = false
		return false
	}
	short := false
	for _, member := range residentWaterParty(e) {
		short = short || w.waterBreathShort(member)
	}
	if !short {
		r.waterResupply = false
		return false
	}
	if !r.waterResupply {
		r.waterResupply, r.waterResupplyUntil = true, w.now().Add(10*time.Minute)
		w.pauseResidentTraining(e)
		w.recordAIProfile(e.aiActor, "水下补给", fmt.Sprintf("水中呼吸剩 %d 分钟，身上没有鱼鳃草，上岸找老渔民补给", e.water))
	}
	if exit, ok := w.waterBreathExit(e); ok && w.walkPublicResidentExit(e, exit, "水中呼吸将尽，沿原生出口上岸补给") {
		return true
	}
	r.waterResupply = false
	r.returning = true
	w.recordAIProfile(e.aiActor, "水下补给", "水中呼吸将尽，这里没有能走到的上岸出口，按原生规则回村补给")
	return false
}

// stepResidentWaterResupply takes the free herb on the shore for every
// resident in the party that has no breathing item.
func (w *World) stepResidentWaterResupply(e *entity) bool {
	r := e.aiActor.resident
	step, ok := tearSeaHerbStep()
	if r.returning || !ok || e.floor != step.Floor {
		r.waterResupply = false
		return false
	}
	var buyer *entity
	for _, member := range residentWaterParty(e) {
		if member.floor == e.floor && w.needsRouteHerb(member, step) {
			buyer = member
			break
		}
	}
	if buyer == nil {
		r.waterResupply = false
		w.recordAIProfile(e.aiActor, "水下补给", "已补到鱼鳃草，继续原来的计划")
		return false
	}
	npc := w.routeHerbFisher(step)
	if npc == nil || w.freeBagSlots(buyer) == 0 || w.now().After(r.waterResupplyUntil) {
		r.waterResupply, r.returning = false, true
		w.pauseResidentTraining(e)
		w.recordAIProfile(e.aiActor, "水下补给", "在岸边领不到鱼鳃草（找不到老渔民、背包已满或超时），回村补给")
		return false
	}
	if residentCounter(npc).reached(buyer.x, buyer.y) && w.collectRouteHerb(buyer, npc) {
		w.recordAIProfile(buyer.aiActor, "路线补给", "向老渔民领取鱼鳃草")
		return true
	}
	e.aiActor.goal = "上岸向老渔民领取鱼鳃草"
	goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkAIResident(e, goal)
		return true
	}
	// A follower trails the leader's previous tile: step once on the shore
	// to bring it into conversation range.
	for _, direction := range MOVE {
		x, y := e.x+direction[0], e.y+direction[1]
		if goal.reached(x, y) && w.residentWalkable(e, x, y) {
			w.walkAIResident(e, aiWaypoint{x: x, y: y})
			return true
		}
	}
	return true
}

// stepPlayerWaterBreath is the same rule inside an assist training task:
// short of breath underwater, walk up to the shore. There the task's route
// visits the old fisher again before the entrance (nativeTrainingRouteStep).
func (w *World) stepPlayerWaterBreath(e *entity, task *playerAssistTask) bool {
	if !w.waterBreathShort(e) {
		return false
	}
	exit, ok := w.waterBreathExit(e)
	if !ok {
		w.pausePlayerAssistTask(e, "水中呼吸将尽且没有鱼鳃草，请上岸补给后继续")
		return true
	}
	task.sendStatus(e, "running", "水中呼吸将尽且没有鱼鳃草，上岸找老渔民补给", false)
	route := activities.Route{Floor: e.floor, At: activities.Point{exit.x, exit.y}, To: exit.exitFloor, Action: activities.RouteWarp}
	w.walkPlayerAssistRoute(e, task, route, exit)
	return true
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
