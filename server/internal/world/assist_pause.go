package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
)

// assistReasonUser marks a pause the player asked for or took over from; it
// never resumes by itself. The other reason codes are defined with the shared
// executor result (assistTaskReason); player_hp, pet_hp, pet_required and busy
// pauses carry a resume condition and continue on their own (#532).
const assistReasonUser assistTaskReason = "user"

// assistPause is the structured state of a paused task.
type assistPause struct {
	kind   assistTaskReason
	reason string
	resume assistResumeCondition
}

// assistResumeCondition is what has to hold before a paused task continues
// on its own. A zero condition means the pause waits for a decision.
type assistResumeCondition struct {
	helperUntil           time.Time // shared with the planner so a late heal cannot restart an expired return
	guard                 *assistGuardWait
	tile                  *assistTileWait
	charHP, petHP, rideHP int // minimum percent of max HP
	encounterHP           int // minimum HP percent for the character and active pets
	free                  bool
	heldPet               *Pet                    // A replacement gets a fresh threshold check on the next training step.
	petRoute              *activities.NativeRoute // battle pet must meet this route again
}

func (c assistResumeCondition) auto() bool {
	return c.guard != nil || c.tile != nil || c.charHP > 0 || c.petHP > 0 || c.rideHP > 0 || c.encounterHP > 0 || c.free || c.petRoute != nil
}

func (c assistResumeCondition) describe() string {
	var parts []string
	if c.guard != nil {
		return "挑战结束后重新检查当前步骤"
	}
	if c.tile != nil {
		return fmt.Sprintf("30 秒内目标格 (%d,%d) 腾空", c.tile.goal.x, c.tile.goal.y)
	}
	if c.charHP > 0 {
		parts = append(parts, fmt.Sprintf("人物体力 ≥ %d%%", c.charHP))
	}
	if c.petHP > 0 {
		parts = append(parts, fmt.Sprintf("战宠体力 ≥ %d%%", c.petHP))
	}
	if c.rideHP > 0 {
		parts = append(parts, fmt.Sprintf("乘骑宠物体力 ≥ %d%%", c.rideHP))
	}
	if c.encounterHP > 0 {
		parts = append(parts, fmt.Sprintf("人物及出战和乘骑宠物体力 ≥ %d%%", c.encounterHP))
	}
	if c.petRoute != nil {
		parts = append(parts, "出战宠物符合路线要求")
	}
	if c.free {
		parts = append(parts, "结束当前交互")
	}
	return strings.Join(parts, "，")
}

// assistResumePercent leaves a margin above the pause threshold so a task
// does not stop again right after continuing. A configured field-recovery
// resume level wins when it is higher.
func (e *entity) assistResumePercent(pauseBelow int) int {
	policy, _ := e.fieldRecoveryPolicy()
	return min(100, max(pauseBelow+1, policy.resumeAt, pauseBelow+20, 70))
}

func (w *World) heldPetChanged(e *entity, c assistResumeCondition) bool {
	if c.heldPet == nil {
		return false
	}
	slot := e.pets.Battle
	if c.rideHP > 0 {
		slot = e.pets.Ride
	}
	return w.petAt(e, slot) != c.heldPet
}

func (w *World) assistResumeMet(e *entity, c assistResumeCondition) bool {
	if !c.auto() || !c.helperUntil.IsZero() && !w.now().Before(c.helperUntil) {
		return false
	}
	if g := c.guard; g != nil {
		return g.valid(w, e) && !e.busy() && e.window == nil && e.fight == nil && !w.battleScreenOpen(e) && !w.npcEnemyBusy(g.npc)
	}
	if wait := c.tile; wait != nil {
		if !wait.valid(w, e) || e.busy() || e.window != nil || e.fight != nil {
			return false
		}
		occupied, eligible := w.assistWalkOccupancy(e, wait.goal)
		return eligible && !occupied && len(w.searchAIResidentPath(e, e.x, e.y, wait.goal, 0)) > 0
	}
	if w.heldPetChanged(e, c) {
		return true
	}
	if c.encounterHP > 0 && w.belowEncounterHP(e, c.encounterHP) {
		return false
	}
	if c.charHP > 0 {
		maxHP, _ := w.maxHPMP(e)
		if e.char.HP < 0 || e.char.HP*100 < maxHP*c.charHP {
			return false
		}
	}
	if c.petHP > 0 {
		if p := w.petAt(e, e.pets.Battle); p != nil && p.HP*100 < w.petMaxHP(p)*c.petHP {
			return false
		}
	}
	if c.rideHP > 0 {
		if p := w.petAt(e, e.pets.Ride); p != nil && p.HP*100 < w.petMaxHP(p)*c.rideHP {
			return false
		}
	}
	if c.petRoute != nil && !w.residentRoutePetReady(e, c.petRoute, e.pets.Battle) {
		return false
	}
	if c.free && (e.busy() || e.isFollower() || e.window != nil || e.fight != nil) {
		return false
	}
	return true
}

