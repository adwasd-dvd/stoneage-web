package world

import (
	"slices"

	"sa/server/internal/activities"
)

const (
	airlineFishSam  = "s2-a8e86cb82e2b-walk828"
	airlineFishKuo  = "airline-fish-kuo"
	airlineFishQika = "s2-9e9e6aa16234"
)

// 金飞任务之捉鱼2 starts in either village. The imported Sam route
// already includes the cave entrance. Add just the alternate Kuo start.
func (w *World) withAirlineFish(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool {
		return p.ID == airlineFishSam && p.Floor == 1000 && p.Unavailable == "" && p.Contract != nil && p.Contract.Produces.At != nil && *p.Contract.Produces.At == (activities.ContractPlace{Floor: 10201, Anchor: activities.Point{7, 7}})
	}) {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "金飞捉鱼 · ", "脚本2 金飞任务之捉鱼2（萨村或柯奥），柯奥起步")
	add(airlineFishKuo, "柯奥到捉鱼点，预留宠位", 1100, []classicWalkPoint{
		{48, 95, 0}, {51, 97, 0}, {56, 97, 0}, {59, 95, 0}, {61, 92, 0}, {64, 90, 0}, {67, 87, 0}, {69, 83, 0}, {73, 77, 0}, {77, 75, 0}, {81, 72, 0}, {85, 68, 0}, {87, 64, 0}, {92, 63, 0}, {95, 62, 0}, {96, 62, 10201},
		{7, 6, 0}, {7, 7, 0},
	})
	return programs
}
