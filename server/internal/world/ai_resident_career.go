package world

import (
	"fmt"
	"time"

	"sa/server/internal/store"
)

type residentCareer struct {
	Name string `json:"name"`
	Next string `json:"next"`
}

func hasMatureMarefia(e *entity) bool {
	for _, pet := range e.pets.Pets {
		if residentKeepsMarefia(pet) && !pet.Away {
			return true
		}
	}
	return false
}

func (w *World) residentMarefiaPlan(e *entity) string {
	if a, _ := w.kelMedicine(e); a.ID != "" {
		return a.Purpose
	}
	if a, _ := w.kelEntry(e); a.ID != "" {
		return a.Purpose
	}
	if a, _ := w.kaluEntry(e); a.ID != "" {
		return a.Purpose
	}
	if a, _ := w.blueEntry(e); a.ID != "" {
		return a.Purpose
	}
	if a, _ := w.mmFordSupplyEntry(e); a.ID != "" {
		return a.Purpose
	}
	if e.inv != nil && e.pets != nil {
		if _, m, b := journeyPet(e); b == "" && kelReturnStage(e, m) {
			if h := w.kelShortage(e, m); h != "" {
				return h + kelReturnAdvice
			}
		}
	}
	if hasMatureMarefia(e) {
		for _, p := range e.pets.Pets {
			if petIsMarefia(p) && p.Level > 79 {
				return w.petBlessingAdvice(e)
			}
		}
		if reason := w.petBlessingAdvice(e); reason != "" {
			return "暂留 79 级 MM，" + reason
		}
		return "主战宠符合转宠基本条件。转生会交出本人 79 级 MM，主战宠回到 1 级。"
	}
	growing := false
	katanReturn, kelPractice, poruPractice := false, false, false
	for _, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.Level >= 79 || (pet.TempNo != transPetRebel && pet.TempNo != transPetRebl2) {
			continue
		}
		growing = true
		if katanPracticeStage(e, pet) && pet.EnemyID == 1479 && e.eventDone(70) && w.hasItem(e, 19624) {
			katanReturn = true
		}
		if poruRaised(e, pet) && pet.EnemyID == 1479 && e.eventDone(70) && w.hasItem(e, 19624) {
			poruPractice = true
		}
		if fordStage(e, pet) && pet.EnemyID == 1479 && e.eventDone(70) && w.hasItem(e, 19624) {
			return practiceTripFor(pet.LimitLevel).publicAdvice()
		}
		if kelPracticeStage(e, pet) && pet.EnemyID == 1479 && e.eventDone(70) && w.hasItem(e, 19624) {
			if kelReturnStage(e, pet) {
				return kelReturnAdvice
			}
			kelPractice = true
		}
		if pet.Level != pet.LimitLevel {
			continue
		}
		floor, next := w.marefiaScenery(pet.TempNo, pet.Level, e.floor)
		if floor == 0 {
			continue
		}
		action := "前往"
		if floor == e.floor {
			action = "已到站"
		}
		hint := sceneryAdvice(pet.TempNo, pet.Level, floor, next)
		if pet.Level == 15 && pet.TempNo == transPetRebel && e.floor == fishingVillage && w.importedAssistRoutes[mmKatanApproach].script != nil && w.importedAssistRoutes[mmKatanFromCamp].script != nil {
			hint += mmKatanApproachHint
		}
		if pet.Level >= 65 {
			hint += mmStoneRule
		}
		if kinzoDestination(pet.Level, floor) && floor != e.floor {
			hint += kinzoAdvice
		}
		return fmt.Sprintf("MM 卡在 %d 级，%s%s地图 %d，%s", pet.Level, action, w.floorName(floor), floor, hint)
	}
	if katanReturn {
		return w.katanReturnAdvice(e)
	}
	if poruPractice {
		_, hint := w.poruJourney(e)
		return hint + kaluAdvice
	}
	if kelPractice {
		return kelPracticeAdvice
	}
	if growing {
		return "观察手里的 MM 练到 79 级需要多久，再决定自养或交换"
	}
	return ""
}

type residentCareerResult struct {
	FromLevel     int     `json:"fromLevel"`
	FromRebirth   int     `json:"fromRebirth"`
	Minutes       float64 `json:"minutes"`
	BasePoints    int     `json:"basePoints"`
	Unspent       int     `json:"unspent"`
	RebirthLevels []int   `json:"rebirthLevels"`
}

type residentCareerProgress struct {
	FromLevel     int                   `json:"fromLevel"`
	FromRebirth   int                   `json:"fromRebirth"`
	Seconds       float64               `json:"seconds"`
	Experience    int                   `json:"experience"`
	RebirthLevels []int                 `json:"rebirthLevels,omitempty"`
	Result        *residentCareerResult `json:"result,omitempty"`
	lastTick      time.Time
}

func (p *residentCareerProgress) tick(now time.Time, c store.Character) {
	if p.Result != nil {
		return
	}
	if p.FromLevel == 0 {
		p.FromLevel, p.FromRebirth = c.Level, c.Trans
	}
	if !p.lastTick.IsZero() {
		elapsed := now.Sub(p.lastTick)
		if elapsed > 0 && elapsed <= 5*time.Second {
			p.Seconds += elapsed.Seconds()
		}
	}
	p.lastTick = now
}

