package world

import (
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
)

// The seventh-floor spring is a password shop. Keep it out of the
// ordinary shop search and use the same one-bottle order as the visitor.
func (w *World) residentSupplyWalkReady(e *entity) bool {
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.assistTask != nil ||
		a.owner != nil || a.commission.State == "accepted" || a.sparring || r.script != nil || r.nativeRouteID != "" || r.sharedAssist != nil || r.returning || r.scriptCheckpoint != nil ||
		r.clinicVisited || r.afterSupply != nil || r.prepTrip != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	_, stone := sotProgress(e)
	return stone == 0
}

const abuWater, abuPrice = 2400, 100
const abuPassword = "给我力量吧神圣之水啊发出耀眼的光芒吧"

func (w *World) needsAbuWater(e *entity, maxMP int) bool {
	if e.char.MP < 0 || e.char.MP*2 >= maxMP || !w.residentHasHealingSpirit(e) || w.freeBagSlots(e) < 8 ||
		w.residentDiscretionaryGold(e)/8 < abuPrice || w.hasItem(e, abuWater) || w.energyShortfall(e, maxMP-e.char.MP) <= 0 {
		return false
	}
	return true
}

func (w *World) buyAbuWater(e *entity, maxMP int) bool {
	if e.floor != 10007 || !w.residentSupplyWalkReady(e) || e.aiActor.resident.defeats > 0 || !w.needsAbuWater(e, maxMP) {
		return false
	}
	n := w.abuCounter(e)
	if n == nil || chebyshev(e, n) > 1 {
		return false
	}
	w.face(e, n)
	w.shopTalk(e, n, abuPassword)
	if win := e.window; win == nil || win.kind != "shop" || win.npc != n.id || win.seq != seqShopBuy {
		return false
	}
	w.npcWindowReply(e.id, n.id, seqShopBuy, 0, "1|1")
	if win := e.window; win != nil && win.kind == "shop" && win.npc == n.id {
		w.dismissWindow(e)
	}
	if !w.hasItem(e, abuWater) {
		return false
	}
	if e.aiActor.resident.abuVisit == abuCounterStop {
		e.aiActor.resident.abuVisit = abuPurchased
	}
	w.recordAIProfile(e.aiActor, "supply", "气力不足，在阿布之泉花 100 石币买了一份阿布的水")
	w.saveAIActor(e)
	return true
}

func (w *World) abuCounter(e *entity) *entity {
	for _, n := range w.floors[10007] {
		if n.npc == nil || n.npc.Function != "ItemShop" || n.hidden() || n.x != 38 || n.y != 24 ||
			!slices.Contains(n.npc.Args, "file:genout/ss_10007_38_24") {
			continue
		}

		if word, ok := data.ArgField(n.npc.Arg, "buy_msg"); !ok || word != abuPassword || !strings.Contains(n.npc.Arg, "EVENT") || strings.Contains(n.npc.Arg, "LIMITSHOP") {
			return nil
		}
		goods := w.buyerShopGoods(e, n)
		if len(goods) != 1 {
			return nil
		}
		g := goods[0]
		if !isEnergyRecovery(g.def) || g.def.ID != abuWater || g.def.DropAtLogout || argNum(g.def.Argument, "气", 0) != 100 || g.price != abuPrice || g.fame > 0 {
			return nil
		}
		return n
	}
	return nil
}

// Start only the reviewed free walks. A catalog entry with the same name
// must never turn a supply trip into a different action.
func (w *World) abuRoutesReady() bool {
	expected := w.withAbuVisits(nil)
	if len(expected) != 5 {
		return false
	}
	for _, p := range expected {
		d := w.importedAssistRoutes[p.ID]
		if d.program == nil || !w.residentSharedAssistProgram(d.program) || w.aiActors.scripts[p.ID] != d.program || experienceSourceVersion(p) != experienceSourceVersion(d.program) {
			return false
		}
	}
	return true
}
func (w *World) startAbuWalk(e *entity, id string) bool {
	if !abuVisitWalk(id) || !w.abuRoutesReady() {
		return false
	}
	d := w.importedAssistRoutes[id]
	if d.program == nil || !w.startResidentSharedAssist(e, id, d.program.Title) {
		return false
	}
	e.aiActor.resident.sharedAssist.abuTrip = true
	return true
}

const (
	abuGateStop    = "gate"
	abuChallenged  = "challenged"
	abuCounterStop = "counter"
	abuPurchased   = "purchased"
	abuLeaving     = "retreat"
	abuExit        = "exit"
)

