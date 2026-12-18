package world

import (
	"fmt"
	"slices"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Buy only techniques the autonomous wild battle policy can use.
func residentFieldTechnique(s *data.Skill) bool {
	if s == nil || s.Field != 1 {
		return false
	}
	switch s.ID {
	case 12:
		return s.Func == "PETSKILL_ContinuationAttack" && s.Option == "4"
	case 503:
		return s.Func == "PETSKILL_DamageToHp" && s.Option == "30|50"
	case 612:
		return s.Func == "PETSKILL_BattleProperty" && s.Option == "PET_PetskillPropertyEvent" && s.Target == data.MagicTargetNone
	case 830:
		return s.Func == "PETSKILL_AttackShoot" && s.Option == "3|5"
	case 831:
		return s.Func == "PETSKILL_BattleModel" && s.Option == "5|4|麻|1|30|攻%-30|101867 101868"
	case 832:
		return s.Func == "PETSKILL_Regret" && s.Option == "命%20 攻%30 防-50%"
	case 833:
		return s.Func == "PETSKILL_BattleModel" && s.Option == "5|4|麻|2|30|攻%-30|101867 101868"
	case 615:
		return s.Func == "PETSKILL_BattleTearDamage" && s.Option == "20"
	}
	return false
}

// Village lessons must not change the eligibility checks at other shops.
func villagePhysicalSkill(s *data.Skill) bool {
	if s == nil || s.Field != 1 {
		return false
	}
	switch s.ID {
	case 541:
		return s.Func == "PETSKILL_WildViolentAttack" && s.Option == "攻%+100 防%-35 回避30" && s.Target == data.MagicTargetOtherWithoutMyself
	case 542:
		return s.Func == "PETSKILL_SpeedyAttack" && s.Option == "防%-30 敏%+30" && s.Target == data.MagicTargetOtherWithoutMyself
	}
	return false
}

func residentLessonOffer(village, dueling bool, s *data.Skill) bool {
	if !village {
		return residentFieldTechnique(s)
	}
	switch s.ID {
	case 600:
		return s.Field == 1 && s.Func == "PETSKILL_Vary" && s.Option == "攻%+30 敏%+30"
	case 830, 612:
		return residentFieldTechnique(s)
	}
	return villagePhysicalSkill(s) || villageBoost(s) || villageControl(s) && (s.ID == 580 || dueling)
}

// At both manor shops a counter separates the reachable aisle from
// the instructor. The original NPC allows a two-tile facing conversation.
func specialLessonGoal(n *entity) aiWaypoint {
	if n.floor == 3036 || n.floor == 4035 {
		return aiWaypoint{x: n.x - 2, y: n.y}
	}
	return aiWaypoint{x: n.x, y: n.y, radius: 1}
}

func (w *World) stepResidentSpecialLesson(e *entity) bool {
	r := e.aiActor.resident
	if (w.game.TrainingFloors[e.floor] == nil && e.floor != 2000) || e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.assistTask != nil || e.window != nil || r.intent.Goal != "pet" || r.script != nil || e.busy() || e.char.Level < 12 {
		return false
	}
	slot := e.pets.Battle
	if !w.residentBattlePetAvailable(e, slot) {
		return false
	}
	p := e.pets.Pets[slot]
	if p.Owner != e.char.ID || p.MailItem != nil || p.CommissionID != 0 || p.Guard || w.petLoyalty(e, p) < 50 {
		return false
	}
	field := slices.Index(p.Skills[:clamp(p.Slot, 0, len(p.Skills))], -1)
	if field < 0 {
		return false
	}
	for _, id := range p.Skills {
		if residentFieldTechnique(w.game.Battle.Skills[id]) {
			return false
		}
	}
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || (!n.npc.IsSpecialTrainer() && !n.npc.IsVillageTrainer()) || n.hidden() || !w.freePetSkillShopPass(e, n) {
			continue
		}
		for i, s := range w.petSkillShopList(n) {
			if !residentLessonOffer(n.npc.IsVillageTrainer(), e.fs&fsDuel != 0, s) || slices.Contains(p.Skills[:], s.ID) || !w.canLearnSpecialPetSkill(p, n, s) || s.Price <= 0 || s.Price > w.residentDiscretionaryGold(e)/6 || petSkillRate(n) != 1 {
				continue
			}
			goal := specialLessonGoal(n)
			if !goal.reached(e.x, e.y) && !w.canUseFreePetSkillShop(e, n) {
				if len(w.searchAIResidentPath(e, e.x, e.y, goal, 20)) == 0 {
					return false
				}
				r.nextPetResourceCheck = w.now()
				e.aiActor.goal = "找训练师学习" + s.Name
				w.walkAIResident(e, goal)
				return true
			}
			defer func() { e.window = nil; e.residentGoldReason = "" }()
			w.face(e, n)
			w.talkNPC(e, n)
			if win := e.window; win != nil && win.npc == n.id && win.seq == seqFreePetSkillStart {
				w.npcWindowReply(e.id, n.id, win.seq, BtnNext, "")
			}
			if win := e.window; win != nil && win.npc == n.id && win.seq == seqFreePetSkillTeach {
				e.noteResidentGold("学习宠技")
				w.npcWindowReply(e.id, n.id, win.seq, 0, fmt.Sprintf("%d|%d|%d|%d", i+1, slot+1, field+1, s.Price))
			}
			if p.Skills[field] != s.ID {
				return false
			}
			e.aiActor.goal = "给战宠学习" + s.Name
			w.recordAIProfile(e.aiActor, "宠物学技", fmt.Sprintf("%s向%s学会%s，支付%d石币", p.displayName(), n.name, s.Name, s.Price))
			w.saveAIActor(e)
			return true
		}
	}
	return false
}

