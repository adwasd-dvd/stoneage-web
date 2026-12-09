package data

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The reference pack's 风城 trainer teaches 镶宝石 (572) to the 克克尔 family
// (skillcode.txt code Da). The running pack has the skill and the pets but
// neither the trainer nor skillcode.txt, so nobody can learn it (#531).
const (
	gemTrainerPlacement = "freeshop/freeshop01.create"
	gemTrainerName      = "特殊技能饲育员"
	gemTrainerFloor     = 7405
	gemTrainerX         = 16
	gemTrainerY         = 16
	gemSkill            = 572
)

func (n NPC) isGemTrainer() bool {
	skills, _ := ArgField(n.Arg, "pet_skill")
	return n.Floor == gemTrainerFloor && n.X == gemTrainerX && n.Y == gemTrainerY && n.Name == gemTrainerName &&
		n.Function == "NPC_FreePetSkill" && skills == strconv.Itoa(gemSkill)
}

// RestoreGemTrainer places the reference trainer and gives its floor the
// reference rules for 镶宝石: price and the species that may learn it. Only
// species whose template has the same name here are kept. A second call
// changes nothing and reports false.
func (g *Game) RestoreGemTrainer(dir string) (bool, error) {
	if slices.ContainsFunc(g.NPCs[gemTrainerFloor], NPC.isGemTrainer) {
		return false, nil
	}
	if g.Battle == nil {
		return false, fmt.Errorf("没有战斗数据")
	}
	npcDir := filepath.Join(dir, "npc")
	b, err := os.ReadFile(filepath.Join(npcDir, filepath.FromSlash(gemTrainerPlacement)))
	if err != nil {
		return false, err
	}
	var trainer *NPC
	for _, n := range parseCreate(GBK(b), gemTrainerPlacement) {
		if n.Type != "FreePetSkill" {
			continue
		}
		n.Function, n.Arg = "NPC_FreePetSkill", argString(npcDir, n.Args)
		if n.isGemTrainer() {
			trainer = &n
			break
		}
	}
	if trainer == nil {
		return false, fmt.Errorf("参考包缺少风城的镶宝石训练师")
	}
	f := g.Floors[trainer.Floor]
	if f == nil || !f.In(trainer.X, trainer.Y) || trainer.Sprite <= 0 ||
		slices.ContainsFunc(g.NPCs[trainer.Floor], func(o NPC) bool { return o.X == trainer.X && o.Y == trainer.Y && showMapNPC(o) }) {
		return false, fmt.Errorf("镶宝石训练师的原坐标不可用：%d (%d,%d)", trainer.Floor, trainer.X, trainer.Y)
	}
	reachable := false
	for dx := -1; dx <= 1; dx++ {
		for dy := -1; dy <= 1; dy++ {
			reachable = reachable || (dx != 0 || dy != 0) && g.Tiles.Walkable(f, trainer.X+dx, trainer.Y+dy)
		}
	}
	if !reachable {
		return false, fmt.Errorf("镶宝石训练师旁边没有可走的格子")
	}

	ref, err := loadRegionalPetTraining(dir, g.Battle.Skills)
	if err != nil {
		return false, err
	}
	skill := (*Skill)(nil)
	if ref != nil {
		skill = ref.Skills[gemSkill]
	}
	if skill == nil || skill.Func != "PETSKILL_Inslay" || skill.TrainingCode == "" {
		return false, fmt.Errorf("参考包的镶宝石与本服技能对不上")
	}
	lines, err := readLines(filepath.Join(dir, "skillcode.txt"))
	if err != nil {
		return false, err
	}
	training := &PetTraining{Codes: make(map[int]string), Skills: map[int]*Skill{gemSkill: skill}}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) != 4 || !strings.Contains(fields[3], skill.TrainingCode) {
			continue
		}
		id, err := strconv.Atoi(fields[2])
		if t := g.Battle.Temps[id]; err == nil && t != nil && t.Name == fields[0] && ref.Codes[id] == fields[3] {
			training.Codes[id] = fields[3]
		}
	}
	if len(training.Codes) == 0 {
		return false, fmt.Errorf("参考包没有本服能学镶宝石的宠物")
	}
	g.NPCs[trainer.Floor] = append(g.NPCs[trainer.Floor], *trainer)
	if g.TrainingFloors == nil {
		g.TrainingFloors = make(map[int]*PetTraining)
	}
	g.TrainingFloors[trainer.Floor] = training
	return true, nil
}
