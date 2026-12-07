package data

// ApplyTrainingEconomy improves ordinary sellable loot on the tested
// training routes. It leaves the gated Hero Island water dragons' drops
// alone so that stocking up beforehand remains a viable choice.
func (g *Game) ApplyTrainingEconomy() int {
	if g.Battle == nil {
		return 0
	}
	adjustments := [...]struct {
		enemy, template, minLevel, maxLevel int
		item, rate                          int
	}{
		{275, 52, 28, 30, 1236, 180},     // 阿布六楼，肉 3% → 18%
		{1448, 333, 90, 95, 1238, 250},   // 波拉岛普通龙，大块肉 25%
		{1449, 334, 90, 95, 1238, 250},   // 波拉岛普通龙，大块肉 25%
		{1954, 972, 126, 130, 1238, 320}, // 库塔伊一楼，大块肉提高至 32%
		{1957, 973, 126, 130, 1238, 320},
		{1960, 974, 126, 130, 1238, 320},
	}
	changed := 0
	for _, a := range adjustments {
		enemy, item := g.Battle.Enemies[a.enemy], g.Items[a.item]
		if enemy == nil || enemy.TempNo != a.template || enemy.LvMin != a.minLevel || enemy.LvMax != a.maxLevel ||
			item == nil || item.UseFunc != "ITEM_useRecovery" || item.Cost <= 0 {
			continue
		}
		free, slot := -1, -1
		for i, id := range enemy.Items {
			if id == a.item {
				slot = i
				break
			}
			if free == -1 && id == 0 && enemy.ItemProbs[i] == 0 {
				free = i
			}
		}
		if slot == -1 {
			slot = free
		}
		if slot >= 0 && enemy.ItemProbs[slot] < a.rate {
			enemy.Items[slot], enemy.ItemProbs[slot] = a.item, a.rate
			changed++
		}
	}
	return changed
}
