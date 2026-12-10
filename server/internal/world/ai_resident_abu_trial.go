package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"
)

const (
	residentAbuTrialFloor = 10006
	residentAbuTrialArea  = 78
	residentAbuTrialLimit = 3
)

type residentAbuTrial struct {
	until                              time.Time
	anchor                             aiWaypoint
	battles, experience, petExperience int
	unsafe                             bool
	walkBack, onWayHome                bool
}

func (w *World) startResidentAbuTrial(e *entity) bool {
	stop, trial := w.residentAbuTrialOffer(e)
	if trial == nil {
		return false
	}
	t := &e.aiActor.resident.training
	t.abuTrial, t.gateTransport = trial, stop
	if !w.stepResidentGateTransport(e, w.fishingTrainingTransport()) {
		return false
	}
	t.nextAbuTrial = w.now().Add(30 * time.Minute)
	return true
}

// The same outbound and return checks are used when evaluating pet treatment
// and before committing to the practice trip.
func (w *World) residentAbuTrialOffer(e *entity) (trainingTransportStop, *residentAbuTrial) {
	t, now := &e.aiActor.resident.training, w.now()
	if e.floor != fishingVillage || now.Before(t.nextAbuTrial) || w.fishingTrainingTransport() == nil {
		return trainingTransportStop{}, nil
	}
	for _, stop := range trainingTransportStops {
		if stop.floor != residentAbuTrialFloor || stop.encounter != residentAbuTrialArea {
			continue
		}
		trial := &residentAbuTrial{
			until: now.Add(6 * time.Minute), walkBack: e.eventNow(28) && w.hasItem(e, 2507),
		}
		landing, ok := w.residentAbuTrialLanding(e, stop, trial)
		if !ok || trial.walkBack && !w.residentAbuTrialWalkBackAvailable(e, landing) {
			return trainingTransportStop{}, nil
		}
		return landing, trial
	}
	return trainingTransportStop{}, nil
}

func (w *World) residentAbuTrialLanding(e *entity, stop trainingTransportStop, trial *residentAbuTrial) (trainingTransportStop, bool) {
	r := e.aiActor.resident
	home := w.elderPos(e)
	floor := w.game.Floors[home.Floor]
	if e.floor != fishingVillage || e.char.Level < 49 || e.char.Level > 60 ||
		e.party != nil || r.returning || r.script != nil || r.trainingRoute != nil || r.nativeRouteID != "" ||
		!w.now().Before(trial.until) || noWarpFloors[stop.floor] ||
		home.Floor != r.circuit.homeFloor && home.Floor != r.circuit.villageFloor ||
		floor == nil || !w.game.Tiles.Walkable(floor, home.X, home.Y) ||
		!w.residentAbuTrialReady(e, trial.walkBack) {
		return trainingTransportStop{}, false
	}
	landing, ok := w.trainingTransportLanding(stop)
	return landing, ok && w.trainingTransportTeamBlock(e, landing) == ""
}

func (w *World) residentAbuTrialWalkBackAvailable(e *entity, landing trainingTransportStop) bool {
	probe := *e
	probe.floor, probe.x, probe.y = landing.floor, landing.x, landing.y
	for i := len(residentAbuStairs) - 1; i >= 0; i-- {
		exit := residentAbuStairs[i].up
		warp, ok := w.game.WarpAt(probe.floor, exit.x, exit.y)
		if !ok || warp.ToFloor != exit.exitFloor || warp.Free != "" ||
			!exit.reached(probe.x, probe.y) && len(w.findAIResidentPath(&probe, probe.x, probe.y, exit, 140, false)) == 0 {
			return false
		}
		probe.floor, probe.x, probe.y = warp.ToFloor, warp.ToX, warp.ToY
	}
	r := e.aiActor.resident
	door := r.circuit.returnVillage[r.doorOffset]
	warp, ok := w.game.WarpAt(fishingOutskirts, door.x, door.y)
	if !ok || warp.ToFloor != fishingVillage || warp.Free != "" {
		return false
	}
	for _, point := range residentFishingRetreatRoads[1] {
		if max(abs(probe.x-point.x), abs(probe.y-point.y)) <= 55 &&
			(point.reached(probe.x, probe.y) || len(w.findAIResidentPath(&probe, probe.x, probe.y, point, 72, false)) > 0) {
			return true
		}
	}
	return false
}

