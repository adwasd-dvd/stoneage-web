package world

import "fmt"

const trioTrainingID = "fishing-training-trio-140"
const petTrainingID = "fishing-training-pets-140"

// Bind the original objects, not a name or a slot that can be reused.
type trainingPair struct {
	ride, battle *Pet
}

func (w *World) selectedTrainingPair(e *entity) trainingPair {
	if e.pets == nil {
		return trainingPair{}
	}
	return trainingPair{w.petAt(e, e.pets.Ride), w.petAt(e, e.pets.Battle)}
}

func (p trainingPair) level() int {
	if p.ride == nil || p.battle == nil {
		return 0
	}
	return min(p.ride.Level, p.battle.Level)
}

func (w *World) trainingLevel(e *entity, d residentTrainingDestination) int {
	if d.petPair {
		lv := w.selectedTrainingPair(e).level()
		if d.trio {
			return min(lv, e.char.Level)
		}
		return lv
	}
	return e.char.Level
}

func (w *World) trainingPairBlock(e *entity, until int, trio bool) string {
	if !trio && e.char.Level < MaxLevel {
		return "双宠练级需要 140 级人物带队"
	}
	if w.game.Ride == nil {
		return "此世界没有骑乘资料"
	}
	if !w.Rules.ShareExp {
		return "当前未开启参战经验共享，无法保证双宠同练"
	}
	pair := w.selectedTrainingPair(e)
	if pair.ride == nil || pair.battle == nil || pair.ride == pair.battle {
		return "请先骑乘一只宠物，再选另一只战宠出战"
	}
	for _, p := range []*Pet{pair.ride, pair.battle} {
		if p.Away || p.Guard || p.CommissionID != 0 || p.Egg != nil || p.HP <= 0 || p.TempNo == stoneExperiencePet || petMaxLevel(p) < until {
			return fmt.Sprintf("请检查两只宠物的状态和等级上限，目标 %d 级", until)
		}
	}
	// Loyalty 100 is required to mount again, not to remain seated.
	if trio && w.petLoyalty(e, pair.ride) < residentSafeBattleLoyalty {
		return "骑宠忠诚度不足，请先照料"
	}
	if why := w.rideRequirements(e, pair.ride, !trio); why != "ok" {
		if trio {
			return "请检查当前骑乘资格和课程，重新上骑需要忠诚度 100"
		}
		return "请检查骑乘资格、课程和骑宠忠诚度（需要 100）"
	}
	if learnRide(e) < until {
		return fmt.Sprintf("请先完成可骑乘 %d 级骑宠的课程", until)
	}
	if w.petLoyalty(e, pair.battle) < residentSafeBattleLoyalty {
		return "战宠忠诚度不足，请先照料"
	}
	if isResident(e) && !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return "当前战宠需要保留，请重新选择"
	}
	return ""
}

func (e *entity) trainingPets() bool {
	t := e.assistTask
	return t != nil && t.state == "running" && t.training != nil && t.training.destination.petPair
}

func (w *World) startResidentPetTraining(e *entity) bool {
	if !isResident(e) || w.trainingPairBlock(e, MaxLevel, false) != "" {
		return false
	}
	return w.startResidentSharedAssist(e, petTrainingID, "双宠练级")
}

// A max-level leader can spend one practice block on a pair. A developing
// resident can take the full shared route if no prior commitment intervenes.
func (w *World) residentPairPractice(e *entity) bool {
	if !isResident(e) || e.party != nil || e.bus != nil || e.busy() || e.assistTask != nil ||
		(e.floor != fishingVillage && e.floor != fishingElderHouse) || residentHasFreight(e) {
		return false
	}
	r := e.aiActor.resident
	trio := e.char.Level < MaxLevel
	id := petTrainingID
	if trio {
		if !w.freeForTrio(e) {
			return false
		}
		id = trioTrainingID
	}
	if e.aiActor.owner != nil || r.returning || r.script != nil || r.sharedAssist != nil || r.trainingRoute != nil ||
		r.nativeRouteID != "" || r.practicePet != nil || r.abuPracticePet != nil || r.intent.heroDeparture != nil || r.intent.heroFeather != nil ||
		w.residentWorkResumePending(e) || r.lastScript == id && w.now().Before(r.lastScriptUntil) {
		return false
	}
	_, why := w.trainingCampaignPlan(e, residentTrainingDestination{campaign: true, petPair: true, trio: trio})
	return why == ""
}

// Only the battle result may request a formation restore. Losing a role in
// the pet window, a sale or a slot replacement must never acquire this right.
func (w *World) recoverTrainingPair(e *entity, task *playerAssistTask) bool {
	t := task.training
	if !t.pairDown {
		return false
	}
	stop := func() bool {
		w.pausePlayerAssistTask(e, "请检查原骑宠和战宠，恢复阵容后再继续")
		return true
	}
	if !isResident(e) || e.party != nil || e.aiActor.owner != nil || e.pets == nil {
		return stop()
	}
	slot := func(p *Pet) int {
		if p == nil || p.Guard || p.Away || p.CommissionID != 0 || p.Egg != nil {
			return -1
		}
		for i, held := range e.pets.Pets {
			if held == p && e.pets.Standby&(1<<i) == 0 {
				return i
			}
		}
		return -1
	}
	a, b := slot(t.pair.ride), slot(t.pair.battle)
	if a < 0 || b < 0 || a == b || e.pets.Ride >= 0 && e.pets.Ride != a || e.pets.Battle >= 0 && e.pets.Battle != b {
		return stop()
	}
	if t.clinic {
		return w.stepTrainingClinic(e, task)
	}
	for _, p := range []*Pet{t.pair.ride, t.pair.battle} {
		if p.HP*100 < 85*w.petMaxHP(p) {
			return stop()
		}
	}
	if w.rideInfo(e, t.pair.ride) != "ok" || !w.residentBattlePetAvailable(e, b) || w.petLoyalty(e, t.pair.battle) < residentSafeBattleLoyalty {
		return stop()
	}
	if e.pets.Ride < 0 && !w.requestPetRide(e, a) || e.pets.Battle < 0 && !w.requestPetState(e, b, "battle") {
		return stop()
	}
	t.pairDown = false
	return true
}
