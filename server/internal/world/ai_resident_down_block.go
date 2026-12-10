package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/data"
)

// A resident that keeps going down at the same place must not just heal and
// go back (#523, #315): a Lv.53 resident fresh on Jiru Island went down there
// 14 times in a row, healing at the Danna clinic in between. Danger reports
// did not stop it: losses on the way have no practice area, and the clinic
// resets the defeat count. Character downs are therefore counted per
// encounter area, and per native route destination when the down happened
// on the route; enough of them within the window block the area for the
// resident for a cooldown. Spot choice, native routes, the decision point's
// diagnosis and its danger retry all respect the block, so the resident has
// to choose something else: a lower-tier spot, its pet or gear, or a party.
const (
	residentDownBlockCount    = 3
	residentDownBlockWindow   = 2 * time.Hour
	residentDownBlockCooldown = 2 * time.Hour
	residentDownBlockReason   = "近两小时在此倒下多次，暂停前往，先换地方或补强"
)

// A careful retry of a stale danger report is a probe: in the #570 replay
// one sent a resident that had idled in its village all hour in the control
// arm to Jiru Island, where it went down 11 times. A character down on the
// retry trip closes the retried area at once. The probe lives only as long
// as the retry decision and its trip: once the decision ends, the resident
// takes up something else, or it heads for another place, a later down is
// an ordinary one.
const residentDangerRetryProbe = 30 * time.Minute

type residentRetryProbe struct {
	area, floor    int
	started, until time.Time
	// clinic is the resident's clinic flag when the retry started: only a
	// clinic visit after that ends the probe.
	clinic bool
}

type residentDownGuard struct {
	downs   map[int][]time.Time // encounter area -> recent character downs
	blocked map[int]time.Time   // encounter area -> blocked until
	probe   *residentRetryProbe // the running danger retry, if any
}

func (g *residentDownGuard) startRetry(r *aiResident, area, floor int, now time.Time) {
	g.probe = &residentRetryProbe{area: area, floor: floor, started: now, until: now.Add(residentDangerRetryProbe), clinic: r.clinicVisited}
}

// endProbeOnRetreat ends the probe once the resident turns back to resupply
// or retreats (Codex on 8944278aa): the leftover training target still
// points at the retried area, but the trip is over, and later downs count
// under the normal rule against where they happened.
func (g *residentDownGuard) endProbeOnRetreat(r *aiResident) {
	if g.probe != nil && (r.returning || r.clinicVisited && !g.probe.clinic) {
		g.probe = nil
	}
}

// residentRetryProbeTrip reports that a down at area happened on the running
// retry's trip: the retry is still the active decision, and the resident
// went down in the retried area, is walking to a spot in it, or is on a
// native route to it.
func (w *World) residentRetryProbeTrip(e *entity, area *data.EncountArea) bool {
	r := e.aiActor.resident
	r.downGuard.endProbeOnRetreat(r)
	probe := r.downGuard.probe
	if probe == nil || !w.now().Before(probe.until) {
		return false
	}
	active := r.decision.active
	if active == nil || active.kind != residentOptionRetrySpot || !active.at.Equal(probe.started) {
		return false
	}
	if area != nil && area.Index == probe.area {
		return true
	}
	if route := residentNativeRouteByID(r.nativeRouteID); route != nil {
		return route.Destination.Encounter == probe.area
	}
	t := &r.training
	if t.replacementFloor != probe.floor || e.floor != probe.floor || w.game.Battle == nil {
		return false
	}
	target := w.game.Battle.AreaAt(probe.floor, t.replacement.x, t.replacement.y)
	return target != nil && target.Index == probe.area
}

