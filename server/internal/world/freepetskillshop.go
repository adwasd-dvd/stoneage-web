package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/data"
)

const (
	seqFreePetSkillStart = 10
	seqFreePetSkillTeach = 23
)

func (w *World) canUseFreePetSkillShop(p, n *entity) bool {
	return !p.busy() && p.floor == n.floor && (chebyshev(p, n) <= 1 || faceToFace(p, n, 2))
}

func (w *World) freePetSkillShopOpen(p, n *entity) {
	if !w.canUseFreePetSkillShop(p, n) {
		return
	}
	if !w.freePetSkillShopPass(p, n) {
		w.sysMsg(p, "你想让宠物学特殊技能？可你的条件还不够喔！", colorYellow)
		return
	}
	if msg, ok := data.ArgField(n.npc.Arg, "start_msg"); ok && msg != "" {
		w.sendWindow(p, n, "message", BtnNext, seqFreePetSkillStart, npcText(msg))
	}
}

func (w *World) freePetSkillShopPass(p, n *entity) bool {
	cond, ok := data.ArgField(n.npc.Arg, "FREE")
	return !ok || w.passCheck(p, cond)
}

func (w *World) freePetSkillShopReply(p, n *entity, win *npcWindow, button int, text string) {
	if !w.canUseFreePetSkillShop(p, n) {
		return
	}
	switch win.seq {
	case seqFreePetSkillStart:
		if button == BtnNext && w.freePetSkillShopPass(p, n) {
			w.sendPetSkillShopWindow(p, n, seqFreePetSkillTeach)
		}
	case seqFreePetSkillTeach:
		w.buyFreePetSkill(p, n, text)
	}
}

func (w *World) buyFreePetSkill(p, n *entity, text string) bool {
	if !w.canUseFreePetSkillShop(p, n) || !w.freePetSkillShopPass(p, n) {
		return false
	}
	skill, pet, slot, cost := w.petSkillPurchase(p, n, text)
	if skill == nil {
		w.sendInventory(p)
		w.sendPetSkillShopWindow(p, n, seqFreePetSkillTeach)
		return false
	}
	if (n.npc.IsSpecialTrainer() || n.npc.IsVillageTrainer() && (skill.ID == 830 || skill.ID == 612)) && (slot >= pet.Slot || pet.Guard || pet.CommissionID != 0 || slices.Contains(pet.Skills[:], skill.ID)) {
		w.sysMsg(p, "请核对宠物状态、技能栏及已学技能", colorYellow)
		w.sendPetSkillShopWindow(p, n, seqFreePetSkillTeach)
		return false
	}
	if reason := w.specialPetTrainingRefusal(pet, n, skill); reason != "" {
		w.sendInventory(p)
		w.sysMsg(p, reason, colorYellow)
		w.sysMsg(p, "条件不足!!", colorYellow)
		w.sendPetSkillShopWindow(p, n, seqFreePetSkillTeach)
		return false
	}
	eventCost, _ := data.ArgField(n.npc.Arg, "DelGold")
	if p.char.Gold-cost < max(0, data.Atoi(eventCost)) || !w.runEventAction(p, n.npc.Arg) {
		w.sysMsg(p, "所需物品或石币不足。", colorYellow)
		w.sendPetSkillShopWindow(p, n, seqFreePetSkillTeach)
		return false
	}
	w.teachPetSkill(p, pet, slot, skill, cost)
	if !w.specialTrainingWarp(p, n) {
		w.sendPetSkillShopWindow(p, n, seqFreePetSkillTeach)
	}
	return true
}

func (w *World) canLearnSpecialPetSkill(pet *Pet, n *entity, skill *data.Skill) bool {
	return w.specialPetTrainingRefusal(pet, n, skill) == ""
}

func (w *World) specialPetTrainingRefusal(pet *Pet, n *entity, skill *data.Skill) string {
	if pet == nil || pet.Away {
		return "这只宠物目前无法学习技能。"
	}
	if skill.TrainingCode == "" {
		return ""
	}
	codes := w.game.PetTrainingCode(n.floor, pet.TempNo)
	if codes == "" {
		return fmt.Sprintf("%s不能学特殊技能!!", pet.Name)
	}
	if !strings.Contains(codes, skill.TrainingCode) {
		return fmt.Sprintf("%s不能学%s!!", pet.Name, skill.Name)
	}
	conditions, ok := strings.CutPrefix(skill.TrainingCondition, "FREE:")
	if !ok {
		return ""
	}
	for _, raw := range strings.Split(conditions, "|") {
		cond := strings.TrimSpace(raw)
		met := true
		switch {
		case strings.HasPrefix(cond, "LV>"):
			met = pet.Level > data.Atoi(cond[3:])
		case strings.HasPrefix(cond, "LV<"):
			met = pet.Level < data.Atoi(cond[3:])
		case strings.HasPrefix(cond, "SK!="):
			// GMSV rejects this form whether the skill is found or absent.
			met = false
		case strings.HasPrefix(cond, "SK="):
			id := data.Atoi(cond[3:])
			met = w.game.Battle.Skills[id] != nil && slices.Contains(pet.Skills[:], id)
		}
		if !met {
			return fmt.Sprintf("%s现在还不能学%s!", pet.Name, skill.Name)
		}
	}
	return ""
}

func (w *World) specialTrainingWarp(p, n *entity) bool {
	moved := false
	if spec, ok := data.ArgField(n.npc.Arg, "NPC_POINT"); ok {
		var points [][3]int
		for _, entry := range strings.Split(spec, ";") {
			if len(points) == 10 {
				break
			}
			if floor, x, y, valid := w.trainingWarpPoint(entry); valid {
				points = append(points, [3]int{floor, x, y})
			}
		}
		if len(points) > 0 {
			point := points[w.rnd.IntN(len(points))]
			w.removeFromFloor(n)
			n.floor, n.x, n.y = point[0], point[1], point[2]
			w.addToFloor(n)
			w.announce(n)
			moved = true
		}
	}
	if spec, ok := data.ArgField(n.npc.Arg, "WARP"); ok {
		if floor, x, y, valid := w.trainingWarpPoint(spec); valid {
			w.warpTo(p, floor, x, y)
			moved = true
		}
	}
	return moved
}

func (w *World) trainingWarpPoint(spec string) (floor, x, y int, valid bool) {
	fields := strings.Split(spec, ",")
	if len(fields) != 3 {
		return 0, 0, 0, false
	}
	floor, x, y = data.Atoi(fields[0]), data.Atoi(fields[1]), data.Atoi(fields[2])
	f := w.game.Floors[floor]
	return floor, x, y, f != nil && f.In(x, y)
}
