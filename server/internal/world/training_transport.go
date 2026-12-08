package world

import (
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

const (
	trainingTransportMenu     = 2410
	trainingTransportConfirm  = 2411
	trainingTransportPageSize = 6
)

type trainingTransportStop struct {
	name                          string
	level, floor, x, y, encounter int
	event                         int
}

var trainingTransportStops = []trainingTransportStop{
	{name: "渔村外草地", level: 1, floor: 100, x: 145, y: 632, encounter: 28},
	{name: "萨伊那斯绿龟区", level: 4, floor: 100, x: 459, y: 490, encounter: 26},
	{name: "柯奥山小洞窟", level: 8, floor: 11001, x: 20, y: 38, encounter: 232},
	{name: "阿布洞窟一楼", level: 16, floor: 10001, x: 34, y: 17, encounter: 72},
	{name: "阿布洞窟六楼", level: 25, floor: 10006, x: 25, y: 50, encounter: 78},
	{name: "奇努伊海底通路", level: 34, floor: 31401, x: 48, y: 31, encounter: 337},
	{name: "福尔德南岸", level: 38, floor: 300, x: 264, y: 417, encounter: 306},
	{name: "达那外野", level: 46, floor: 300, x: 356, y: 178, encounter: 478},
	{name: "加鲁卡泪之海中层", level: 51, floor: 817, x: 161, y: 88, encounter: 1025},
	{name: "伊甸大陆南方原野", level: 58, floor: 703, x: 33, y: 68, encounter: 835},
	{name: "福尔德外野", level: 70, floor: 300, x: 156, y: 210, encounter: 607, event: 4},
	{name: "蒙达村地下通路", level: 76, floor: 60300, x: 6, y: 30, encounter: 847},
	{name: "风洞低层", level: 90, floor: 60059, x: 10, y: 10, encounter: 969},
	{name: "凯菈村外练级区", level: 97, floor: 7402, x: 17, y: 92, encounter: 855},
	{name: "库塔伊洞窟一楼雷龙区", level: 114, floor: 60049, x: 35, y: 36, encounter: 878},
	{name: "库塔伊洞窟二楼雷龙区", level: 126, floor: 60050, x: 35, y: 36, encounter: 879},
	{name: "库塔伊洞窟三楼雷龙区", level: 131, floor: 60051, x: 35, y: 36, encounter: 880},
}

func (w *World) trainingTransportArea(stop trainingTransportStop) *data.EncountArea {
	floor := w.game.Floors[stop.floor]
	if floor == nil || w.game.Battle == nil || !floor.In(stop.x, stop.y) ||
		!w.game.Tiles.Walkable(floor, stop.x, stop.y) {
		return nil
	}
	if _, ok := w.game.WarpAt(stop.floor, stop.x, stop.y); ok {
		return nil
	}
	area := w.game.Battle.AreaAt(stop.floor, stop.x, stop.y)
	if area == nil || area.Index != stop.encounter || area.ProbMax <= 0 {
		return nil
	}
	return area
}

func (w *World) trainingTransportLanding(stop trainingTransportStop) (trainingTransportStop, bool) {
	if w.trainingTransportArea(stop) != nil {
		return stop, true
	}
	for distance := 1; distance <= 5; distance++ {
		for dx := -distance; dx <= distance; dx++ {
			for dy := -distance; dy <= distance; dy++ {
				if max(abs(dx), abs(dy)) != distance {
					continue
				}
				candidate := stop
				candidate.x, candidate.y = stop.x+dx, stop.y+dy
				if w.trainingTransportArea(candidate) != nil {
					return candidate, true
				}
			}
		}
	}
	return stop, false
}

func (w *World) trainingTransportBlock(p *entity, stop trainingTransportStop) string {
	if w.trainingTransportArea(stop) == nil || w.Rules.EncounterRate <= 0 {
		return "此练级点目前不可用。"
	}
	if p.char.Level < stop.level {
		return fmt.Sprintf("达到 %d 级后即可前往。", stop.level)
	}
	if stop.event > 0 && !p.eventDone(stop.event) {
		return "请先完成该地点要求的成人礼。"
	}
	return ""
}

func trainingTransportNearby(p, n *entity) bool {
	return n != nil && n.npc != nil && n.npc.Function == "TrainingTransport" && !n.hidden() &&
		p.floor == n.floor && chebyshev(p, n) <= 2 && !p.busy()
}

func (w *World) trainingTransportTeamBlock(p *entity, stop trainingTransportStop) string {
	if reason := w.trainingTransportBlock(p, stop); reason != "" {
		return reason
	}
	if p.isFollower() {
		return "请由队长选择练级地点。"
	}
	if p.party != nil {
		for _, member := range p.party.slots {
			if member == nil || member == p {
				continue
			}
			if member.floor != p.floor || chebyshev(member, p) > 3 || member.busy() {
				return "请等全体队员到齐再出发。"
			}
			if reason := w.trainingTransportBlock(member, stop); reason != "" {
				return member.name + "｜" + reason
			}
		}
	}
	return ""
}

func (w *World) fishingTrainingTransport() *entity {
	for _, npc := range w.floors[fishingVillage] {
		if npc.npc != nil && npc.npc.Function == "TrainingTransport" && !npc.hidden() {
			return npc
		}
	}
	return nil
}

func (w *World) trainingTransportOpen(p, n *entity) {
	w.trainingTransportPage(p, n, 0)
}

func (w *World) trainingTransportPage(p, n *entity, page int) {
	if !trainingTransportNearby(p, n) {
		return
	}
	w.face(p, n)
	if p.isFollower() {
		w.npcSay(p, n, "请由队长选择练级地点。")
		return
	}
	var stops []int
	for i, stop := range trainingTransportStops {
		if _, ok := w.trainingTransportLanding(stop); ok {
			stops = append(stops, i)
		}
	}
	if len(stops) == 0 {
		w.npcSay(p, n, "目前没有可前往的练级地点。")
		return
	}
	pages := (len(stops) + trainingTransportPageSize - 1) / trainingTransportPageSize
	page = max(0, min(page, pages-1))
	start := page * trainingTransportPageSize
	end := min(len(stops), start+trainingTransportPageSize)
	rows := []string{"2", n.name, fmt.Sprintf("选择练级地点（%d/%d）", page+1, pages)}
	for _, index := range stops[start:end] {
		stop := trainingTransportStops[index]
		landing, _ := w.trainingTransportLanding(stop)
		label := fmt.Sprintf("%s（%d 级起）", stop.name, stop.level)
		if reason := w.trainingTransportBlock(p, landing); reason != "" {
			label += "【未解锁】"
		}
		rows = append(rows, label)
	}
	buttons := BtnCancel
	if page > 0 {
		buttons |= BtnPrev
	}
	if page+1 < pages {
		buttons |= BtnNext
	}
	w.sendWindow(p, n, "select", buttons, trainingTransportMenu, strings.Join(rows, "\n"))
	p.window.ids, p.window.event = stops[start:end], page
}

func (w *World) trainingTransportReply(p, n *entity, win *npcWindow, button int, choice string) {
	if !trainingTransportNearby(p, n) || p.isFollower() {
		return
	}
	switch win.seq {
	case trainingTransportMenu:
		if button == BtnPrev && win.buttons&BtnPrev != 0 {
			w.trainingTransportPage(p, n, win.event-1)
			return
		}
		if button == BtnNext && win.buttons&BtnNext != 0 {
			w.trainingTransportPage(p, n, win.event+1)
			return
		}
		row, err := strconv.Atoi(choice)
		if button != 0 || err != nil || row < 1 || row > len(win.ids) {
			return
		}
		index := win.ids[row-1]
		stop, ok := w.trainingTransportLanding(trainingTransportStops[index])
		if !ok {
			w.npcSay(p, n, "此练级点目前不可用。")
			return
		}
		if reason := w.trainingTransportBlock(p, stop); reason != "" {
			w.npcSay(p, n, reason)
			return
		}
		w.sendWindow(p, n, "message", BtnYesNo, trainingTransportConfirm, "免费传送到「"+stop.name+"」？")
		p.window.event = index
	case trainingTransportConfirm:
		if button == BtnYes {
			w.takeTrainingTransport(p, n, trainingTransportStops[win.event])
		}
	}
}

func (w *World) takeTrainingTransport(p, n *entity, stop trainingTransportStop) bool {
	if !trainingTransportNearby(p, n) {
		return false
	}
	stop, _ = w.trainingTransportLanding(stop)
	if reason := w.trainingTransportTeamBlock(p, stop); reason != "" {
		w.npcSay(p, n, reason)
		return false
	}
	w.warpTo(p, stop.floor, stop.x, stop.y)
	return true
}
