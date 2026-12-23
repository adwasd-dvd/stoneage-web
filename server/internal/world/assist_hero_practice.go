package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	heroDioEnemy            = 1481
	heroWaterStonePlan      = "hero-water-stone"
	heroKameiPolePlan       = "hero-kamei-pole"
	heroWindStonePlan       = "hero-wind-stone"
	obedientPracticeLoyalty = 80
	heroMiningEncounter     = 239
	heroMiningOre           = 2471
	heroMiningOreTarget     = 5
)

func miningBagShortage(step activities.Step) bool {
	return step.PlanID == heroWaterStonePlan && step.ReserveItem == heroMiningOre && step.BagNeed > 0 && step.Blocked != ""
}

func (w *World) heroMiningOreNeeded(e *entity) int {
	return max(0, heroMiningOreTarget-w.countItem(e, heroMiningOre))
}

func (w *World) heroMiningLootReservation(e *entity, area *data.EncountArea) int {
	if area == nil || area.Index != heroMiningEncounter || w.hasItem(e, 2474) {
		return 0
	}
	if task := e.assistTask; task != nil && task.state == "running" && task.mine != nil {
		return w.heroMiningOreNeeded(e)
	}
	if !e.eventNow(64) || !e.eventNow(55) {
		return 0
	}
	if task := e.assistTask; task != nil && task.state == "running" && task.plan.ID == heroWaterStonePlan {
		return w.heroMiningOreNeeded(e)
	}
	if e.aiActor != nil && e.aiActor.resident != nil {
		if run := e.aiActor.resident.script; run != nil && run.activityID == heroWaterStonePlan {
			return w.heroMiningOreNeeded(e)
		}
	}
	return 0
}

type activityPracticeSelection struct {
	original, selected *Pet
}

func (s *activityPracticeSelection) restore(w *World, e *entity) bool {
	if s.selected == nil || e.fight != nil {
		return false
	}
	if w.petAt(e, e.pets.Battle) == s.selected && s.original != s.selected {
		e.pets.Battle = -1
		if s.original != nil && s.original.HP > 0 && !s.original.Away && !s.original.Guard {
			for slot, pet := range e.pets.Pets {
				if pet == s.original && slot != e.pets.Ride {
					e.pets.Battle = slot
					e.pets.Standby &^= 1 << slot
					break
				}
			}
		}
		w.petsChanged(e)
	}
	*s = activityPracticeSelection{}
	return true
}

func activityPracticePet(e *entity, enemy int) (int, *Pet) {
	slot := -1
	for index, pet := range e.pets.Pets {
		if pet == nil || pet.EnemyID != enemy || pet.Away || pet.Guard {
			continue
		}
		if slot >= 0 {
			return -1, nil
		}
		slot = index
	}
	if slot < 0 {
		return -1, nil
	}
	return slot, e.pets.Pets[slot]
}

func activityPracticePetLevel(e *entity, enemy int) int {
	_, pet := activityPracticePet(e, enemy)
	if pet == nil {
		return 0
	}
	return pet.Level
}

func activeActivityPracticePetLevel(e *entity, enemy int) int {
	slot, pet := activityPracticePet(e, enemy)
	if pet == nil || e.pets.Battle != slot {
		return 0
	}
	return pet.Level
}

func hasSingleDioToHandIn(e *entity) bool {
	return hasSingleHeroPetToHandIn(e, "PET=30-719", heroDioEnemy)
}

func hasSingleHeroPetToHandIn(e *entity, requirement string, enemy int) bool {
	condition := parseExPet(requirement)
	found := false
	for _, pet := range e.pets.Pets {
		if !condition.match(pet, "", false) {
			continue
		}
		if found || pet.EnemyID != enemy || pet.Away || pet.Guard {
			return false
		}
		found = true
	}
	return found
}

// A route to an NPC does not authorize giving away a pet. Only the
// three training hand-ins in flows.json select a specific recruit.
func residentActivityHandIn(e *entity, plan activities.Plan, step activities.Step) *Pet {
	if step.Target.Action != "exchange" || step.Blocked != "" || !e.eventNow(64) {
		return nil
	}
	var enemy int
	switch {
	case plan.ID == heroWaterStonePlan && step.Target.NPC == "poru/team01" && step.DialogueEvent == 55 && e.eventNow(55) && hasSingleHeroPetToHandIn(e, "PET=30-720", 1483):
		enemy = 1483
	case plan.ID == heroWaterStonePlan && step.Target.NPC == "poru/team02" && step.Phase == "submit" && e.eventNow(56) && hasSingleDioToHandIn(e):
		enemy = heroDioEnemy
	case plan.ID == heroWindStonePlan && step.Target.NPC == "poru/team03" && step.DialogueEvent == 57 && e.eventNow(57) && hasSingleHeroPetToHandIn(e, "PET=33-721", 1482):
		enemy = 1482
	default:
		return nil
	}
	_, pet := activityPracticePet(e, enemy)
	if !residentHeroRecruit(e, pet) {
		return nil
	}
	return pet
}

func (w *World) prepareActivityPracticePet(e *entity, enemy int, selection *activityPracticeSelection) (bool, string) {
	slot, pet := activityPracticePet(e, enemy)
	if pet == nil {
		return false, "请携带唯一一只符合条件的任务宠物"
	}
	if e.pets.Ride == slot {
		return false, "请先解除任务宠物的乘骑状态"
	}
	if pet.HP <= 0 {
		return false, "任务宠物已经倒下，请先治疗"
	}
	if loyalty := w.petLoyalty(e, pet); loyalty < residentSafeBattleLoyalty {
		return false, fmt.Sprintf("任务宠物忠诚度只有 %d，请先提高魅力或宠物忠诚", loyalty)
	}
	if selection != nil && selection.selected == nil {
		selection.original, selection.selected = w.petAt(e, e.pets.Battle), pet
	}
	if e.pets.Battle != slot {
		e.pets.Battle = slot
		e.pets.Standby &^= 1 << slot
		w.petsChanged(e)
	}
	if w.tickAssistRecovery(e) {
		return false, ""
	}
	maxHP, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*2 < maxHP || pet.HP*2 < w.petMaxHP(pet) {
		return false, "人物或任务宠物体力不足，请回复后继续"
	}
	return true, ""
}

