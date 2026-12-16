package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

var residentJiajiaFreightScript = activities.Script{
	ID: "native-jiajia-freight", Title: "渔村—加加村双向货运",
	Purpose:  "在渔村备齐两村羽毛，到加加村交货并捎回程行李。每站用本村价补下一轮羽毛。",
	Category: "生计", RunMinutes: 20, Code: [][]string{{"settle_jiajia_freight"}},
}

var (
	jiajiaFreightCircuit = aiResidentCircuit{villageFloor: 3000}
	jiajiaShuttleHome    = residentFreightStop{
		circuit: &fishingCircuit, floor: 2011,
		in: aiWaypoint{x: 103, y: 80, exitFloor: 2011}, out: aiWaypoint{x: 15, y: 21, exitFloor: fishingVillage}, cargo: 2407,
	}
	jiajiaShuttleAway = residentFreightStop{
		circuit: &jiajiaFreightCircuit, floor: 3011,
		in: aiWaypoint{x: 105, y: 66, exitFloor: 3011}, out: aiWaypoint{x: 15, y: 21, exitFloor: 3000}, cargo: 2412,
	}
)

func residentFreightProgram(id string) bool {
	return id == residentFreightScript.ID || id == residentJiajiaFreightScript.ID
}

func (w *World) residentJiajiaFreightReady(e *entity) (residentFreightShuttle, int) {
	r, now := e.aiActor.resident, w.now()
	if !w.aiActors.residentRescue || w.aiActors.scripts[residentJiajiaFreightScript.ID] == nil ||
		e.party != nil || e.busy() || e.aiActor.owner != nil || r.returning || residentIsNewcomer(e) ||
		r.script != nil || residentHasFreight(e) || r.freightAccount.LongRoute ||
		now.Before(r.nextFreight) || now.Before(r.nextScriptTrial) ||
		r.lastScript == residentJiajiaFreightScript.ID && now.Before(r.lastScriptUntil) ||
		w.aiActors.activeScriptTrials >= 6 || !w.residentFreightHasCapacity(e) {
		return residentFreightShuttle{}, 0
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 {
		return residentFreightShuttle{}, 0
	}
	travel := 0
	switch e.floor {
	case fishingVillage:
	case fishingElderHouse, fishingFreight.floor:
		travel = 60
	default:
		if w.jiajiaFreightCanReturnToFishing(e) {
			travel = 120
		} else if e.floor == samugirCircuit.villageFloor || e.floor == fishingOutskirts {
			travel = residentFreightRoadSeconds(r)
		} else {
			return residentFreightShuttle{}, 0
		}
	}
	plan, _, _ := w.residentFreightShuttlePlan(e, &jiajiaShuttleHome, &jiajiaShuttleAway)
	return plan, travel
}

func (w *World) jiajiaFreightCanReturnToFishing(e *entity) bool {
	return w.elderPos(e).Floor == fishingElderHouse &&
		!w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.Type == data.ItemWares || d.DropAtLogout })
}

func (w *World) residentJiajiaFreightOpportunity(e *entity, state residentDecisionState) (float64, string) {
	plan, travel := w.residentJiajiaFreightReady(e)
	if plan.legs == 0 {
		return 0, ""
	}
	units := fmt.Sprintf("渔村—加加村双向，每趟 %d 件", plan.units)
	return w.residentFreightQuoteValue(e, state, plan.net, plan.legs*residentFreightFlightSeconds+travel, units, true)
}