// Only substitute an ordinary attack in the same safe solo window as
// donation. Never redirect a capture, a scripted command or a finishing hit.
func residentFieldAttack(e *entity, ft *fight, pet *battle.Fighter, target int) *data.Skill {
	room := ft.room
	if room.pvp || room.familyWar || room.npc != nil || room.onEnd != nil || len(room.members) != 1 || room.help || e.aiActor.resident.script != nil || e.assistTask != nil || e.party != nil || ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != target || target < 0 || target >= len(ft.b.F) {
		return nil
	}
	foe := ft.b.F[target]
	if !foe.Alive() || foe.Player || foe.Pet || foe.Side() == pet.Side() {
		return nil
	}
	for i, s := range pet.Skills {
		if pet.ForgottenSkillMask()&(1<<i) != 0 {
			continue
		}
		if villageControl(s) && s.ID == 580 && foe.HP > 2*(ft.b.EstimateNormalHit(pet, foe)+ft.b.EstimateNormalHit(ft.b.F[ft.slot], foe)) && ft.b.SilenceThreat(pet, foe) {
			return s
		}
		if villageBoost(s) && worthwhileVillageBoost(ft, pet, foe, s) {
			return s
		}
		if villagePhysicalSkill(s) && worthwhilePhysicalTurn(ft, pet, foe, s) {
			return s
		}
		if !residentFieldTechnique(s) {
			continue
		}
		if s.ID == 612 && worthwhilePropertyTurn(ft, pet, foe) {
			return s
		}
		// Save multi-hit and control moves for enemies still above half HP.
		if s.ID >= 830 && s.ID <= 833 && foe.HP*2 > foe.MaxHP {
			return s
		}
		if s.ID == 12 || s.ID == 503 && pet.HP*4 < pet.MaxHP*3 || s.ID == 615 && foe.HP*2 < foe.MaxHP {
			return s
		}
	}
	// Only commit multiple turns against a healthy, heavily armored foe.
	// Prefer the shorter charge when both can exceed its defense.
	if pet.HP*4 >= pet.MaxHP*3 && foe.HP*2 > foe.MaxHP && pet.FixAtk > 0 && foe.FixDef >= pet.FixAtk {
		var longer *data.Skill
		for i, s := range pet.Skills {
			if s == nil || s.Field != 1 || s.Func != "PETSKILL_ChargeAttack" || pet.ForgottenSkillMask()&(1<<i) != 0 {
				continue
			}
			if s.ID == 30 && s.Option == "1 攻%+90" && pet.FixAtk*190/100 > foe.FixDef {
				return s
			}
			if s.ID == 31 && s.Option == "2 攻%+110" && pet.FixAtk*210/100 > foe.FixDef {
				longer = s
			}
		}
		if longer != nil {
			return longer
		}
	}
	// Spend a turn transforming only when the extra hits can repay it.
	// Estimate the full five follow-up actions against the same opponent.
	if pet.WolfForm() || pet.HP*4 < pet.MaxHP*3 || foe.HP*2 <= foe.MaxHP {
		return nil
	}
	for i, s := range pet.Skills {
		if s == nil || s.ID != 600 || s.Field != 1 || s.Func != "PETSKILL_Vary" || pet.ForgottenSkillMask()&(1<<i) != 0 {
			continue
		}
		wolf := pet.EstimateWolfForm(s)
		normal := ft.b.EstimateNormalHit(pet, foe)
		boosted := ft.b.EstimateNormalHit(&wolf, foe)
		owner := ft.b.EstimateNormalHit(ft.b.F[ft.slot], foe)
		if boosted*5 > normal*6 && foe.HP > (owner+normal)*5 && ft.b.EstimateNormalHit(foe, &wolf)*6 < pet.HP {
			return s
		}
	}
	return nil
}

