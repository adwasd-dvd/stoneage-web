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

// PetGrowthAlias joins the printed guide number with the one-based number
// shown by the client (PetAlbumTbl index field + 1). Never use it to
// identify an individual, a template, or an eligible quest hand-in.
type PetGrowthAlias struct {
	Pet         string `json:"pet"`
	AlbumName   string `json:"albumName"`
	AlbumNumber int    `json:"albumNumber"`
}

func PetGrowthAliases() []PetGrowthAlias {
	return []PetGrowthAlias{
		{"霍克尔", "霍尔克", 187},
		{"布伊伦斯", "布依伦斯", 207},
		{"拉可洛斯", "拉可拉斯", 213},
		{"缪娜", "缪那", 251},
	}
}

func petGrowthGuide(q string) (residentGuideExcerpt, bool) {
	names, ok := strings.CutSuffix(q, "成长")
	if !ok {
		return residentGuideExcerpt{}, false
	}
	pets := strings.Split(names, "和")
	if len(pets) > 2 {
		return residentGuideExcerpt{}, false
	}
	text := "参考成长（体力/攻击/防御/敏捷）"
	previous := ""
	for _, name := range pets {
		label := name
		for _, a := range PetGrowthAliases() {
			if name == a.AlbumName || name == a.Pet {
				name = a.Pet
				label = fmt.Sprintf("%s（图鉴%d %s）", name, a.AlbumNumber, a.AlbumName)
				break
			}
		}
		if name != "" && name == previous {
			continue
		}
		previous = name
		ref, found := residentPetReferences[name]
		if !found {
			return residentGuideExcerpt{}, false
		}
		g := ref.Growth
		text += fmt.Sprintf("%s %g/%g/%g/%g。", label, g[0], g[1], g[2], g[3])
	}
	return residentGuideExcerpt{Title: "宠物成长", Text: text + "按宠名查表，个体成长可能不同。"}, true
}
