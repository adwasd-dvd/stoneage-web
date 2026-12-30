package world

import (
	"fmt"
	"strings"

	"sa/server/internal/proto"
)

// Fall back to ordinary home-raised prospects only when the established
// pair and dedicated training plans did not bid. Re-evaluate at dispatch.
func (w *World) residentPracticeGoals(e *entity) ([PetSlots]*Pet, proto.AssistTaskControl) {
	var pets [PetSlots]*Pet
	cmd := proto.AssistTaskControl{ID: trainingCampaignID}
	if !isResident(e) || e.pets == nil || e.busy() || e.assistTask != nil ||
		(e.floor != fishingVillage && e.floor != fishingElderHouse) || !w.freeForPairTraining(e, cmd.ID) {
		return pets, cmd
	}
	r := e.aiActor.resident
	if r.sharedAssist != nil || r.lastScript == cmd.ID && w.now().Before(r.lastScriptUntil) {
		return pets, cmd
	}
	cmd.TrainGoals = make([]int, 1+PetSlots)
	for i, p := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, i) || p.KatanCatch || p.EventPet || residentKeepsMarefia(p) ||
			!w.residentRaisedFromLevelOne(p) || p.HP*4 < w.petMaxHP(p)*3 || w.petLoyalty(e, p) < residentSafeBattleLoyalty {
			continue
		}
		if target := min(petMaxLevel(p), w.residentPetPracticeTarget(e, p)); target > p.Level {
			pets[i], cmd.TrainGoals[i+1] = p, target
		}
	}
	if pets != [PetSlots]*Pet{} && e.char.Level < MaxLevel {
		cmd.TrainGoals[0] = e.char.Level + 1
	}
	g, why := w.bindTrainingGoals(e, cmd)
	if why != "" {
		return [PetSlots]*Pet{}, cmd
	}
	g.residentPractice = true // same internal selection used by the actual dispatch
	if _, why := w.trainingCampaignPlan(e, residentTrainingDestination{campaign: true, goals: g}); why != "" {
		return [PetSlots]*Pet{}, cmd
	}
	return pets, cmd
}

// Goals are local to this run. Zero omits a subject. Wire order is the
// character followed by bag slots 0..PetSlots-1, never the display order.
type trainingGoals struct {
	target   [1 + PetSlots]int
	pets     [PetSlots]*Pet
	fighter  *Pet
	weights  [4]int
	spent    [4]int
	pending  int
	reserved int

	residentPractice bool // internal planner selection; never provided by an assist command
}

func (d residentTrainingDestination) selfChosenResidentPractice(e *entity) bool {
	return isResident(e) && e.aiActor.owner == nil && d.campaign && d.stage == 0 && !d.petPair && !d.trio &&
		d.goals != nil && d.goals.residentPractice && d.goals.target[0] > 0
}

// Classify the resolved record, not the resident's current floor or birthplace.
// Other records remain outside this fishing practice.
func practiceRecordVillage(floor int) int {
	switch floor {
	case fishingVillage, fishingElderHouse:
		return fishingVillage
	case 1000, 1006:
		return 1000
	case 3000, 3006:
		return 3000
	case 4000, 4006:
		return 4000
	default:
		return 0
	}
}

func (g *trainingGoals) hasPets() bool {
	return g != nil && g.pets != [PetSlots]*Pet{}
}

func (w *World) bindTrainingGoals(e *entity, cmd proto.AssistTaskControl) (*trainingGoals, string) {
	g := &trainingGoals{reserved: e.char.Points}
	if len(cmd.TrainGoals) != len(g.target) {
		return nil, "请选择练级对象"
	}
	copy(g.target[:], cmd.TrainGoals)
	for i, target := range g.target {
		if target < 0 || target > MaxLevel {
			return nil, "目标等级超出范围"
		}
		if i == 0 || target == 0 {
			continue
		}
		if e.pets == nil || e.pets.Pets[i-1] == nil {
			return nil, fmt.Sprintf("宠物栏 %d 已空，请重新选择", i)
		}
		g.pets[i-1] = e.pets.Pets[i-1]
	}
	if why := g.check(w, e); why != "" {
		return nil, why
	}
	if level, _ := g.next(e); level == MaxLevel {
		return nil, "请选择至少一个尚未达标的对象"
	}
	if cmd.TrainStats != nil || cmd.TrainSaved != 0 {
		if isResident(e) || g.target[0] <= e.char.Level || len(cmd.TrainStats) != 4 ||
			cmd.TrainSaved < 0 || cmd.TrainSaved != 0 && cmd.TrainSaved != e.char.Points {
			return nil, "请重新确认人物目标和待分配点数"
		}
		for i, weight := range cmd.TrainStats {
			if weight < 0 || weight > 100 {
				return nil, "加点权重须为 0 到 100 的整数"
			}
			g.weights[i] = weight
		}
		if g.weights == [4]int{} {
			return nil, "请至少选择一项属性"
		}
		g.pending = cmd.TrainSaved
		g.reserved -= cmd.TrainSaved
	}
	return g, ""
}

