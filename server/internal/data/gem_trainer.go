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
// species whose template has the same name here are kept. The trainer and the
// rules are checked separately, so a pack that already has one of them still
// gets the other. Nothing changes unless every missing part can be restored;
// a second call changes nothing and reports false.
func (g *Game) RestoreGemTrainer(dir string) (bool, error) {
	hasTrainer := slices.ContainsFunc(g.NPCs[gemTrainerFloor], NPC.isGemTrainer)
	hasRules := g.hasGemTraining()
	if hasTrainer && hasRules {
		return false, nil
	}
	var trainer *NPC
	if !hasTrainer {
		var err error
		if trainer, err = g.referenceGemTrainer(dir); err != nil {
			return false, err
		}
	}
	var training *PetTraining
	if !hasRules {
		var err error
		if training, err = g.referenceGemTraining(dir); err != nil {
			return false, err
		}
	}
	if trainer != nil {
		g.NPCs[trainer.Floor] = append(g.NPCs[trainer.Floor], *trainer)
	}
	if training != nil {
		if g.TrainingFloors == nil {
			g.TrainingFloors = make(map[int]*PetTraining)
		}
		if t := g.TrainingFloors[gemTrainerFloor]; t != nil {
			// Keep the floor's other rules and add 镶宝石 to them.
			if t.Skills == nil {
				t.Skills = make(map[int]*Skill)
			}
			if t.Codes == nil {
				t.Codes = make(map[int]string)
			}
			t.Skills[gemSkill] = training.Skills[gemSkill]
			for id, code := range training.Codes {
				if !strings.Contains(t.Codes[id], training.Skills[gemSkill].TrainingCode) {
					t.Codes[id] += code
				}
			}
		} else {
			g.TrainingFloors[gemTrainerFloor] = training
		}
	}
	return true, nil
}

// hasGemTraining reports whether the trainer's floor already teaches 镶宝石 to
// at least one species.
func (g *Game) hasGemTraining() bool {
	t := g.TrainingFloors[gemTrainerFloor]
	if t == nil || t.Skills[gemSkill] == nil || t.Skills[gemSkill].TrainingCode == "" {
		return false
	}
	code := t.Skills[gemSkill].TrainingCode
	for _, c := range t.Codes {
		if strings.Contains(c, code) {
			return true
		}
	}
	return false
}

// referenceGemTrainer reads the trainer from the reference placement file and
// checks that its spot is free and reachable here.
func (g *Game) referenceGemTrainer(dir string) (*NPC, error) {
	npcDir := filepath.Join(dir, "npc")
	b, err := os.ReadFile(filepath.Join(npcDir, filepath.FromSlash(gemTrainerPlacement)))
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("参考包缺少风城的镶宝石训练师")
	}
	f := g.Floors[trainer.Floor]
	if f == nil || !f.In(trainer.X, trainer.Y) || trainer.Sprite <= 0 ||
		slices.ContainsFunc(g.NPCs[trainer.Floor], func(o NPC) bool { return o.X == trainer.X && o.Y == trainer.Y && showMapNPC(o) }) {
		return nil, fmt.Errorf("镶宝石训练师的原坐标不可用：%d (%d,%d)", trainer.Floor, trainer.X, trainer.Y)
	}
	reachable := false
	for dx := -1; dx <= 1; dx++ {
		for dy := -1; dy <= 1; dy++ {
			reachable = reachable || (dx != 0 || dy != 0) && g.Tiles.Walkable(f, trainer.X+dx, trainer.Y+dy)
		}
	}
	if !reachable {
		return nil, fmt.Errorf("镶宝石训练师旁边没有可走的格子")
	}
	return trainer, nil
}

// referenceGemTraining reads the reference price of 镶宝石 and the species that
// may learn it, keeping only species whose template has the same name here.
func (g *Game) referenceGemTraining(dir string) (*PetTraining, error) {
	if g.Battle == nil {
		return nil, fmt.Errorf("没有战斗数据")
	}
	ref, err := loadRegionalPetTraining(dir, g.Battle.Skills)
	if err != nil {
		return nil, err
	}
	skill := (*Skill)(nil)
	if ref != nil {
		skill = ref.Skills[gemSkill]
	}
	if skill == nil || skill.Func != "PETSKILL_Inslay" || skill.TrainingCode == "" {
		return nil, fmt.Errorf("参考包的镶宝石与本服技能对不上")
	}
	lines, err := readLines(filepath.Join(dir, "skillcode.txt"))
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("参考包没有本服能学镶宝石的宠物")
	}
	return training, nil
}
