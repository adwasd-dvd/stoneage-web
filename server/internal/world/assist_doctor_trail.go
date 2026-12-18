package world

import (
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const doctorHuntTitle = "恐龙博士① · 捕捉 15–16 级鲁尼帖斯"

var doctorMarinaRoad = []activities.Point{
	{85, 613}, {91, 611}, {97, 609}, {103, 607}, {110, 605}, {117, 603},
	{125, 601}, {133, 599}, {138, 598}, {146, 596}, {154, 594}, {162, 592},
	{170, 590}, {178, 588}, {186, 586}, {194, 584}, {202, 582}, {210, 580},
	{218, 578}, {226, 576}, {234, 574}, {242, 572}, {250, 570}, {258, 568},
	{266, 566}, {274, 564}, {282, 562}, {290, 560}, {298, 558}, {306, 556},
	{314, 554}, {322, 552}, {331, 551}, {341, 551}, {345, 545}, {350, 540},
	{355, 535}, {358, 530}, {363, 527}, {367, 522}, {366, 517}, {365, 512},
	{367, 506}, {368, 500}, {371, 495}, {369, 491}, {367, 487}, {365, 483},
	{367, 478}, {371, 473}, {378, 470}, {386, 468}, {392, 466}, {397, 461},
	{400, 456}, {404, 451}, {408, 446}, {413, 443}, {416, 438}, {418, 433},
	{419, 427}, {418, 422}, {421, 418}, {425, 414}, {429, 410}, {430, 403},
	{431, 396}, {434, 390}, {442, 390}, {447, 388}, {449, 385}, {453, 380},
	{455, 374}, {457, 368}, {460, 361}, {463, 354}, {466, 347}, {468, 340},
	{470, 333}, {473, 326}, {474, 318}, {474, 310}, {472, 298},
	{473, 290}, {474, 283}, {474, 273}, {476, 268}, {475, 260}, {474, 252},
	{475, 244}, {474, 242}, {474, 235}, {475, 233}, {476, 224}, {475, 218},
	{475, 210}, {475, 202}, {475, 194}, {475, 186}, {475, 178},
}

type doctorApproach struct {
	flight bool
	exit   int
	road   []activities.Point
	next   int
}

func (w *World) doctorHuntEntry(e *entity) proto.AssistScript {
	a := proto.AssistScript{ID: doctorKatanSpot.assistID(), Title: doctorHuntTitle, Native: true, Category: "抓宠", Folder: "版本任务 › 1.82", Purpose: "从渔村步行过愿藏桥，或用一张卡坦单人羽毛。抓到符合哈鲁委托的鲁尼帖斯即停，交宠由你决定。",
		Steps: []string{"留一个宠物空位，解除避敌。可飞时持卡坦单人羽毛可选飞行或步行，也可在卡坦村启动。", "步行到桥前需手动挑战愿藏。到北岛（475,178）只抓 15 或 16 级，建议带会手下留情的战宠。", "回渔村搜索哈鲁，带一格空背包。交付会收走第一只合格宠物，请核对栏位，选错就取消。"}}
	_, a.Reason = w.playerCaptureCheck(e, doctorKatanSpot, false)
	return a
}

func (w *World) doctorMarinaExit() bool {
	warp, ok := w.game.WarpAt(2000, 74, 34)
	return ok && warp.Free == "" && warp.ToFloor == 100 && warp.ToX == 79 && warp.ToY == 615
}

func (w *World) doctorFlightReady(e *entity) bool {
	return e.floor == 2000 && w.doctorKatanTicket(e) >= 0 && !w.questFeatherWouldDiscardItems(e) && !residentHasFreight(e) && w.doctorKatanOpen(e)
}

func (w *World) doctorHuntBlock(e *entity) string {
	if e.aiActor != nil {
		return "居民使用博士委托路线"
	}
	if e.char.Level+5 < 15 && !w.pickAllPets(e) {
		return "请先升到 10 级或装备可解除捕获等级限制的戒指"
	}
	switch e.floor {
	case 2000:
		if !w.doctorFlightReady(e) && !w.doctorMarinaExit() {
			return "渔村北门不可用"
		}
	case 1400:
		if !w.doctorKatanOpen(e) {
			return "请检查卡坦村出口和避敌状态"
		}
	case 100:
		if len(w.newDoctorApproach(e).road) == 0 {
			return "请到渔村、卡坦村或北岛抓宠路线附近"
		}
	default:
		return "请先到渔村、卡坦村或北岛抓宠点附近"
	}
	if w.Rules.EncounterRate <= 0 || !w.doctorAreaReady(e, doctorKatanSpot) {
		return "请先解除避敌，核对北岛遇敌区"
	}
	return ""
}

func (w *World) newDoctorApproach(e *entity) *doctorApproach {
	a := &doctorApproach{flight: w.doctorFlightReady(e), exit: e.floor}
	if e.floor == 1400 || a.flight {
		a.road = doctorKatanRoad
	} else if e.floor == 2000 {
		a.road = doctorMarinaRoad
	} else {
		// Resume only from the same outdoor road, without spending another ticket.
		best := 25
		for _, road := range [][]activities.Point{doctorKatanRoad, doctorMarinaRoad} {
			for i, p := range road {
				if d := max(abs(e.x-p[0]), abs(e.y-p[1])); d < best {
					best, a.next, a.road = d, i, road
				}
			}
		}
	}
	return a
}

func (w *World) stepDoctorApproach(e *entity, t *playerAssistTask) bool {
	a := t.capture.approach
	if a.flight {
		slot := w.doctorKatanTicket(e)
		if !w.doctorFlightReady(e) || slot < 0 {
			w.pausePlayerAssistTask(e, "出发地或卡坦羽毛已变化，请重新启动")
			return true
		}
		if !t.confirmTravelTicket {
			w.pausePlayerAssistForFeather(e, 1400, "使用一张卡坦村单人羽毛前往抓宠点，请确认")
			return true
		}
		t.confirmTravelTicket = false
		a.flight = false
		a.exit = 1400
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 1400 {
			w.pausePlayerAssistTask(e, "未抵达卡坦村")
		}
		return true
	}
	if e.floor != 100 {
		if e.floor != a.exit || a.next != 0 {
			w.pausePlayerAssistTask(e, "已离开抓宠路线，请重新启动")
			return true
		}
		at := activities.Point{71, 116}
		if e.floor == 2000 {
			if !w.doctorMarinaExit() {
				w.pausePlayerAssistTask(e, "渔村北门不可用")
				return true
			}
			at = activities.Point{74, 34}
		}
		r := activities.Route{Floor: e.floor, At: at, To: 100, Action: "walk"}
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: at[0], y: at[1], exitFloor: 100})
		return true
	}
	a.exit = 100
	if len(a.road) == 0 {
		w.pausePlayerAssistTask(e, "请从渔村、卡坦或原路附近开始")
		return true
	}
	for a.next < len(a.road) {
		p := a.road[a.next]
		if e.x == p[0] && e.y == p[1] {
			a.next++
			continue
		}
		if e.x == 472 && e.y == 298 && p[1] < 297 && w.blockingBridgeGuard(100, 472, 297) != nil {
			w.pausePlayerAssistTask(e, "请手动挑战守桥的愿藏，桥面开放后点继续。")
			return true
		}
		t.sendStatus(e, "running", "前往北岛鲁尼帖斯抓宠点", false)
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 100, At: p, Action: "walk"}, aiWaypoint{x: p[0], y: p[1]})
		return true
	}
	return false
}

func (c *playerAssistCapture) matchesLevel(level int) bool {
	if c.spot == doctorKatanSpot {
		return level == 15 || level == 16
	}
	if k := c.spot.fishTarget(); k != nil {
		return level >= k.low && level <= k.high
	}
	return level == 1
}

func (c *playerAssistCapture) targetName() string {
	if c.spot == doctorKatanSpot {
		return "15–16 级" + c.name
	}
	if k := c.spot.fishTarget(); k != nil {
		return fmt.Sprintf("%d–%d 级%s", k.low, k.high, k.pet)
	}
	return "Lv.1 " + c.name
}
