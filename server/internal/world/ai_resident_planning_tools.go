package world

import "strings"

type residentPlanningSkill struct {
	ID    string `json:"id"`
	Steps string `json:"steps"`
}

const (
	residentProtectQuestSkill   = "核对携物限制和助手的原生下一步。记录点不可用时沿经核验的公开入口步行。途经无关怪可按赶路规则撤退，目标战斗保留原生判定。"
	residentFindTrainingSkill   = "先区分到不了、到得了但打不过、能打却没有收益。只选通过此刻原生检查的方案，用实际经验、耗时和战损验收；失败过的同路线等条件变化后再复查。"
	residentRaiseBattlePetSkill = "用当前忠诚、耐久和出战评分选现役，用预计满级能力选长线培养。原生补练有目标等级才开始，战宠需治疗时先准备补给。"
)

type residentBattleReadiness struct {
	Slot           int  `json:"slot"`
	Current        bool `json:"current"`
	Loyalty        int  `json:"loyalty"`
	Health         int  `json:"hpPercent"`
	BattleEligible bool `json:"passesBasicBattleChecks"`
	CurrentFit     int  `json:"currentFit,omitempty"`
}

type residentTrainingRouteCheck struct {
	ID           string `json:"id"`
	Floor        int    `json:"destinationFloor"`
	TravelBudget int    `json:"travelBudget"`
}

type residentAbuPracticeCheck struct {
	Floor            int    `json:"floor,omitempty"`
	Target           int    `json:"targetLevel,omitempty"`
	RecoveryPractice bool   `json:"recoveryPractice"`
	Blocked          string `json:"blocked,omitempty"`
}

type residentProtectedTrialCheck struct {
	DestinationFloor int  `json:"destinationFloor"`
	MaxBattles       int  `json:"maxBattles"`
	NeedsPetClinic   bool `json:"needsPetClinic"`
}

type residentTrainingChecks struct {
	NativeRoute    *residentTrainingRouteCheck  `json:"nativeRoute,omitempty"`
	RouteReasons   []residentStallAttempt       `json:"nativeRouteReasons,omitempty"`
	AbuPractice    residentAbuPracticeCheck     `json:"abuPractice"`
	ProtectedTrial *residentProtectedTrialCheck `json:"protectedWalkingTrial,omitempty"`
	BattlePets     []residentBattleReadiness    `json:"battlePets,omitempty"`
}

func residentStallPlanningSkills(stall residentStall, hasProtectedItems bool) ([]residentPlanningSkill, bool) {
	var skills []residentPlanningSkill
	if hasProtectedItems {
		skills = append(skills, residentPlanningSkill{"preserve-quest-items", residentProtectQuestSkill})
	}
	training := strings.Contains(stall.key.Kind, "练级") || strings.Contains(stall.key.Kind, "战宠")
	if training {
		skills = append(skills, residentPlanningSkill{"find-native-training", residentFindTrainingSkill},
			residentPlanningSkill{"prepare-battle-pet", residentRaiseBattlePetSkill})
	}
	return skills, training
}

// These checks run only when handing a qualifying stall to the planner. Use
// the ordinary eligibility rules so a model cannot price or authorize actions.
func (w *World) residentReadTrainingChecks(e *entity) *residentTrainingChecks {
	checks := &residentTrainingChecks{ProtectedTrial: w.residentReadProtectedTrial(e)}
	var blockedRoutes []residentStallAttempt
	if option, ok := w.inspectResidentNativeTraining(e, &blockedRoutes); ok {
		checks.NativeRoute = &residentTrainingRouteCheck{
			ID: option.script.ID, Floor: option.floor, TravelBudget: option.script.TravelBudget,
		}
	}
	checks.RouteReasons = blockedRoutes[:min(5, len(blockedRoutes))]
	practice, reason := w.inspectResidentAbuPetPractice(e, false)
	checks.AbuPractice = residentAbuPracticeCheck{
		Floor: practice.floor, Target: practice.target, RecoveryPractice: practice.recovery, Blocked: reason,
	}
	for slot, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.CommissionID != 0 {
			continue
		}
		fit := 0
		if w.residentBattlePetAvailable(e, slot) {
			fit = w.residentBattlePetValue(e, pet)
		}
		checks.BattlePets = append(checks.BattlePets, residentBattleReadiness{
			Slot: slot, Current: slot == e.pets.Battle, Loyalty: w.petLoyalty(e, pet),
			Health: decisionHP(pet.HP, w.petMaxHP(pet)), BattleEligible: fit > 0 && (slot == e.pets.Battle || pet.HP*2 >= w.petMaxHP(pet)), CurrentFit: fit,
		})
	}
	return checks
}

// This reports a verified walking return, including when the same native
// checks only pass after a clinic visit. Scheduling remains with the resident.
func (w *World) residentReadProtectedTrial(e *entity) *residentProtectedTrialCheck {
	r := e.aiActor.resident
	if e.floor != fishingVillage || !r.training.gateLayover || r.training.abuTrial != nil ||
		r.supportAssembly != nil || !e.eventNow(28) || !w.hasItem(e, 2507) {
		return nil
	}
	check := residentProtectedTrialCheck{DestinationFloor: residentAbuTrialFloor, MaxBattles: residentAbuTrialLimit}
	if _, trial := w.residentAbuTrialOffer(e); trial != nil && trial.walkBack {
		return &check
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || !w.residentAbuTrialNeedsPetTreatment(e, pet) {
		return nil
	}
	check.NeedsPetClinic = true
	return &check
}