func (w *World) observeResidentCareer(e *entity, before, after store.Character) {
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || e.aiActor.resident == nil {
		return
	}
	p := &e.aiActor.resident.progress
	if p.Result != nil {
		return
	}
	if p.FromLevel == 0 {
		p.FromLevel, p.FromRebirth = before.Level, before.Trans
	}
	if after.Trans > before.Trans {
		p.RebirthLevels = append(p.RebirthLevels, before.Level)
	}
	if after.Trans != transMax || after.Level < MaxLevel {
		return
	}
	p.Result = &residentCareerResult{
		FromLevel: p.FromLevel, FromRebirth: p.FromRebirth, Minutes: p.Seconds / 60,
		BasePoints: after.Vital + after.Str + after.Tgh + after.Dex, Unspent: after.Points,
		RebirthLevels: append([]int(nil), p.RebirthLevels...),
	}
	w.recordAIProfile(e.aiActor, "满级结算", fmt.Sprintf("六转 Lv.%d · 基础能力合计 %d，未分配 %d 点 · 观察到 %.1f 分钟在线行动",
		MaxLevel, p.Result.BasePoints, p.Result.Unspent, p.Result.Minutes))
}

func playerResidentCareer(e *entity) residentCareer {
	switch {
	case e.char.Trans >= transMax:
		return residentCareer{"六转后的冒险", "练回满级，补完任务，培养适合队伍的宠物"}
	case e.char.Level >= transMinLevel:
		target := residentRebirthTarget(e)
		if e.char.Level < target {
			return residentCareer{"打磨转生底子", fmt.Sprintf("可以准备转生，倾向练到 %d 级；看队友、当前练级效率和任务进度再定", target)}
		}
		return residentCareer{"准备转生", fmt.Sprintf("已到计划的 %d 级，核对守护兽和任务，约队友挑战", target)}
	case e.char.Level >= 30 && !e.eventDone(4):
		return residentCareer{"完成成人礼", "按任务日志找接引人，准备战宠和回复道具"}
	case e.char.Level >= 30 && !e.eventDone(31):
		return residentCareer{fiveBrothersCareer, "查吉鲁入口和谜题，清出背包，准备打守关战"}
	case e.char.Level >= 30:
		return residentCareer{"完成中期任务", "换合适的练级区，找队友打任务，并为转生准备"}
	case e.char.Level >= 15:
		return residentCareer{"培养主力与装备", "实测战宠成长，留补给钱，准备成人礼"}
	default:
		return residentCareer{"站稳新手期", "练一只出战宠，熟悉村外路线，带足回复道具"}
	}
}

// These preferences influence the career plan. The native eligibility check
// decides whether a resident can actually accept a rebirth.
func residentRebirthTarget(e *entity) int {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return transMinLevel
	}
	return [...]int{80, 120, 130}[e.aiActor.resident.index%3]
}

const (
	fiveBrothersCareer        = "解五兄弟之谜"
	fiveBrothersTrainingStage = "为五兄弟试炼练级"
)

// residentCareer refines the level-and-event plan with what the resident can
// start now. The Five Brothers stage spans Lv.30–79, while its native trial is
// a single Lv.67–68 guardian. Until a healthy resident could win that fight
// the quest is not offered, so the plan names the training gap instead of a
// quest step the resident cannot take (#553). A started puzzle keeps its stage.
func (w *World) residentCareer(e *entity) residentCareer {
	career := playerResidentCareer(e)
	if career.Name != fiveBrothersCareer || e.eventNow(28) || e.eventDone(28) || e.eventNow(31) {
		return career
	}
	if guardian := w.residentFiveBrothersTrialGap(e); guardian != "" {
		return residentCareer{fiveBrothersTrainingStage, guardian +
			" 暂时打不过：先换合适的练级区升级、练主力宠并保持忠诚，或先做转生前置任务；战力够了再去吉鲁解谜"}
	}
	return career
}

// residentFiveBrothersTrialGap names the guardian when the native trial
// forecast fails even at full HP. Current HP decides departures, not the stage.
func (w *World) residentFiveBrothersTrialGap(e *entity) string {
	plan, ok := playerAssistPlan(playerQuestPrefix + "five-brothers")
	if !ok {
		return ""
	}
	for _, stage := range plan.Stage {
		if stage.Target.Action != "battle" {
			continue
		}
		npc := w.residentActivityGuard(stage.Target, true)
		guardian, _ := w.residentBrudeTarget(npc)
		if guardian == nil {
			return ""
		}
		probe, bag := *e, *e.pets
		probe.char.HP, probe.pets = -1, &bag
		for slot, pet := range bag.Pets {
			if pet != nil {
				healthy := *pet
				healthy.HP = w.petMaxHP(pet)
				bag.Pets[slot] = &healthy
			}
		}
		if _, block := w.residentBrudeTrial(&probe, npc); block != "" {
			return fmt.Sprintf("%s Lv.%d", guardian.Name, guardian.Level)
		}
		return ""
	}
	return ""
}
