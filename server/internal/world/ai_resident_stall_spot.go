package world

// 居民摆摊的位置规则（#658）。原版 lssproto_STREET_VENDOR_recv / CHAR_sendStreetVendor
// （docs/gmsv-code/callfromcli.c:2897、char/char.c:9057）只拒绝"同一格已有人摆摊"，对传送点、NPC、通道没有限制，
// 所以这是本服给居民加的礼貌规则：真人摆摊的行为不变。
const (
	residentStallWarpClear  = 3  // 离传送点（Chebyshev）至少这么远
	residentStallNPCClear   = 2  // 离 NPC 至少这么远
	residentStallSearchSpan = 14 // 找替代地点最多走这么多步
	residentStallWalkBudget = 40 // 为了摆摊最多走这么多步，超过就放弃
)

// residentStallSpotOK 判断 (x,y) 能不能摆摊：不在传送点及其周围、不在 NPC 正前方、不在窄道里。
func (w *World) residentStallSpotOK(floor, x, y int) bool {
	f := w.game.Floors[floor]
	if f == nil || !w.game.Tiles.Walkable(f, x, y) {
		return false
	}
	for _, o := range w.floors[floor] {
		if o.stall != nil && o.x == x && o.y == y {
			return false // 已有人在这格摆摊，原版也拒绝同格开摊
		}
	}
	for dy := -residentStallWarpClear; dy <= residentStallWarpClear; dy++ {
		for dx := -residentStallWarpClear; dx <= residentStallWarpClear; dx++ {
			if _, warp := w.game.WarpAt(floor, x+dx, y+dy); warp {
				return false
			}
		}
	}
	for _, o := range w.floors[floor] {
		if o.kind == "npc" && max(abs(o.x-x), abs(o.y-y)) <= residentStallNPCClear {
			return false
		}
	}
	for _, n := range w.game.NPCs[floor] {
		if max(abs(n.X-x), abs(n.Y-y)) <= residentStallNPCClear {
			return false
		}
	}
	open := 0
	for _, m := range MOVE {
		if w.game.Tiles.Walkable(f, x+m[0], y+m[1]) {
			open++
		}
	}
	for _, m := range [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
		if !w.game.Tiles.Walkable(f, x+m[0], y+m[1]) {
			return false
		}
	}
	return open >= 6
}

// residentStallCapReached 数当前楼层居民摊位，达到四个就不再开新摊（走路之前先看，满了就不必走）。
func (w *World) residentStallCapReached(e *entity) bool {
	active := 0
	for _, other := range w.floors[e.floor] {
		if other.stall != nil && isResidentVendorActor(other) {
			active++
		}
	}
	return active >= 4
}

// stepResidentToStallSpot 在当前位置不适合摆摊时走向附近合适的空地。返回 ok=true 表示这里可以摆；
// walking=true 表示已经迈了一步（或正在走）；两者都为 false 表示附近找不到地方。
func (w *World) stepResidentToStallSpot(e *entity) (ok, walking bool) {
	r := e.aiActor.resident
	if w.residentStallSpotOK(e.floor, e.x, e.y) {
		r.stallWalk = 0
		return true, false
	}
	if r.stallWalk >= residentStallWalkBudget {
		r.stallWalk = 0
		return false, false
	}
	path := w.findAIPath(e, e.x, e.y, aiWaypoint{}, residentStallSearchSpan, true, func(x, y int) bool {
		return (x != e.x || y != e.y) && w.residentStallSpotOK(e.floor, x, y)
	})
	if len(path) == 0 {
		r.stallWalk = 0
		return false, false
	}
	tx, ty := e.x, e.y
	for _, d := range path {
		tx, ty = tx+MOVE[d][0], ty+MOVE[d][1]
	}
	r.stallWalk++
	w.walkAIResident(e, aiWaypoint{x: tx, y: ty})
	return false, true
}
