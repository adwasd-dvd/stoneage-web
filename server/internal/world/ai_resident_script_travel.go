package world

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"sa/server/internal/activities"
)

type residentActivityDetour struct {
	floor int
	at    activities.Point
	goal  aiWaypoint
}

func (d residentActivityDetour) matches(route activities.Route) bool {
	return d.goal.exitFloor != 0 && d.floor == route.Floor && d.at == route.At && d.goal.exitFloor == route.To
}

// LoadResidentScriptTravel converts only verified public walk transitions.
// The original scripts contain loops and client commands and are never run here.
func (w *World) LoadResidentScriptTravel(path string) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var catalog struct {
		Files []struct {
			Hints []struct {
				Floor   int
				At      activities.Point
				ToFloor int `json:"to_floor"`
				Landing activities.Point
			} `json:"native_warp_hints"`
		}
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return 0, err
	}
	edges := make(map[int][]activities.Route)
	count := 0
	for _, file := range catalog.Files {
		for _, h := range file.Hints {
			warp, ok := w.game.WarpAt(h.Floor, h.At[0], h.At[1])
			if !ok || warp.Free != "" || warp.ToFloor != h.ToFloor || warp.ToX != h.Landing[0] || warp.ToY != h.Landing[1] {
				continue
			}
			route := activities.Route{Floor: h.Floor, At: h.At, To: h.ToFloor, Action: "walk"}
			if slices.ContainsFunc(edges[h.Floor], func(old activities.Route) bool { return old.At == route.At }) {
				continue
			}
			edges[h.Floor] = append(edges[h.Floor], route)
			count++
		}
	}
	w.aiActors.scriptTravel = edges
	return count, nil
}

// Try a verified nearby entrance from the catalog when a reviewed quest has
// no approach on the current floor. Its stages and prerequisites still apply.
func (w *World) residentScriptApproach(e *entity, target int, routes []activities.Route) (activities.Route, bool) {
	var best activities.Route
	bestDistance := 19
	for _, candidate := range w.aiActors.scriptTravel[e.floor] {
		distance := max(abs(candidate.At[0]-e.x), abs(candidate.At[1]-e.y))
		if distance >= bestDistance {
			continue
		}
		warp, _ := w.game.WarpAt(e.floor, candidate.At[0], candidate.At[1])
		if candidate.To != target && !slices.ContainsFunc(routes, func(r activities.Route) bool {
			return r.Floor == candidate.To && r.To != e.floor &&
				(r.StartRadius == 0 || max(abs(r.At[0]-warp.ToX), abs(r.At[1]-warp.ToY)) <= r.StartRadius)
		}) {
			continue
		}
		best, bestDistance = candidate, distance
	}
	return best, bestDistance < 19
}

func (w *World) residentActivityBlocked(e *entity, step activities.Step, reason string) {
	p, r := e.aiActor, e.aiActor.resident
	if run := r.script; run != nil && run.activityID != "" {
		run.activityBlock = reason
	}
	r.nextPetQuest = w.now().Add(time.Minute)
	if r.script != nil {
		r.script.blockedAt = w.now()
	}
	p.goal = step.Plan + " · " + reason
	if a := r.activityReview; a != nil && (!a.live(e, w.now()) || !a.sameStep(step)) {
		if r.review == a.label {
			r.review = ""
		}
		r.activityReview = nil
	}
	if w.now().Before(r.nextActivityReview) {
		return
	}
	r.nextActivityReview = w.now().Add(activityReviewWindow)
	label := fmt.Sprintf("任务排查｜%s · %s｜地图 %d (%d,%d)，目标 (%d,%d)：%s",
		step.Plan, step.Task, e.floor, e.x, e.y, step.Target.At[0], step.Target.At[1], reason)
	w.recordAIProfile(p, "任务卡关", label)
	w.askResidentQuestHelp(e, step)
	r.review = label
	r.activityReview = &activityReviewTicket{label: label, planID: step.PlanID, task: step.Task, phase: step.Phase, blocked: step.Blocked,
		conditions: w.activityReviewConditions(e, step), life: e.char.ID, trans: e.char.Trans, run: r.script, deadline: r.nextActivityReview}
	if r.script != nil {
		r.activityReview.frame = r.script.residentScriptFrame
	}
}

func (w *World) handleBlockedCampaignHeroEntry(e *entity, run *residentScriptRun) {
	streak := &run.heroEntryBlock
	if streak.frame != run.residentScriptFrame || streak.reason != run.activityBlock {
		*streak = residentActivityBlockStreak{frame: run.residentScriptFrame, reason: run.activityBlock}
	}
	streak.count++
	if streak.count < 3 {
		return
	}
	w.rememberResidentScriptOutcome(e, false)
	e.aiActor.resident.intent = residentIntent{}
	w.finishResidentScript(e, "入岛任务连续受阻，恢复固定练级 · "+run.activityBlock, false)
}

func (w *World) tryResidentAlternateEntrance(e *entity, step activities.Step, beforeSave func()) bool {
	target := step.Target
	original, ok := w.game.WarpAt(target.Floor, target.At[0], target.At[1])
	if !ok || original.Free != "" || original.ToFloor != target.To {
		return false
	}
	for _, candidate := range w.aiActors.scriptTravel[e.floor] {
		if candidate.At == target.At || candidate.To != target.To ||
			max(abs(candidate.At[0]-target.At[0]), abs(candidate.At[1]-target.At[1])) > 8 {
			continue
		}
		warp, _ := w.game.WarpAt(e.floor, candidate.At[0], candidate.At[1])
		if max(abs(warp.ToX-original.ToX), abs(warp.ToY-original.ToY)) > 8 {
			continue
		}
		goal := aiWaypoint{x: candidate.At[0], y: candidate.At[1], exitFloor: candidate.To}
		path := w.aiResidentPath(e, goal)
		if len(path) == 0 {
			continue
		}
		r := e.aiActor.resident
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
		r.activityDetour = residentActivityDetour{floor: target.Floor, at: target.At, goal: goal}
		w.walkAIResidentWithWarp(e, goal, beforeSave)
		return true
	}
	return false
}
