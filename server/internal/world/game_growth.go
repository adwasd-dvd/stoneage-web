package world

import (
	"fmt"
	"sort"
	"strings"
)

// PetGrowthFact is indexed by reference name. It cannot identify a live
// template, predict an individual roll, or prove where a pet is obtainable.
type PetGrowthFact struct {
	Pet              string  `json:"pet"`
	ReferenceHP      float64 `json:"referenceHpGrowth"`
	ReferenceAttack  float64 `json:"referenceAttackGrowth"`
	ReferenceDefense float64 `json:"referenceDefenseGrowth"`
	ReferenceSpeed   float64 `json:"referenceSpeedGrowth"`
}

func PetGrowthReferences() []PetGrowthFact {
	rows := make([]PetGrowthFact, 0, len(residentPetReferences))
	for name, ref := range residentPetReferences {
		g := ref.Growth
		rows = append(rows, PetGrowthFact{name, g[0], g[1], g[2], g[3]})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Pet < rows[j].Pet })
	return rows
}

func petGrowthGuide(q string) (residentGuideExcerpt, bool) {
	names, ok := strings.CutSuffix(q, "成长")
	if !ok {
		return residentGuideExcerpt{}, false
	}
	pets := strings.Split(names, "和")
	if len(pets) == 2 && pets[0] == pets[1] {
		pets = pets[:1]
	}
	if len(pets) > 2 {
		return residentGuideExcerpt{}, false
	}
	text := "参考成长（体力/攻击/防御/敏捷）"
	for _, name := range pets {
		ref, found := residentPetReferences[name]
		if !found {
			return residentGuideExcerpt{}, false
		}
		g := ref.Growth
		text += fmt.Sprintf("%s %g/%g/%g/%g。", name, g[0], g[1], g[2], g[3])
	}
	return residentGuideExcerpt{Title: "宠物成长", Text: text + "按宠名查表，个体成长可能不同。"}, true
}