func (g *trainingGoals) check(w *World, e *entity) string {
	for slot, p := range g.pets {
		if p == nil {
			continue
		}
		if e.pets == nil || e.pets.Pets[slot] != p {
			return fmt.Sprintf("宠物栏 %d 已更换，请恢复原宠或重新选择", slot+1)
		}
		target := g.target[slot+1]
		if p.Level >= target {
			continue
		}
		switch {
		case target > petMaxLevel(p):
			return fmt.Sprintf("宠物栏 %d 等级上限为 %d", slot+1, petMaxLevel(p))
		case p.Away || p.Guard || p.CommissionID != 0 || p.Egg != nil || p.TempNo == stoneExperiencePet || p.HP <= 0:
			return fmt.Sprintf("宠物栏 %d 当前不能参战，请先检查状态", slot+1)
		case slot == e.pets.Ride && e.pets.Battle != slot:
			return fmt.Sprintf("请先让宠物栏 %d 的宠物下骑再练", slot+1)
		case w.petLoyalty(e, p) < residentSafeBattleLoyalty:
			return fmt.Sprintf("宠物栏 %d 忠诚不足，请先照料", slot+1)
		case isResident(e) && (!w.residentBattlePetAvailable(e, slot) || p.KatanCatch):
			return "居民需保留此宠物"
		}
	}
	if g.fighter != nil && (e.pets == nil || w.petAt(e, e.pets.Battle) != g.fighter) {
		return "出战宠物已变动，请恢复原阵容或重新选择"
	}
	return ""
}

// Pick the lowest unfinished pet. Reevaluate after each level, breaking
// ties by slot. Completed goals must never pin the campaign to a low zone.
func (g *trainingGoals) next(e *entity) (int, int) {
	level, slot := MaxLevel, -1
	for i, p := range g.pets {
		if p != nil && p.Level < g.target[i+1] && p.Level < level {
			level, slot = p.Level, i
		}
	}
	if e.char.Level < g.target[0] {
		level = min(level, e.char.Level)
	}
	return level, slot
}

func (g *trainingGoals) progress(e *entity) string {
	var parts []string
	if g.target[0] > 0 {
		parts = append(parts, fmt.Sprintf("人物 %d/%d", e.char.Level, g.target[0]))
	}
	for i, p := range g.pets {
		if p != nil {
			parts = append(parts, fmt.Sprintf("宠物栏 %d · %d/%d", i+1, p.Level, g.target[i+1]))
		}
	}
	return strings.Join(parts, "，")
}

// Only points credited by a running campaign and explicitly confirmed
// savings can be spent. A manual allocation takes precedence.
func (g *trainingGoals) allocate(e *entity) bool {
	g.pending = min(g.pending, max(0, e.char.Points-g.reserved))
	var capped [4]bool
	changed := false
	for g.pending > 0 {
		best := -1
		for i, weight := range g.weights {
			if !capped[i] && weight > 0 && (best < 0 || weight*(g.spent[best]+1) > g.weights[best]*(g.spent[i]+1)) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		if !spendStatPoint(e, best) {
			capped[best] = true
			continue
		}
		g.spent[best]++
		g.pending--
		changed = true
	}
	return changed
}

func (w *World) stepTrainingGoals(e *entity, g *trainingGoals) bool {
	if reason := g.check(w, e); reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return true
	}
	if e.party != nil || e.fight != nil || e.trade != nil || e.stall != nil || e.buying != nil {
		w.pausePlayerAssistTask(e, "请先在战斗外恢复单人状态")
		return true
	}
	if !isResident(e) && g.allocate(e) {
		w.sendStatus(e)
		w.saveProgress(e)
		if e.char.Points == 0 {
			w.selectAngel(e)
		}
	}
	level, slot := g.next(e)
	if level == MaxLevel {
		w.finishPlayerAssistTask(e, "done", "全部达标 · "+g.progress(e))
		return true
	}
	if slot >= 0 {
		if e.pets.Battle != slot && !w.requestPetState(e, slot, "battle") {
			w.pausePlayerAssistTask(e, "无法切换到所选宠物，请检查出战状态")
			return true
		}
		g.fighter = g.pets[slot]
	}
	return false
}
