package world

import (
	"fmt"
	"time"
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
}

func (w *World) startResidentAbuTrial(e *entity) bool {
	t := &e.aiActor.resident.training
	now := w.now()
	if e.floor != fishingVillage || now.Before(t.nextAbuTrial) {
		return false
	}
	npc := w.fishingTrainingTransport()
	if npc == nil {
		return false
	}
	for _, stop := range trainingTransportStops {
		if stop.floor != residentAbuTrialFloor || stop.encounter != residentAbuTrialArea {
			continue
		}
		t.abuTrial = &residentAbuTrial{until: now.Add(6 * time.Minute)}
		t.gateTransport = stop
		if !w.stepResidentGateTransport(e, npc) {
			return false
		}
		t.nextAbuTrial = now.Add(30 * time.Minute)
		return true
	}
	return false
}

func (w *World) residentAbuTrialLanding(e *entity, stop trainingTransportStop) (trainingTransportStop, bool) {
	r := e.aiActor.resident
	home := w.elderPos(e)
	floor := w.game.Floors[home.Floor]
	if e.floor != fishingVillage || e.char.Level < 49 || e.char.Level > 60 ||
		e.party != nil || r.returning || r.script != nil || r.trainingRoute != nil || r.nativeRouteID != "" ||
		!w.now().Before(r.training.abuTrial.until) || noWarpFloors[stop.floor] ||
		home.Floor != r.circuit.homeFloor && home.Floor != r.circuit.villageFloor ||
		floor == nil || !w.game.Tiles.Walkable(floor, home.X, home.Y) ||
		!w.residentAbuTrialReady(e) {
		return trainingTransportStop{}, false
	}
	landing, ok := w.trainingTransportLanding(stop)
	return landing, ok && w.trainingTransportTeamBlock(e, landing) == ""
}

func (w *World) residentAbuTrialReady(e *entity) bool {
	sample := e.aiActor.resident.training.known[residentAbuTrialArea]
	if w.game.Battle == nil || w.Rules.EncounterRate <= 0 ||
		w.residentRecentTrainingDanger(e, e.aiActor.resident.training.known[-10001]) ||
		w.residentRecentTrainingDanger(e, sample) ||
		sample.Avoid && !sample.Team && abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.Until) ||
		!w.residentTrainingTransportReady(e) || !w.residentBattlePetAvailable(e, e.pets.Battle) {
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
	case r.returning || !w.residentAbuTrialReady(e):
		reason = "需要返程或养护"
	default:
		e.aiActor.goal = "阿布六楼短试练"
		w.walkResidentPracticeArea(e, trial.anchor, residentAbuTrialArea)
		return true
	}
	t.abuTrial = nil
	w.recordAIProfile(e.aiActor, "阿布六楼短试练", fmt.Sprintf("%s · %d 场，人物经验 +%d，出战宠经验 +%d",
		reason, trial.battles, trial.experience, trial.petExperience))
	if !stillSolo {
		return false
	}
	r.returning = true
	return w.travelAIResident(e)
}
