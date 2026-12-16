package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	shinzoJade   = "shinzo-jade-return"
	shinzoStart  = "shinzo-grandfather"
	shinzoFord   = "shinzo-ford-kui"
	shinzoShop   = "s2-14c74183f88b"
	shinzoGate   = shinzoShop + "-p105"
	shinzoHelp   = shinzoShop + "-p131"
	shinzoFirst  = "s2-af26f6ab71d3"
	shinzoBoss   = shinzoFirst + "-p260"
	shinzoReturn = shinzoFirst + "-p383"
)

func (w *World) withShinzoWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == shinzoFirst && p.Floor == 30601 && p.Unavailable == "" }) {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "找新藏 · ", "精灵王后传，渔村祖父和福村至库伊原生出口")
	add(shinzoStart, "① 渔村找祖父", 2000, []classicWalkPoint{{64, 58, 0}, {50, 49, 0}})
	add(shinzoFord, "② 福村找库伊", 5000, fordToKui())
	// The battle moves the winner to a different copy of the room.
	// Both south exits meet at the same tile on the fourth floor.
	for _, p := range programs {
		if p.ID != shinzoReturn || p.Floor != 30605 || p.Unavailable != "" {
			continue
		}
		if points := w.shinzoJadeWalk(p); len(points) > 0 {
			add(shinzoJade, "⑥ 蛙王战后带黑玉回新藏", 30607, points)
		}
		break
	}
	return programs
}

func (w *World) shinzoJadeWalk(p *activities.Script) []classicWalkPoint {
	for _, floor := range []int{30605, 30607} {
		warp, ok := w.game.WarpAt(floor, 7, 24)
		if !ok || warp.Free != "" || warp.ToFloor != 30604 || warp.ToX != 20 || warp.ToY != 53 {
			return nil
		}
	}
	route, err := w.compileScript2Route(p, nil)
	if err != nil || route.Destination.Floor != 30602 || route.Destination.At != (activities.Point{47, 24}) {
		return nil
	}
	var points []classicWalkPoint
	crossed := false
	for _, step := range route.Steps {
		pt := classicWalkPoint{x: step.At[0], y: step.At[1]}
		switch step.Action {
		case activities.RouteWalk:
		case activities.RouteWarp:
			if !crossed && (step.Floor != 30605 || pt.x != 7 || pt.y != 24 || step.To != 30604) {
				return nil
			}
			crossed = true
			pt.to = step.To
		default:
			return nil
		}
		points = append(points, pt)
	}
	if !crossed {
		return nil
	}
	return points
}

func (w *World) describeShinzo(e *entity, entry *proto.AssistScript) {
	var title, hint string
	switch entry.ID {
	case shinzoStart:
		title, hint = "① 渔村找祖父", "成人礼后找祖父（50,48）接下找新藏的委托。接好后可选交通「渔村-福村」，使用福村单人或团体羽毛。"
		if e.eventNow(69) {
			hint = "已接委托，不必重复接取。去福尔德村找库伊。"
		}
	case shinzoFord, shinzoShop:
		title, hint = "② 福村找库伊", "与库伊老爷爷（15,10）对话领护身符，留一个道具空位。"
		if entry.ID == shinzoShop {
			title = "② 从地图 5001 找库伊"
		}
		if w.countItem(e, 19621) > 0 {
			hint = "已有护身符，可从库伊家出发去卡卡金宝。"
		}
	case shinzoGate:
		title, hint = "③ 库伊家到卡卡金宝", "与卡卡金宝（29,9）确认进洞会交出一枚护身符。"
		if w.countItem(e, 19621) == 0 {
			hint = "缺护身符，先找库伊老爷爷（15,10）领取再出发。"
		}
	case shinzoFirst:
		title, hint = "④ 进洞找新藏", "找新藏（47,23）领取金珠后再去挑战蛙王。"
		if w.countItem(e, 19622) > 0 {
			hint = "已有金珠，可去挑战里昂蛙王。"
		}
	case shinzoBoss:
		title, hint = "⑤ 新藏到里昂蛙王", "手动挑战。胜利后找蛙王用金珠换黑玉，在地图 30607 选战后返程。"
	case shinzoJade:
		title, hint = "⑥ 战后带黑玉回新藏", "回到新藏（47,23）处交黑玉。"
		if w.countItem(e, 19623) == 0 {
			hint = "还没有黑玉，先在这里与蛙王对话，用金珠换黑玉。"
		}
	case shinzoReturn:
		title, hint = "备用 · 从地图 30605 返回新藏处", "带黑玉找新藏（47,23）对话。"
	case shinzoHelp:
		title, hint = "帮打 · 进洞直达里昂蛙王", "跳过新藏，仅供帮打。自己做任务请先找新藏领金珠。"
	default:
		return
	}
	if entry.ID != shinzoStart && entry.ID != shinzoHelp && !e.eventNow(69) && !e.eventDone(69) {
		hint = "成人礼后先到渔村找祖父（50,48）接委托。" + hint
	}
	entry.Title = "找新藏 · " + title
	entry.Folder = "版本任务 › 2.5 › 精灵王后传 › 黑蛙王"
	entry.Purpose = "仅带路，到站后手动操作。" + hint
}
