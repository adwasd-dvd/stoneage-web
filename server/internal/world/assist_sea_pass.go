package world

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"sa/server/internal/activities"
)

const seaPassID = "assa-1145098d514b"
const jiluPassID = "assa-bb8ccc8a4e6c"
const northPassID = "assa-75b26f4d29df"
const seaPassFare = 300

type seaPassSpec struct {
	title, purpose string
	gate           activities.Point
	floor          int
	dest           activities.Point
	source, action string
}

var seaPasses = map[string]seaPassSpec{
	seaPassID: {
		title: "南岛海底关卡通行", purpose: "从南岛海底关卡入口出发，支付 300 石币通行，到海底通路后停止。",
		gate: activities.Point{12, 18}, floor: 31501, dest: activities.Point{32, 2},
		source: "36b5c1a28ca4eb47c413bbb85493c5ae1206c858551583306e013f6411a40bcd",
		action: "3687ae82aa5d356d781b77035d9cf42ddc78783ee1416930d38e101ec696343c",
	},
	northPassID: {
		title: "南岛往北岛海底关卡", purpose: "从南岛海底关卡单人出发，支付 300 石币，到北岛方向的奇努伊海底通路后停止。",
		gate: activities.Point{1, 8}, floor: 31401, dest: activities.Point{92, 27},
		source: "d4d0c17d465e4aa2cd6a2a3ad35c31664a22aca95c1f5096e3f4448374a3d290",
		action: "7c30f32107610d6f2db630d9318022e3ef68759403bfa298b86a8ecb49a54f72",
	},
	jiluPassID: {
		title: "南岛往吉鲁岛海底关卡", purpose: "从南岛海底关卡单人出发，支付 300 石币，到吉鲁岛方向的海底通路后停止。",
		gate: activities.Point{13, 1}, floor: 31301, dest: activities.Point{10, 104},
		source: "87313f2c750122b67c73150750aa458ec7d869c01259e69e7f50b386c5d2f492",
		action: "b40cefaa82933f63c0e914272ea9752408c34d581103998ddee5a8c5e0321371",
	},
}

func isSeaPass(id string) bool { _, ok := seaPasses[canonicalSeaPass(id)]; return ok }

// The old script's 确定 is not a general authorization to answer Yes.
// Match the exact approach, NPC action, destination and native tariff.
func (w *World) loadSeaPass(p *activities.Script) {
	if _, ok := villageCrossings[p.ID]; ok {
		w.loadVillageCrossing(p)
		return
	}
	spec, ok := seaPasses[p.ID]
	if !ok || p.Category != "任务" || p.Unavailable != "" || p.Composite() || p.Goal != nil ||
		fmt.Sprintf("%x", experienceSourceVersion(p)) != spec.source {
		return
	}
	route := &activities.NativeRoute{ID: p.ID, Title: spec.title, Level: 1, TravelBudget: seaPassFare,
		Purpose:     spec.purpose,
		Destination: activities.RouteDestination{Floor: spec.floor, At: spec.dest}}
	for _, line := range p.Code {
		if scriptArg(line, 0) == "walkpos" {
			point, ok := scriptPoint(line[1:])
			if !ok {
				return
			}
			route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: 40, Action: activities.RouteWalk, At: point})
		}
	}
	route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: 40, At: spec.gate, To: spec.floor, Action: activities.RouteGate, Note: "向通关处看守者支付 300 石币"})
	w.importedAssistRoutes[p.ID] = residentTrainingDestination{name: route.Title, level: 1, floor: spec.floor, anchor: aiWaypoint{x: spec.dest[0], y: spec.dest[1]}, script: route, program: p}
}

func (s seaPassSpec) tollKey() string {
	return fmt.Sprintf("gate:40:%d:%d", s.gate[0], s.gate[1])
}

// Before gates shared a physical key, the south passage stored only its
// script ID. Either unexpired deadline protects the same payment.
func residentGatePaid(fees map[string]time.Time, key string, now time.Time) bool {
	return now.Before(fees[key]) || (key == seaPasses[seaPassID].tollKey() && now.Before(fees[seaPassID]))
}