func (w *World) atActivityPractice(e *entity, areaIndex int) bool {
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	return area != nil && area.Index == areaIndex
}

func (w *World) needsActivityPetClinic(e *entity, enemy int) bool {
	_, pet := activityPracticePet(e, enemy)
	if pet == nil || pet.HP*2 >= w.petMaxHP(pet) {
		return false
	}
	if pet.HP <= 0 {
		return true
	}
	if e.assist.medicine && w.residentRecoverySlotFor(e, true, false, w.petMaxHP(pet)-pet.HP) >= 0 {
		return false
	}
	if e.assist.spirits {
		if slot, _, _ := w.healingSpirit(e, w.petMaxHP(pet)-pet.HP, e.char.MP, false, true, false); slot >= 0 {
			return false
		}
	}
	return true
}

func (w *World) healActivityPets(e, nurse *entity) {
	e.captureResidentNPC()
	defer func() { e.window, e.residentNPC = nil, nil }()
	w.face(e, nurse)
	w.healerReply(e, nurse, healStart, 0, "6")
}

// Quote the native charm treatments for both recruits. Charm belongs to
// the character, so raising it for one pet also helps the other.
func (w *World) heroPracticeCharmQuote(e *entity) int {
	if e.eventDone(56) || w.game.Battle == nil {
		return 0
	}
	dio := w.questPetCharmQuote(e, heroDioEnemy)
	if e.eventDone(55) || e.eventNow(67) || e.eventNow(56) {
		return dio
	}
	return max(dio, w.questPetCharmQuote(e, 1483))
}

func (w *World) questPetCharmQuote(e *entity, enemyID int) int {
	var future Pet
	if _, pet := activityPracticePet(e, enemyID); pet != nil {
		if pet.Level >= 30 {
			return 0
		}
		future = *pet
	} else {
		enemy := w.game.Battle.Enemies[enemyID]
		if enemy == nil || w.game.Battle.Temps[enemy.TempNo] == nil {
			return 0
		}
		future.ModAI = w.game.Battle.Temps[enemy.TempNo].ModAI
	}
	future.Level = 30
	probe := *e
	total := 0
	for probe.char.Charm < 100 && w.petLoyalty(&probe, &future) < obedientPracticeLoyalty {
		total += charmCost(&probe.char)
		probe.char.Charm = min(100, probe.char.Charm+5)
	}
	return total
}

func (w *World) needsActivityPetCharm(e *entity, enemy int) bool {
	_, pet := activityPracticePet(e, enemy)
	if pet == nil || e.char.Charm >= 100 {
		return false
	}
	future := *pet
	future.Level = 30
	return w.petLoyalty(e, &future) < obedientPracticeLoyalty
}

func charmNPCGoal(n *entity) aiWaypoint {
	forward := MOVE[n.dir]
	return aiWaypoint{x: n.x + forward[0], y: n.y + forward[1]}
}

func (w *World) buyActivityPracticeCharm(e, stylist *entity, budget int) (int, string) {
	cost := charmCost(&e.char)
	if cost < 0 || cost > e.char.Gold {
		return 0, "当前无法支付原生美容费用"
	}
	if cost > budget {
		return 0, fmt.Sprintf("美容需要 %d 石币，已确认额度不足。可手动提高魅力后继续，或重新启动脚本确认费用", cost)
	}
	e.captureResidentNPC()
	defer func() { e.window, e.residentNPC = nil, nil }()
	w.face(e, stylist)
	w.talkNPC(e, stylist)
	if win := e.window; win != nil && win.npc == stylist.id && win.seq == seqCharmStart {
		w.npcWindowReply(e.id, stylist.id, win.seq, 0, "2")
	}
	if win := e.window; win != nil && win.npc == stylist.id && win.seq == seqCharmEnd && win.buttons&BtnYes != 0 {
		gold, charm := e.char.Gold, e.char.Charm
		w.npcWindowReply(e.id, stylist.id, win.seq, BtnYes, "")
		if e.char.Charm > charm {
			return gold - e.char.Gold, ""
		}
	}
	return 0, "美容师未完成这次魅力回复"
}

// The maker takes one of each ingredient in inventory order. With a
// full bag at least one of these first stacks must be consumed entirely.
func poleRecipeFreesSlot(e *entity) bool {
	for _, id := range []int{2569, 2572} {
		for slot, item := range e.inv {
			if item != nil && item.ID == id {
				if slot >= data.EquipSlots && item.count() == 1 {
					return true
				}
				break
			}
		}
	}
	return false
}

// Mary04 ends the recruitment event when granting Ruu. Titan's next dialogue
// requires event 55 to be active after that original exchange.
func (w *World) continueHeroRuuTrainingAfterRecruitment(e *entity, plan activities.Plan, step activities.Step) {
	if plan.ID != heroWaterStonePlan || step.Target.NPC != "poru/mary04" || step.DialogueEvent != 55 ||
		!e.eventDone(66) || e.eventDone(55) || e.eventNow(55) {
		return
	}
	if slices.ContainsFunc(e.pets.Pets[:], func(pet *Pet) bool {
		return pet != nil && pet.TempNo == 720 && pet.EnemyID == 1483
	}) {
		e.setEventNow(55)
		w.saveProgress(e)
	}
}
