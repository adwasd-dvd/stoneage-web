package world

import (
	"encoding/json"
	"fmt"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func (w *World) professionBattleOptions(e *entity) []proto.ProfessionBattleSkill {
	var options []proto.ProfessionBattleSkill
	for slot, record := range professionSkillsForBattle(e) {
		if skill, use, ok := w.activeProfessionSkill(e, record); ok {
			options = append(options, proto.ProfessionBattleSkill{Slot: slot, Name: skill.Name, Mp: use.MP, SelfTarget: use.Self})
		}
	}
	return options
}

func professionSkillsForBattle(e *entity) []learnedProfessionSkill {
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
	learned := professionSkillsForBattle(e)
	if slot < 0 || slot >= len(learned) {
		return wait
	}
	record := &learned[slot]
	skill, use, ok := w.activeProfessionSkill(e, *record)
	if !ok {
		return wait
	}
	f := ft.b.F[ft.slot]
	if target < 0 || target >= battle.Slots || !ft.b.F[target].Alive() {
		return wait
	}
	if use.Self && target != f.Slot || !use.Self && ft.b.F[target].Side() == f.Side() {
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
