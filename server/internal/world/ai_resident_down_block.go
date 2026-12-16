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
// retry trip closes the retried area at once.
//
// The probe is a token created when the retry option starts to execute
// (resident, target area, decision). It is valid only while the resident is
// still doing exactly that retry: the decision is still the active one, it
// is on its way to or in the target area, and nothing else has taken
// control of it. Every step checks the token first, before any other
// controller runs, and the first failed check clears it for good; a down
// checks it again. Only a down while the token is valid is a probe down.
const residentDangerRetryProbe = 30 * time.Minute

// residentRetryProbeStart is how long a retry may take to set off: a
// cross-map retry chooses its native route on a later step.
const residentRetryProbeStart = 5 * time.Minute

type residentRetryProbe struct {
	area, floor    int
	started, until time.Time // started is the decision's start: its identity
	// clinic is the resident's clinic flag when the retry started: only a
	// clinic visit after that ends the probe.
	clinic bool
	// staleFloor and stale are the training target left from before the
	// retry; it is no sign of another target while unchanged.
	staleFloor int
	stale      aiWaypoint
	// The training anchor from before the retry, likewise (Codex blocker 1
	// on 2bff1f683): an unchanged old anchor elsewhere is no reassignment.
	staleAssigned    bool
	staleAnchorFloor int
	staleAnchor      aiWaypoint
	// report is the danger evidence the retry set aside. It is restored
	// when the token ends without the probe succeeding, unless a newer
	// record took its place (Codex blocker 2 on 2bff1f683).
	report    residentTrainingSample
	hasReport bool
	// set off once the route or walk to the target began, by native route
	// when viaRoute; arrived once the resident stood in the target area.
	setOff, viaRoute, arrived bool
}

type residentDownGuard struct {
	downs   map[int][]time.Time // encounter area -> recent character downs
	blocked map[int]time.Time   // encounter area -> blocked until
	// petDowns are recent battle-pet downs per encounter area; petBlocked
	// marks a block that pet downs closed (#610), which the diagnosis names
	// as a pet quality gap rather than a character one.
	petDowns   map[int][]time.Time
	petBlocked map[int]bool
	// floorDowns is the latest own character or battle-pet down per floor,
	// in any wild fight: solo or party, win or loss (#633). The per-area
	// lists above are pruned to their short block windows and cleared by a
	// block, so they cannot say whether the resident went down on a floor
	// within residentDangerReportLifetime.
	floorDowns map[int]time.Time
	probe      *residentRetryProbe // the running danger retry, if any
}

// noteFloorDown records an own down on a floor.
func (g *residentDownGuard) noteFloorDown(floor int, now time.Time) {
	if floor == 0 {
		return
	}
	if g.floorDowns == nil {
		g.floorDowns = make(map[int]time.Time)
	}
	g.floorDowns[floor] = now
}

// residentFreshOwnDownOnFloor reports that this resident's character or
// battle pet went down on the floor within residentDangerReportLifetime
// (#633). In the #633 replay 9 of 36 downs followed an earlier one on the
// same floor: pet downs wrote no danger report, so the floor's other old
// reports still lifted, and a party's support let one resident walk
// straight back to where it had just lost.
func (w *World) residentFreshOwnDownOnFloor(e *entity, floor int) bool {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	at, ok := e.aiActor.resident.downGuard.floorDowns[floor]
	return ok && w.now().Sub(at) < residentDangerReportLifetime
}

func (g *residentDownGuard) startRetry(r *aiResident, area, floor int, now time.Time) {
	t := &r.training
	g.probe = &residentRetryProbe{area: area, floor: floor, started: now, until: now.Add(residentDangerRetryProbe),
		clinic: r.clinicVisited, staleFloor: t.replacementFloor, stale: t.replacement,
		staleAssigned: t.assigned, staleAnchorFloor: t.floor, staleAnchor: t.anchor}
}

// setAsideReport keeps the evidence the retry clears, to restore it if the
// probe does not succeed.
func (g *residentDownGuard) setAsideReport(sample residentTrainingSample) {
	if g.probe != nil {
		g.probe.report, g.probe.hasReport = sample, true
	}
}

// endResidentRetryProbe clears the token. Unless the probe succeeded (the
// window ran out with the resident arrived and no probe down), the danger
// evidence the retry set aside goes back, unless a newer record is there.
func (w *World) endResidentRetryProbe(e *entity, succeeded bool) {
	r := e.aiActor.resident
	probe := r.downGuard.probe
	r.downGuard.probe = nil
	if probe == nil || succeeded || !probe.hasReport {
		return
	}
	current := r.training.known[probe.area]
	if current.UnsafeLoadout != nil || current.UnsafeUntil.After(probe.report.UnsafeUntil) {
		return // a newer record at the same place wins
	}
	current.UnsafeLoadout, current.UnsafeUntil = probe.report.UnsafeLoadout, probe.report.UnsafeUntil
	current.UnsafeLevel, current.UnsafeParty = probe.report.UnsafeLevel, probe.report.UnsafeParty
	if r.training.known == nil {
		r.training.known = make(map[int]residentTrainingSample)
	}
	r.training.known[probe.area] = current
}

