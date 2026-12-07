package data

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type ProfessionPrerequisite struct {
	SkillID, Proficiency int
}

// ProfessionSkill is one row of GMSV's profession.txt.
type ProfessionSkill struct {
	ID, Class, Target, MP, Use, Kind int
	Icon, ReadySprite, AttackSprite  int
	Price, Growth                    int
	Name, Description, Function      string
	Options                          string
	Prerequisites                    [4]ProfessionPrerequisite
}

func LoadProfessionSkills(path string) (map[int]ProfessionSkill, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	skills := make(map[int]ProfessionSkill)
	for lineNo, line := range strings.Split(GBK(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) != 23 {
			return nil, fmt.Errorf("profession.txt 第 %d 行需要 23 栏，实际 %d 栏", lineNo+1, len(fields))
		}
		var n [19]int
		for i, f := range fields[4:] {
			n[i], err = strconv.Atoi(strings.TrimSpace(f))
			if err != nil {
				return nil, fmt.Errorf("profession.txt 第 %d 行第 %d 栏：%w", lineNo+1, i+5, err)
			}
		}
		skill := ProfessionSkill{
			ID: n[0], Class: n[1], Target: n[2], MP: n[3], Use: n[4], Kind: n[5],
			Icon: n[6], ReadySprite: n[7], AttackSprite: n[8], Price: n[9], Growth: n[10],
			Name: fields[0], Description: fields[1], Function: fields[2], Options: fields[3],
		}
		for i := range skill.Prerequisites {
			skill.Prerequisites[i] = ProfessionPrerequisite{n[11+i*2], n[12+i*2]}
		}
		if _, duplicate := skills[skill.ID]; duplicate || skill.ID <= 0 || skill.Class < 1 || skill.Class > 4 ||
			skill.Name == "" || skill.Function == "" || skill.Price < 0 {
			return nil, fmt.Errorf("profession.txt 第 %d 行技能定义无效（编号 %d）", lineNo+1, skill.ID)
		}
		skills[skill.ID] = skill
	}
	return skills, nil
}

// ProfessionShopSkillIDs preserves the teacher's menu order.
func ProfessionShopSkillIDs(n NPC) []int {
	list, _ := ArgField(n.Arg, "profession_skill")
	return ints(list, ",")
}

// RestoreProfessionTeachers loads the original teachers with their own arguments
// and coordinates. Existing placements take precedence over the reference pack.
func (g *Game) RestoreProfessionTeachers(dir string) (int, error) {
	catalog := g.ProfessionSkills
	if len(catalog) == 0 {
		var err error
		catalog, err = LoadProfessionSkills(filepath.Join(dir, "profession.txt"))
		if err != nil {
			return 0, err
		}
	}
	root := filepath.Join(dir, "npc")
	source := "sa70/skill.create"
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(source)))
	if err != nil {
		return 0, err
	}
	var added []NPC
	teachers := 0
	for _, n := range parseCreate(GBK(raw), source) {
		if n.Type != "ProfessionShop" {
			continue
		}
		teachers++
		f := g.Floors[n.Floor]
		if f == nil || n.X < 0 || n.Y < 0 || n.X >= f.W || n.Y >= f.H {
			return 0, fmt.Errorf("职业教官 %s 位于无效位置：%d (%d,%d)", n.Name, n.Floor, n.X, n.Y)
		}
		present := false
		for _, current := range g.NPCs[n.Floor] {
			if current.Function == "welfare" && current.X == n.X && current.Y == n.Y {
				present = true
				break
			}
		}
		if present {
			continue
		}
		n.Function, n.Arg = "welfare", argString(root, n.Args)
		ids := ProfessionShopSkillIDs(n)
		if len(ids) == 0 {
			return 0, fmt.Errorf("职业教官 %s 没有技能目录", n.Name)
		}
		for _, id := range ids {
			if _, ok := catalog[id]; !ok {
				return 0, fmt.Errorf("职业教官 %s 引用了未知技能 %d", n.Name, id)
			}
		}
		added = append(added, n)
	}
	if teachers == 0 {
		return 0, fmt.Errorf("%s 没有职业教官", source)
	}
	g.ProfessionSkills = catalog
	for _, n := range added {
		g.NPCs[n.Floor] = append(g.NPCs[n.Floor], n)
	}
	return len(added), nil
}
