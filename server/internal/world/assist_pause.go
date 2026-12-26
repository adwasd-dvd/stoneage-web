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
	bag                   int                     // actual free slots, not a pending sale or pickup
	lineup                *trainingPair           // role identities at a temporary handoff
	heldPet               *Pet                    // A replacement gets a fresh threshold check on the next training step.
	petRoute              *activities.NativeRoute // battle pet must meet this route again

	trainingFieldConflict bool // recheck only this automatic hold after an STW policy edit
}

func (c assistResumeCondition) auto() bool {
	return c.bag > 0 || c.guard != nil || c.tile != nil || c.charHP > 0 || c.petHP > 0 || c.rideHP > 0 || c.encounterHP > 0 || c.free || c.petRoute != nil
}

func (c assistResumeCondition) describe() string {
	var parts []string
	if c.guard != nil {
		return "挑战结束后重新检查当前步骤"
	}
	if c.tile != nil {
		if c.tile.detour {
			return fmt.Sprintf("%d 秒内通往 (%d,%d) 的路让开", c.tile.seconds, c.tile.goal.x, c.tile.goal.y)
		}
		return fmt.Sprintf("%d 秒内目标格 (%d,%d) 腾空", c.tile.seconds, c.tile.goal.x, c.tile.goal.y)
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
	if c.bag > 0 {
		parts = append(parts, fmt.Sprintf("背包空位 ≥ %d", c.bag))
	}
	if c.lineup != nil {
		parts = append(parts, "保持原战宠和骑宠")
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
	if c.lineup != nil && *c.lineup != w.selectedTrainingPair(e) {
		return false
	}
	if c.bag > 0 && w.freeBagSlots(e) < c.bag {
		return false
	}
	if g := c.guard; g != nil {
		return g.valid(w, e) && !e.busy() && e.window == nil && e.fight == nil && !w.battleScreenOpen(e) && !w.npcEnemyBusy(g.npc)
	}
	if wait := c.tile; wait != nil {
		if !wait.valid(w, e) || e.busy() || e.window != nil || e.fight != nil {
			return false
		}
		if wait.detour {
			// Every search covers the whole blocked area, so look once a second.
			if w.now().Before(wait.nextSearch) {
				return false
			}
			wait.nextSearch = w.now().Add(time.Second)
		} else if occupied, eligible := w.assistWalkOccupancy(e, wait.goal); !eligible || occupied {
			return false
		}
		if len(w.searchAIResidentPath(e, e.x, e.y, wait.goal, 0)) == 0 {
			return false
		}
		e.assist.releasedTile = wait
		return true
	}
	if (c.free || c.bag > 0 || c.lineup != nil) && (e.busy() || e.isFollower() || e.window != nil || w.battleScreenOpen(e)) {
		return false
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
	from       assistRoutePoint
	goal       aiWaypoint
	until      time.Time
	seconds    int  // offered when this wait began, for the notice
	detour     bool // players close every way to the goal, not only its tile
	nextSearch time.Time
	nextCheck  time.Time // looks for obstacles that players leaving cannot clear
	script     string    // with step, the training step that is blocked
	step       int
}

func (wait *assistTileWait) valid(w *World, e *entity) bool {
	return w.now().Before(wait.until) && e.party == nil && wait.from == (assistRoutePoint{e.floor, e.x, e.y})
}

// Inspect ordinary steps and the expected public map exit only. An
// automatic resume still executes the original step, including its warp.
func (w *World) assistWalkOccupancy(e *entity, goal aiWaypoint) (occupied, eligible bool) {
	wp, portal := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !w.game.Tiles.Walkable(w.game.Floors[e.floor], goal.x, goal.y) || portal != (goal.exitFloor > 0) || portal && (wp.Free != "" || wp.ToFloor != goal.exitFloor || w.assistTimedExit(e.floor, goal.x, goal.y)) || w.blockedByGround(e.floor, goal.x, goal.y) {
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

// assistPlayerAt reports another player on an ordinary tile, whoever else
// stands there. Entering a warp moves on to another map, so those do not count.
func (w *World) assistPlayerAt(e *entity, x, y int) bool {
	if _, portal := w.game.WarpAt(e.floor, x, y); portal {
		return false
	}
	for _, o := range w.floors[e.floor] {
		if o != e && o.kind == "player" && o.x == x && o.y == y && !o.hidden() {
			return true
		}
	}
	return false
}

// assistTimedExit reports a warp that only opens for part of the game day.
func (w *World) assistTimedExit(floor, x, y int) bool {
	wp, ok := w.game.WarpAt(floor, x, y)
	return ok && (wp.Period == "M" || wp.Period == "A" || wp.Period == "N")
}

// waitForAssistTile reports whether it paused the walk. A walk that still has
// a path only checks the goal tile. A route to a timed exit does not wait for
// players to clear the way, since the exit may be or become shut meanwhile.
func (w *World) waitForAssistTile(e *entity, task *playerAssistTask, route activities.Route, goal aiWaypoint) bool {
	if w.waitForAssistGoal(e, task, route, goal) {
		return true
	}
	if len(task.path) > 0 || w.assistTimedExit(e.floor, goal.x, goal.y) || w.assistTimedExit(route.Floor, route.At[0], route.At[1]) {
		return false
	}
	return w.waitForAssistPath(e, task, goal)
}

func (w *World) waitForAssistGoal(e *entity, task *playerAssistTask, route activities.Route, goal aiWaypoint) bool {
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
	w.pauseForAssistTile(e, task, assistReasonOccupied, fmt.Sprintf("目标格 (%d,%d) 有人", goal.x, goal.y), goal, false)
	return true
}

// pauseForAssistTile waits up to 30 seconds for the way to clear. A walk
// released before taking a step keeps its first deadline, so players who
// step aside and back cannot hold the same step open forever.
func (w *World) pauseForAssistTile(e *entity, task *playerAssistTask, kind assistTaskReason, blocked string, goal aiWaypoint, detour bool) {
	now := w.now()
	wait := &assistTileWait{from: assistRoutePoint{e.floor, e.x, e.y}, goal: goal, until: now.Add(30 * time.Second), detour: detour, nextCheck: now.Add(time.Second)}
	if detour {
		wait.nextSearch = now.Add(time.Second)
	}
	if t := task.training; t != nil {
		wait.script, wait.step = playerTrainingID(t.destination), t.step
	}
	last := e.assist.releasedTile
	e.assist.releasedTile = nil
	if last != nil && last.from == wait.from && last.script == wait.script && last.step == wait.step {
		wait.until = last.until
	}
	if !now.Before(wait.until) {
		w.pausePlayerAssistTaskFor(e, kind, blocked+"，等候已结束，请核对位置后手动继续")
		return
	}
	wait.seconds = int((wait.until.Sub(now) + time.Second - 1) / time.Second)
	w.pausePlayerAssistUntil(e, kind, fmt.Sprintf("%s，最多等待 %d 秒", blocked, wait.seconds), assistResumeCondition{tile: wait})
}

// waitForAssistPath waits when only players standing in the way close every
// path to the goal. Terrain, ground objects and NPCs do not move aside, so
// those still hand control back at once.
func (w *World) waitForAssistPath(e *entity, task *playerAssistTask, goal aiWaypoint) bool {
	if !humanAssistWalk(e, task) || task.training == nil || goal.reached(e.x, e.y) {
		return false
	}
	if !w.assistWayOpen(e, goal) {
		return false
	}
	w.pauseForAssistTile(e, task, assistReasonPath, fmt.Sprintf("通往 (%d,%d) 的路被其他人挡住", goal.x, goal.y), goal, true)
	return true
}

// assistWayOpen reports whether a path to the goal remains once every other
// player has stepped aside.
func (w *World) assistWayOpen(e *entity, goal aiWaypoint) bool {
	fixed := map[[2]int]bool{}
	for _, o := range w.floors[e.floor] {
		if o != e && o.kind != "player" && o.kind != "item" && o.kind != "gold" && !o.hidden() && !o.isAIActorPet() && (!o.passableVillager() || goal.reached(o.x, o.y)) {
			fixed[[2]int{o.x, o.y}] = true
		}
	}
	open := func(x, y int) bool { return !fixed[[2]int{x, y}] && !w.blockedByGround(e.floor, x, y) }
	return len(w.findAIPathWithin(e, e.x, e.y, goal, 0, false, nil, open)) != 0
}

// endShutAssistWait hands control back when something other than a player has
// come to close the way during the wait. It searches the whole blocked area,
// so it looks once a second. Clearing the obstacle does not restart the walk.
func (w *World) endShutAssistWait(e *entity, task *playerAssistTask) bool {
	wait := task.resume.tile
	if task.state != "paused" || wait == nil || w.now().Before(wait.nextCheck) {
		return false
	}
	wait.nextCheck = w.now().Add(time.Second)
	if w.assistWayOpen(e, wait.goal) {
		return false
	}
	task.resume = assistResumeCondition{}
	if task.reason != assistReasonPath { // now a path problem, which offers script help
		task.reason = assistReasonPath
		w.noteAssistHelpPause(e, task)
	}
	task.sendStatus(e, "paused", fmt.Sprintf("通往 (%d,%d) 的路有障碍，可手动绕过障碍后继续", wait.goal.x, wait.goal.y), true)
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

// Field assistance may heal the selected pets but may not choose a new
// roster for a suspended script, including while its supply order is active.
func (e *entity) assistOwnsLineup() bool {
	t := e.assistTask
	if t == nil {
		return false
	}
	return e.trainingPets() || t.practice.selected != nil || t.fishPractice != nil || t.mm != nil || t.mmParent != nil ||
		t.resume.lineup != nil || t.after != nil && (t.after.caveFill != nil || t.after.resume != nil && t.after.resume.gapLineup != nil)
}

func (w *World) routePetCanRecover(e *entity, route *activities.NativeRoute) bool {
	return w.residentBattlePetAvailable(e, e.pets.Battle) &&
		w.residentRoutePetQualified(e, route, w.petAt(e, e.pets.Battle))
}

// Only HP is repairable in place. The normal care tick uses the higher
// threshold for this pause alone and respects each role's saved settings.
func (w *World) pauseForRoutePet(e *entity, route *activities.NativeRoute, reason assistTaskReason) {
	c := assistResumeCondition{petRoute: route}
	if reason == assistReasonPetHP && w.routePetCanRecover(e, route) {
		c.petHP = 75
	}
	w.pausePlayerAssistUntil(e, reason, "请准备符合这条路线等级、忠诚和体力要求的出战宠物", c)
}

// Check before the next route action too, including a paid crossing or a
// paced walk between actor ticks. A stronger substitute cannot finish a goal.
func (w *World) interruptChangedLineup(e *entity, task *playerAssistTask) bool {
	if after := task.after; after != nil && after.resume != nil && w.gapLineupChanged(e, after.resume) {
		w.finishPlayerAssistTask(e, "stopped", "补给期间阵容已变化，停止补给并交回原任务")
		return true
	}
	t := task.training
	if t == nil || t.goal == nil || t.goal.trainee == nil || w.petAt(e, e.pets.Battle) == t.goal.trainee {
		return false
	}
	w.pausePlayerAssistTaskFor(e, assistReasonPetRequired, "练宠目标已变化，请恢复原战宠后继续")
	return true
}
