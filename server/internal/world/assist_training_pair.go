package world

import (
	"fmt"
	"strings"
)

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
	if d.goals != nil {
		level, _ := d.goals.next(e)
		return level
	}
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
		return "双宠练级需要 140 级人物带队，未满级请选「人物与双宠同练」"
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
	for i, p := range []*Pet{pair.ride, pair.battle} {
		role := [2]string{"骑宠", "战宠"}[i]
		switch {
		case p.Away || p.Guard || p.CommissionID != 0:
			return role + "正在外出、驻守或执行委托，请先收回"
		case p.Egg != nil || p.TempNo == stoneExperiencePet:
			return role + "不能参加练级，请重新选择"
		case p.HP <= 0:
			return role + "已倒下，请先治疗"
		case petMaxLevel(p) < until:
			return fmt.Sprintf("%s等级上限为 %d，低于目标 %d 级，请换宠或选择较低的分段", role, petMaxLevel(p), until)
		}
	}
	// Trio training may continue below 100 while mounted. Remounting
	// still goes through rideInfo and requires full loyalty.
	if loyalty := w.petLoyalty(e, pair.ride); trio && loyalty < residentSafeBattleLoyalty {
		return fmt.Sprintf("骑宠忠诚度 %d，低于 %d，请先照料", loyalty, residentSafeBattleLoyalty)
	}
	if why := w.rideRequirements(e, pair.ride, !trio); why != "ok" {
		if need, ok := strings.CutPrefix(why, "need:"); ok {
			return "暂时无法骑乘，" + need
		}
		return "这只宠物不能骑乘，请更换骑宠"
	}
	if learnRide(e) < until {
		return fmt.Sprintf("请先完成可骑乘 %d 级骑宠的课程", until)
	}
	if loyalty := w.petLoyalty(e, pair.battle); loyalty < residentSafeBattleLoyalty {
		return fmt.Sprintf("战宠忠诚度 %d，低于 %d，请先照料", loyalty, residentSafeBattleLoyalty)
	}
	if isResident(e) && !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return "当前战宠需要保留，请重新选择"
	}
	return ""
}

// The original trainee also owns the pause and the short supply detour.
// Keep opportunistic captures and nursery trials out of those battles.
func (e *entity) trainingPets() bool {
	t := e.assistTask
	if t != nil && t.after != nil && t.after.resume != nil {
		t = t.after.resume
	}
	return t != nil && (t.state == "running" || t.state == "paused") && t.training != nil &&
		(t.training.destination.petPair || t.training.destination.goals.hasPets() || t.training.goal != nil && t.training.goal.trainee != nil)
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
	if !isResident(e) || e.busy() || e.assistTask != nil || (e.floor != fishingVillage && e.floor != fishingElderHouse) {
		return false
	}
	r := e.aiActor.resident
	trio := e.char.Level < MaxLevel
	id := petTrainingID
	if trio {
		id = trioTrainingID
	}
	// Check again at dispatch. A prior script may have paused or a freight
	// deposit may have been paid since this opportunity was scored.
	if r.sharedAssist != nil || !w.freeForPairTraining(e, id) || r.lastScript == id && w.now().Before(r.lastScriptUntil) {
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
