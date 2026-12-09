package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

// assistPauseKind says why the shared assist executor paused, so a caller —
// the human panel or a resident planner — can tell a pause that clears by
// itself from one that needs a decision (#532).
type assistPauseKind string

const (
	// Needs a person or a planner: NPC handling, changed routes, shops, items.
	assistPauseManual assistPauseKind = "manual"
	// The player paused the script or took over movement. Never auto-resumes.
	assistPauseUser assistPauseKind = "user"
	// Spending a feather, ticket or gold waits for an explicit confirmation.
	assistPauseConfirm assistPauseKind = "confirm"
	// The task battle was lost or fled.
	assistPauseDefeat assistPauseKind = "defeat"
	// The next waypoint cannot be reached from here.
	assistPauseUnreachable assistPauseKind = "unreachable"
	// Recoverable: these carry a resume condition and continue by themselves.
	assistPauseCharHP   assistPauseKind = "char_hp"
	assistPausePetHP    assistPauseKind = "pet_hp"
	assistPauseRideHP   assistPauseKind = "ride_hp"
	assistPausePetReady assistPauseKind = "pet_ready"
	assistPauseBusy     assistPauseKind = "busy"
)

// assistPause is the structured state of a paused task.
type assistPause struct {
	kind   assistPauseKind
	reason string
	resume assistResumeCondition
}

// assistResumeCondition is what has to hold before a paused task continues
// on its own. A zero condition means the pause waits for a decision.
type assistResumeCondition struct {
	charHP, petHP, rideHP int // minimum percent of max HP
	free                  bool
	petRoute              *activities.NativeRoute // battle pet must meet this route again
}

func (c assistResumeCondition) auto() bool {
	return c.charHP > 0 || c.petHP > 0 || c.rideHP > 0 || c.free || c.petRoute != nil
}

func (c assistResumeCondition) describe() string {
	var parts []string
	if c.charHP > 0 {
		parts = append(parts, fmt.Sprintf("人物体力 ≥ %d%%", c.charHP))
	}
	if c.petHP > 0 {
		parts = append(parts, fmt.Sprintf("战宠体力 ≥ %d%%", c.petHP))
	}
	if c.rideHP > 0 {
		parts = append(parts, fmt.Sprintf("乘骑宠物体力 ≥ %d%%", c.rideHP))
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

func (w *World) assistResumeMet(e *entity, c assistResumeCondition) bool {
	if !c.auto() {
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
		return task.pause, true
	}
	return assistPause{}, false
}
