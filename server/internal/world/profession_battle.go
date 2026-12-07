package world

import (
	"encoding/json"
	"fmt"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func (w *World) prepareProfessionCommand(e *entity, slot, target int) battle.Command {
	wait := battle.Command{Kind: battle.None}
	ft := e.fight
	c := &e.char
	var learned []learnedProfessionSkill
	if c.Profession <= 0 || json.Unmarshal([]byte(c.ProfessionSkills), &learned) != nil ||
		slot < 0 || slot >= min(len(learned), maxProfessionSkills) {
		return wait
	}
	record := &learned[slot]
	skill, ok := w.game.ProfessionSkills[record.ID]
	if !ok || skill.Class != c.Profession || skill.Use == 0 || record.Proficiency < 100 {
		return wait
	}
	switch skill.ID {
	case 23, 51:
		// These physical skills use the table's flat MP cost.
	default:
		return wait
	}
	f := ft.b.F[ft.slot]
	if target < 0 || target >= battle.Slots || !ft.b.F[target].Alive() || ft.b.F[target].Side() == f.Side() {
		return wait
	}
	if skill.MP <= 0 || f.MP < skill.MP {
		w.sysMsg(e, "气力不足，无法使用职业技能。", colorYellow)
		return wait
	}
	cmd := battle.Command{Kind: battle.Profession, Target: target,
		ProfessionSkill: &skill, ProfessionRank: battle.ProfessionAttackRank(record.Proficiency)}
	f.MP -= skill.MP
	c.MP = f.MP
	w.growProfessionSkill(e, learned, slot, skill)
	w.saveProgress(e)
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
