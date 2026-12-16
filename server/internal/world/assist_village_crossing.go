package world

import (
	"context"
	"encoding/json"
	"fmt"

	"sa/server/internal/activities"
)

// Each village route reuses one existing physical pass. Only reviewed
// programs can turn their sole pre-gate pause into a budgeted native gate.
var villageCrossings = map[string]struct{ pass, source, title string }{
	"s2-ec2677588d7b": {jiluPassID, "8c9372946880e42d54c3af152c8dcab17e754363a9792676e0548ddd0b3d00cb", "塔姆塔姆到福村"},
	"s2-9cefd2582c82": {jiluPassID, "29ce4c0b5b20739064db227b17d962bb4134ac4a885183cbdedecc0864c6adb3", "奇努伊到福村"},
	"s2-8c65816a0118": {jiluPassID, "11cc6f9dc2eb3d3e5a9e4c85c6cbbd6f1e28acf7c13357b8e337a8104a7fe11a", "霍特尔到福村"},
	"s2-76629b01e337": {northPassID, "f5e6c4446f2e4a4418879416184cafb65979e91021640d551a00dec8c2a4376e", "塔姆塔姆到霍特尔"},
	"s2-d7e9a1734fec": {northPassID, "4d64dade8708679879553bd4daf8f211a8e527054c4341d9bc9ae9dfe6ba70df", "奇努伊到霍特尔"},
	"s2-4904dee9c8af": {northPassID, "2e4995f002898cf84cea0b0fd8105ba36110825f99b8aed6169c29b90cff2b5e", "福村到霍特尔"},
	"s2-8d54501c95eb": {seaPassID, "c1fa84c3613915840fda038233f190f51217e2fd4cb2f34642bbac54d087253d", "奇努伊到塔姆塔姆"},
	"s2-034dceffba76": {seaPassID, "48ee65189dd7ff9d90141d07b74039bdded3ccc48a2910be5756421f75300004", "福村到塔姆塔姆"},
	"s2-194e75b3b487": {seaPassID, "076188083993e744cfecbf9c6a69fd96159079f1407c467cec911cce8668a346", "霍特尔到塔姆塔姆"},
}

func canonicalSeaPass(id string) string {
	if cross, ok := villageCrossings[id]; ok {
		return cross.pass
	}
	return id
}

func (w *World) loadVillageCrossing(p *activities.Script) {
	cross, ok := villageCrossings[p.ID]
	if !ok || p.Contract == nil || p.Title != cross.title || p.Category != "交通" || p.Unavailable != "" || p.Composite() || p.Goal != nil ||
		fmt.Sprintf("%x", experienceSourceVersion(p)) != cross.source {
		return
	}
	route, err := w.compileScript2Route(p, nil)
	if err != nil || route.Destination.Encounter != 0 {
		return
	}
	gates := 0
	for _, s := range route.Steps {
		if s.Action == activities.RouteGate {
			gates++
		}
		if s.Action != activities.RouteWalk && s.Action != activities.RouteWarp && s.Action != activities.RouteGate {
			return
		}
	}
	if gates != 1 {
		return
	}
	route.TravelBudget = seaPassFare
	route.Purpose = "单人出发，海底通行费 300 石币，过关后继续到村。"
	dst := route.Destination
	w.importedAssistRoutes[p.ID] = residentTrainingDestination{name: p.Title, level: route.Level, floor: dst.Floor, anchor: aiWaypoint{x: dst.At[0], y: dst.At[1]}, script: route, program: p}
}

// A paid checkpoint can only resume a walking suffix. Never replenish its
// budget, even when the player has enough cash for a second crossing.
func (w *World) restartVillageCrossing(e *entity, cp *scriptCheckpoint) (*playerAssistTask, assistTaskResult) {
	a := cp.Assist
	d, ok := w.playerTrainingDestination(a.Command.ID)
	refuse := func() (*playerAssistTask, assistTaskResult) {
		return nil, assistTaskResult{Reason: assistReasonUnknownTask, Detail: "海底路线或付款断点已变更，请重新选择路线"}
	}
	if !ok || e.aiActor != nil || d.script == nil || cp.Program != a.Command.ID ||
		a.RouteHash == "" || a.RouteHash != assistPlanRouteHash(d) ||
		a.TrainingStep < -1 || a.TrainingStep > len(d.script.Steps) || cp.Step != max(1, a.TrainingStep+1) || !a.Command.ConfirmGold {
		return refuse()
	}
	paid := false
	for i, step := range d.script.Steps {
		if step.Action == activities.RouteGate {
			paid = i < a.TrainingStep
			break
		}
	}
	if !paid {
		if a.Command.GoldLimit != seaPassFare {
			return refuse()
		}
		return w.startAssistTask(e, a.Command)
	}
	if a.Command.GoldLimit != 0 {
		return refuse()
	}
	return w.startAssistDestinationAt(e, a.Command, nil, &d, assistPaidCrossing)
}

// Build the post-gate checkpoint before starting the ordered SQL commit.
// No in-memory cursor or budget changes until the transaction succeeds.
func (w *World) paidCrossingCheckpoint(e *entity, spec seaPassSpec) (string, int) {
	task := e.assistTask
	if task == nil || task.training == nil || task.training.budget != seaPassFare || !task.start.ConfirmGold {
		return "", 0
	}
	cp := w.assistTaskCheckpoint(e, task)
	if cp == nil || cp.Assist.RouteHash == "" {
		return "", 0
	}
	for i, s := range task.training.destination.script.Steps {
		if s.Action != activities.RouteGate || s.Floor != 40 || s.At != spec.gate || s.To != spec.floor {
			continue
		}
		cp.Floor, cp.X, cp.Y = spec.floor, spec.dest[0], spec.dest[1]
		cp.Step, cp.Assist.TrainingStep, cp.Assist.Command.GoldLimit = i+2, i+1, 0
		raw, err := json.Marshal(cp)
		if err != nil {
			return "", 0
		}
		return string(raw), i + 1
	}
	return "", 0
}

// Keep the running task and its durable spent budget on a busy writer.
func (w *World) finishPaidCrossing(e *entity) error {
	id, floor, x, y, dir := e.char.ID, e.floor, e.x, e.y, e.dir
	return w.savePassage(func(ctx context.Context) error {
		return w.db.FinishPaidCrossing(ctx, id, floor, x, y, dir, assistCheckpointKey(int(id)))
	})
}
