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

func residentMarefiaPlan(e *entity) string {
	ready, growing := 0, 0
	for _, pet := range e.pets.Pets {
		if pet == nil || pet.Away || (pet.TempNo != transPetRebel && pet.TempNo != transPetRebl2) {
			continue
		}
		switch {
		case pet.Level == 79:
			ready++
		case pet.Level < 79:
			growing++
		}
	}
	if ready > 0 {
		canUse := e.char.Level >= 80 && e.eventDone(4) && e.eventDone(69) && e.eventDone(70)
		if canUse && e.pets.Battle >= 0 {
			pet := e.pets.Pets[e.pets.Battle]
			if pet != nil && pet.Level >= 80 && pet.Trans < 2 {
				return "优先留一只 79 级 MM 给主力，余下再看换宠或换道具的报价"
			}
		}
		return "暂留 79 级 MM，自用条件成熟前优先比较换宠或换道具的报价"
	}
	if growing > 0 {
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
		return residentCareer{"解五兄弟之谜", "查吉鲁入口和谜题，清出背包，准备打守关战"}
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
