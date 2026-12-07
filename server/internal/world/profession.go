package world

import "fmt"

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
	sum := c.Vital + c.Str + c.Tgh + c.Dex
	// PROFESSION_RESTORE_POINT divides before multiplying. The remainder goes to Vital.
	c.Str, c.Tgh, c.Dex = 20*(c.Str/sum), 20*(c.Tgh/sum), 20*(c.Dex/sum)
	c.Vital = 20 - c.Str - c.Tgh - c.Dex
	c.Points = sum - 20
	c.Profession, c.ProfessionLevel, c.ProfessionPoints = class, 1, 1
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
