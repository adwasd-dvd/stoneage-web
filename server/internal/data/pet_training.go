package data

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type PetTraining struct {
	Codes  map[int]string
	Skills map[int]*Skill
}

// GMSV keys the species rules by CHAR_PETID, the third column of skillcode.txt.
func loadPetSkillCodes(path string) (map[int]string, error) {
	lines, err := readLines(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	codes := make(map[int]string)
	for _, line := range lines[:min(500, len(lines))] {
		fields := strings.Fields(line)
		if len(fields) != 4 {
			continue
		}
		id, err := strconv.Atoi(fields[2])
		if _, exists := codes[id]; err == nil && id >= 0 && !exists {
			codes[id] = fields[3]
		}
	}
	return codes, nil
}

func loadRegionalPetTraining(dir string, live map[int]*Skill) (*PetTraining, error) {
	codes, err := loadPetSkillCodes(filepath.Join(dir, "skillcode.txt"))
	if err != nil || codes == nil {
		return nil, err
	}
	regional, err := loadSkills(filepath.Join(dir, "petskill2.txt"))
	if err != nil {
		return nil, err
	}
	training := &PetTraining{Codes: codes, Skills: make(map[int]*Skill)}
	for id, offer := range regional {
		skill := live[id]
		if skill == nil || skill.Name != offer.Name || !strings.EqualFold(skill.Func, offer.Func) {
			continue // Some packs reuse a skill ID for a different ability.
		}
		// Teach the active battle skill, using this region's shop price and rules.
		trainingSkill := *skill
		trainingSkill.Price = offer.Price
		trainingSkill.Unlisted = skill.Unlisted || offer.Unlisted
		trainingSkill.TrainingCondition = offer.TrainingCondition
		trainingSkill.TrainingCode = offer.TrainingCode
		training.Skills[id] = &trainingSkill
	}
	return training, nil
}

func (g *Game) SpecialTrainingSkill(floor, id int) *Skill {
	if IsFishingArea(floor) && g.FishingMarket != nil && g.FishingMarket.Training != nil {
		return g.FishingMarket.Training.Skills[id]
	}
	if t := g.TrainingFloors[floor]; t != nil {
		return t.Skills[id]
	}
	if g.Battle == nil {
		return nil
	}
	return g.Battle.Skills[id]
}

func (g *Game) PetTrainingCode(floor, petID int) string {
	if IsFishingArea(floor) && g.FishingMarket != nil && g.FishingMarket.Training != nil {
		return g.FishingMarket.Training.Codes[petID]
	}
	if t := g.TrainingFloors[floor]; t != nil {
		return t.Codes[petID]
	}
	return g.PetSkillCodes[petID]
}
