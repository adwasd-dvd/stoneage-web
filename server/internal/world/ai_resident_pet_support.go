package world

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func residentPetHealing(skill *data.Skill) int {
	if skill == nil || skill.Field == 2 || skill.Func != "PETSKILL_SetMagicPet" ||
		skill.Target != data.MagicTargetAllMySide {
		return 0
	}
	parts := strings.Split(skill.Option, "|")
	if len(parts) < 3 || strings.TrimSpace(parts[2]) != "HP" {
		return 0
	}
	return max(0, data.Atoi(parts[1]))
}

func (w *World) residentPetHealPower(pet *Pet) int {
	if pet == nil || w.game.Battle == nil {
		return 0
	}
	amount := 0
	for _, id := range pet.Skills {
		amount = max(amount, residentPetHealing(w.game.Battle.Skills[id]))
	}
	return amount
}

func (w *World) residentPetBoxUsable(def *data.ItemDef) bool {
	return len(w.petBoxEnemies(def)) != 0
}

func (w *World) residentPetHealingManual(def *data.ItemDef) int {
	if def == nil || def.UseFunc != "ITEM_useSkillCanned" || def.Field == 1 || w.game.Battle == nil {
		return 0
	}
	return residentPetHealing(w.game.Battle.Skills[data.Atoi(def.Argument)])
}

func (w *World) residentManualFitsPet(def *data.ItemDef, pet *Pet) bool {
	if def.ID != 26043 { // T水罐头，说明标注为虎鲸专属
		return true
	}
	for _, enemy := range w.petBoxEnemies(w.game.Items[25833]) { // 虎鲸宠物盒子
		if pet.TempNo == enemy.TempNo {
			return true
		}
	}
	return false
}

func (w *World) residentHealingStudent(e *entity, power int, manual *data.ItemDef, eligible func(*Pet) bool) (petSlot, skillSlot int) {
	return w.residentSkillStudent(e, manual, 50, func(pet *Pet) bool {
		return (eligible == nil || eligible(pet)) && w.residentPetHealPower(pet) < power
	})
}

func (w *World) residentSkillStudent(e *entity, manual *data.ItemDef, loyalty int, eligible func(*Pet) bool) (petSlot, skillSlot int) {
	petSlot, skillSlot, best := -1, -1, 0
	for i, pet := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, i) || manual != nil && !w.residentManualFitsPet(manual, pet) ||
			!eligible(pet) || w.petLoyalty(e, pet) < loyalty {
			continue
		}
		value := w.residentBattlePetValue(e, pet)
		for j, current := range pet.Skills[:clamp(pet.Slot, 0, len(pet.Skills))] {
			if current < 0 && value > best {
				petSlot, skillSlot, best = i, j, value
				break
			}
		}
	}
	return
}

func residentRedeemableItem(def *data.ItemDef) bool {
	return def != nil && def.Type == data.ItemOther && def.Field != 1 &&
		(def.UseFunc == "ITEM_Gold" || def.UseFunc == "ITEM_AddFame") && data.Atoi(def.Argument) > 0
}

func (w *World) stepResidentUsefulItems(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if e.busy() || e.isFollower() || r.returning || r.script != nil || w.game.Battle == nil ||
		now.Before(r.nextPetResourceCheck) {
		return false
	}
	r.nextPetResourceCheck = now.Add(4 * time.Second)
	if o := e.follow; o != nil && e.assistTask == nil && e.aiActor.owner == nil && e.floor == o.floor &&
		chebyshev(e, o) <= 1 && e.pets.Following != nil && e.pets.free() >= 0 &&
		w.canCareForPet(e, e.pets.Following) && w.pickupFollowPet(e, o) {
		return true
	}
	if w.feedResidentMarefia(e) {
		return true
	}
	room := w.residentIntakeRoom(e)
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		def := w.itemDef(e.inv[slot])
		if def == nil || e.inv[slot].QuestReward || room.reserves(def) {
			continue
		}
		if residentRedeemableItem(def) {
			amount := data.Atoi(def.Argument)
			if def.UseFunc != "ITEM_Gold" || amount <= maxGold(e.char.Trans)-e.char.Gold {
				e.noteResidentGold("使用" + def.Name)
				w.useItem2(e, slot, def, nil)
				e.residentGoldReason = ""
				e.aiActor.goal = "使用" + def.Name
				w.recordAIProfile(e.aiActor, "道具使用", "使用"+def.Name)
				w.saveAIActor(e)
				return true
			}
		}
		if w.residentPetBoxUsable(def) && room.pets > residentPetBufferSlots && w.residentOptionalPetRoom(e, room) {
			w.mysteriousGift(e, slot, def)
			e.aiActor.goal = "打开宠物盒"
			return true
		}
		student, field := -1, -1
		goal := "给战宠学习治疗技能"
		if power := w.residentPetHealingManual(def); power > 0 {
			student, field = w.residentHealingStudent(e, power, def, nil)
		} else if def.Field != 1 && def.Target == 1 && (def.Type == data.ItemDish || def.Type == data.ItemOther) && residentRefreshSkill(w.cannedSkill(def)) && e.window == nil {
			goal = "给战宠学习净化"
			student, field = w.residentSkillStudent(e, def, residentRefreshLoyalty, func(p *Pet) bool {
				for _, id := range p.Skills {
					if id == 592 {
						return false
					}
				}
				return true
			})
		}
		if student >= 0 {
			win := cannedWindow(e, slot, student)
			w.itemWindowReply(e, win, 0, strconv.Itoa(field))
			id := data.Atoi(def.Argument)
			if pet := e.pets.Pets[student]; pet.Skills[field] == id {
				e.aiActor.goal = goal
				w.recordAIProfile(e.aiActor, "宠物学技", fmt.Sprintf("%s用%s学会%s", pet.displayName(), def.Name, w.game.Battle.Skills[id].Name))
				w.saveAIActor(e)
				return true
			}
		}
	}
	return w.stepResidentHealingTrainer(e) || w.stepResidentDonationLesson(e) || w.stepResidentSpecialLesson(e)
}

