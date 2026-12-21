package world

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
)

const learnedAssistRouteLimit = 48
const assistTraceLimit = 320
const assistFragmentLimit = 80

type assistRoutePoint struct{ Floor, X, Y int }

type assistRouteMove struct {
	From, Through, To assistRoutePoint
}

type learnedAssistRoute struct {
	ID, Source, Title string
	Trace             []assistRouteMove
	Activity          *learnedAssistActivity    `json:",omitempty"`
	MobileContact     *assistRoutePoint         `json:",omitempty"`
	Practice          *learnedAssistPractice    `json:",omitempty"`
	Guard             bool                      `json:",omitempty"`
	Workflow          []learnedActivityLeg      `json:",omitempty"`
	Approach          []learnedWorkflowTravel   `json:",omitempty"`
	OtherApproaches   [][]learnedWorkflowTravel `json:",omitempty"`
	Observations      int
	LastObserved      int64
}

type residentAssistTravel struct {
	source    string
	trace     []assistRouteMove
	observing bool
	limit     int
}

func (w *World) walkResidentAssistTravel(e *entity, goal aiWaypoint, source string, limit int) {
	w.trackResidentAssistTravel(e, source, limit, func() { w.walkAIResident(e, goal) })
}

func (w *World) trackResidentAssistTravel(e *entity, source string, limit int, walk func()) {
	travel := &e.aiActor.resident.assistTravel
	if e.party != nil || travel.source != source {
		*travel = residentAssistTravel{source: source, limit: limit}
	}
	travel.observing = e.party == nil
	walk()
	travel.observing = false
}

func (w *World) finishResidentAssistTravel(e *entity, source string) {
	r := e.aiActor.resident
	travel := r.assistTravel
	r.assistTravel = residentAssistTravel{}
	if e.party != nil || travel.source != source || len(travel.trace) == 0 ||
		travel.trace[len(travel.trace)-1].To != (assistRoutePoint{e.floor, e.x, e.y}) {
		return
	}
	trace := optimizeAssistTrace(travel.trace)
	if w.publishAssistJourney(e, source, trace) {
		w.publishResidentAssistFragments(e, source, trace)
	}
}

func (w *World) observeResidentAssistMove(e *entity, from, through assistRoutePoint, fixed bool) {
	move := assistRouteMove{From: from, Through: through, To: assistRoutePoint{e.floor, e.x, e.y}}
	w.observeHumanRecruitmentMove(e, move, fixed)
	if e.aiActor == nil || e.aiActor.owner != nil || e.aiActor.resident == nil || e.party != nil {
		return
	}
	r := e.aiActor.resident
	if travel := &r.assistTravel; travel.observing {
		trace := travel.trace
		// Publish only the final contiguous walking leg after a relocation.
		if !fixed || len(trace) == travel.limit || len(trace) > 0 && trace[len(trace)-1].To != from {
			trace = nil
		}
		if fixed {
			trace = append(trace, move)
		}
		travel.trace = trace
	} else {
		r.assistTravel = residentAssistTravel{}
	}
	run := r.script
	if run == nil || strings.HasPrefix(run.entryID, "learned-") {
		return
	}
	if !fixed {
		run.assistTrace = nil
		run.assistJourneyInterrupted = true
		return
	}
	trace := run.assistTrace
	if len(trace) > 0 && trace[len(trace)-1].To != from {
		trace = nil
		run.assistJourneyInterrupted = true
	}
	if len(trace) == assistTraceLimit {
		copy(trace, trace[1:])
		trace = trace[:len(trace)-1]
		run.assistJourneyInterrupted = true
	}
	run.assistTrace = append(trace, move)
}

// Erase loops from a witnessed route. Every edge in the result is still an
// edge the resident actually walked.
func optimizeAssistTrace(trace []assistRouteMove) []assistRouteMove {
	out := make([]assistRouteMove, 0, len(trace))
	index := make(map[assistRoutePoint]int, len(trace))
	for _, step := range trace {
		if len(out) == 0 {
			index[step.From] = 0
		}
		if end, visited := index[step.To]; visited {
			for _, discarded := range out[end:] {
				delete(index, discarded.To)
			}
			out = out[:end]
			continue
		}
		out = append(out, step)
		index[step.To] = len(out)
	}
	return out
}

func (w *World) assistRouteSteps(trace []assistRouteMove) ([][]string, bool) {
	if len(trace) < 4 || len(trace) > assistTraceLimit {
		return nil, false
	}
	var code [][]string
	last := trace[0].From
	walked := 0
	for index, step := range trace {
		if _, valid := w.assistMoveDirection(step); last != step.From || !valid {
			return nil, false
		}
		_, portal := w.game.WarpAt(step.Through.Floor, step.Through.X, step.Through.Y)
		x, y := strconv.Itoa(step.Through.X), strconv.Itoa(step.Through.Y)
		if portal {
			code = append(code, []string{"chmap", x, y}, []string{"waitmap", strconv.Itoa(step.To.Floor)})
			walked = 0
		} else {
			walked++
			var nextIsPortal bool
			if index+1 < len(trace) {
				next := trace[index+1].Through
				_, nextIsPortal = w.game.WarpAt(next.Floor, next.X, next.Y)
			}
			if walked >= 14 || nextIsPortal || index+1 == len(trace) {
				code = append(code, []string{"walkpos", x, y})
				walked = 0
			}
		}
		last = step.To
	}
	code = append(code, []string{"end"})
	return code, len(code) <= 50
}