// residentRetryProbeBreak names what ended the retry trip, or "" while the
// resident is still on it. Assist travel (public approach guidance on the
// way, such as through Danna) and pet food or an egg feed do not take
// control and are not listed.
func (w *World) residentRetryProbeBreak(e *entity) string {
	p := e.aiActor
	r := p.resident
	probe := r.downGuard.probe
	t := &r.training
	switch active := r.decision.active; {
	case probe == nil:
		return "no retry"
	case !w.now().Before(probe.until):
		return "probe window over"
	case active == nil || active.kind != residentOptionRetrySpot || !active.at.Equal(probe.started):
		return "retry decision ended"
	case r.sharedAssist != nil || e.assistTask != nil:
		return "shared assist"
	case r.script != nil:
		return "script"
	case r.returning:
		return "returning"
	case r.clinicVisited && !probe.clinic:
		return "clinic"
	case e.party != nil:
		return "party"
	}
	if why := w.residentTripCommitment(e); why != "" {
		return why
	}
	// The trip itself, independent of the transient route and target
	// fields: setting off (the route is chosen on a later step), on a
	// native route to the target or a walk to a spot in it, or training
	// inside the target area (arrival zeroes the walk target).
	if route := residentNativeRouteByID(residentRiskRouteID(e)); route != nil {
		if route.Destination.Encounter != probe.area {
			return "route to another target"
		}
		probe.setOff, probe.viaRoute = true, true
		return ""
	}
	bd := w.game.Battle
	if bd == nil {
		return "left the retry trip"
	}
	here := bd.AreaAt(e.floor, e.x, e.y)
	inArea := here != nil && here.Index == probe.area
	if inArea {
		probe.setOff, probe.arrived = true, true
	} else if probe.arrived {
		// Leaving the area ends the trip before any leftover target or
		// anchor in it could keep the token.
		return "left the target area"
	}
	// A new walk target or training anchor elsewhere ends it, in the area too.
	changed := t.replacementFloor != 0 && (t.replacementFloor != probe.staleFloor || t.replacement != probe.stale)
	toTarget := false
	if changed {
		target := bd.AreaAt(t.replacementFloor, t.replacement.x, t.replacement.y)
		if target == nil || target.Index != probe.area {
			return "another target"
		}
		toTarget = true
	}
	if t.assigned && t.floor == probe.floor &&
		(!probe.staleAssigned || t.floor != probe.staleAnchorFloor || t.anchor != probe.staleAnchor) {
		target := bd.AreaAt(t.floor, t.anchor.x, t.anchor.y)
		if target == nil || target.Index != probe.area {
			return "another target" // training reassigned elsewhere on the map
		}
		toTarget = true
	}
	if inArea || toTarget {
		probe.setOff = true
		return ""
	}
	switch {
	case probe.viaRoute && e.floor == probe.floor:
		// The last leg after the native route, before a spot is chosen:
		// alive, but no down is a probe down until it heads for the area.
		return ""
	case probe.setOff:
		return "left the retry trip" // the route ended elsewhere, or the walk target was dropped
	case !w.now().Before(probe.started.Add(residentRetryProbeStart)):
		return "trip did not start"
	}
	return ""
}

// residentRetryDownIsProbe reports that a down while the token is alive is
// physically on the retry trip: on a native route to the target, walking to
// a target or anchor inside the target area, or inside the area itself.
// Before departure, or on the last leg before a spot is chosen, the token
// stays alive but no down is a probe down. Codex on 91d9cad26.
func (w *World) residentRetryDownIsProbe(e *entity, area *data.EncountArea) bool {
	r := e.aiActor.resident
	probe, t, bd := r.downGuard.probe, &r.training, w.game.Battle
	if probe == nil || bd == nil {
		return false
	}
	if route := residentNativeRouteByID(residentRiskRouteID(e)); route != nil {
		return route.Destination.Encounter == probe.area
	}
	if area != nil && area.Index == probe.area {
		return true
	}
	if here := bd.AreaAt(e.floor, e.x, e.y); here != nil && here.Index == probe.area {
		return true
	}
	if e.floor != probe.floor {
		return false
	}
	if t.replacementFloor == probe.floor && (t.replacementFloor != probe.staleFloor || t.replacement != probe.stale) {
		if target := bd.AreaAt(t.replacementFloor, t.replacement.x, t.replacement.y); target != nil && target.Index == probe.area {
			return true
		}
	}
	if t.assigned && t.floor == probe.floor &&
		(!probe.staleAssigned || t.floor != probe.staleAnchorFloor || t.anchor != probe.staleAnchor) {
		if target := bd.AreaAt(t.floor, t.anchor.x, t.anchor.y); target != nil && target.Index == probe.area {
			return true
		}
	}
	return false
}

