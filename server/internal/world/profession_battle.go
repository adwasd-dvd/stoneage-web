package world

import (
	"encoding/json"
	"fmt"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func (w *World) applyProfessionPassives(e *entity, f *battle.Fighter) {
	weapon := professionWeaponOption(f.Weapon)
	for _, record := range learnedProfessionSkills(e) {
		skill, ok := w.game.ProfessionSkills[record.ID]
		if !ok || skill.Class != e.char.Profession {
			continue
		}
		rank := battle.ProfessionAttackRank(record.Proficiency)
		switch skill.Function {
		case "PROFESSION_AVOID":
			f.ProfessionDodge = rank * 2
			if rank > 5 {
				f.ProfessionDodge = (rank - 5) * 3
			}
		case "PROFESSION_REBACK":
			f.ProfessionRecoveryRank = battle.ProfessionMagicRank(record.Proficiency)
		case "PROFESSION_WEAPON_FOCUS":
			if weapon != "无" && strings.Contains(skill.Options, weapon) {
				f.ProfessionWeaponBonus = rank * 2
				if rank > 5 {
					f.ProfessionWeaponBonus = 10 + (rank-5)*3
				}
			}
		case "PROFESSION_FIRE_PRACTICE", "PROFESSION_THUNDER_PRACTICE", "PROFESSION_ICE_PRACTICE":
			rank := battle.ProfessionMagicRank(record.Proficiency)
			power := rank * 2
			if rank > 5 {
				power = 10 + (rank-5)*3
			}
			element := battle.ProfessionFire
			if skill.Function == "PROFESSION_THUNDER_PRACTICE" {
				element = battle.ProfessionThunder
			} else if skill.Function == "PROFESSION_ICE_PRACTICE" {
				element = battle.ProfessionIce
			}
			f.ProfessionMagicPractice[element] = power
		}
	}
	f.Atk = f.Atk * (100 + f.ProfessionWeaponBonus) / 100
}

func (w *World) practiceProfessionPassive(e *entity, f *battle.Fighter, practice battle.ProfessionPractice) {
	if e == nil {
		return
	}
	learned := learnedProfessionSkills(e)
	weapon := "无"
	if practice == battle.PracticeProfessionWeapon {
		if held := w.weapon(e); held != nil {
			weapon = professionWeaponOption(held.Type)
		}
	}
	for slot, record := range learned {
		skill, ok := w.game.ProfessionSkills[record.ID]
		if !ok || skill.Class != e.char.Profession {
			continue
		}
		match := practice == battle.PracticeProfessionDodge && skill.Function == "PROFESSION_AVOID" ||
			practice == battle.PracticeProfessionParry && skill.Function == "PROFESSION_DEFLECT" ||
			practice == battle.PracticeProfessionStatusRecovery && skill.Function == "PROFESSION_REBACK" ||
			practice == battle.PracticeProfessionFire && skill.Function == "PROFESSION_FIRE_PRACTICE" ||
			practice == battle.PracticeProfessionThunder && skill.Function == "PROFESSION_THUNDER_PRACTICE" ||
			practice == battle.PracticeProfessionIce && skill.Function == "PROFESSION_ICE_PRACTICE" ||
			practice == battle.PracticeProfessionDualWeapon && skill.Function == "PROFESSION_DUAL_WEAPON" ||
			practice == battle.PracticeProfessionWeapon && skill.Function == "PROFESSION_WEAPON_FOCUS" && strings.Contains(skill.Options, weapon)
		if match {
			w.growProfessionSkill(e, learned, slot, skill)
			if learned[slot].Proficiency != record.Proficiency {
				if practice == battle.PracticeProfessionStatusRecovery {
					f.ProfessionRecoveryRank = battle.ProfessionMagicRank(learned[slot].Proficiency)
				}
				w.saveProgress(e)
			}
			return
		}
	}
}

func professionWeaponOption(weapon int) string {
	switch weapon {
	case data.ItemAxe:
		return "斧"
	case data.ItemClub:
		return "棍"
	case data.ItemSpear:
		return "枪"
	case data.ItemBow:
		return "弓"
	case data.ItemBoomerang:
		return "镖"
	case data.ItemBoundThrow:
		return "投"
	case data.ItemBreakThrow:
		return "石"
	default:
		return "无"
	}
}

func (w *World) professionBattleOptions(e *entity) []proto.ProfessionBattleSkill {
	var options []proto.ProfessionBattleSkill
	for slot, record := range learnedProfessionSkills(e) {
		if skill, use, ok := w.activeProfessionSkill(e, record); ok {
			options = append(options, proto.ProfessionBattleSkill{Slot: slot, Name: skill.Name, Mp: use.MP, SelfTarget: use.Self, TargetMode: use.TargetMode})
		}
	}
	return options
}

func learnedProfessionSkills(e *entity) []learnedProfessionSkill {
	var learned []learnedProfessionSkill
	if e.char.Profession <= 0 || e.char.ProfessionSkills == "" ||
		json.Unmarshal([]byte(e.char.ProfessionSkills), &learned) != nil {
		return nil
	}
	return learned[:min(len(learned), maxProfessionSkills)]
}

func (w *World) activeProfessionSkill(e *entity, record learnedProfessionSkill) (data.ProfessionSkill, battle.ProfessionSkillUse, bool) {
	skill, ok := w.game.ProfessionSkills[record.ID]
	if !ok || skill.Class != e.char.Profession {
		return skill, battle.ProfessionSkillUse{}, false
	}
	use, ok := battle.ProfessionUse(skill, record.Proficiency)
	return skill, use, ok
}

func (w *World) prepareProfessionCommand(e *entity, slot, target int) battle.Command {
	wait := battle.Command{Kind: battle.None}
	ft := e.fight
	c := &e.char
	learned := learnedProfessionSkills(e)
	if slot < 0 || slot >= len(learned) {
		return wait
	}
	record := &learned[slot]
	skill, use, ok := w.activeProfessionSkill(e, *record)
	if !ok {
		return wait
	}
	f := ft.b.F[ft.slot]
	if !ft.b.ValidProfessionTarget(f, target, use) {
		return wait
	}
	if f.MP < use.MP {
		w.sysMsg(e, "气力不足，无法使用职业技能。", colorYellow)
		return wait
	}
	cmd := battle.Command{Kind: battle.Profession, Target: target,
		ProfessionSkill: &skill, ProfessionRank: use.Rank}
	f.MP -= use.MP
	c.MP = f.MP
	w.growProfessionSkill(e, learned, slot, skill)
	w.saveProgress(e)
	if skill.ID == 38 {
		shield := w.itemDef(e.inv[data.SlotShield])
		if shield == nil || shield.Type != data.ItemWShield {
			w.sysMsg(e, "未装备盾牌，无法使用此技能", colorYellow)
			return wait
		}
	}
	return cmd
}

func (w *World) growProfessionSkill(e *entity, learned []learnedProfessionSkill, slot int, skill data.ProfessionSkill) {
	record := &learned[slot]
	if record.Proficiency >= 10000 {
		return
	}
	roll := w.rnd.IntN(10001)
	fix := w.rnd.IntN(max(0, skill.Growth)*100 + 1)
	if roll <= record.Proficiency+fix {
		return
	}
	record.Proficiency++
	recordJSON, _ := json.Marshal(learned)
	e.char.ProfessionSkills = string(recordJSON)
	if record.Proficiency%100 != 0 {
		return
	}
	w.sysMsg(e, fmt.Sprintf("%s技能熟练度上升为%d。", skill.Name, record.Proficiency/100), colorYellow)
	total := 0
	for _, s := range learned {
		switch s.ID {
		case 63, 64, 65:
			total += 5000
		default:
			total += s.Proficiency
		}
	}
	if total >= e.char.ProfessionLevel*7000 {
		e.char.ProfessionLevel++
		e.char.ProfessionPoints++
		w.sysMsg(e, fmt.Sprintf("职业等级上升为%d级，技能点数上升1点。", e.char.ProfessionLevel), colorYellow)
	}
}
