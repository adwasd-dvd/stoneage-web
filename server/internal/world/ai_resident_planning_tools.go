package world

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

type residentPlanningSkill struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Steps   string `json:"steps"`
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

type residentPetQuoteCheck struct {
	Name    string `json:"name"`
	Level   int    `json:"level"`
	Price   int    `json:"price"`
	Blocked string `json:"blocked,omitempty"`
}

type residentPetAcquisitionChecks struct {
	FreePetSlots     int                     `json:"freePetSlots"`
	FreeStorageSlots int                     `json:"freeStorageSlots"`
	MarketBlocked    string                  `json:"marketBlocked,omitempty"`
	MarketRetryAfter int                     `json:"marketRetryAfter,omitempty"`
	NearbyOffers     []residentPetQuoteCheck `json:"nearbyOffers,omitempty"`
}

type residentTrainingChecks struct {
	NativeRoute    *residentTrainingRouteCheck  `json:"nativeRoute,omitempty"`
	RouteReasons   []residentStallAttempt       `json:"nativeRouteReasons,omitempty"`
	AbuPractice    residentAbuPracticeCheck     `json:"abuPractice"`
	ProtectedTrial *residentProtectedTrialCheck `json:"protectedWalkingTrial,omitempty"`
	BattlePets     []residentBattleReadiness    `json:"battlePets,omitempty"`
	PetAcquisition residentPetAcquisitionChecks `json:"petAcquisition"`
}

func residentStallPlanningSkills(stall residentStall, hasProtectedItems bool) ([]residentPlanningSkill, bool) {
	var skills []residentPlanningSkill
	if hasProtectedItems {
		skills = append(skills, residentPlanningSkill{ID: "preserve-quest-items", Version: 1, Steps: residentProtectQuestSkill})
	}
	training := strings.Contains(stall.key.Kind, "练级") || strings.Contains(stall.key.Kind, "战宠")
	if training {
		skills = append(skills,
			residentPlanningSkill{ID: "find-native-training", Version: 1, Steps: residentFindTrainingSkill},
			residentPlanningSkill{ID: "prepare-battle-pet", Version: 1, Steps: residentRaiseBattlePetSkill},
		)
	}
	return skills, training
}

// These checks run only when handing a qualifying stall to the planner. Use
// the ordinary eligibility rules so a model cannot price or authorize actions.
func (w *World) residentReadTrainingChecks(e *entity) *residentTrainingChecks {
	checks := &residentTrainingChecks{
		ProtectedTrial: w.residentReadProtectedTrial(e), PetAcquisition: w.residentReadPetAcquisition(e),
	}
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

func (w *World) residentReadPetAcquisition(e *entity) residentPetAcquisitionChecks {
	now := w.now()
	report := residentPetAcquisitionChecks{
		FreePetSlots: e.pets.freeCount(), FreeStorageSlots: max(0, poolLimit(e)-len(e.pets.Pool)),
		MarketBlocked: w.residentVendorBrowseBlock(e, now),
	}
	if retry := e.aiActor.resident.nextVendorBuy.Sub(now); retry > 0 {
		report.MarketRetryAfter = int((retry + time.Second - 1) / time.Second)
	}
	for _, seller := range w.floors[e.floor] {
		steps := w.residentVendorPathLimit(e, seller, now)
		if steps == 0 {
			continue
		}
		for _, entry := range seller.stall.entries {
			if entry.kind != 1 || entry.sold || entry.price <= 0 {
				continue
			}
			offer := vendorPetOffer(seller, entry)
			if offer == nil {
				continue
			}
			blocked := w.residentPetPurchaseBlock(e, offer)
			if blocked == "" && seller.char.Gold+entry.price > maxGold(seller.char.Trans) {
				blocked = "摊主石币已满"
			}
			if blocked == "" && chebyshev(e, seller) > 1 && len(w.searchAIResidentPath(e, e.x, e.y,
				aiWaypoint{x: seller.x, y: seller.y, radius: 1}, steps)) == 0 {
				blocked = "走不到摊位旁边"
			}
			report.NearbyOffers = append(report.NearbyOffers, residentPetQuoteCheck{
				Name: offer.pet.displayName(), Level: offer.pet.Level, Price: entry.price, Blocked: blocked,
			})
		}
	}
	slices.SortFunc(report.NearbyOffers, func(a, b residentPetQuoteCheck) int {
		if a.Blocked == "" && b.Blocked != "" {
			return -1
		}
		if a.Blocked != "" && b.Blocked == "" {
			return 1
		}
		return cmp.Or(cmp.Compare(a.Price, b.Price), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Level, b.Level))
	})
	report.NearbyOffers = report.NearbyOffers[:min(3, len(report.NearbyOffers))]
	return report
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
