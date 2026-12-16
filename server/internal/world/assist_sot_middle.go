package world

import (
	"fmt"
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

const (
	sotThirdWalk    = "s2-3bb8e4bc7e27-p230"
	sotFourthWalk   = "sot-c3-to-c4"
	sotFifthWalk    = "sot-c4-to-c5"
	sotSixthWalk    = "sot-c5-to-c6"
	sotSeventhWalk  = "sot-c6-to-c7"
	sotEighthWalk   = "sot-c7-to-c8"
	sotNinthWalk    = "sot-c8-to-c9"
	sotTenthWalk    = "sot-c9-to-c10"
	sotEleventhWalk = "sot-c10-to-c11"
	sotTwelfthWalk  = "sot-c11-to-c12"
)

// Keep the original outdoor start for C5. The cave return reverses the
// unguarded exits from C3 and joins the original approach to Marina.
func (w *World) withSOTMiddleWalks(programs []*activities.Script) []*activities.Script {
	var road, dRoad *activities.Script
	for _, p := range programs {
		switch p.ID {
		case "s2-3bb8e4bc7e27-p570":
			road = p
		case sotDInside:
			dRoad = p
		}
	}
	if w.game == nil {
		return programs
	}
	type point struct{ x, y, to int }
	add := func(id, title, description string, from, to activities.ContractPlace, path []point, tail [][]string) {
		if slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == id || slices.Contains(p.Aliases, id) }) {
			return
		}
		line := "C"
		if sotDWalkStep(id) != 0 {
			line = "D"
		}
		p := &activities.Script{
			ID: id, Title: "萨岛环岛 SOT-" + line + " · " + title, Category: "任务", Folder: "版本任务 › 1.82",
			Purpose: "仅带路，" + description + "。无需羽毛。先答题换石，到达后刷新看下一站提示。",
			Floor:   from.Floor, Anchor: from.Anchor, Entries: []activities.ScriptEntry{{Floor: from.Floor, Anchor: from.Anchor}},
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Evidence: "脚本2 环岛 SOT-" + line + " 步行段及原生出口", Requires: activities.ContractRequires{At: &from}, Produces: activities.ContractProduces{At: &to}},
			Code:     [][]string{{"waitmap", strconv.Itoa(from.Floor), "3"}, {"set", "自动逃跑", "1"}},
		}
		if id == sotDMine {
			p.Contract.Requires.Gates = []string{sotMinerCondition}
		}
		if id == sotEleventhWalk {
			p.Contract.Requires.Gates = []string{"水井的看守：LV>0"}
		}
		for _, pt := range path {
			op := "walkpos"
			if pt.to != 0 {
				op = "chmap"
			}
			p.Code = append(p.Code, []string{op, strconv.Itoa(pt.x), strconv.Itoa(pt.y)})
			if pt.to != 0 {
				p.Code = append(p.Code, []string{"waitmap", strconv.Itoa(pt.to), "3"})
			}
		}
		if tail == nil {
			p.Code = append(p.Code, []string{"end"})
		} else {
			p.Code = append(p.Code, tail...)
		}
		r, err := w.compileScript2Route(p, nil)
		if err == nil && r.Destination.Floor == to.Floor && r.Destination.At == to.Anchor && r.Destination.Encounter == 0 {
			programs = append(programs, p)
		}
	}
	place := func(f, x, y int) activities.ContractPlace {
		return activities.ContractPlace{Floor: f, Anchor: activities.Point{x, y}}
	}
	// ⑥ SOT-D lines 61–107, 117–219, 256–263 and 从萨到愿藏.
	// Both outdoor checkers are on 100, but the walking route must
	// return through the village before approaching the bridge.
	// The original (545,286) is blocked on map 100. Pass one tile north.
	if dRoad != nil && dRoad.Unavailable == "" && fmt.Sprintf("%x", experienceSourceVersion(dRoad)) == "de1788191b6436bcee1a814f42510efd421a6318508edf6a29d21a1e6f00074e" {
		first := place(100, 726, 500)
		add(sotDFirst, "报名到第一站", "从萨村柜台持石出村到第一站", place(1000, 33, 57), first, []point{
			{33, 78, 0}, {36, 83, 0}, {47, 88, 0}, {67, 91, 0}, {89, 93, 0}, {99, 94, 0}, {113, 108, 0}, {119, 111, 0}, {119, 112, 100},
			{711, 493, 0}, {720, 494, 0}, {723, 500, 0}, {726, 500, 0},
		}, nil)
		add(sotDSecond, "第一站到第二站", "回萨村换出口，经愿藏桥前往霍特尔村外。守桥时手动挑战，打赢点继续", first, place(100, 670, 246), []point{
			{721, 498, 0}, {711, 492, 0}, {709, 489, 0}, {709, 487, 1000},
			{117, 111, 0}, {107, 111, 0}, {106, 120, 0}, {97, 121, 0}, {77, 115, 0}, {58, 114, 0}, {50, 116, 0}, {49, 116, 100},
			{629, 491, 0}, {609, 479, 0}, {589, 455, 0}, {573, 439, 0}, {531, 399, 0}, {506, 371, 0}, {476, 341, 0}, {475, 323, 0}, {471, 311, 0}, {471, 303, 0}, {472, 298, 0}, {472, 297, 0}, {472, 292, 0},
			{480, 286, 0}, {509, 286, 0}, {545, 285, 0}, {566, 284, 0}, {581, 280, 0}, {601, 280, 0}, {625, 284, 0}, {640, 287, 0}, {643, 272, 0}, {654, 259, 0}, {664, 246, 0}, {670, 246, 0},
		}, nil)
		// ⑥ SOT-D 444–524. Finish in Katan before confirming the well.
		add(sotDFourth, "萨村到卡坦", "从萨村过愿藏桥到卡坦村，打赢后点继续。到村再确认下井", place(1000, 92, 99), place(1400, 72, 107), []point{
			{97, 121, 0}, {77, 115, 0}, {58, 114, 0}, {50, 116, 0}, {49, 116, 100},
			{629, 491, 0}, {609, 479, 0}, {589, 455, 0}, {573, 439, 0}, {531, 399, 0}, {506, 371, 0}, {476, 341, 0}, {475, 323, 0}, {471, 311, 0}, {471, 303, 0}, {472, 298, 0}, {472, 297, 0}, {472, 292, 0},
			{429, 267, 0}, {393, 235, 0}, {356, 210, 0}, {324, 199, 0}, {292, 185, 0}, {264, 178, 0}, {259, 172, 0}, {259, 170, 1400}, {72, 107, 0},
		}, nil)
		// ⑥ SOT-D 760–792. Turn south of the bridge. The free gate
		// lands at (28,49), nine tiles short of the imported walk.
		add(sotDMine, "萨村到坑道", "从萨村出村，向矿工确认免费入坑，刷新后选坑道内带路", place(1000, 92, 99), place(10601, 29, 40), []point{
			{97, 121, 0}, {77, 115, 0}, {58, 114, 0}, {50, 116, 0}, {49, 116, 100},
			{629, 491, 0}, {609, 479, 0}, {589, 455, 0}, {573, 439, 0}, {531, 399, 0}, {506, 371, 0}, {476, 341, 0}, {475, 323, 0},
			{471, 328, 0}, {465, 327, 0}, {459, 326, 0}, {453, 326, 0}, {447, 325, 0}, {441, 324, 0}, {435, 325, 0}, {431, 327, 0}, {426, 328, 0}, {422, 329, 0}, {418, 330, 0}, {414, 331, 0}, {412, 333, 0}, {411, 334, 0}, {411, 339, 0},
		}, [][]string{{"talk", "412", "339"}, {"button", "左键"}, {"waitmap", "10601", "3"}, {"walkpos", "29", "40"}, {"end"}})
		// ⑥ SOT-D lines 600–690. The next walk starts at (72,98).
		add(sotDOut, "出井到卡坦", "从虚伪的洞窟步行返回卡坦村，刷新后选第五站带路", place(10404, 36, 7), place(1400, 72, 98), []point{
			{32, 7, 0}, {29, 8, 0}, {27, 12, 0}, {26, 19, 0}, {30, 22, 0}, {37, 22, 0}, {42, 18, 0}, {44, 16, 10402},
			{40, 20, 0}, {32, 22, 0}, {24, 22, 0}, {17, 23, 0}, {15, 29, 0}, {16, 35, 10407},
			{15, 30, 0}, {23, 21, 0}, {32, 22, 0}, {44, 16, 10408},
			{25, 23, 0}, {32, 36, 0}, {39, 40, 0}, {42, 40, 1400},
			{79, 76, 0}, {79, 88, 0}, {77, 92, 0}, {74, 95, 0}, {72, 98, 0},
		}, nil)
		// ⑥ SOT-D lines 269–333. Stop before speaking the password.
		add(sotDThird, "第二站到盗贼入口", "从霍特尔村外到盗贼门前，刷新后单独确认第三站暗语", place(100, 670, 246), place(100, 442, 127), []point{
			{667, 243, 0}, {660, 237, 0}, {650, 231, 0}, {637, 226, 0}, {622, 219, 0}, {607, 211, 0}, {593, 198, 0}, {581, 183, 0}, {569, 171, 0}, {557, 159, 0}, {543, 150, 0}, {526, 149, 0}, {508, 146, 0}, {490, 143, 0}, {472, 140, 0}, {454, 137, 0}, {443, 136, 0}, {437, 133, 0}, {436, 130, 0}, {437, 127, 0}, {438, 127, 0}, {439, 127, 0}, {440, 127, 0}, {441, 127, 0}, {442, 127, 0},
		}, nil)
	}
	if road == nil || road.Unavailable != "" || fmt.Sprintf("%x", experienceSourceVersion(road)) != "10ba057f7770edb7174542ba9cdca23997dfb168673189ca1d0f93f4c2bc804a" {
		return programs
	}
	marina := place(2000, 79, 115)
	add(sotFourthWalk, "第三站出洞到第四站", "从柯奥山小洞窟四层返回玛丽娜丝村", place(11004, 21, 9), marina, []point{
		{10, 10, 0}, {7, 5, 11003}, {7, 17, 0}, {19, 20, 0}, {23, 8, 0}, {42, 3, 11002},
		{10, 22, 0}, {21, 22, 0}, {31, 10, 0}, {42, 12, 0}, {46, 42, 11001},
		{25, 10, 0}, {7, 11, 0}, {5, 34, 0}, {0, 43, 100},
		{322, 624, 0}, {250, 527, 0}, {203, 553, 0}, {161, 586, 0}, {116, 611, 0}, {89, 613, 0}, {78, 615, 2000},
		{72, 39, 0}, {76, 54, 0}, {77, 76, 0}, {82, 102, 0}, {79, 115, 0},
	}, nil)
	add(sotFifthWalk, "第四站出村到第五站", "从玛丽娜丝村步行到盗贼的洞窟", marina, place(10703, 42, 45), []point{
		{79, 103, 0}, {77, 87, 0}, {76, 65, 0}, {76, 46, 0}, {72, 36, 0}, {74, 34, 100},
	}, road.Code)
	// Reverse C5's cave exits and join the original Abu approach on the
	// island. Use only native movement, including the fourth floor.
	add(sotSixthWalk, "第五站到第六站关前", "从盗贼的洞窟返回萨伊那斯，走到阿布的洞窟七层（29,40）。请手动挑战北面的查罕三兄弟，胜利过关后再选第六站答题", place(10703, 42, 45), place(10007, 29, 40), []point{
		{57, 41, 0}, {72, 35, 0}, {69, 12, 0}, {64, 3, 10702},
		{40, 31, 0}, {23, 28, 0}, {8, 19, 0}, {20, 11, 0}, {22, 3, 10701},
		{25, 22, 0}, {39, 31, 0}, {45, 46, 0}, {63, 57, 0}, {76, 67, 100},
		{157, 419, 0}, {185, 371, 0}, {191, 365, 10001},
		{32, 16, 0}, {24, 39, 0}, {25, 42, 10002},
		{30, 42, 0}, {41, 37, 0}, {40, 24, 0}, {35, 6, 0}, {21, 9, 0}, {8, 18, 10003},
		{27, 31, 0}, {37, 31, 0}, {44, 20, 0}, {45, 10, 0}, {36, 3, 10004},
		{26, 27, 0}, {23, 29, 0}, {24, 33, 10005},
		{35, 28, 0}, {32, 37, 0}, {20, 33, 0}, {19, 26, 10006},
		{19, 9, 0}, {22, 41, 0}, {28, 60, 0}, {37, 74, 0}, {31, 84, 0}, {14, 91, 10007},
		{35, 48, 0}, {29, 40, 0},
	}, nil)
	add(sotSeventhWalk, "第六站到第七站", "从阿布的洞窟七层出洞，经萨伊那斯到柯尔克的大坑道", place(10007, 23, 10), place(10915, 53, 10), []point{
		{30, 8, 0}, {34, 8, 100}, {195, 435, 0}, {209, 447, 0}, {225, 448, 0}, {237, 445, 10901},
		{34, 31, 0}, {45, 21, 0}, {46, 4, 10912},
		{5, 16, 0}, {10, 35, 0}, {14, 15, 0}, {30, 7, 0}, {35, 31, 0}, {26, 35, 0}, {23, 34, 10913},
		{14, 23, 0}, {44, 34, 0}, {40, 43, 0}, {13, 44, 0}, {10, 35, 0}, {34, 33, 0}, {35, 31, 10914},
		{24, 53, 0}, {35, 48, 0}, {32, 36, 0}, {14, 36, 0}, {6, 26, 0}, {7, 4, 10915},
		{19, 7, 0}, {45, 6, 0}, {52, 9, 0}, {53, 10, 0},
	}, nil)
	// Walk back through the mine, then join the C8 approach on Sainasu.
	add(sotEighthWalk, "第七站到第八站", "从柯尔克的大坑道返回萨伊那斯，经三层洞窟去柯尔克村", place(10915, 53, 10), place(1200, 85, 96), []point{
		{52, 9, 0}, {45, 6, 0}, {19, 7, 0}, {6, 7, 10914},
		{6, 26, 0}, {14, 36, 0}, {32, 36, 0}, {35, 48, 0}, {24, 53, 0}, {17, 53, 10913},
		{34, 33, 0}, {10, 35, 0}, {13, 44, 0}, {40, 43, 0}, {44, 34, 0}, {14, 23, 0}, {7, 21, 10912},
		{26, 35, 0}, {35, 31, 0}, {30, 7, 0}, {14, 15, 0}, {10, 35, 0}, {5, 16, 0}, {6, 3, 10901},
		{45, 21, 0}, {34, 31, 0}, {26, 49, 100},
		{267, 455, 0}, {286, 446, 0}, {299, 440, 0}, {313, 435, 0}, {318, 428, 10101},
		{14, 44, 0}, {11, 39, 0}, {9, 12, 0}, {14, 4, 0}, {25, 3, 0}, {37, 7, 0}, {41, 17, 0}, {38, 27, 0}, {33, 33, 0}, {41, 40, 10102},
		{45, 32, 0}, {35, 18, 0}, {22, 10, 0}, {13, 1, 10103},
		{9, 10, 0}, {11, 25, 0}, {18, 31, 0}, {28, 32, 0}, {32, 42, 0}, {38, 43, 0}, {43, 49, 1200},
		{49, 38, 0}, {54, 59, 0}, {64, 79, 0}, {83, 92, 0}, {85, 96, 0},
	}, nil)
	// Reverse C8 and join the SOT approach to Ganzou. The occupied
	// bridge tile is a native challenge, never a walk-through shortcut.
	add(sotNinthWalk, "第八站到第九站", "从柯尔克村经愿藏桥到霍特尔村。守桥时须手动挑战愿藏，打赢点继续", place(1200, 85, 96), place(1300, 65, 27), []point{
		{83, 92, 0}, {64, 79, 0}, {54, 59, 0}, {49, 38, 0}, {49, 26, 10103},
		{38, 43, 0}, {32, 42, 0}, {28, 32, 0}, {18, 31, 0}, {11, 25, 0}, {9, 10, 0}, {13, 8, 10102},
		{22, 10, 0}, {35, 18, 0}, {45, 32, 0}, {46, 44, 10101},
		{33, 33, 0}, {38, 27, 0}, {41, 17, 0}, {37, 7, 0}, {25, 3, 0}, {14, 4, 0}, {9, 12, 0}, {11, 39, 0}, {14, 44, 0}, {14, 49, 100},
		{317, 447, 0}, {338, 457, 0}, {366, 468, 0}, {398, 461, 0}, {439, 460, 0}, {495, 455, 0}, {522, 452, 0}, {551, 462, 0},
		{573, 439, 0}, {531, 399, 0}, {506, 371, 0}, {476, 341, 0}, {475, 323, 0}, {471, 311, 0}, {471, 303, 0}, {472, 298, 0}, {472, 297, 0}, {472, 292, 0},
		{480, 286, 0}, {509, 286, 0}, {531, 274, 0}, {547, 253, 0}, {559, 233, 0}, {574, 213, 0}, {592, 199, 0}, {613, 195, 0}, {622, 194, 1300},
		{31, 59, 0}, {40, 53, 0}, {52, 44, 0}, {63, 31, 0}, {65, 27, 0},
	}, nil)
	add(sotTenthWalk, "第九站到第十站入口", "从霍特尔村到盗贼面前。到达后刷新并确认第十站，才会说暗语进基地", place(1300, 65, 27), place(100, 442, 127), []point{
		{43, 32, 0}, {26, 46, 0}, {24, 62, 0}, {23, 62, 100},
		{608, 190, 0}, {578, 175, 0}, {548, 160, 0}, {514, 149, 0}, {479, 139, 0}, {450, 137, 0}, {436, 133, 0}, {436, 128, 0}, {442, 127, 0},
	}, nil)
	// Reverse the hideout, then join the original Katan approach. The
	// well uses the same verified free WarpMan window as the merchant walk.
	well := place(10402, 36, 6)
	add(sotEleventhWalk, "第十站到第十一站", "从盗贼大本营出洞，步行至卡坦村，经水井看守免费进入迷幻洞窟", place(11104, 10, 41), well, []point{
		{7, 3, 11103}, {19, 5, 0}, {30, 6, 0}, {36, 11, 0}, {34, 17, 0}, {15, 17, 0}, {8, 19, 0}, {8, 35, 0}, {11, 37, 11102},
		{29, 45, 0}, {14, 36, 0}, {3, 12, 0}, {32, 7, 0}, {46, 7, 11101},
		{51, 8, 0}, {31, 10, 0}, {27, 14, 0}, {21, 26, 0}, {16, 31, 0}, {3, 34, 0}, {3, 58, 0}, {19, 59, 0}, {33, 55, 0}, {33, 28, 100},
		{436, 128, 0}, {436, 133, 0}, {450, 137, 0}, {479, 139, 0}, {514, 149, 0}, {548, 160, 0}, {524, 191, 0},
		{476, 191, 0}, {440, 191, 0}, {404, 193, 0}, {362, 193, 0}, {320, 193, 0}, {280, 191, 0}, {261, 181, 0}, {259, 170, 1400},
		{72, 110, 0}, {74, 104, 0}, {78, 100, 0}, {88, 100, 0}, {98, 97, 0}, {99, 97, 0},
	}, [][]string{{"talk", "100", "97"}, {"button", "左键"}, {"waitmap", "10402", "3"}, {"walkpos", "25", "18"}, {"walkpos", "29", "9"}, {"walkpos", "36", "6"}, {"end"}})
	add(sotTwelfthWalk, "第十一站到第十二站", "从迷幻洞窟经商人所在层返回卡坦村", well, place(1400, 109, 81), []point{
		{31, 8, 0}, {25, 19, 0}, {17, 23, 0}, {15, 29, 0}, {16, 35, 10407},
		{15, 30, 0}, {23, 21, 0}, {32, 22, 0}, {44, 16, 10408},
		{25, 23, 0}, {32, 36, 0}, {39, 40, 0}, {42, 40, 1400},
		{79, 73, 0}, {91, 77, 0}, {98, 81, 0}, {109, 81, 0},
	}, nil)
	return programs
}
