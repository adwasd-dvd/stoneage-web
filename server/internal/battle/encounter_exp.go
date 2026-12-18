package battle

import "sa/server/internal/data"

// EncounterExpCeiling bounds a single participant's shared experience before
// boosts. Include even gated groups and random replacements, without drawing
// from the world's RNG. The encounter may roll fewer than EnemyMax opponents.
func EncounterExpCeiling(bd *data.BattleData, area *data.EncountArea, level int) int {
	best := 0
	consider := func(id int) {
		en := bd.Enemies[id]
		if en == nil || bd.Temps[en.TempNo] == nil {
			return
		}
		for lv := en.LvMin; lv <= en.LvMax; lv++ {
			best = max(best, KillExp(data.EnemyExp(en, bd.Temps[en.TempNo], lv), level, lv))
		}
	}
	group := func(id int) {
		if g := bd.Groups[id]; g != nil {
			for _, num := range g.Enemies {
				if replacements, ok := randomEnemies[num]; ok {
					for _, alt := range replacements {
						consider(alt)
					}
				} else {
					consider(num)
				}
			}
		}
	}
	for _, id := range area.Groups {
		group(id)
	}
	if area.EventNow > 0 || area.EventDone > 0 {
		group(area.EventGroup)
	}
	// BATTLE_AddComboExp (battle.c:6708) can award one extra share
	// to each participant in addition to the normal shared award.
	return 2 * best * area.EnemyMax
}
