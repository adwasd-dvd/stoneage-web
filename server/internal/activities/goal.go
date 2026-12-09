package activities

import (
	"fmt"
	"strings"
)

// GoalCondition turns the end of a program into a goal segment (#530 stage
// 4): at the encounter spot where the route ends, the shared assist keeps
// training or capturing with the player's own settings until the condition
// holds. The time and gold limits bound a segment that cannot reach it.
type GoalCondition struct {
	CharLevel int `json:"charLevel,omitempty"` // character level ≥
	Gain      int `json:"gain,omitempty"`      // character levels gained in this segment
	PetLevel  int `json:"petLevel,omitempty"`  // battle pet level ≥
	// PetBelowChar sets the battle pet target relative to the character:
	// pet level ≥ character level − n. Zero is unused; use -1 for "equal".
	PetBelowChar int           `json:"petBelowChar,omitempty"`
	Catch        *GoalCatch    `json:"catch,omitempty"`
	Item         *ContractItem `json:"item,omitempty"` // item count ≥ Count
	Minutes      int           `json:"minutes,omitempty"`
	Gold         int           `json:"gold,omitempty"`   // gold spent in the segment ≤
	Return       bool          `json:"return,omitempty"` // free return to the record point after
}

// GoalCatch is a native Lv.1 capture of one enemy template.
type GoalCatch struct {
	Template int    `json:"template"`
	Name     string `json:"name"`
	Count    int    `json:"count,omitempty"`
}

func (c GoalCatch) Need() int { return max(1, c.Count) }

// PetTarget is the battle pet level the goal asks for at this character
// level, or 0.
func (g GoalCondition) PetTarget(charLevel int) int {
	target := g.PetLevel
	if g.PetBelowChar != 0 {
		target = max(target, charLevel-max(0, g.PetBelowChar))
	}
	return target
}

// Validate rejects a goal with nothing to reach or without any limit.
func (g GoalCondition) Validate() error {
	if g.CharLevel <= 0 && g.Gain <= 0 && g.PetLevel <= 0 && g.PetBelowChar == 0 && g.Catch == nil && g.Item == nil {
		return fmt.Errorf("goal without a condition")
	}
	if g.Catch != nil && (g.Catch.Template <= 0 || g.Catch.Name == "") {
		return fmt.Errorf("goal capture without a template and name")
	}
	if g.Item != nil && g.Item.ID <= 0 && g.Item.Name == "" {
		return fmt.Errorf("goal item without an id or name")
	}
	if g.Minutes <= 0 {
		return fmt.Errorf("goal without a time limit")
	}
	return nil
}

// Describe is the goal in one line, for the panel and history.
func (g GoalCondition) Describe() string {
	var parts []string
	if g.CharLevel > 0 {
		parts = append(parts, fmt.Sprintf("人物练到 %d 级", g.CharLevel))
	}
	if g.Gain > 0 {
		parts = append(parts, fmt.Sprintf("人物再升 %d 级", g.Gain))
	}
	if g.PetLevel > 0 {
		parts = append(parts, fmt.Sprintf("出战宠物练到 %d 级", g.PetLevel))
	}
	if g.PetBelowChar > 0 {
		parts = append(parts, fmt.Sprintf("出战宠物练到人物等级 −%d", g.PetBelowChar))
	} else if g.PetBelowChar < 0 {
		parts = append(parts, "出战宠物练到与人物同级")
	}
	if c := g.Catch; c != nil {
		parts = append(parts, fmt.Sprintf("捕获 Lv.1 %s ×%d", c.Name, c.Need()))
	}
	if g.Item != nil {
		parts = append(parts, "收集 "+g.Item.Label())
	}
	text := strings.Join(parts, "，")
	limits := []string{fmt.Sprintf("最多 %d 分钟", g.Minutes)}
	if g.Gold > 0 {
		limits = append(limits, fmt.Sprintf("花费不超过 %d 石币", g.Gold))
	}
	text += "（" + strings.Join(limits, "，") + "）"
	if g.Return {
		text += "，完成后回记录点"
	}
	return text
}

// applyGoal adds what a goal segment produces to a contract.
func (c *ScriptContract) applyGoal(g *GoalCondition) {
	if g == nil {
		return
	}
	p := &c.Produces
	p.Goal = g.Describe()
	p.XP = p.XP || g.CharLevel > 0 || g.Gain > 0
	if g.Catch != nil {
		p.Pets = append(p.Pets, g.Catch.Name)
	}
	if g.Item != nil {
		p.Items = append(p.Items, *g.Item)
	}
	c.Consumes.Minutes += g.Minutes
	c.Consumes.Gold += g.Gold
	if g.Return {
		p.At = nil
	}
}
