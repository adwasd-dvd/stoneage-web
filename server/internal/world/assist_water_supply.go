package world

import (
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

func (w *World) needsRouteHerb(e *entity, step activities.NativeRouteStep) bool {
	return step.Item == waterBreathHerb && e.water >= 0 && waterBreathAssistEnabled(e) && w.countItem(e, step.Item) == 0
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
			w.dismissWindow(e)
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
