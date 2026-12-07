package world

import (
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
		w.sysMsg(p, freePetSkillShopRefusal(n), colorYellow)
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

func freePetSkillShopRefusal(n *entity) string {
	if msg, _ := data.ArgField(n.npc.Arg, "err_msg"); msg != "" {
		return npcText(msg)
	}
	return "条件不足。"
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
		return false
	}
	if !w.canLearnSpecialPetSkill(pet, n, skill) {
		w.sysMsg(p, freePetSkillShopRefusal(n), colorYellow)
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
	if pet == nil || pet.Away {
		return false
	}
	if skill.TrainingCode == "" {
		return true
	}
	if !strings.Contains(w.game.PetTrainingCode(n.floor, pet.TempNo), skill.TrainingCode) {
		return false
	}
	conditions, ok := strings.CutPrefix(skill.TrainingCondition, "FREE:")
	if !ok {
		return true
	}
	for _, raw := range strings.Split(conditions, "|") {
		cond := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(cond, "LV>"):
			if pet.Level <= data.Atoi(cond[3:]) {
				return false
			}
		case strings.HasPrefix(cond, "LV<"):
			if pet.Level >= data.Atoi(cond[3:]) {
				return false
			}
		case strings.HasPrefix(cond, "SK!="):
			// GMSV rejects this form whether the skill is found or absent.
			return false
		case strings.HasPrefix(cond, "SK="):
			id := data.Atoi(cond[3:])
			if w.game.Battle.Skills[id] == nil || !slices.Contains(pet.Skills[:], id) {
				return false
			}
		}
	}
	return true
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
