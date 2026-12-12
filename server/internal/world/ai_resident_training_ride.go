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
// resident that never fights there rides at most five times an hour.
const (
	residentTrainingRideMissLimit  = 3
	residentTrainingRideBackoff    = 10 * time.Minute
	residentTrainingRideBackoffMax = 40 * time.Minute
)

type residentTrainingRide struct {
	stop   string // name of the last stop ridden to
	floor  int
	at     time.Time
	fought bool // an encounter battle on floor since the ride
	misses int  // earlier consecutive rides to stop without a battle
	noted  bool // the current backoff is already in the history
}

func (ride *residentTrainingRide) backoff() time.Duration {
	streak := ride.misses + 1
	if ride.fought || streak < residentTrainingRideMissLimit {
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
	ride := &e.aiActor.resident.trainingRide
	wait := ride.backoff()
	if ride.stop != stop.name || wait == 0 || !w.now().Before(ride.at.Add(wait)) {
		return false
	}
	if !ride.noted {
		ride.noted = true
		w.recordAIProfile(e.aiActor, "练级传送", fmt.Sprintf("连续 %d 次搭乘练级传送前往%s都没在那里打上仗，%d 分钟内先不去",
			ride.misses+1, stop.name, int(wait/time.Minute)))
	}
	return true
}

func (w *World) noteResidentTrainingRide(e *entity, stop trainingTransportStop) {
	ride := &e.aiActor.resident.trainingRide
	if ride.stop == stop.name && !ride.fought {
		ride.misses++
	} else {
		ride.misses = 0
	}
	*ride = residentTrainingRide{stop: stop.name, floor: stop.floor, at: w.now(), misses: ride.misses}
}

// noteResidentTrainingRideBattle marks an encounter battle on the floor a
// resident last rode the training transport to.
func noteResidentTrainingRideBattle(members []*entity) {
	for _, m := range members {
		if m.aiActor == nil || m.aiActor.resident == nil {
			continue
		}
		if ride := &m.aiActor.resident.trainingRide; ride.stop != "" && ride.floor == m.floor {
			ride.fought = true
		}
	}
}
