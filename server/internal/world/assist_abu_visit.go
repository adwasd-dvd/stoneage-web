package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
)

func abuLower() []classicWalkPoint {
	return []classicWalkPoint{{191, 365, 10001},
		{32, 16, 0}, {24, 39, 0}, {25, 42, 10002},
		{30, 42, 0}, {41, 37, 0}, {40, 24, 0}, {35, 6, 0}, {21, 9, 0}, {8, 18, 10003},
		{27, 31, 0}, {37, 31, 0}, {44, 20, 0}, {45, 10, 0}, {36, 3, 10004},
		{26, 27, 0}, {23, 29, 0}, {24, 33, 10005},
	}
}

func abuRoad() []classicWalkPoint {
	return []classicWalkPoint{
		// The original (70,60) is blocked. Rejoin the C5 village exit.
		{76, 65, 0}, {76, 46, 0}, {72, 36, 0}, {74, 34, 100},
		{81, 610, 0}, {90, 595, 0}, {101, 575, 0}, {115, 553, 0}, {130, 533, 0}, {141, 506, 0}, {150, 482, 0}, {161, 450, 0}, {163, 419, 0}, {171, 396, 0}, {187, 366, 0}, {190, 365, 0},
	}
}

func abuUpper() []classicWalkPoint {
	return append([]classicWalkPoint{
		{35, 28, 0}, {32, 37, 0}, {20, 33, 0}, {19, 26, 10006},
		{19, 9, 0}, {22, 41, 0},
	}, abuGuardApproach()...)
}

func abuGuardApproach() []classicWalkPoint {
	return []classicWalkPoint{{28, 60, 0}, {37, 74, 0}, {31, 84, 0}, {14, 91, 10007},
		{35, 48, 0}, {29, 40, 0},
	}
}

const (
	abuFromMarina = "abu-spring-marina"
	abuFromSixth  = "abu-spring-sixth"
	abuToShop     = "abu-spring-counter"
	abuToMarina   = "abu-spring-return"
	abuRetreat    = "abu-spring-retreat"
)

func abuVisitWalk(id string) bool {
	switch id {
	case abuFromMarina, abuFromSixth, abuToShop, abuToMarina, abuRetreat:
		return true
	}
	return false
}

// S08 shares the island tour's roads, not its stones, rewards or guard authorization.
func (w *World) withAbuVisits(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !w.sotAbuExits(sotDMarina) || !w.sotFinalExits(sotDPrizeReturn) {
		return programs
	}
	for _, step := range [][6]int{{10006, 14, 91, 10007, 41, 48}, {10007, 41, 48, 10006, 14, 91}, {10007, 34, 8, 100, 191, 425}} {
		exit, ok := w.game.WarpAt(step[0], step[1], step[2])
		if !ok || exit.Free != "" || exit.Period != "" || exit.ToFloor != step[3] || exit.ToX != step[4] || exit.ToY != step[5] {
			return programs
		}
	}
	add := w.classicWalkBuilder(&programs, "阿布之泉 · ", "北岛 S08，4662–4963，查罕守关与卖水人")
	add(abuFromMarina, "渔村（65,58）到七层，向北手动挑战查罕三兄弟", 2000, slices.Concat([]classicWalkPoint{{65, 58, 0}}, abuRoad(), abuLower(), abuUpper()))
	add(abuFromSixth, "六层（25,50）到七层查罕关前", 10006, append([]classicWalkPoint{{25, 50, 0}}, abuGuardApproach()...))
	add(abuToShop, "查罕胜利落点到卖水人，面东说「给我力量吧神圣之水啊发出耀眼的光芒吧」", 10007, []classicWalkPoint{{29, 37, 0}, {29, 35, 0}, {32, 26, 0}, {37, 24, 0}})
	add(abuRetreat, "查罕关前撤回六层练宠点", 10007, []classicWalkPoint{{29, 40, 0}, {35, 48, 0}, {41, 48, 10006}, {31, 84, 0}, {37, 74, 0}, {28, 60, 0}, {25, 50, 0}})
	add(abuToMarina, "卖水人旁出洞步行回渔村", 10007, []classicWalkPoint{{37, 24, 0}, {38, 13, 0}, {34, 8, 100}, {169, 415, 0}, {163, 419, 0}, {161, 450, 0}, {150, 482, 0}, {141, 506, 0}, {130, 533, 0}, {115, 553, 0}, {101, 575, 0}, {90, 595, 0}, {81, 610, 0}, {78, 615, 2000}, {72, 39, 0}, {76, 54, 0}, {65, 58, 0}})
	return programs
}

// A departure is checked on the panel and again on the request, never
// during the walk where leaving the anchor is expected.
func (w *World) abuDepartureReason(e *entity, p *activities.Script) string {
	if p == nil || !abuVisitWalk(p.ID) || (e.floor == p.Floor && e.x == p.Anchor[0] && e.y == p.Anchor[1]) {
		return ""
	}
	return fmt.Sprintf("请从%s（%d,%d）开始阿布之泉带路", w.assistFloorName(p.Floor), p.Anchor[0], p.Anchor[1])
}
