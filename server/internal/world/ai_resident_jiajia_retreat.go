package world

import "time"

const jiajiaCavernApproachSource = "jiajia-public-cavern-approach"

var residentJiajiaCrystalDoor = aiWaypoint{x: 56, y: 118, exitFloor: 200}

// Stay on the public exit road west of Jiajia. The northern bend at
// (540,362) is separated by cliffs. The last point joins the Namida road.
var residentJiajiaCrystalRoad = [...]aiWaypoint{
	{x: 540, y: 377}, {x: 510, y: 369}, {x: 480, y: 395}, {x: 450, y: 423}, {x: 431, y: 441},
}

type residentJiajiaCrystalRetreat struct {
	Step  int       `json:"step"`
	Until time.Time `json:"until"`
}

func (w *World) startResidentJiajiaCrystalRetreat(e *entity) bool {
	r := e.aiActor.resident
	if e.floor != jiajiaFreightCircuit.villageFloor || r.returning || r.script != nil || e.party != nil || e.bus != nil ||
		residentHasFreight(e) || !e.eventNow(31) || !w.hasItem(e, 2517) || w.residentNamidaReturnGate(e) == nil {
		return false
	}
	hp, _ := w.maxHPMP(e)
	plan, found := playerAssistPlan(playerQuestPrefix + "five-brothers")
	if !found || decisionHP(e.char.HP, hp) < 75 || w.residentQuestTrialBlock(e, plan) == "" {
		return false
	}
	door := residentJiajiaCrystalDoor
	warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
	if !ok || warp.Free != "" || warp.ToFloor != door.exitFloor {
		return false
	}
	probe := *e
	probe.floor, probe.x, probe.y = warp.ToFloor, warp.ToX, warp.ToY
	for _, goal := range residentJiajiaCrystalRoad {
		if !goal.reached(probe.x, probe.y) && len(w.findAIResidentPath(&probe, probe.x, probe.y, goal, 64, false)) == 0 {
			return false
		}
		probe.x, probe.y = goal.x, goal.y
	}
	r.jiajiaCrystalRetreat = &residentJiajiaCrystalRetreat{Until: w.now().Add(35 * time.Minute)}
	r.returning = true
	walking := w.stepResidentJiajiaCrystalRetreat(e)
	if walking {
		w.saveAIActor(e)
	}
	return walking
}

func (w *World) stepResidentJiajiaCrystalRetreat(e *entity) bool {
	r := e.aiActor.resident
	trip := r.jiajiaCrystalRetreat
	if trip == nil {
		return false
	}
	if trip.Step < 0 || trip.Step > len(residentJiajiaCrystalRoad) || !w.now().Before(trip.Until) ||
		e.party != nil || e.bus != nil || r.script != nil ||
		residentHasFreight(e) || !e.eventNow(31) || !w.hasItem(e, 2517) {
		r.jiajiaCrystalRetreat = nil
		w.saveAIActor(e)
		return false
	}
	switch e.floor {
	case jiajiaFreightCircuit.villageFloor:
		var walking bool
		w.trackResidentAssistTravel(e, jiajiaCavernApproachSource, assistTraceLimit, func() {
			walking = w.walkPublicResidentExitWithin(e, residentJiajiaCrystalDoor, "保留智慧晶石，从加加村步行返回柯奥", 85)
		})
		if walking {
			return true
		}
		r.returning = false
	case 200:
		if trip.Step < len(residentJiajiaCrystalRoad) && residentJiajiaCrystalRoad[trip.Step].reached(e.x, e.y) {
			trip.Step++
			w.saveAIActor(e)
		}
		if trip.Step == len(residentJiajiaCrystalRoad) {
			if r.assistTravel.source == jiajiaCavernApproachSource {
				if validJiajiaCavernApproach(r.assistTravel.trace) {
					w.finishResidentAssistTravel(e, jiajiaCavernApproachSource)
				} else {
					r.assistTravel = residentAssistTravel{}
				}
			}
			if w.walkResidentNamidaRetreat(e) {
				return true
			}
		} else {
			goal := residentJiajiaCrystalRoad[trip.Step]
			if r.destination == goal && len(r.path) != 0 || len(w.aiResidentPath(e, goal)) != 0 {
				e.aiActor.goal = "沿加鲁卡公共道路接上海底洞窟返程线"
				w.walkResidentAssistTravel(e, goal, jiajiaCavernApproachSource, assistTraceLimit)
				return true
			}
		}
	case 10203, 10202, 10201:
		if w.walkResidentKoaoRetreat(e) || w.stepResidentTearSeaRetreat(e) {
			return true
		}
	case 1100:
		r.stall = residentStall{}
		w.recordAIProfile(e.aiActor, "脱困助手结果", "持智慧晶石沿原生道路和海底洞窟关卡步行抵达柯奥")
	}
	r.jiajiaCrystalRetreat = nil
	w.saveAIActor(e)
	return false
}

// A checkpoint can resume after the village exit, but the public entry
// requires a witnessed, continuous approach from that actual public door.
func validJiajiaCavernApproach(trace []assistRouteMove) bool {
	if len(trace) == 0 || trace[0].From.Floor != jiajiaFreightCircuit.villageFloor {
		return false
	}
	join := residentJiajiaCrystalRoad[len(residentJiajiaCrystalRoad)-1]
	if trace[len(trace)-1].To != (assistRoutePoint{200, join.x, join.y}) {
		return false
	}
	crossed := false
	door := assistRoutePoint{jiajiaFreightCircuit.villageFloor, residentJiajiaCrystalDoor.x, residentJiajiaCrystalDoor.y}
	for _, step := range trace {
		if step.From.Floor == step.To.Floor {
			continue
		}
		if crossed || step.Through != door || step.To.Floor != residentJiajiaCrystalDoor.exitFloor {
			return false
		}
		crossed = true
	}
	return crossed
}