// The pet gives up its first attack. Compare estimated turns to finish
// with the owner still attacking, including the actual field affinity.
func worthwhilePropertyTurn(ft *fight, pet, foe *battle.Fighter) bool {
	if pet.HP*4 < pet.MaxHP*3 || foe.HP*2 <= foe.MaxHP {
		return false
	}
	adapted, ok := pet.EstimatePropertyForm()
	if !ok {
		return false
	}
	owner := ft.b.EstimateNormalHit(ft.b.F[ft.slot], foe)
	normal := ft.b.EstimateNormalHit(pet, foe)
	boosted := ft.b.EstimateNormalHit(&adapted, foe)
	if normal <= 0 || boosted <= normal || foe.HP <= owner+normal {
		return false
	}
	before := 1 + (foe.HP-1)/(owner+normal)
	after := 2 + (foe.HP-owner-1)/(owner+boosted)
	return after < before && ft.b.EstimateNormalHit(foe, &adapted) <= ft.b.EstimateNormalHit(foe, pet)
}

// Trade defense only with enough health to absorb the estimated return hit.
// Speed matters when it can change the order. Wild attacks divide the damage
// among swings and suffer extra dodge, so require a substantial gain.
func worthwhilePhysicalTurn(ft *fight, pet, foe *battle.Fighter, s *data.Skill) bool {
	if pet.HP*4 < pet.MaxHP*3 || foe.HP*2 <= foe.MaxHP {
		return false
	}
	normal := ft.b.EstimateNormalHit(pet, foe)
	if normal+ft.b.EstimateNormalHit(ft.b.F[ft.slot], foe) >= foe.HP {
		return false
	}
	stance := pet.EstimatePhysicalStance(s)
	if ft.b.EstimateNormalHit(foe, &stance)*5 >= pet.HP {
		return false
	}
	if s.ID == 542 {
		speed := pet.NormalInitiative()
		enemy := foe.NormalInitiative() + foe.Sequence
		return speed+pet.Sequence <= enemy && speed*13/10+pet.Sequence > enemy && normal > 1
	}
	// Use ten swings for rounding and discount three for the dodge penalty.
	return (ft.b.EstimateNormalHit(&stance, foe)/10)*7 > normal
}
