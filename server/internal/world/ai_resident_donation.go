package world

import (
	"fmt"
	"slices"
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Only the reviewed Aa pair at the fishing village is known to agree with
// the reference species table. Do not extrapolate this to other manuals.
func (w *World) stepResidentDonationLesson(e *entity) bool {
	r := e.aiActor.resident
	if e.floor != 2000 || e.aiActor.owner != nil || e.party != nil || e.assistTask != nil || e.window != nil || r.intent.Goal != "pet" || r.script != nil || e.busy() {
		return false
	}
	student := e.pets.Battle
	if !w.residentBattlePetAvailable(e, student) {
		return false
	}
	p := e.pets.Pets[student]
	if p.TempNo != 725 || p.Owner != e.char.ID || p.MailItem != nil || w.petLoyalty(e, p) < 50 || slices.Contains(p.Skills[:], 211) {
		return false
	}
	field := slices.Index(p.Skills[:clamp(p.Slot, 0, len(p.Skills))], -1)
	if field < 0 {
		return false
	}
	n := w.residentActivityNPC(activities.Route{Floor: 2000, Action: "donation-trainer", At: activities.Point{72, 38}})
	if n == nil || !w.freePetSkillShopPass(e, n) {
		return false
	}
	row, price := 0, 0
	for i, s := range w.petSkillShopList(n) {
		if s.ID == 211 && s.Func == "PETSKILL_StealMoney" && s.TrainingCode == "Aa" && w.canLearnSpecialPetSkill(p, n, s) {
			row, price = i+1, int(float64(s.Price)*petSkillRate(n))
			break
		}
	}
	if row == 0 {
		return false
	}
	book := -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || it.ID != 26028 || it.count() != 1 || it.QuestReward {
			continue
		}
		def := w.itemDef(it)
		if sk := w.cannedSkill(def); sk != nil && sk.ID == 211 && sk.Func == "PETSKILL_StealMoney" && def.Field != 1 && (e.char.Trans > 0 || def.Level <= e.char.Level) && !w.residentProtectedItem(def) {
			book = i
			break
		}
	}
	if book < 0 && (price != 3500 || price > w.residentDiscretionaryGold(e)/6) {
		return false
	}
	if book < 0 && !w.canUseFreePetSkillShop(e, n) {
		goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, 20)) == 0 {
			return false
		}
		r.nextPetResourceCheck = w.now()
		e.aiActor.goal = "去特殊训练师处学习捐献"
		w.walkAIResident(e, goal)
		return true
	}
	before := e.char.Gold
	defer func() { e.window = nil; e.residentGoldReason = "" }()
	if book >= 0 {
		w.itemUse(e, book, student+1)
		if win := e.window; win != nil && win.lesson != nil {
			w.npcWindowReply(e.id, 0, win.seq, 0, strconv.Itoa(field))
		}
	} else {
		w.face(e, n)
		w.talkNPC(e, n)
		if win := e.window; win != nil && win.npc == n.id && win.seq == seqFreePetSkillStart {
			w.npcWindowReply(e.id, n.id, win.seq, BtnNext, "")
		}
		if win := e.window; win != nil && win.npc == n.id && win.seq == seqFreePetSkillTeach {
			e.noteResidentGold("学习捐献")
			w.npcWindowReply(e.id, n.id, win.seq, 0, fmt.Sprintf("%d|%d|%d|%d", row, student+1, field+1, price))
		}
	}
	if p.Skills[field] != 211 {
		return false
	}
	e.aiActor.goal = "给扑满乌力学习捐献"
	reason := "使用庄园宠技学习书"
	if book < 0 {
		reason = fmt.Sprintf("向特殊训练师支付%d石币", before-e.char.Gold)
	}
	w.recordAIProfile(e.aiActor, "宠物学技", reason+"，扑满乌力学会捐献")
	w.saveAIActor(e)
	return true
}

// Donation withdraws the pet on success. Only consider it once in a safe
// solo wild fight where the owner can continue without pet support.
func residentDonationSkill(e *entity, ft *fight, pet *battle.Fighter, target int) *data.Skill {
	room := ft.room
	if room.pvp || room.familyWar || room.npc != nil || room.onEnd != nil || room.turn != 0 || len(room.members) != 1 || room.help ||
		e.aiActor.resident.script != nil || e.char.Gold >= maxGold(e.char.Trans) || target < 0 || target >= len(ft.b.F) ||
		ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != target || ft.pet < 0 || e.pets.Pets[ft.pet] == nil || e.pets.Pets[ft.pet].TempNo != 725 {
		return nil
	}
	foe, owner := ft.b.F[target], ft.b.F[ft.slot]
	if !foe.Alive() || foe.Player || foe.Pet || foe.Side() == pet.Side() || foe.Level >= owner.Level || owner.HP*4 < owner.MaxHP*3 || pet.HP*4 < pet.MaxHP*3 {
		return nil
	}
	// Recompute without the active pet's attack or threat sharing.
	hit := ft.b.EstimateNormalHit(owner, foe)
	if hit <= 0 {
		return nil
	}
	turns := 1 + (foe.HP-1)/hit
	if turns > 3 || (turns+1)*residentConcentratedPressure(ft, owner, -1)*2 >= owner.HP {
		return nil
	}
	for i, s := range pet.Skills {
		if s != nil && s.ID == 211 && s.Func == "PETSKILL_StealMoney" && (s.Field == 0 || s.Field == 1) && pet.ForgottenSkillMask()&(1<<i) == 0 {
			return s
		}
	}
	return nil
}
