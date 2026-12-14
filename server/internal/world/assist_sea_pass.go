package world

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"sa/server/internal/activities"
)

const seaPassID = "assa-1145098d514b"
const seaPassFare = 300

// The old script's 确定 is not a general authorization to answer Yes.
// Only the replayed village-side approach and native tariff are covered.
func (w *World) loadSeaPass(p *activities.Script) {
	if p.ID != seaPassID || p.Category != "任务" || p.Unavailable != "" || p.Composite() || p.Goal != nil ||
		fmt.Sprintf("%x", experienceSourceVersion(p)) != "36b5c1a28ca4eb47c413bbb85493c5ae1206c858551583306e013f6411a40bcd" {
		return
	}
	route := &activities.NativeRoute{ID: p.ID, Title: "南岛海底关卡通行", Level: 1, TravelBudget: seaPassFare,
		Purpose:     "从南岛海底关卡入口出发，支付 300 石币通行，到海底通路后停止。",
		Destination: activities.RouteDestination{Floor: 31501, At: activities.Point{32, 2}}}
	for _, line := range p.Code {
		if scriptArg(line, 0) == "walkpos" {
			point, ok := scriptPoint(line[1:])
			if !ok {
				return
			}
			route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: 40, Action: activities.RouteWalk, At: point})
		}
	}
	route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: 40, At: activities.Point{12, 18}, To: 31501, Action: activities.RouteGate, Note: "向通关处看守者支付 300 石币"})
	w.importedAssistRoutes[p.ID] = residentTrainingDestination{name: route.Title, level: 1, floor: 31501, anchor: aiWaypoint{x: 32, y: 2}, script: route, program: p}
}

func (w *World) canPaySeaPass(e *entity) bool {
	if e.aiActor == nil {
		return e.char.Gold >= seaPassFare
	}
	r := e.aiActor.resident
	return r != nil && w.residentDiscretionaryGold(e) >= seaPassFare && !w.now().Before(r.nativeRouteFees[seaPassID])
}

func (w *World) seaPassGate(e, n *entity) bool {
	f := w.game.Floors[31501]
	if f == nil || !w.game.Tiles.Walkable(f, 32, 2) {
		return false
	}
	if e.floor != 40 || e.party != nil || n == nil || n.floor != 40 || n.x != 12 || n.y != 18 || n.npc == nil || n.hidden() || n.npc.Function != "WarpMan" || chebyshev(e, n) != 1 {
		return false
	}
	// Pin the complete action as well as the price and destination. A new
	// event or an item hand-in at the same coordinates needs separate review.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == "3687ae82aa5d356d781b77035d9cf42ddc78783ee1416930d38e101ec696343c"
}

// Only the pinned, single-destination WarpMan may take this path.
// A resident snapshot already stores cash and position together.
func (w *World) settleSeaPass(p, n *entity) {
	if p.aiActor == nil {
		// As for a depot purchase, wait for the ordered commit before
		// changing the live character. A failed write leaves the gate unpaid.
		id, gold, dir := p.char.ID, p.char.Gold-seaPassFare, p.dir
		finished := make(chan error, 1)
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		select {
		case w.saves <- func() { finished <- w.db.SavePaidPassage(ctx, id, gold, 31501, 32, 2, dir) }:
		case <-ctx.Done():
			p.refuseResidentNPC("存档繁忙，尚未扣款")
			return
		}
		if err := <-finished; err != nil {
			w.log.Warn("保存南岛通行失败", "err", err)
			p.refuseResidentNPC("无法保存过关位置，尚未扣款")
			return
		}
	} else {
		w.rememberResidentRouteFee(p, seaPassID)
	}
	p.noteResidentGold("支付" + n.name + "的通行费")
	p.char.Gold -= seaPassFare
	w.placeOnFloor(p, 31501, 32, 2, p.dir)
	if p.aiActor != nil {
		w.saveAIActor(p)
	}
	w.sendInventory(p)
}
