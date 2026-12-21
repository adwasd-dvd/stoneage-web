package world

import "time"

// Residents read 练级情报 as candidate inputs (#525 step 4). A post only
// adjusts the estimate for a spot the resident has not measured itself; the
// spot or route still has to pass every rule gate (level, pet, safety,
// path, fees, the resident's own avoid records) before anyone goes there.
// When a resident then trains at a spot a post pointed to, its own result is
// recorded on that post as an adoption.

// residentBBSAdoptWindow is how long a post stays linked to a resident's
// choice; a measurement after that is no longer attributed to the post.
const residentBBSAdoptWindow = 90 * time.Minute

// residentBBSCandidate is one choice made from a post, with the context it
// was made in. Only a window measured in that same context is attributed.
//
// An entry stays as a closed tombstone after it is settled, dropped or
// expired, so a route that keeps running on the same post cannot register
// it again and win a fresh window. Tombstones are pruned once the post can
// no longer be read (residentBBSFresh), which bounds the map.
// residentBBSCandidateKey keeps one entry per post and spot, so a later
// choice of another post for the same area cannot overwrite a closed one.
type residentBBSCandidateKey struct{ floor, area, post int }

type residentBBSCandidate struct {
	post         int
	at           time.Time // first actual execution; never refreshed
	level, party int
	closed       bool
}

func (w *World) residentBBSPartySize(e *entity) int {
	if e.isLeader() {
		return len(w.battleMembers(e))
	}
	return 1
}

// residentBBSEstimate returns the rule score per minute a fresh, comparable
// post reports for one encounter area, bounded like a resident's own sample.
func (w *World) residentBBSEstimate(e *entity, floor, area int) (float64, int, bool) {
	post, ok := w.residentBBSTrainingIntel(e, floor, area)
	if !ok || post.disputedTrainingGain(e.aiActor.key) {
		return 0, 0, false
	}
	return min(6, max(-5, post.Training.Score)), post.ID, true
}

// markResidentBBSCandidate notes that e acted on a post for floor/area. Call
// it when the choice is first executed; repeated calls for the same post,
// before or after its window ran out, keep the original entry, so retries
// and continued scheduling cannot extend the attribution window.
func (w *World) markResidentBBSCandidate(e *entity, floor, area, post int) {
	if post <= 0 || e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r, now := e.aiActor.resident, w.now()
	if r.bbsCandidates == nil {
		r.bbsCandidates = make(map[residentBBSCandidateKey]residentBBSCandidate)
	}
	key := residentBBSCandidateKey{floor, area, post}
	if _, ok := r.bbsCandidates[key]; ok {
		return // checked before any pruning: this post already has its entry
	}
	for other, c := range r.bbsCandidates {
		switch {
		case now.Sub(c.at) >= residentBBSFresh:
			delete(r.bbsCandidates, other)
		case other.floor == floor && other.area == area && !c.closed:
			// A different post now drives this area; the earlier one is
			// closed for good, so switching back cannot reopen it.
			c.closed = true
			r.bbsCandidates[other] = c
		}
	}
	r.bbsCandidates[key] = residentBBSCandidate{post: post, at: now, level: e.char.Level, party: w.residentBBSPartySize(e)}
}

// adoptResidentBBSTraining records the first usable window a resident
// trained at a spot it chose from a post.
func (w *World) adoptResidentBBSTraining(e *entity, window residentBBSWindow) {
	if !w.residentBBSEnabled() || e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	var key residentBBSCandidateKey
	var c residentBBSCandidate
	found := false
	for k, candidate := range r.bbsCandidates {
		if k.floor == window.floor && k.area == window.area && !candidate.closed {
			key, c, found = k, candidate, true // at most one open entry per area
			break
		}
	}
	if !found {
		return
	}
	if w.now().Sub(c.at) >= residentBBSAdoptWindow {
		c.closed = true
		r.bbsCandidates[key] = c
		return
	}
	if window.party == 0 || window.baseXP <= 0 || window.battles <= 0 || !window.unsafe && window.minutes < 1 {
		return // no single measured spot yet, not even for a failure; wait
	}
	c.closed = true
	r.bbsCandidates[key] = c
	if window.party != c.party || abs(window.level-c.level) >= 3 {
		return // the party or level changed since the choice; not this post's result
	}
	w.recordResidentBBSAdoption(e, c.post, window)
}

// A missing or incompatible baseline is unknown, not a measured loss.
// Actual nonpositive results still discourage paying for the same trip.
func (s residentTrainingSample) usableRouteScore(pace int) bool {
	return s.Score <= 0 || (s.Base != nil && s.Base.Pace > 0 && s.Base.Pace == pace)
}

func (w *World) residentOwnRouteSample(e *entity, sample residentTrainingSample, now time.Time) bool {
	return sample.usableRouteScore(w.residentIdleSpeed(now)) && now.Before(sample.Until) && abs(sample.Level-e.char.Level) < 3 && sample.Team == (e.party != nil)
}

// noteResidentBBSRouteChoice links an executed native route to the post that
// informed its utility, if the resident had no fresh sample of its own.
func (w *World) noteResidentBBSRouteChoice(e *entity, d residentTrainingDestination) {
	floor, area := d.script.Destination.Floor, d.script.Destination.Encounter
	if _, post, ok := w.residentBBSEstimate(e, floor, area); ok &&
		!w.residentOwnRouteSample(e, e.aiActor.resident.training.known[area], w.now()) {
		w.markResidentBBSCandidate(e, floor, area, post)
	}
}