func (w *World) stepResidentHealingTrainer(e *entity) bool {
	r := e.aiActor.resident
	if r.intent.Goal != "pet" || e.floor == fishingOutskirts || e.char.Level < 12 {
		return false
	}
	budget := w.residentDiscretionaryGold(e) / 6
	var trainer *entity
	var selected *data.Skill
	var student, empty, choice, price int
	for _, npc := range w.floors[e.floor] {
		if npc.npc == nil || npc.hidden() {
			continue
		}
		special := npc.npc.Function == "NPC_FreePetSkill"
		if npc.npc.Function != "PetSkillShop" && (!special || !w.freePetSkillShopPass(e, npc)) {
			continue
		}
		for i, skill := range w.petSkillShopList(npc) {
			power := residentPetHealing(skill)
			cost := int(float64(skill.Price) * petSkillRate(npc))
			if power <= 0 || cost < 0 || cost > budget {
				continue
			}
			slot, field := w.residentHealingStudent(e, power, nil, func(pet *Pet) bool {
				return !special || w.canLearnSpecialPetSkill(pet, npc, skill)
			})
			if slot < 0 || trainer != nil && (cost > price || cost == price && npc.id >= trainer.id) {
				continue
			}
			trainer, selected, student, empty, choice, price = npc, skill, slot, field, i+1, cost
		}
	}
	if trainer == nil {
		return false
	}
	goal := aiWaypoint{x: trainer.x, y: trainer.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, 20)) == 0 {
			return false
		}
		r.nextPetResourceCheck = w.now()
		e.aiActor.goal = "去宠物技能店学习治疗"
		w.walkAIResident(e, goal)
		return true
	}
	w.face(e, trainer)
	e.noteResidentGold("学习宠物治疗技能")
	purchase := fmt.Sprintf("%d|%d|%d", choice, student+1, empty+1)
	if trainer.npc.Function == "NPC_FreePetSkill" {
		w.buyFreePetSkill(e, trainer, purchase)
	} else {
		w.petSkillShopReply(e, trainer, purchase)
	}
	e.window = nil
	e.residentGoldReason = ""
	pet := e.pets.Pets[student]
	if pet.Skills[empty] != selected.ID {
		return false
	}
	e.aiActor.goal = "给战宠学习治疗技能"
	w.recordAIProfile(e.aiActor, "宠物学技", fmt.Sprintf("%s向%s学会%s，实付%d石币", pet.displayName(), trainer.name, selected.Name, price))
	w.saveAIActor(e)
	return true
}