func (w *World) assistMoveDirection(step assistRouteMove) (int, bool) {
	dir := slices.Index(MOVE[:], [2]int{step.Through.X - step.From.X, step.Through.Y - step.From.Y})
	through, landing := w.game.Floors[step.Through.Floor], w.game.Floors[step.To.Floor]
	if dir < 0 || step.From.Floor != step.Through.Floor || through == nil || landing == nil ||
		!w.game.Tiles.Walkable(through, step.From.X, step.From.Y) ||
		!w.game.Tiles.CanStep(through, step.From.X, step.From.Y, step.Through.X, step.Through.Y) ||
		!w.game.Tiles.Walkable(landing, step.To.X, step.To.Y) {
		return -1, false
	}
	warp, portal := w.game.WarpAt(step.Through.Floor, step.Through.X, step.Through.Y)
	if portal {
		return dir, warp.Free == "" && step.To == (assistRoutePoint{warp.ToFloor, warp.ToX, warp.ToY})
	}
	return dir, step.To == step.Through
}

func (w *World) publishResidentAssistRoute(e *entity, run *residentScriptRun, completed bool) {
	trace := optimizeAssistTrace(run.assistTrace)
	if completed && !run.assistJourneyInterrupted && len(trace) > 0 && trace[0].From == run.assistEntry &&
		trace[len(trace)-1].To == (assistRoutePoint{e.floor, e.x, e.y}) {
		w.publishAssistJourney(e, run.entryID, trace)
	}
	w.publishResidentAssistFragments(e, run.entryID, trace)
}

func (w *World) publishResidentAssistFragments(e *entity, source string, trace []assistRouteMove) {
	start := 0
	changed := false
	for index, step := range trace {
		_, portal := w.game.WarpAt(step.Through.Floor, step.Through.X, step.Through.Y)
		end := index + 1
		if portal || end-start >= assistFragmentLimit || end == len(trace) {
			changed = w.learnResidentAssistFragment(e, source, trace[start:end]) || changed
			start = end
		}
	}
	if changed {
		w.saveAssistRouteBook(w.learnedAssistKey(), w.learnedRoutes)
	}
}

func (w *World) learnResidentAssistFragment(e *entity, source string, trace []assistRouteMove) bool {
	code, valid := w.assistRouteSteps(trace)
	if !valid {
		return false
	}
	start, end := trace[0].From, trace[len(trace)-1].To
	key := sha256.Sum256([]byte(fmt.Sprintf("%v:%v", start, end)))
	id := fmt.Sprintf("learned-%x", key[:8])
	if w.learnedRoutes == nil {
		w.learnedRoutes = make(map[string]learnedAssistRoute)
	}
	old, existing := w.learnedRoutes[id]
	if !existing && len(w.learnedRoutes) >= learnedAssistRouteLimit {
		var evict learnedAssistRoute
		for _, candidate := range w.learnedRoutes {
			if evict.ID == "" || candidate.Observations < evict.Observations || candidate.Observations == evict.Observations &&
				(candidate.LastObserved < evict.LastObserved || candidate.LastObserved == evict.LastObserved && candidate.ID < evict.ID) {
				evict = candidate
			}
		}
		delete(w.learnedRoutes, evict.ID)
		delete(w.aiActors.scripts, evict.ID)
	}
	now := w.now().Unix()
	if existing && len(old.Trace) <= len(trace) {
		old.Observations++
		old.LastObserved = now
		w.learnedRoutes[id] = old
		return true
	}
	route := learnedAssistRoute{ID: id, Source: source, Trace: slices.Clone(trace), Observations: old.Observations + 1, LastObserved: now,
		Title: fmt.Sprintf("居民路线 · %s → %s (%d,%d)", w.assistFloorName(start.Floor), w.assistFloorName(end.Floor), end.X, end.Y)}
	w.learnedRoutes[id] = route
	w.registerLearnedAssistRoute(route, code)
	if existing {
		w.recordAIProfile(e.aiActor, "脚本优化", fmt.Sprintf("%s：已走通路段由 %d 步缩短为 %d 步", route.Title, len(old.Trace), len(trace)))
	} else {
		w.recordAIProfile(e.aiActor, "脚本生成", fmt.Sprintf("%s：已按原生地图复核 %d 步", route.Title, len(trace)))
	}
	return true
}

