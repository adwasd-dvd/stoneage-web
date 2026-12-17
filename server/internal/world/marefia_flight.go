package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	mmReferral = "mm-flight-25-referral"
	mmRescue   = "mm-flight-25-rescue"
	mmGateHint = "请单人从米兰达出发。无通行凭证时先找机场克拉克（37,31）领推荐函，需人物81级并完成成人礼。"
)

func mmFlightFloor(id string) int {
	switch id {
	case mmReferral:
		return 5577
	case mmRescue:
		return 5578
	}
	return 0
}

// Only the reviewed, free eden81_5w dialogue. The native handler picks the
// first matching block, including when the player holds several credentials.
func (w *World) mmFlightGate() *entity {
	var gate *entity
	for _, n := range w.floors[5540] {
		if n.npc == nil || n.x != 501 || n.y != 647 {
			continue
		}
		if gate != nil || n.hidden() || n.npc.Function != "WarpMan" || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "ba4fd5a1382ec18fe9790e563d5d2ceb173f2cfc593fb7bb5b8c02365c8bf08f" {
			return nil
		}
		gate = n
	}
	return gate
}

func (w *World) mmFlightPass(e *entity) (floor, event int) {
	n := w.mmFlightGate()
	if n == nil || e.party != nil {
		return 0, 0
	}
	for i, b := range strings.Split(n.npc.Arg, "OVER") {
		if !strings.Contains(b, "TALKEVENT") {
			continue
		}
		free, _ := data.ArgField(b, "FREE")
		if w.passCheck(e, free) {
			warp, _ := data.ArgField(b, "WARP")
			return data.Atoi(warp), i
		}
	}
	return 0, 0
}

func (w *World) mmFlightBlock(e *entity, id string) string {
	to := mmFlightFloor(id)
	if to == 0 {
		return ""
	}
	floor, _ := w.mmFlightPass(e)
	if floor == to {
		return ""
	}
	if floor != 0 {
		return fmt.Sprintf("助手会送你到地图 %d，请选该地图的二代 MM 路线。", floor)
	}
	return mmGateHint
}

func (w *World) mmFlightConfirm(e, n *entity, to int) bool {
	if (to != 5577 && to != 5578) || e.floor != 5540 || n == nil || n != w.mmFlightGate() || chebyshev(e, n) != 1 {
		return false
	}
	floor, event := w.mmFlightPass(e)
	win := e.window
	return floor == to && win != nil && win.npc == n.id && win.event == event && win.seq == seqNewWarpMan && win.cost == -1 && win.buttons == BtnYesNo
}

func (w *World) withMMFlight(programs []*activities.Script) []*activities.Script {
	var road *activities.Script
	for _, p := range programs {
		if mmFlightFloor(p.ID) != 0 || slices.Contains(p.Aliases, mmReferral) || slices.Contains(p.Aliases, mmRescue) {
			return programs
		}
		if p.ID == "s2-c8386b321425" {
			road = p
		}
	}
	if road == nil || road.Unavailable != "" || road.Floor != 5543 || road.Contract == nil || road.Contract.Produces.At == nil || road.Contract.Produces.At.Floor != 5540 || road.Contract.Produces.At.Anchor != (activities.Point{500, 647}) || len(road.Code) == 0 || !slices.Equal(road.Code[len(road.Code)-1], []string{"end"}) || w.mmFlightGate() == nil {
		return programs
	}
	for _, id := range []string{mmReferral, mmRescue} {
		p := *road
		p.ID, p.Aliases, p.SourceLines = id, nil, nil
		p.Category, p.Folder = "宠物培养", "带MM看风景脚本"
		floor := mmFlightFloor(id)
		p.Title = fmt.Sprintf("MM · 二代25级（米兰达→飞龙场 %d）", floor)
		p.Purpose = "单人带推荐函、捕捉说明书或正在救援时使用。只进场，不交宠。"
		if floor == 5578 {
			p.Purpose = "已完成救援或持有救援凭证时使用。只进场，不交宠。"
		}
		p.Code = append(slices.Clone(road.Code[:len(road.Code)-1]), []string{"talk", "501", "647"}, []string{"button", "左键"}, []string{"waitmap", strconv.Itoa(floor), "3"}, []string{"walkpos", "17", "24"}, []string{"end"})
		c := *road.Contract
		c.Evidence = "脚本2 金飞推荐函路线接米兰达出发，按助手原生通行条件分流。"
		c.Produces.At = &activities.ContractPlace{Floor: floor, Anchor: activities.Point{17, 24}}
		p.Contract = &c
		programs = append(programs, &p)
	}
	return programs
}