func (w *World) canPaySeaPass(e *entity, id string) bool {
	id = canonicalSeaPass(id)
	if e.aiActor == nil {
		return e.char.Gold >= seaPassFare
	}
	r := e.aiActor.resident
	spec, ok := seaPasses[id]
	if !ok || r == nil || w.residentDiscretionaryGold(e) < seaPassFare {
		return false
	}
	now := w.now()
	return !residentGatePaid(r.nativeRouteFees, spec.tollKey(), now) &&
		(id != jiluPassID || !now.Before(r.nativeRouteFees["giiru-sea"]))
}

func (w *World) seaPassGate(e, n *entity, id string) bool {
	return w.seaPassReplyAllowed(e, n, id, false)
}

func (w *World) seaPassReplyAllowed(e, n *entity, id string, manual bool) bool {
	id = canonicalSeaPass(id)
	spec, ok := seaPasses[id]
	if !ok {
		return false
	}
	f := w.game.Floors[spec.floor]
	if f == nil || !w.game.Tiles.Walkable(f, spec.dest[0], spec.dest[1]) {
		return false
	}
	if e.floor != 40 || e.party != nil || !spec.matchesGate(n) {
		return false
	}
	// WarpMan permits replying a step away from the original window.
	if manual {
		return chebyshev(e, n) <= 2
	}
	return chebyshev(e, n) == 1
}

func (spec seaPassSpec) matchesGate(n *entity) bool {
	if n == nil || n.floor != 40 || n.x != spec.gate[0] || n.y != spec.gate[1] || n.npc == nil || n.hidden() || n.npc.Function != "WarpMan" {
		return false
	}
	// Pin the complete action as well as the price and destination. A new
	// event or an item hand-in at the same coordinates needs separate review.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == spec.action
}

// Only the pinned, single-destination WarpMan may take this path.
// A resident snapshot already stores cash and position together.
func (w *World) settleSeaPass(p, n *entity, passID string) {
	quarry := passID == mmQuarryReturn
	_, crossing := villageCrossings[passID]
	passID = canonicalSeaPass(passID)
	spec := seaPasses[passID]
	if p.aiActor == nil {
		// As for a depot purchase, wait for the ordered commit before
		// changing the live character. A failed write leaves the gate unpaid.
		id, gold, dir := p.char.ID, p.char.Gold-seaPassFare, p.dir
		var raw string
		var cursor int
		if crossing {
			raw, cursor = w.paidCrossingCheckpoint(p, spec)
			if raw == "" {
				p.refuseResidentNPC("无法保留过关断点，尚未扣款")
				return
			}
		}
		err := w.savePassage(func(ctx context.Context) error {
			if crossing {
				return w.db.SavePaidCrossing(ctx, id, gold, spec.floor, spec.dest[0], spec.dest[1], dir, assistCheckpointKey(int(id)), raw)
			}
			return w.db.SavePaidPassage(ctx, id, gold, spec.floor, spec.dest[0], spec.dest[1], dir)
		})
		if err == context.DeadlineExceeded {
			p.refuseResidentNPC("存档繁忙，尚未扣款")
			return
		}
		if err != nil {
			w.log.Warn("保存南岛通行失败", "err", err)
			p.refuseResidentNPC("无法保存过关位置，尚未扣款")
			return
		}
		if crossing {
			p.assistCheckpointStored = true
			// The automatic gate handler advances and accounts after this callback.
			if !p.assistTask.answering {
				p.assistTask.training.step = cursor
				p.assistTask.training.budget = 0
			}
		}
	} else {
		// Share the physical gate and approach cooldowns with training routes.
		w.rememberResidentRouteFee(p, spec.tollKey())
		if quarry && p.assistTask != nil && p.assistTask.start.ID == mmQuarryReturn && p.assistTask.training != nil {
			p.aiActor.resident.quarryPaidRoute = assistPlanRouteHash(p.assistTask.training.destination)
		}
		if passID == jiluPassID {
			w.rememberResidentRouteFee(p, "giiru-sea")
		}
	}
	p.noteResidentGold("支付" + n.name + "的通行费")
	p.char.Gold -= seaPassFare
	w.placeOnFloor(p, spec.floor, spec.dest[0], spec.dest[1], p.dir)
	if p.aiActor != nil {
		w.saveAIActor(p)
	}
	w.sendInventory(p)
}
