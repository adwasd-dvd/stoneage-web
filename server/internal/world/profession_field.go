package world

import (
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const professionEncounterDuration = 3 * time.Minute

type professionEncounterEffect struct {
	percent int
	until   time.Time
}

func (w *World) professionFieldSkill(e *entity, record learnedProfessionSkill) (data.ProfessionSkill, bool) {
	skill, ok := w.game.ProfessionSkills[record.ID]
	return skill, ok && e.char.Profession == professionHunter && skill.Class == professionHunter &&
		(skill.Function == "PROFESSION_TRACK" || skill.Function == "PROFESSION_ESCAPE") &&
		skill.Use == 0 && skill.MP > 0 && record.Proficiency >= 100
}

func (w *World) professionFieldOptions(e *entity) []proto.ProfessionFieldSkill {
	if e.char.Profession != professionHunter {
		return nil
	}
	var skills []proto.ProfessionFieldSkill
	for slot, record := range learnedProfessionSkills(e) {
		if skill, ok := w.professionFieldSkill(e, record); ok {
			skills = append(skills, proto.ProfessionFieldSkill{Slot: slot, Name: skill.Name, Mp: skill.MP})
		}
	}
	return skills
}

// ProfessionFieldUse is the map command BATTLESKILL for learned tracking skills.
func (w *World) ProfessionFieldUse(charID, slot int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.fight != nil || e.watch != nil || e.char.Profession != professionHunter {
			return
		}
		learned := learnedProfessionSkills(e)
		if slot < 0 || slot >= len(learned) {
			return
		}
		record := learned[slot]
		skill, ok := w.professionFieldSkill(e, record)
		if !ok {
			return
		}
		if e.char.MP < skill.MP {
			w.sysMsg(e, "气力不足，无法使用职业技能。", colorYellow)
			return
		}

		now := w.now().Truncate(time.Second)
		replacing := !e.professionEncounter.until.IsZero() && !now.After(e.professionEncounter.until)
		_, rate, _ := strings.Cut(skill.Options, "倍%")
		percent := (record.Proficiency / 1000) * data.Atoi(rate)
		text, color := "遇敌率上升", colorRed
		if skill.Function == "PROFESSION_ESCAPE" {
			percent = -percent
			text, color = "遇敌率下降", 5 // CHAR_COLORGREEN
		}
		e.char.MP -= skill.MP
		e.professionEncounter = professionEncounterEffect{percent: percent, until: now.Add(professionEncounterDuration)}
		w.sysMsg(e, text, color)
		// The original replaces the modifier even when the handler returns -1.
		// In that case only six of ten rolls reach the usual proficiency check.
		if !replacing || w.rnd.IntN(10) <= 5 {
			w.growProfessionSkill(e, learned, slot, skill)
		}
		w.sendStatus(e)
		w.saveProgress(e)
	})
}

func (w *World) professionEncounterValue(e *entity, base int) int {
	effect := e.professionEncounter
	if effect.until.IsZero() {
		return base
	}
	if w.now().Truncate(time.Second).After(effect.until) {
		e.professionEncounter = professionEncounterEffect{}
		if effect.percent != 0 {
			w.sysMsg(e, "技能效用结束。", colorYellow)
		}
		return base
	}
	return base * (100 + effect.percent) / 100
}
