package world

import (
	"encoding/json"
	"fmt"

	"sa/server/internal/store"
)

const (
	professionNone = iota
	professionFighter
	professionWizard
	professionHunter
)

var professionNames = [...]string{"", "白狼勇士", "闇灵法师", "追猎者"}

// Check before issuing the NPC's starter equipment so a refused hire is retryable.
func professionChangeError(p *entity, class int) string {
	c := &p.char
	switch {
	case class < professionNone || class > professionHunter:
		return "这个职业不存在。"
	case c.Profession != professionNone && class != professionNone:
		return "你已经有职业了！"
	case c.Points > 0:
		return "请将能力点数加完！"
	case class != professionNone && c.Vital+c.Str+c.Tgh+c.Dex < 20:
		return "能力点数不足，无法就职。"
	}
	return ""
}

func (w *World) joinProfession(p *entity, class int) {
	c := &p.char
	sum := c.Vital*100 + c.Str*100 + rawToughness(c) + c.Dex*100
	// PROFESSION_RESTORE_POINT divides before multiplying. The remainder goes to Vital.
	c.Str, c.Tgh, c.Dex = 20*(c.Str*100/sum), 20*(rawToughness(c)/sum), 20*(c.Dex*100/sum)
	c.Vital = 20 - c.Str - c.Tgh - c.Dex
	c.ToughRemainder = 0
	c.Points = sum/100 - 20
	c.Profession, c.ProfessionLevel, c.ProfessionPoints = class, 1, 1
	// New professions already use the current skill format. Legacy point
	// reconstruction on the next login would discard consumable bonuses.
	p.setEventDone(legacyProfessionSkillsEvent)
	c.ProfessionBaseMP = 0
	resist := [...]int{0, 0, 10, 25}[class]
	for i := range c.ProfessionResist {
		c.ProfessionResist[i] += resist
	}
	w.sysMsg(p, fmt.Sprintf("还原点数得到 %d", c.Points), colorYellow)
	if hp, _ := w.maxHPMP(p); c.HP > hp {
		c.HP = hp
	}
}

func (w *World) leaveProfession(p *entity) {
	c := &p.char
	c.Profession, c.ProfessionLevel, c.ProfessionPoints = 0, 0, 0
	c.ProfessionBaseMP = 0
	c.ProfessionResist = [3]int{}
	c.ProfessionSkills = ""
	p.professionEncounter = professionEncounterEffect{}
	for event := 145; event <= 147; event++ {
		p.clearEvent(event)
	}
	w.unequipProfession(p)
	hp, mp := w.maxHPMP(p)
	c.HP, c.MP = min(c.HP, hp), min(c.MP, mp)
}

func professionStatCap(class, stat int) int {
	switch {
	case class == professionFighter && stat == 3:
		return 200
	case (class == professionWizard || class == professionHunter) && (stat == 1 || stat == 2):
		return 200
	case class == professionHunter && stat == 3:
		return 400
	}
	return 0
}

func spendStatPoint(p *entity, stat int) bool {
	c := &p.char
	points := [...]*int{&c.Vital, &c.Str, &c.Tgh, &c.Dex}
	if c.Points <= 0 || stat < 0 || stat >= len(points) {
		return false
	}
	if cap := professionStatCap(c.Profession, stat); cap > 0 && *points[stat] >= cap {
		return false
	}
	*points[stat]++
	c.Points--
	return true
}

func rawToughness(c *store.Character) int {
	return c.Tgh*100 + c.ToughRemainder
}

const legacyProfessionSkillsEvent = 155

// migrateProfessionSkills follows CHAR_CheckProfessionSkill on the first login
// of a profession character. Event 155 prevents repeating the point deductions.
func migrateProfessionSkills(p *entity) bool {
	c := &p.char
	if c.Profession < professionFighter || c.Profession > professionHunter || p.eventDone(legacyProfessionSkillsEvent) {
		return false
	}
	var learned []learnedProfessionSkill
	if c.ProfessionSkills != "" && json.Unmarshal([]byte(c.ProfessionSkills), &learned) != nil {
		return false // Keep an unreadable legacy record recoverable.
	}
	remaining := learned[:0]
	for _, skill := range learned {
		switch skill.ID {
		case 63:
			deduction := [...]int{0, 25, 10, 15}[c.Profession]
			tough := max(0, rawToughness(c)-deduction)
			c.Tgh, c.ToughRemainder = tough/100, tough%100
		case 64:
			c.ProfessionBaseMP = 100
		case 65:
			// The old persisted pile bonus is not present in Go saves.
		default:
			if skill.ID > 0 {
				remaining = append(remaining, skill)
			}
		}
	}
	if len(remaining) == 0 {
		c.ProfessionSkills = ""
	} else {
		buf, _ := json.Marshal(remaining)
		c.ProfessionSkills = string(buf)
	}
	c.ProfessionPoints = max(0, c.ProfessionLevel-len(remaining))
	p.setEventDone(legacyProfessionSkillsEvent)
	return true
}