// Reuse only the part of a witnessed fragment that starts under the actor and
// reaches the requested native waypoint. Dynamic blockers still require a fresh search.
func (w *World) learnedAssistPath(e *entity, goal aiWaypoint) []int {
	start := assistRoutePoint{e.floor, e.x, e.y}
	if goal.reached(e.x, e.y) {
		return nil
	}
	var best []int
	try := func(route learnedAssistRoute) {
		begin := slices.IndexFunc(route.Trace, func(step assistRouteMove) bool { return step.From == start })
		if begin < 0 {
			return
		}
		var path []int
		for _, step := range route.Trace[begin:] {
			if len(best) > 0 && len(path) >= len(best) {
				break
			}
			at := step.Through
			arrived := goal.reached(at.X, at.Y)
			warp, portal := w.game.WarpAt(at.Floor, at.X, at.Y)
			if portal {
				if !arrived || goal.exitFloor == 0 || warp.ToFloor != goal.exitFloor || warp.Free != "" {
					break
				}
			} else if !w.aiWalkTile(at.Floor, at.X, at.Y, !arrived, false) || arrived && goal.exitFloor != 0 {
				break
			}
			dir, valid := w.assistMoveDirection(step)
			if !valid {
				break
			}
			path = append(path, dir)
			if arrived {
				if len(best) == 0 || len(path) < len(best) || len(path) == len(best) && slices.Compare(path, best) < 0 {
					best = path
				}
				break
			}
		}
	}
	for _, route := range w.learnedRoutes {
		try(route)
	}
	tryEntrance := func(travel []learnedWorkflowTravel) {
		for _, leg := range travel {
			entrance := leg.Entrance
			if entrance.Floor == e.floor && entrance.At == (activities.Point{goal.x, goal.y}) &&
				(entrance.Action == "walk" && goal.exitFloor == entrance.To || entrance.Action == "gate" && goal.exitFloor == 0) {
				try(learnedAssistRoute{Trace: leg.Trace})
			}
		}
	}
	for _, route := range w.learnedJourneys {
		if ref := route.Activity; ref != nil && ref.Floor == e.floor && ref.At == (activities.Point{goal.x, goal.y}) {
			try(route)
		}
		if ref := route.Practice; ref != nil && goal.exitFloor == 0 && ref.At == (assistRoutePoint{e.floor, goal.x, goal.y}) {
			try(route)
		}
		for _, leg := range route.Workflow {
			if leg.Action.Floor == e.floor && leg.Action.At == (activities.Point{goal.x, goal.y}) {
				try(learnedAssistRoute{Trace: leg.Trace})
			}
			tryEntrance(leg.Travel)
		}
		tryEntrance(route.Approach)
		for _, approach := range route.OtherApproaches {
			tryEntrance(approach)
		}
	}
	return best
}

func (w *World) registerLearnedAssistRoute(route learnedAssistRoute, code [][]string) {
	if w.aiActors == nil || len(route.Trace) == 0 {
		return
	}
	if w.aiActors.scripts == nil {
		w.aiActors.scripts = make(map[string]*activities.Script)
	}
	start := route.Trace[0].From
	w.aiActors.bagKeep = nil
	w.aiActors.scripts[route.ID] = &activities.Script{
		ID: route.ID, Title: route.Title, Category: "居民路线", Purpose: "重走居民完成脚本时走通的路段",
		Floor: start.Floor, Entries: []activities.ScriptEntry{{Floor: start.Floor, Anchor: activities.Point{start.X, start.Y}}},
		Code: code,
	}
}

func (w *World) learnedAssistKey() string {
	return fmt.Sprintf("assist-learned-routes:v1:%d", w.aiActors.line)
}

func (w *World) loadLearnedAssistRoutes() {
	w.learnedRoutes = w.readAssistRouteBook(w.learnedAssistKey(), "learned-")
	for _, route := range w.learnedRoutes {
		code, valid := w.assistRouteSteps(route.Trace)
		if valid {
			w.registerLearnedAssistRoute(route, code)
		} else {
			delete(w.learnedRoutes, route.ID)
		}
	}
}

func (w *World) readAssistRouteBook(key, prefix string) map[string]learnedAssistRoute {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := w.db.GetKV(ctx, key)
	if err != nil || raw == "" {
		return nil
	}
	var routes map[string]learnedAssistRoute
	if json.Unmarshal([]byte(raw), &routes) != nil || len(routes) > learnedAssistRouteLimit {
		return nil
	}
	for id, route := range routes {
		if id != route.ID || !strings.HasPrefix(id, prefix) {
			delete(routes, id)
		}
	}
	return routes
}

func (w *World) saveAssistRouteBook(key string, routes map[string]learnedAssistRoute) {
	snapshot := maps.Clone(routes)
	w.enqueue(key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if raw, err := json.Marshal(snapshot); err == nil {
			if err = w.db.PutKV(ctx, key, string(raw)); err != nil {
				w.log.Warn("保存居民生成路线失败", "error", err)
			}
		}
	})
}
