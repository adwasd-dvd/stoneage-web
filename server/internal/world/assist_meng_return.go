package world

import (
	"slices"

	"sa/server/internal/activities"
)

// Return on the existing village roads when the character already has
// the stones but lacks a flight. Rebuild only the leg still owed.
func (w *World) mengReturnWalk(e *entity, m *mengRun, floor, dest int) bool {
	if floor == dest {
		return true
	}
	add := func(title string, x, y, to int, via []activities.Point) bool {
		if to != 0 {
			wp, ok := w.game.WarpAt(floor, x, y)
			if !ok || wp.ToFloor != to || wp.Free != "" || wp.Period != "" || w.warpClosedReason(wp) != "" {
				return false
			}
		}
		m.legs = append(m.legs, gemLeg{title: title, route: activities.Route{Floor: floor, Action: "walk", At: activities.Point{x, y}, To: to, Checkpoints: via, FallbackCheckpoints: true}})
		if to != 0 {
			floor = to
		}
		return true
	}
	if dest == 1300 {
		if floor == 1400 && !add("离开卡坦村", 71, 116, 100, nil) {
			return false
		}
		road := w.gemRoad("meng-katan")
		if floor != 100 || len(road) != 3 {
			return false
		}
		via := road[1].route.Checkpoints
		slices.Reverse(via)
		return add("步行去霍特尔交还保护石", 622, 192, 1300, via)
	}
	if floor == 1300 && !add("离开霍特尔村", 23, 62, 100, nil) {
		return false
	}
	north, bridge := w.gemRoad("meng-hotter"), w.gemRoad("meng-bridge")
	if floor != 100 || len(north) != 2 || len(bridge) != 5 {
		return false
	}
	if e.floor != 100 || e.y <= 296 {
		n := w.mineNPC(&entity{floor: 100}, 472, 297, mengNPCs[[3]int{100, 472, 297}])
		if n == nil || !n.hidden() && (w.guardAttackRisk(e, n, "愿藏") != "" || isResident(e) && !w.sotBridgeCanPass(e)) {
			return false
		}
		via := north[0].route.Checkpoints
		slices.Reverse(via)
		add("步行到愿藏桥北", 472, 296, 0, via)
		m.legs = append(m.legs, gemLeg{title: "挑战愿藏返回柯尔克", route: activities.Route{Floor: 100, Action: "battle", At: activities.Point{472, 297}}})
	}
	via := bridge[4].route.Checkpoints
	slices.Reverse(via)
	if !add("步行返回柯尔克洞口", 318, 428, 10101, via) {
		return false
	}
	road := w.gemRoad("meng-marina")
	if len(road) < 3 || road[2].route.Floor != 10101 {
		return false
	}
	m.legs = append(m.legs, road[2:]...)
	return true
}