// assistPauseState reports the current pause of an entity's assist task, for
// callers that act on the reason instead of reading text.
func (e *entity) assistPauseState() (assistPause, bool) {
	if task := e.assistTask; task != nil && task.state == "paused" {
		return assistPause{kind: task.reason, reason: task.detail, resume: task.resume}, true
	}
	return assistPause{}, false
}

// Waiting never consumes a route step. A manual pause, movement, or timeout
// hands control back instead of starting a fresh walk from a different tile.
type assistTileWait struct {
	from  assistRoutePoint
	goal  aiWaypoint
	until time.Time
}

func (wait *assistTileWait) valid(w *World, e *entity) bool {
	return w.now().Before(wait.until) && e.party == nil && wait.from == (assistRoutePoint{e.floor, e.x, e.y})
}

// Inspect ordinary steps and the expected public map exit only. An
// automatic resume still executes the original step, including its warp.
func (w *World) assistWalkOccupancy(e *entity, goal aiWaypoint) (occupied, eligible bool) {
	wp, portal := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !w.game.Tiles.Walkable(w.game.Floors[e.floor], goal.x, goal.y) || portal != (goal.exitFloor > 0) || portal && (wp.Free != "" || wp.ToFloor != goal.exitFloor || wp.Period == "M" || wp.Period == "A" || wp.Period == "N") || w.blockedByGround(e.floor, goal.x, goal.y) {
		return false, false
	}

	for _, o := range w.floors[e.floor] {
		if o == e || o.x != goal.x || o.y != goal.y || o.hidden() || o.isAIActorPet() || o.kind == "gold" || o.kind == "item" {
			continue
		}
		if o.kind != "player" {
			return true, false
		}
		occupied = true
	}
	return occupied, true
}

func (w *World) waitForAssistTile(e *entity, task *playerAssistTask, route activities.Route, goal aiWaypoint) bool {
	if !humanAssistWalk(e, task) || task.training == nil || goal.radius != 0 || goal.counter || goal.office || goal.reached(e.x, e.y) {
		return false
	}
	if goal.exitFloor == 0 && route.Action != activities.RouteWalk || goal.exitFloor != 0 && ((route.Action != activities.RouteWarp && route.Action != activities.RouteWalk) || route.To != goal.exitFloor) {
		return false
	}
	occupied, eligible := w.assistWalkOccupancy(e, goal)
	if occupied && !eligible {
		w.pausePlayerAssistTaskFor(e, assistReasonPath, fmt.Sprintf("目标格 (%d,%d) 有障碍，请核对后继续", goal.x, goal.y))
		return true
	}
	if !occupied {
		return false
	}
	// Test access to the last step without ignoring any intervening obstacles.
	approach := aiWaypoint{x: goal.x, y: goal.y, radius: 1}
	if !approach.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, approach, 0)) == 0 {
		return false
	}
	wait := &assistTileWait{from: assistRoutePoint{e.floor, e.x, e.y}, goal: goal, until: w.now().Add(30 * time.Second)}
	w.pausePlayerAssistUntil(e, assistReasonOccupied, fmt.Sprintf("目标格 (%d,%d) 有人，最多等待 30 秒", goal.x, goal.y), assistResumeCondition{tile: wait})
	return true
}

// Waiting only releases the original step. Its NPC, equipment, quest and
// battle checks still run, even when someone else removed the obstacle.
type assistGuardWait struct {
	from  assistRoutePoint
	npc   *entity
	until time.Time
}

func (g *assistGuardWait) valid(w *World, e *entity) bool {
	return w.now().Before(g.until) && g.sameEncounter(w, e)
}

func (g *assistGuardWait) sameEncounter(w *World, e *entity) bool {
	return e.party == nil && g.from == (assistRoutePoint{e.floor, e.x, e.y}) && g.npc != nil && w.floors[e.floor][g.npc.id] == g.npc
}

func (w *World) waitForAssistGuard(e, n *entity) {
	g := &assistGuardWait{from: assistRoutePoint{e.floor, e.x, e.y}, npc: n, until: w.now().Add(30 * time.Second)}
	w.pausePlayerAssistUntil(e, assistReasonGuardBusy, "其他人正在挑战"+n.name+"，原地等候最多 30 秒", assistResumeCondition{guard: g})
}

// A potion may consume the release tick. Keep the original deadline so a
// new challenger cannot renew the same wait while the character heals.
func (w *World) tickGuardRecovery(e *entity, task *playerAssistTask) bool {
	if !w.tickFieldRecovery(e) {
		return false
	}
	if g := task.releasedGuard; g != nil {
		w.pausePlayerAssistUntil(e, assistReasonGuardBusy, "补给后继续检查挑战，保留原等候期限", assistResumeCondition{guard: g})
	}
	return true
}