// checkResidentRetryProbe clears the token once the retry trip is over and
// reports whether it is still valid.
func (w *World) checkResidentRetryProbe(e *entity) bool {
	g := &e.aiActor.resident.downGuard
	if g.probe != nil {
		if why := w.residentRetryProbeBreak(e); why != "" {
			w.endResidentRetryProbe(e, why == "probe window over" && g.probe.arrived)
		}
	}
	return g.probe != nil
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
	if route := residentNativeRouteByID(residentRiskRouteID(e)); route != nil && (area == nil || route.Destination.Encounter != area.Index) {
		areas = append(areas, route.Destination.Encounter)
	}
	now := w.now()
	g := &r.downGuard
	if g.downs == nil {
		g.downs, g.blocked = make(map[int][]time.Time), make(map[int]time.Time)
	}
	// The floor of the down, and that of the route destination it counts
	// against, are fresh own downs (#633).
	if area != nil {
		g.noteFloorDown(area.Floor, now)
	} else {
		g.noteFloorDown(e.floor, now)
	}
	for _, index := range areas {
		if a := w.residentEncounterArea(index); a != nil {
			g.noteFloorDown(a.Floor, now)
		}
	}
	// Only the retried area closes after one down on the retry trip, and
	// that ends the probe. A down that is not on the trip (before it sets
	// off) counts normally and leaves the token alive.
	probeArea := 0
	if w.checkResidentRetryProbe(e) && w.residentRetryDownIsProbe(e, area) {
		probeArea = g.probe.area
		if !slices.Contains(areas, probeArea) {
			areas = append(areas, probeArea)
		}
		w.endResidentRetryProbe(e, false)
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
		delete(g.petBlocked, index)
		if w.aiActors != nil {
			w.aiActors.decisions.DownBlocks++
		}
		r.training.assigned = false
		r.training.replacementFloor = 0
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

// noteResidentPetDown records a battle-pet down in a wild fight at an area
// (#610). In the #601 run 4 replay one resident's pet went down 17 times in
// one session at the Namida undersea before the spot was marked: the older
// pet-loss memory only counts solo wins and clears with any stat upgrade.
// residentPetDownBlockCount downs within residentPetDownBlockWindow close the
// area like character downs do, and the resident leaves it.
//
// Every pet down also marks its floor as a fresh own down, so the floor's
// old danger reports stay in force (#633).
func (w *World) noteResidentPetDown(e *entity, area *data.EncountArea) {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	now := w.now()
	g := &r.downGuard
	if area == nil {
		g.noteFloorDown(e.floor, now)
		return
	}
	g.noteFloorDown(area.Floor, now)
	if g.downs == nil {
		g.downs, g.blocked = make(map[int][]time.Time), make(map[int]time.Time)
	}
	if g.petDowns == nil {
		g.petDowns, g.petBlocked = make(map[int][]time.Time), make(map[int]bool)
	}
	index := area.Index
	kept := g.petDowns[index][:0]
	for _, at := range g.petDowns[index] {
		if now.Sub(at) < residentPetDownBlockWindow {
			kept = append(kept, at)
		}
	}
	kept = append(kept, now)
	g.petDowns[index] = kept
	if len(kept) < residentPetDownBlockCount || now.Before(g.blocked[index]) {
		return
	}
	g.blocked[index] = now.Add(residentDownBlockCooldown)
	g.petBlocked[index] = true
	g.petDowns[index] = nil
	if w.aiActors != nil {
		w.aiActors.decisions.PetDownBlocks++
	}
	r.training.assigned = false
	r.training.replacementFloor = 0
	r.nativeRouteID, r.trainingRoute = "", nil
	r.returning = true
	w.recordAIProfile(e.aiActor, "连续倒下", fmt.Sprintf("%s遇敌区 %d · 战宠 %d 分钟内倒下 %d 次，撤离，%d 小时内不再前往，先换战宠或改去低一档",
		w.floorName(area.Floor), index, int(residentPetDownBlockWindow.Minutes()), len(kept), int(residentDownBlockCooldown.Hours())))
}

// residentPetDownBlocked reports that the area's current block came from
// battle-pet downs.
func (w *World) residentPetDownBlocked(e *entity, area int) bool {
	return w.residentDownBlocked(e, area) && e.aiActor.resident.downGuard.petBlocked[area]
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

// residentTripCommitment identifies work that takes precedence over resuming
// an earlier trip, including appointments before an actual trade starts.
func (w *World) residentTripCommitment(e *entity) string {
	p := e.aiActor
	r := p.resident
	t := &r.training
	switch {
	case r.recruitmentLeader != nil || w.residentRecruitments[e] != nil:
		return "summon or recruitment"
	case r.supportAssembly != nil || r.supportGate != nil:
		return "support assembly"
	case p.meeting != nil || p.commission.Kind == "capture" && p.commission.State == "accepted":
		return "commission"
	case r.brudeHelpTarget != 0:
		return "rendezvous"
	case r.repaymentMeeting != nil:
		return "repayment"
	case residentHasFreight(e) || r.freightWalkHome || r.credit.FreightStake > 0:
		return "freight"
	case r.jiajiaCrystalRetreat != nil:
		return "crystal retreat"
	case t.fordePractice != nil || r.fordeGather != nil || t.abuTrial != nil || r.abuPracticeTarget != 0:
		return "practice"
	}
	return ""
}