// Uses the native pet skill command, which distributes healing to all
// living allies and shares the owner's recovery with a living mount.
func (w *World) residentPetHealingCommand(ft *fight, pet *battle.Fighter) *battle.Command {
	if pet.Loyalty < 55 || pet.Status() == battle.StNocast {
		return nil
	}
	committed := residentCommittedPetHealing(ft, pet.Side())
	var best *data.Skill
	bestAmount, bestValue := 0, 0
	for slot, skill := range pet.Skills {
		if pet.ForgottenSkillMask()&(1<<slot) != 0 {
			continue
		}
		amount := residentPetHealing(skill)
		if amount <= 0 {
			continue
		}
		value, wounded, urgent := 0, 0, false
		for _, ally := range ft.b.F {
			if !ally.Alive() || ally.Side() != pet.Side() {
				continue
			}
			if ft.cmd != nil && ft.cmd.Target == ally.Slot &&
				(ft.cmd.Kind == battle.Magic && recoverySpirit(ft.cmd.Magic) ||
					ft.cmd.Kind == battle.UseItem && ft.cmd.ItemFunc == "ITEM_useRecovery" && strings.Contains(ft.cmd.ItemArg, "体")) {
				continue
			}
			ownMissing, mountMissing := ally.MaxHP-ally.HP, 0
			mountHP := 0
			if mount := ally.Ride; mount != nil && !mount.Fell && mount.HP > 0 {
				mountHP, mountMissing = mount.HP, mount.MaxHP-mount.HP
			}
			totalMissing := ownMissing + mountMissing
			reserved := min(committed, totalMissing)
			ownRecovery := reserved * ownMissing / max(1, totalMissing)
			missing := totalMissing - reserved
			if missing > 0 {
				value += min(missing, amount)
				if missing >= max(8, ally.MaxHP/6) {
					wounded++
				}
				urgent = urgent || (ally.HP+ownRecovery)*5 <= ally.MaxHP*3 ||
					mountHP > 0 && (mountHP+reserved-ownRecovery)*5 <= ally.Ride.MaxHP*3
			}
		}
		if (urgent || wounded >= 2 && value >= min(amount/2, pet.MaxHP/2)) &&
			(value > bestValue || value == bestValue && best != nil && amount < bestAmount) {
			best, bestAmount, bestValue = skill, amount, value
		}
	}
	if best == nil {
		return nil
	}
	return &battle.Command{Kind: battle.Attack, Target: pet.Slot, Skill: best}
}

func residentCommittedPetHealing(ft *fight, side int) int {
	var amount int
	for _, member := range ft.room.members {
		ally := member.fight
		if ally == nil || ally == ft || ally.rescuePending || ally.petCmd == nil ||
			ally.petCmd.Kind != battle.Attack || ally.slot/battle.SideOffset != side {
			continue
		}
		caster := ft.b.F[ally.slot+5]
		heal := residentPetHealing(ally.petCmd.Skill)
		// From 80 loyalty the native obedience check always follows the command.
		if heal > 0 && caster.Alive() && caster.Loyalty >= 80 &&
			caster.Status() == battle.StNone && !residentBattlePetMayFall(ft, caster) {
			amount += heal
		}
	}
	return amount
}

// petskill2 592 is an unrestricted team cure. Do not infer eligibility
// from an item's name or teach restricted variants without species data.
func residentRefreshSkill(s *data.Skill) bool {
	return s != nil && s.ID == 592 && s.Func == "PETSKILL_Refresh" && s.Option == "全" &&
		s.Field == 1 && s.Target == data.MagicTargetAllMySide && s.TrainingCode == "" && s.TrainingCondition == ""
}

// BATTLE_PetLoyalCheck may redirect a command below 80 loyalty.
const residentRefreshLoyalty = 80

func residentReadyRefresh(pet *battle.Fighter) *data.Skill {
	if !pet.Alive() || pet.Loyalty < residentRefreshLoyalty {
		return nil
	}
	switch pet.Status() {
	case battle.StNone, battle.StPoison, battle.StDeepPoison, battle.StWeaken:
	default:
		return nil
	}
	for i, s := range pet.Skills {
		if residentRefreshSkill(s) && pet.ForgottenSkillMask()&(1<<i) == 0 {
			return s
		}
	}
	return nil
}

func residentRefreshCommand(ft *fight, pet *battle.Fighter) *battle.Command {
	s := residentReadyRefresh(pet)
	if s == nil {
		return nil
	}
	for _, member := range ft.room.members {
		other := member.fight
		if other == nil || other == ft || other.rescuePending || other.slot/battle.SideOffset != pet.Side() || other.petCmd == nil ||
			other.petCmd.Kind != battle.Attack || !residentRefreshSkill(other.petCmd.Skill) {
			continue
		}
		caster := ft.b.F[other.slot+5]
		// Deep poison can kill a queued caster before its turn, independently
		// of enemy damage. It can still try to cure itself.
		if residentReadyRefresh(caster) != nil && caster.Status() != battle.StDeepPoison && !residentBattlePetMayFall(ft, caster) {
			return nil
		}
	}
	for _, ally := range ft.b.F {
		if ally.Alive() && ally.Side() == pet.Side() && ally.Status() != battle.StNone {
			return &battle.Command{Kind: battle.Attack, Target: ally.Slot, Skill: s}
		}
	}
	return nil
}