func (w *World) finishAbuWalk(e *entity, id string) {
	r := e.aiActor.resident
	r.abuVisit = ""
	switch id {
	case abuFromSixth, abuFromMarina:
		r.abuVisit = abuGateStop
	case abuToShop:
		r.abuVisit = abuCounterStop
	}
	w.saveAIActor(e)
}

func (w *World) stepAbuVisit(e *entity, mp int) bool {
	r := e.aiActor.resident
	if r.abuVisit == abuFromMarina {
		if w.stepNorthAbu(e, mp) {
			return true
		}
		r.abuVisit = ""
		return false
	}
	if e.floor != 10007 && r.abuVisit != "" {
		r.abuVisit = ""
	}
	if !w.residentSupplyWalkReady(e) {
		return false
	}
	if e.floor != 10007 {
		// A village resident can shop locally. Only detour from the sixth-floor
		// hunting spot, and never interrupt practice or a stone delivery.
		if e.floor != 10006 || max(abs(e.x-residentAbuSixthHunt.x), abs(e.y-residentAbuSixthHunt.y)) > 5 || r.defeats > 0 ||
			(abuVisitWalk(r.lastScript) && w.now().Before(r.lastScriptUntil)) || !w.needsAbuWater(e, mp) || !sotBattle.ready(w, e) {
			return false
		}
		if !residentAbuSixthHunt.reached(e.x, e.y) {
			if w.importedAssistRoutes[abuFromSixth].program == nil || len(w.searchAIResidentPath(e, e.x, e.y, residentAbuSixthHunt, 10)) == 0 {
				return false
			}
			w.walkAIResident(e, residentAbuSixthHunt)
			return true
		}
		return w.startAbuWalk(e, abuFromSixth)
	}
	switch {
	case e.x == 29 && e.y == 40 && (r.abuVisit == abuGateStop || r.abuVisit == abuChallenged):
		if r.abuVisit == abuGateStop && r.defeats == 0 && w.needsAbuWater(e, mp) && w.sotChallengeReady(e) {
			// Mark before opening the battle. On a loss or interrupted challenge
			// the gate offers the stairs back, never another immediate challenge.
			r.abuVisit = abuChallenged
			w.saveAIActor(e)
			attempted := false
			if sotBattle.challenge(w, e, sotBattle.guard(w, e, sotBattle.point), &attempted) {
				return true
			}
		}
		// Ordinary guided travel pauses at critical HP. Use the same public
		// stairs as other resident retreats even when all food is gone.
		r.abuVisit = abuLeaving
		fallthrough
	case r.abuVisit == abuLeaving && e.y >= 40:
		return w.leaveAbuSpring(e, true)
	case r.abuVisit == abuExit && e.y < 40:
		return w.leaveAbuSpring(e, false)
	case sotVictoryLanding(e) && r.abuVisit == abuChallenged:
		return w.continueAbuVisit(e, abuToShop)
	case e.x == 37 && e.y == 24 && (r.abuVisit == abuCounterStop || r.abuVisit == abuPurchased):
		if r.abuVisit == abuCounterStop && w.buyAbuWater(e, mp) {
			return true
		}
		return w.continueAbuVisit(e, abuToMarina)
	default:
		r.abuVisit = ""
		return w.buyAbuWater(e, mp)
	}
}

// Guided travel stops below 40% HP. Recover if possible and otherwise
// take the public exit instead of restarting the same paused walk.
func (w *World) continueAbuVisit(e *entity, id string) bool {
	r := e.aiActor.resident
	if w.belowEncounterHP(e, 40) {
		if w.recoverWithAssist(e, basicResidentFieldRecovery()) {
			return true
		}
	} else if (r.lastScript != id || !w.now().Before(r.lastScriptUntil)) && w.startAbuWalk(e, id) {
		return true
	}
	r.abuVisit = abuExit
	return w.leaveAbuSpring(e, false)
}

func (w *World) leaveAbuSpring(e *entity, beforeGuard bool) bool {
	exit := aiWaypoint{x: 34, y: 8, exitFloor: 100}
	reason := "从阿布之泉出洞回村休整"
	if beforeGuard {
		exit = aiWaypoint{x: 41, y: 48, exitFloor: 10006}
		reason = "查罕关前撤回阿布六层"
	}
	if !w.walkPublicResidentExit(e, exit, reason) {
		return false
	}
	if e.floor == exit.exitFloor {
		r := e.aiActor.resident
		r.abuVisit = ""
		r.lastScript, r.lastScriptUntil = abuRetreat, w.now().Add(20*time.Minute)
		r.returning = true
		w.saveAIActor(e)
	}
	return true
}
