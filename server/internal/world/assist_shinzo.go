package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	shinzoGrandma = "shinzo-grandmother"
	shinzoExit    = "shinzo-walk-ford"
	shinzoJade    = "shinzo-jade-return"
	shinzoStart   = "shinzo-grandfather"
	shinzoFord    = "shinzo-ford-kui"
	shinzoShop    = "s2-14c74183f88b"
	shinzoGate    = shinzoShop + "-p105"
	shinzoHelp    = shinzoShop + "-p131"
	shinzoFirst   = "s2-af26f6ab71d3"
	shinzoBoss    = shinzoFirst + "-p260"
	shinzoReturn  = shinzoFirst + "-p383"
)

func (w *World) withShinzoWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == shinzoFirst && p.Floor == 30601 && p.Unavailable == "" }) {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "找新藏 · ", "精灵王后传，渔村祖父和福村至库伊原生出口")
	add(shinzoStart, "① 渔村找祖父", 2000, []classicWalkPoint{{64, 58, 0}, {50, 49, 0}})
	add(shinzoGrandma, "⑧ 渔村找祖母领玛蕾菲雅", 2000, []classicWalkPoint{{64, 58, 0}, {48, 48, 0}})
	add(shinzoFord, "② 福村找库伊", 5000, fordToKui())
	for _, p := range programs {
		if p.ID == shinzoFirst && p.Floor == 30601 && p.Unavailable == "" {
			if path := w.shinzoExitPath(p); len(path) > 0 {
				add(shinzoExit, "⑦ 新藏处出洞回福村", 30602, path)
			}
			break
		}
	}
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