func (w *World) residentAbuTrialReady(e *entity, walkBack bool) bool {
	t := &e.aiActor.resident.training
	sample := t.known[residentAbuTrialArea]
	if w.game.Battle == nil || w.Rules.EncounterRate <= 0 ||
		w.residentRecentTrainingDanger(e, t.known[-10001]) ||
		w.residentRecentTrainingDanger(e, sample) ||
		sample.Avoid && !sample.Team && abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.Until) ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	if walkBack {
		hp, _ := w.maxHPMP(e)
		if e.char.HP >= 0 && e.char.HP*5 < hp*4 || residentHasFreight(e) ||
			w.hasItemWhere(e, func(item *data.ItemDef) bool { return item.Type == data.ItemWares }) {
			return false
		}
	} else if !w.residentTrainingTransportReady(e) {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	return pet.HP*4 >= 3*w.petMaxHP(pet) && w.petLoyalty(e, pet) >= residentSafeBattleLoyalty
}

func (w *World) stepResidentAbuTrial(e *entity) bool {
	r := e.aiActor.resident
	t := &r.training
	trial := t.abuTrial
	if trial == nil {
		return false
	}
	otherTrip := e.party != nil || r.script != nil || r.nativeRouteID != "" || r.trainingRoute != nil
	if t.gateTransport.floor != 0 {
		if !t.gateLayover || e.floor != fishingVillage || otherTrip || r.returning || !w.now().Before(trial.until) {
			t.abuTrial = nil
			t.gateTransport = trainingTransportStop{}
		}
		return false
	}
	if trial.onWayHome {
		if e.floor == fishingVillage {
			t.abuTrial = nil
			w.recordAIProfile(e.aiActor, "阿布六楼短试练", "沿原生楼梯和山路步行回到渔村")
			w.saveAIActor(e)
			return false
		}
		if !otherTrip && w.walkResidentAbuTrialHome(e) {
			return true
		}
		t.abuTrial = nil
		return false
	}
	stillSolo := e.floor == residentAbuTrialFloor && !otherTrip
	reason := ""
	switch {
	case !stillSolo:
		reason = "下一项行程已接手"
	case trial.unsafe:
		reason = "战斗出现风险"
	case trial.battles >= residentAbuTrialLimit:
		reason = "达到三场战斗上限"
	case !w.now().Before(trial.until):
		reason = "达到试练时间上限"
	case r.returning || !w.residentAbuTrialReady(e, trial.walkBack):
		reason = "需要返程或养护"
	default:
		e.aiActor.goal = "阿布六楼短试练"
		markResidentActivity(e, activityTraining)
		w.walkResidentPracticeArea(e, trial.anchor, residentAbuTrialArea)
		return true
	}
	w.recordAIProfile(e.aiActor, "阿布六楼短试练", fmt.Sprintf("%s · %d 场，人物经验 +%d，出战宠经验 +%d",
		reason, trial.battles, trial.experience, trial.petExperience))
	if !stillSolo {
		t.abuTrial = nil
		return false
	}
	r.returning = true
	if trial.walkBack {
		trial.onWayHome = true
		w.saveAIActor(e)
		if w.walkResidentAbuTrialHome(e) {
			return true
		}
	}
	t.abuTrial = nil
	return w.travelAIResident(e)
}

func (w *World) walkResidentAbuTrialHome(e *entity) bool {
	if residentDungeonAt(e.floor) == &residentDungeons[1] {
		return w.walkPublicResidentExit(e, residentAbuStairs[e.floor-10001].up, "保留任务道具，沿阿布原生楼梯返程")
	}
	if e.floor == fishingOutskirts {
		r := e.aiActor.resident
		return w.walkResidentFishingRetreat(e) || w.walkPublicResidentExitWithin(e, r.circuit.returnVillage[r.doorOffset],
			"沿原生村口步行回渔村", residentTrainingGateReturnSteps)
	}
	return false
}
