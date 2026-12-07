package data

import (
	"fmt"
	"path/filepath"
	"slices"
)

// Each site is configured in the reference pack and listed at these
// coordinates in the player's guide. Enemy IDs refer to the actual Lv.1
// variants, not the higher-level enemies of the same species.
var verifiedCaptureSites = []struct {
	floor, x, y, area, group, enemy, template int
}{
	{60054, 48, 16, 877, 1097, 1645, 812},  // 斑尼迪克
	{31301, 33, 43, 907, 1124, 1620, 787},  // 梅鲁莎
	{11210, 45, 36, 914, 1133, 1601, 768},  // 戈登尔顿
	{817, 324, 28, 1044, 1295, 2119, 1095}, // 罗多克雷
	{21007, 56, 47, 1016, 1263, 2348, 89},  // 培罗多
	{30008, 81, 19, 1017, 1264, 2347, 80},  // 克雷多
}

func captureGroupContains(area *EncountArea, id int) bool {
	if area == nil || area.ProbMax <= 0 {
		return false
	}
	for index, group := range area.Groups {
		if group == id && area.GroupProbs[index] > 0 {
			return true
		}
	}
	return false
}

// RestoreVerifiedCaptureAreas reconciles only confirmed missing native
// capture areas. Keep the active enemy/group definitions and their item
// requirements, and validate the whole replacement before installing it.
func (g *Game) RestoreVerifiedCaptureAreas(dir string) (int, error) {
	areas, err := loadEncounterAreas(filepath.Join(dir, "encount.txt"))
	if err != nil {
		return 0, err
	}
	ref := BattleData{Areas: areas}
	next := *g.Battle
	next.Areas = slices.Clone(g.Battle.Areas)
	restored := 0
	for _, site := range verifiedCaptureSites {
		if live := next.AreaAt(site.floor, site.x, site.y); live != nil && captureGroupContains(live, site.group) {
			continue
		}
		expected := ref.AreaAt(site.floor, site.x, site.y)
		if expected == nil || expected.Index != site.area || !captureGroupContains(expected, site.group) {
			return 0, fmt.Errorf("参考包未确认捕捉点 %d (%d,%d)", site.floor, site.x, site.y)
		}
		for _, id := range expected.Groups {
			if next.Groups[id] == nil {
				return 0, fmt.Errorf("本服缺少参考遇敌组 %d", id)
			}
		}
		enemy := next.Enemies[site.enemy]
		group := next.Groups[site.group]
		position := slices.Index(group.Enemies, site.enemy)
		if enemy == nil || enemy.TempNo != site.template || enemy.LvMin != 1 || enemy.LvMax != 1 ||
			enemy.PetFlag == 0 || position < 0 || group.Probs[position] <= 0 ||
			(group.AppearItem > 0 && g.Items[group.AppearItem] == nil) {
			return 0, fmt.Errorf("本服幼宠 %d 缺少原生捕捉条件", site.enemy)
		}
		found := slices.IndexFunc(next.Areas, func(area EncountArea) bool {
			return area.Floor == site.floor && area.Index == site.area
		})
		if found < 0 {
			next.Areas = append(next.Areas, *expected)
		} else {
			next.Areas[found] = *expected
		}
		if effective := next.AreaAt(site.floor, site.x, site.y); effective == nil || effective.Index != site.area {
			return 0, fmt.Errorf("捕捉点 %d (%d,%d) 被其他遇敌区覆盖", site.floor, site.x, site.y)
		}
		restored++
	}
	g.Battle.Areas = next.Areas
	return restored, nil
}