// Reverse only the original walking segment. The gate has a separate
// public exit. Never replay a dialogue or charge for the return journey.
func (w *World) shinzoExitPath(p *activities.Script) []classicWalkPoint {
	route, err := w.compileScript2Route(p, nil)
	if err != nil || route.Destination.Floor != 30602 || route.Destination.At != (activities.Point{47, 24}) {
		return nil
	}
	var path []classicWalkPoint
	floor := 30602
	for _, step := range slices.Backward(route.Steps) {
		switch step.Action {
		case activities.RouteWalk:
			if step.Floor != floor {
				return nil
			}
			path = append(path, classicWalkPoint{step.At[0], step.At[1], 0})
		case activities.RouteWarp:
			if floor != 30602 || step.Floor != 30601 || step.At != (activities.Point{11, 58}) || step.To != 30602 {
				return nil
			}
			path = append(path, classicWalkPoint{95, 54, 30601})
			floor = 30601
		default:
			return nil
		}
	}
	if floor != 30601 {
		return nil
	}
	return append(path, classicWalkPoint{86, 34, 30606}, classicWalkPoint{0, 6, 300},
		classicWalkPoint{266, 287, 30600}, classicWalkPoint{14, 8, 0}, classicWalkPoint{16, 15, 0}, classicWalkPoint{15, 21, 300},
		classicWalkPoint{276, 296, 0}, classicWalkPoint{278, 313, 0}, classicWalkPoint{279, 334, 0}, classicWalkPoint{289, 346, 0}, classicWalkPoint{285, 366, 0}, classicWalkPoint{277, 380, 0}, classicWalkPoint{274, 397, 0}, classicWalkPoint{268, 414, 0}, classicWalkPoint{263, 417, 5000}, classicWalkPoint{45, 41, 0})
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
	case shinzoGrandma:
		title, hint = "⑧ 渔村找祖母领玛蕾菲雅", "渔村（49,47）找愿藏的祖母，手动领取玛蕾菲雅和项链。留一个宠位和一个道具格。"
		if e.eventDone(70) {
			hint = "已完成领取。再访祖母可了解项链镶嵌。"
		} else if !e.eventDone(69) || !e.eventNow(70) {
			hint = "先交黑玉并与新藏再对话一次。" + hint
		} else if e.floor == 5000 {
			hint = "可先确认使用渔村羽毛，到站后重新选择⑧。" + hint
		}
	case shinzoStart:
		title, hint = "① 渔村找祖父", "成人礼后找祖父（50,48）接下找新藏的委托。接好后可选交通「渔村-福村」，使用福村单人或团体羽毛。"
		if e.eventNow(69) {
			hint = "已接委托，不必重复接取。去福尔德村找库伊。"
		}
		hint += " 出发前在渔村另备一张渔村羽毛，福村不卖返程羽毛。" + w.shinzoDepartureAdvice(e)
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
		hint += " 每人单独进洞，进洞后再组队。"
	case shinzoFirst:
		title, hint = "④ 进洞找新藏", "找新藏（47,23）领取金珠后再去挑战蛙王。"
		if e.eventNow(70) && !e.eventDone(69) || w.hasItem(e, 19623) {
			hint = w.shinzoKnowledge(e, shinzoFirst).Next
		} else if w.countItem(e, 19622) > 0 {
			hint = "已有金珠，可去挑战里昂蛙王。"
		}
	case shinzoBoss:
		title, hint = "⑤ 新藏到里昂蛙王", "持金珠者当队长，手动挑战。胜利后找蛙王用金珠换黑玉，在地图 30607 选战后返程。"
	case shinzoJade:
		title, hint = "⑥ 战后回新藏", "交黑玉后再和新藏说一次话，完成委托。"
		if w.countItem(e, 19623) == 0 && w.countItem(e, 19622) > 0 {
			hint = "还没有黑玉，先在这里与蛙王对话，用金珠换黑玉。"
		}
		if e.floor == 30607 && w.countItem(e, 19623) == 0 && w.countItem(e, 19622) == 0 {
			hint = "帮打者无需换玉。走到新藏处后可用⑦步行出洞。"
		}
	case shinzoExit:
		title, hint = "⑦ 新藏处出洞回福村", "从新藏身旁步行回福尔德村，不用羽毛。"
		if e.eventNow(70) && !e.eventDone(69) {
			hint = "离开前再和新藏对话一次，完成找新藏的委托。" + hint
		}
		if e.eventDone(69) && e.eventNow(70) {
			hint += " 下一步回渔村找愿藏的祖母（49,47），留一个宠位和一个道具格。"
		}
	case shinzoReturn:
		title, hint = "备用 · 从地图 30605 返回新藏处", "带黑玉找新藏（47,23）对话。"
		if w.countItem(e, 19622) == 0 && w.countItem(e, 19623) == 0 {
			if e.floor != 30605 {
				hint = "帮打者可从战前地图走回新藏处，再选⑦出洞。"
			} else {
				hint = "帮打者留在战前地图时，先走回新藏处，再选⑦步行回福村。"
			}
		} else if w.countItem(e, 19623) == 0 {
			hint = "尚未取得黑玉。若要完成委托，先持金珠挑战蛙王，胜利后换黑玉。"
		}
	case shinzoHelp:
		title, hint = "帮打 · 进洞直达里昂蛙王", "跳过新藏，帮打者到蛙王旁加入持金珠者的队伍。自己做任务请先找新藏领金珠。"
	default:
		return
	}
	if entry.ID == shinzoReturn || entry.ID == shinzoJade {
		if e.eventNow(70) && !e.eventDone(69) {
			hint = "已交黑玉，再和新藏对话一次，完成委托后再出洞。"
		} else if e.eventDone(69) {
			hint = "委托已完成，回到新藏处后选⑦步行回福村。"
		}
		if e.isFollower() {
			hint += " 跟队时由队长带路，单独出发请先离队。"
		}
	}
	if entry.ID != shinzoGrandma && entry.ID != shinzoReturn && entry.ID != shinzoStart && entry.ID != shinzoHelp && entry.ID != shinzoExit && entry.ID != shinzoJade && !e.eventNow(69) && !e.eventDone(69) {
		hint = "成人礼后先到渔村找祖父（50,48）接委托。" + hint
	}
	entry.Title = "找新藏 · " + title
	entry.Folder = "版本任务 › 2.5 › 精灵王后传 › 黑蛙王"
	entry.Purpose = "仅带路，到站后手动操作。" + hint
}
