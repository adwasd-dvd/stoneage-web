package world

import (
	"fmt"
	"time"
)

// A resident that keeps riding the training transport to one stop without
// fighting there (recalled on landing, bag full on arrival, turned back by a
// danger check) backs off that stop instead of riding again every few seconds
// (#681). The limit counts consecutive rides to the same stop with no
// encounter battle on its floor; each further miss doubles the wait, so a
// resident that never fights there rides at most five times an hour. The count
// is kept per stop: riding elsewhere in between neither clears nor shortens a
// stop's backoff.
const (
	residentTrainingRideMissLimit  = 3
	residentTrainingRideBackoff    = 10 * time.Minute
	residentTrainingRideBackoffMax = 40 * time.Minute
)

type residentTrainingRide struct {
	last  string // stop of the latest ride; battles on its floor count for it
	stops map[string]*residentTrainingRideStop
}

type residentTrainingRideStop struct {
	floor  int
	at     time.Time // latest ride to this stop
	fought bool      // an encounter battle on floor after that ride
	misses int       // earlier consecutive rides to this stop without a battle
	noted  bool      // the current backoff is already in the history
}

func (s *residentTrainingRideStop) backoff() time.Duration {
	streak := s.misses + 1
	if s.fought || streak < residentTrainingRideMissLimit {
		return 0
	}
	return min(residentTrainingRideBackoffMax, residentTrainingRideBackoff<<min(streak-residentTrainingRideMissLimit, 2))
}

// residentTrainingRideBlocked reports whether the resident must not board the
// training transport to stop now: it is already on that floor, or its recent
// rides there kept failing and the backoff has not run out.
func (w *World) residentTrainingRideBlocked(e *entity, stop trainingTransportStop) bool {
	if e.floor == stop.floor {
		return true
	}
	s := e.aiActor.resident.trainingRide.stops[stop.name]
	if s == nil {
		return false
	}
	wait := s.backoff()
	if wait == 0 || !w.now().Before(s.at.Add(wait)) {
		return false
	}
	if !s.noted {
		s.noted = true
		w.recordAIProfile(e.aiActor, "练级传送", fmt.Sprintf("连续 %d 次搭乘练级传送前往%s都没在那里打上仗，%d 分钟内先不去",
			s.misses+1, stop.name, int(wait/time.Minute)))
	}
	return true
}

func (w *World) noteResidentTrainingRide(e *entity, stop trainingTransportStop) {
	ride := &e.aiActor.resident.trainingRide
	if ride.stops == nil {
		ride.stops = make(map[string]*residentTrainingRideStop)
	}
	s := ride.stops[stop.name]
	if s == nil {
		s = &residentTrainingRideStop{}
		ride.stops[stop.name] = s
	} else if s.fought {
		s.misses = 0
	} else {
		s.misses++
	}
	s.floor, s.at, s.fought, s.noted = stop.floor, w.now(), false, false
	ride.last = stop.name
}

// noteResidentTrainingRideBattle marks an encounter battle on the floor a
// resident last rode the training transport to. It counts only for that
// latest stop.
func noteResidentTrainingRideBattle(members []*entity) {
	for _, m := range members {
		if m.aiActor == nil || m.aiActor.resident == nil {
			continue
		}
		ride := &m.aiActor.resident.trainingRide
		if s := ride.stops[ride.last]; s != nil && s.floor == m.floor {
			s.fought = true
		}
	}
}

// Only defer the optional "return home to look for work" decision. A ride
// does not authorize fighting or suspend ordinary healing and safety checks.
func (w *World) residentAwaitingFirstEncounter(e *entity) bool {
	ride := &e.aiActor.resident.trainingRide
	last := ride.stops[ride.last]
	if last == nil || last.fought || last.floor != e.floor || w.game.Battle == nil || w.Rules.EncounterRate <= 0 {
		return false
	}
	age := w.now().Sub(last.at)
	if age < 0 || age >= 30*time.Second {
		return false
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.ProbMax <= 0 {
		return false
	}
	for _, stop := range trainingTransportStops {
		if stop.name == ride.last && stop.floor == e.floor && stop.encounter == area.Index {
			return true
		}
	}
	return false
}
