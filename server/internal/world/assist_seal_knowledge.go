package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
)

func sealWalk(id string) bool {
	return id == sealFord || id == sealTunnel || id == sealEntrance || id == sealDescent || id == sealReturn || slices.Contains(sealClimbs[:], id)
}

// The task picker and script help read the same live checkpoint. A suggested
// walk never selects a dialogue response, changes equipment or starts combat.
func (w *World) sealGuide(e *entity) (string, *questKnowledge) {
	if e.inv == nil {
		return "", nil
	}
	k := &questKnowledge{Quest: "封印之间", Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	stop := func(phase, hint string) (string, *questKnowledge) { k.Phase, k.Next = phase, hint; return "", k }
	walk := func(id, hint string) (string, *questKnowledge) {
		d := w.importedAssistRoutes[id]
		if d.script == nil || !d.script.IncludesFloor(e.floor) {
			return stop("unconfirmed", "当前楼层未核到对应带路段，请核对地图后刷新。")
		}
		k.Phase, k.Next = "route", hint
		return id, k
	}
	// king/event69_9 and event69_10 also allow a return trip via
	// the pool. On that branch the spirit leads to the island, not the hall.
	revisit := e.eventNow(71) && e.eventNow(72) || e.eventDone(71) && (e.eventNow(72) || e.eventDone(72))
	if !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || (!revisit && !sealStoryActive(e)) {
		return stop("prepare", "先核对成人礼、找新藏、领玛蕾菲雅与精灵王宠物转生进度。带路不能代替前置。")
	}
	if e.floor == 30691 && e.eventNow(71) && !e.eventDone(71) && !e.eventDone(72) {
		return skyArrival(e, k)
	}
	if e.party != nil {
		return stop("party", "封印剧情需单人操作，先核对队伍状态再刷新。")
	}
	if id := sealApproachRoute(e); id != "" {
		if id == sealEntrance {
			if revisit {
				return walk(id, "沿入口迷宫回到地精灵所在层（30620），确认重返天空之岛。")
			}
			return walk(id, "沿入口迷宫到地精灵所在层（30620），到站后单人找她核对十年前的地震。")
		}
		return walk(id, "沿路到地图 40 的暗语水池，单人面向（10,9）在附近频道说「"+sealPhrase+"」。")
	}
	switch e.floor {
	case 40:
		return stop("pool", "单人面向水池（10,9），在附近频道说「"+sealPhrase+"」。传送后刷新，走入口迷宫。")
	case 30620:
		if revisit {
			return stop("gate", "单人找地精灵（21,15），确认返回天空之岛。")
		}
		return stop("gate", "单人找地精灵（21,15），确认是十年前的地震再进大厅，进门后刷新。")
	}
	if revisit {
		return stop("later", "封印剧情已推进，先核对天空之岛进度，不要重复换甲或挑战。")
	}
	if e.floor < 30611 || e.floor > 30619 {
		return stop("approach", "先到福尔德村（5000）再刷新。入口迷宫与材料区分开带路。")
	}
	target := 0
	slot := sealArmourSlot(e)
	if slot < 0 {
		if e.eventDone(123) {
			return stop("recover", w.sealMaterialHint(e))
		}
		target, _ = w.sealMissing(e)
	}
	hint := w.sealMaterialHint(e)
	if target != 0 {
		k.NeedFree = 1
		if k.FreeBag == 0 {
			return stop("space", "背包已满，先整理出空位。"+hint)
		}
		if e.floor == target {
			return stop("collect", fmt.Sprintf("已在材料区第%d层，先在本层收集，拿到后刷新。", target-30610)+hint)
		}
	}
	if e.floor == 30619 && target == 0 {
		if slot >= 0 {
			return stop("armour", hint)
		}
		return stop("exchange", hint)
	}
	id := w.sealMaterialRoute(e, target)
	switch id {
	case sealDescent:
		hint = "先下到材料区一层，到站后刷新再选楼层。" + hint
	case sealReturn:
		hint = "先沿回程到大厅（30619），到站后刷新。" + hint
	default:
		hint = fmt.Sprintf("前往材料区第%d层，到站后刷新。", target-30610) + hint
	}
	return walk(id, hint)
}

// kingwarp.create uses a same-floor hop before the stairs. Keep the
// checkpoint on that hop. A confirmed path to it says nothing about
// reaching the second portal from its landing.
const sealTransferRecheck = "暂停后已重新找到通往一层（7,23）的路。这是固定同层传送，落在一层（8,4），留在一层符合预期。下一步才从（44,4）上二层。重试只复验并继续当前步骤。"

func (w *World) sealTransferLanding(e *entity, t *playerAssistTask, p assistHelpPlan) (assistRoutePoint, bool) {
	if e.floor != 30611 || !slices.Contains(sealClimbs[:], t.start.ID) || t.training == nil || t.training.step != 0 || e.party != nil || !p.PathReachableNow || p.Checkpoint != w.assistHelpCheckpoint(e, t) {
		return assistRoutePoint{}, false
	}
	id, _ := w.sealGuide(e)
	route := t.training.destination.script
	if id != t.start.ID || route == nil || len(route.Steps) < 2 {
		return assistRoutePoint{}, false
	}
	first := route.Steps[0]
	if t.goal != nativeRouteWaypoint(first) || t.goal.reached(e.x, e.y) || t.route.Action != first.Action || t.route.At != first.At || t.route.To != first.To {
		return assistRoutePoint{}, false
	}
	hops := [2]struct {
		entrance activities.Point
		landing  assistRoutePoint
	}{
		{activities.Point{7, 23}, assistRoutePoint{30611, 8, 4}},
		{activities.Point{44, 4}, assistRoutePoint{30612, 25, 25}},
	}
	for i, hop := range hops {
		x, y := hop.entrance[0], hop.entrance[1]
		to, dx, dy := hop.landing.Floor, hop.landing.X, hop.landing.Y
		step := route.Steps[i]
		warp, ok := w.game.WarpAt(e.floor, x, y)
		floor := w.game.Floors[to]
		if step.Floor != e.floor || step.Action != activities.RouteWarp || step.At != hop.entrance || step.Radius != 0 || step.To != to ||
			!ok || warp.Free != "" || warp.Period != "" || warp.ToFloor != to || warp.ToX != dx || warp.ToY != dy ||
			floor == nil || !floor.In(dx, dy) || w.warpClosedReason(warp) != "" {
			return assistRoutePoint{}, false
		}
	}
	return hops[0].landing, true
}