// Committed trips remain executable after a script interruption or server restart.
func (w *World) stepResidentJiajiaFreight(e *entity) bool {
	r := e.aiActor.resident
	account := &r.freightAccount
	if !account.LongRoute || e.party != nil || e.busy() {
		return false
	}
	home, away := &jiajiaShuttleHome, &jiajiaShuttleAway
	switch e.floor {
	case home.floor, home.circuit.villageFloor, away.floor, away.circuit.villageFloor:
	case fishingElderHouse:
		e.aiActor.goal = "取道族长家继续加加货运"
		w.walkAIResident(e, fishingCircuit.leaveHome[r.doorOffset])
		return true
	default:
		if w.jiajiaFreightCanReturnToFishing(e) && w.returnHome(e) {
			w.recordResidentTravel(e, "回渔村记录点续办已承诺的加加货运")
			return true
		}
		if !residentHasFreight(e) {
			w.pauseEmptyJiajiaFreight(e, "当前位置接不上货运路线，保留已有羽毛")
		}
		return false
	}
	for _, leg := range [][2]*residentFreightStop{{home, away}, {away, home}} {
		if slot := residentCargoSlot(e, leg[1]); slot >= 0 {
			// Preserve a paid shipment until its departure is safe. A resident
			// already on the destination side can still unload normally.
			if (e.floor == leg[0].floor || e.floor == leg[0].circuit.villageFloor) && w.questFeatherWouldDiscardItems(e) {
				e.aiActor.goal = "保留已付货物，等待处理任务麦克风后再飞行"
				return false
			}
			return w.residentFreightBetween(e, leg[0], leg[1], slot, false)
		}
	}
	if e.floor == away.floor || e.floor == away.circuit.villageFloor {
		home, away = away, home
	}
	clerk := w.freightClerk(home)
	_, count := w.residentFreightOffer(e, clerk, away)
	_, _, margin := w.residentFreightQuote(clerk, away)
	feather, cost, startup := w.residentFreightFlightOffer(e, home, away)
	if account.ShuttleLegs == 0 || count == 0 || feather < 0 || !startup && count*margin <= cost {
		w.pauseEmptyJiajiaFreight(e, "下一趟缺少可用羽毛、周转金或载货空间，保留已有羽毛")
		return false
	}
	return w.residentFreightBetween(e, home, away, -1, false)
}

func (w *World) pauseEmptyJiajiaFreight(e *entity, reason string) {
	r := e.aiActor.resident
	w.settleResidentFreightAccount(e)
	r.freightAccount = residentFreightAccount{}
	r.nextFreight = w.now().Add(10 * time.Minute)
	e.aiActor.goal = "加加货运暂缓，重新安排下一趟"
	w.recordAIProfile(e.aiActor, "货运暂缓", reason)
	w.saveAIActor(e)
}

func (w *World) stepResidentJiajiaFreightScript(e *entity, run *residentScriptRun) bool {
	r := e.aiActor.resident
	if !r.freightAccount.LongRoute && run.freightResult != nil {
		r.intent, r.nextIntent = residentIntent{}, time.Time{}
		w.finishResidentScript(e, fmt.Sprintf("渔村—加加双向货运完成，扣保证金和羽毛净收益 %+d 石币", *run.freightResult), true)
		return true
	}
	floor, x, y, gold := e.floor, e.x, e.y, e.char.Gold
	var acted bool
	if r.freightAccount.LongRoute {
		acted = w.stepResidentJiajiaFreight(e)
	} else {
		switch e.floor {
		case fishingVillage:
			acted = w.startResidentFreightShuttle(e, &jiajiaShuttleHome, &jiajiaShuttleAway)
		case fishingElderHouse:
			w.walkAIResident(e, fishingCircuit.leaveHome[r.doorOffset])
			acted = true
		case fishingFreight.floor:
			w.leaveResidentFreight(e, &jiajiaShuttleHome)
			acted = true
		default:
			if w.jiajiaFreightCanReturnToFishing(e) {
				acted = w.returnHome(e)
			} else if e.floor == samugirCircuit.villageFloor {
				w.walkAIResident(e, samugirCircuit.leaveVillage[0])
				acted = true
			} else if e.floor == fishingOutskirts {
				w.walkResidentFreightRoad(e, &fishingFreight)
				acted = true
			}
		}
	}
	if !acted {
		r.intent, r.nextIntent = residentIntent{}, time.Time{}
		w.finishResidentScript(e, "未能准备下一段货运，现有包裹与羽毛已保留", false)
	} else if e.floor != floor || e.x != x || e.y != y || e.char.Gold != gold {
		run.stagnant = 0
	}
	return true
}
