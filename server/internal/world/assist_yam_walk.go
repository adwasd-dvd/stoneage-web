package world

import (
	"slices"

	"sa/server/internal/activities"
)

const (
	yamShop     = "s2-1f6dc5a293e1"
	yamShopExit = yamShop + "-p109"
	yamStart    = yamShop + "-p147"
)

// The source walks across the desert when the Hotter feather is missing.
// Reverse only the land path. The return gates have separate warp tiles.
func (w *World) withYamWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool {
		return p.ID == yamStart && p.Unavailable == "" && p.Contract != nil && p.Contract.Produces.At != nil &&
			*p.Contract.Produces.At == (activities.ContractPlace{Floor: 1400, Anchor: activities.Point{69, 90}})
	}) {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "亚姆亚姆的斧头 · ", "脚本2 卡坦记录点送斧步行分支，原生村门往返")
	katan := []classicWalkPoint{{69, 90, 0}, {71, 92, 0}, {71, 94, 0}, {72, 98, 0}, {72, 102, 0}, {72, 106, 0}, {72, 110, 0}, {72, 114, 0}}
	desert := []classicWalkPoint{
		{261, 177, 0}, {267, 179, 0}, {274, 181, 0}, {281, 183, 0}, {288, 185, 0}, {295, 186, 0},
		{302, 186, 0}, {309, 187, 0}, {316, 188, 0}, {323, 189, 0}, {330, 190, 0}, {333, 190, 0},
		{337, 191, 0}, {344, 192, 0}, {351, 193, 0}, {358, 194, 0}, {365, 195, 0}, {372, 196, 0},
		{379, 197, 0}, {386, 197, 0}, {393, 198, 0}, {400, 198, 0}, {407, 198, 0}, {414, 198, 0},
		{421, 198, 0}, {428, 198, 0}, {435, 198, 0}, {442, 198, 0}, {447, 198, 0}, {448, 197, 0},
		{454, 196, 0}, {460, 195, 0}, {466, 194, 0}, {472, 193, 0}, {478, 192, 0}, {484, 191, 0},
		{487, 191, 0}, {491, 191, 0}, {498, 191, 0}, {506, 191, 0}, {513, 190, 0}, {520, 190, 0},
		{527, 190, 0}, {534, 191, 0}, {541, 192, 0}, {548, 193, 0}, {555, 194, 0}, {562, 194, 0},
		{569, 194, 0}, {576, 194, 0}, {583, 194, 0}, {591, 194, 0}, {598, 193, 0}, {605, 193, 0},
		{612, 193, 0}, {617, 192, 0}}
	hotter := []classicWalkPoint{{24, 61, 0}, {18, 43, 0}}
	out := slices.Concat(katan, []classicWalkPoint{{72, 116, 100}}, desert, []classicWalkPoint{{622, 192, 1300}}, hotter)
	add("yam-out", "② 领斧后步行到霍特尔找马提", 1400, out)
	slices.Reverse(hotter)
	slices.Reverse(desert)
	slices.Reverse(katan)
	back := slices.Concat(hotter, []classicWalkPoint{{23, 61, 100}}, desert, []classicWalkPoint{{260, 170, 1400}}, katan)
	add("yam-back", "③ 拿到感谢信后步行回卡坦交信", 1300, back)
	add("yam-local", "备选 · 霍特尔村内直达马提", 1300, []classicWalkPoint{{24, 27, 0}, {20, 30, 0}, {19, 34, 0}, {18, 38, 0}, {18, 41, 0}})
	return programs
}