// noteResidentCharacterDown records a character down at an area, and at the
// destination of the native route the resident was on.
func (w *World) noteResidentCharacterDown(e *entity, area *data.EncountArea) {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	areas := []int{}
	if area != nil {
		areas = append(areas, area.Index)
	}
	if route := residentNativeRouteByID(r.nativeRouteID); route != nil && (area == nil || route.Destination.Encounter != area.Index) {
		areas = append(areas, route.Destination.Encounter)
	}
	now := w.now()
	g := &r.downGuard
	if g.downs == nil {
		g.downs, g.blocked = make(map[int][]time.Time), make(map[int]time.Time)
	}
	// Only the retried area closes after one down on the retry trip; the
	// probe ends at the first down either way.
	probeArea := 0
	if g.probe != nil {
		if w.residentRetryProbeTrip(e, area) {
			probeArea = g.probe.area
			if !slices.Contains(areas, probeArea) {
				areas = append(areas, probeArea)
			}
		}
		g.probe = nil
	}
	for _, index := range areas {
		need := residentDownBlockCount
		if index == probeArea {
			need = 1
		}
		kept := g.downs[index][:0]
		for _, at := range g.downs[index] {
			if now.Sub(at) < residentDownBlockWindow {
				kept = append(kept, at)
			}
		}
		kept = append(kept, now)
		g.downs[index] = kept
		if len(kept) < need || now.Before(g.blocked[index]) {
			continue
		}
		g.blocked[index] = now.Add(residentDownBlockCooldown)
		g.downs[index] = nil
		if w.aiActors != nil {
			w.aiActors.decisions.DownBlocks++
		}
		r.training.assigned = false
		r.nativeRouteID, r.trainingRoute = "", nil
		name := fmt.Sprintf("%s遇敌区 %d", w.floorName(e.floor), index)
		if a := w.residentEncounterArea(index); a != nil {
			name = fmt.Sprintf("%s遇敌区 %d", w.floorName(a.Floor), index)
		}
		if need == 1 {
			w.recordAIProfile(e.aiActor, "连续倒下", fmt.Sprintf("%s · 谨慎重试时倒下，%d 小时内不再前往，改选低一档、补强宠物装备或组队",
				name, int(residentDownBlockCooldown.Hours())))
			continue
		}
		w.recordAIProfile(e.aiActor, "连续倒下", fmt.Sprintf("%s · %d 小时内倒下 %d 次，%d 小时内不再前往，改选低一档、补强宠物装备或组队",
			name, int(residentDownBlockWindow.Hours()), len(kept), int(residentDownBlockCooldown.Hours())))
	}
}

// residentDownBlocked reports that repeated downs closed an area for now.
func (w *World) residentDownBlocked(e *entity, area int) bool {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	return w.now().Before(e.aiActor.resident.downGuard.blocked[area])
}

func (w *World) residentEncounterArea(index int) *data.EncountArea {
	if w.game.Battle == nil {
		return nil
	}
	for i := range w.game.Battle.Areas {
		if w.game.Battle.Areas[i].Index == index {
			return &w.game.Battle.Areas[i]
		}
	}
	return nil
}

// residentPathCrossesDownBlock reports a walk from (x, y) along path that
// passes through an area closed by repeated downs. A spot that is itself
// allowed but lies behind the closed area is no escape: in the replay of
// #570 a resident blocked on Jiru Island's east field kept walking from the
// Danna exit through it to the next field west and went down on the way.
func (w *World) residentPathCrossesDownBlock(e *entity, x, y int, path []int) bool {
	if e.aiActor == nil || e.aiActor.resident == nil || w.game.Battle == nil {
		return false
	}
	now, active := w.now(), false
	for _, until := range e.aiActor.resident.downGuard.blocked {
		active = active || now.Before(until)
	}
	if !active {
		return false
	}
	for _, dir := range path {
		x, y = x+MOVE[dir][0], y+MOVE[dir][1]
		if area := w.game.Battle.AreaAt(e.floor, x, y); area != nil && w.residentDownBlocked(e, area.Index) {
			return true
		}
	}
	return false
}

// residentPathReaches is the one check for a training target on the current
// map: the resident stands on it, or finds a walk there within maxSteps that
// does not cross an area closed by repeated downs. Spot search, the decision
// point's candidates and their execution all use it.
func (w *World) residentPathReaches(e *entity, goal aiWaypoint, maxSteps int) bool {
	if goal.reached(e.x, e.y) {
		return true
	}
	path := w.searchAIResidentPath(e, e.x, e.y, goal, maxSteps)
	return len(path) != 0 && !w.residentPathCrossesDownBlock(e, e.x, e.y, path)
}
