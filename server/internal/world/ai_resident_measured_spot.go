package world

import (
	"maps"
	"runtime"
	"strings"
	"time"
)

// Measured-spot diagnostics (#525). A training window only yields a
// measured spot (sample.Spot) when its battles all came from one encounter
// area at one party size and pace. 练级分享, the resident forum and the
// decision point's measured options all depend on such windows, so the
// world status counts, in aggregate, why each settled window did or did not
// produce one.
const (
	spotMeasured     = "measured"
	spotNoBattle     = "no_battle"    // no battle in the window's area
	spotFloorMoved   = "floor_moved"  // settled on another floor; counted in addition
	spotMixedPace    = "mixed_pace"   // idle acceleration changed mid-window
	spotMixedParty   = "mixed_party"  // party size changed mid-window
	spotNoXP         = "no_xp"        // battles in the area earned no XP
	spotNoMonsters   = "no_monsters"  // no named enemy recorded
	spotOutsideArea  = "outside_area" // first battle position is outside the area
	spotShortWindow  = "short_window" // under a minute; counted in addition
	spotDespawned    = "despawned"    // resident left the world mid-window; counted in addition
	spotPaceSplit    = "pace_split"   // window closed early at a pace change; counted in addition
	spotWindowsTotal = "windows"
)

// residentSpotOutcome names why trial would or would not yield a measured
// spot. The spot is judged on the floor where the window's battles were
// fought: a resident who was downed, fled or walked home before the window
// settled still measured that spot. Safety comes from the sample itself
// (losses mark it Avoid and reset the forum tally), not from where the
// resident stands at settle time.
func (w *World) residentSpotOutcome(e *entity, trial *residentTrainingTrial) string {
	switch {
	case trial.spot == nil:
		return spotNoBattle
	case trial.mixedPace:
		return spotMixedPace
	case trial.mixedParty:
		return spotMixedParty
	case trial.spotXP <= 0:
		return spotNoXP
	case len(trial.spot.Monsters) == 0:
		return spotNoMonsters
	}
	if area := w.game.Battle.AreaAt(residentTrialFloor(e, trial), trial.spot.X, trial.spot.Y); area == nil || area.Index != trial.area {
		return spotOutsideArea
	}
	return spotMeasured
}

func (w *World) countResidentSpotOutcome(outcome string, trial *residentTrainingTrial, elapsed time.Duration, settleFloor int) {
	roster := w.aiActors
	if roster == nil {
		return
	}
	if roster.spotDiag == nil {
		roster.spotDiag = make(map[string]uint64)
	}
	roster.spotDiag[spotWindowsTotal]++
	roster.spotDiag[outcome]++
	if elapsed < time.Minute {
		roster.spotDiag[spotShortWindow]++
	}
	if trial.despawned {
		roster.spotDiag[spotDespawned]++
	}
	if trial.floor != 0 && trial.floor != settleFloor {
		roster.spotDiag[spotFloorMoved]++
	}
}

// residentTrialFloor is the floor of the window's encounter area.
func residentTrialFloor(e *entity, trial *residentTrainingTrial) int {
	if trial.floor != 0 {
		return trial.floor
	}
	return e.floor
}

func (roster *aiActorRoster) spotDiagSnapshot() map[string]uint64 {
	if roster == nil || len(roster.spotDiag) == 0 {
		return nil
	}
	return maps.Clone(roster.spotDiag)
}

func (w *World) bumpSpotDiag(key string) {
	if w.aiActors == nil {
		return
	}
	if w.aiActors.spotDiag == nil {
		w.aiActors.spotDiag = make(map[string]uint64)
	}
	w.aiActors.spotDiag[key]++
}

// spotDiagCaller names the function that called the caller, for counting
// which paths close training windows early.
func spotDiagCaller() string {
	pc, _, _, ok := runtime.Caller(2)
	if !ok {
		return "unknown"
	}
	name := runtime.FuncForPC(pc).Name()
	return name[strings.LastIndex(name, ".")+1:]
}

// residentActivity is a stable, finite activity category for aggregate
// diagnostics. Goal labels are display text that may carry pet, player or
// place names, so counters never derive keys from them (#525).
type residentActivity string

const (
	activityAssistTraining residentActivity = "assist_training"
	activityAssistCapture  residentActivity = "assist_capture"
	activityAssistOther    residentActivity = "assist_other"
	activityScript         residentActivity = "script"
	activityNativeRoute    residentActivity = "native_route"
	activityDelivery       residentActivity = "delivery"
	activityForage         residentActivity = "forage"
	activityPetPractice    residentActivity = "pet_practice"
	activityExplore        residentActivity = "explore"
	activityTraining       residentActivity = "training"
	activityTrainingTravel residentActivity = "training_travel"
	activityResupply       residentActivity = "resupply"
	activitySocial         residentActivity = "social"
	activityQuest          residentActivity = "quest"
	activityEconomy        residentActivity = "economy"
	activityOther          residentActivity = "other"
)

// residentIntentActivity maps the planner's intent identifiers (a closed
// vocabulary, see residentIntentName) to activity categories.
var residentIntentActivity = map[string]residentActivity{
	"train": activityTraining, "explore": activityExplore, "rest": activityResupply,
	"supply": activityResupply, "team": activitySocial, "help": activitySocial,
	"quest": activityQuest, "craft": activityEconomy, "market": activityEconomy,
	"build": activityEconomy, "freight": activityDelivery, "forage": activityForage,
	"pet": activityPetPractice, "script": activityScript,
}

// markResidentActivity tags what the resident is doing this step. Step
// functions call it next to the goal label they set; stepAIResident clears
// it at the start of every step.
func markResidentActivity(e *entity, activity residentActivity) {
	if e.aiActor != nil && e.aiActor.resident != nil {
		e.aiActor.resident.activity = activity
	}
}

// residentActivityOf names, from resident state only, what the resident is
// doing. The result is always one of the constants above.
func residentActivityOf(e *entity) residentActivity {
	r := e.aiActor.resident
	switch task := e.assistTask; {
	case task != nil:
		return assistTaskActivity(task)
	case r.script != nil:
		return activityScript
	case r.nativeRouteID != "":
		return activityNativeRoute
	case r.activity != "":
		return r.activity
	case e.aiActor.goal == "train":
		return activityTraining
	case residentHasFreight(e):
		return activityDelivery
	case r.training.assigned:
		return activityTrainingTravel
	}
	if activity, ok := residentIntentActivity[r.intent.Goal]; ok {
		return activity
	}
	return activityOther
}

// assistTaskActivity classifies a shared-executor task by its declared kind.
// Tasks built without one fall back to their fields, capture first, because
// a capture approaches its target with a training destination.
func assistTaskActivity(task *playerAssistTask) residentActivity {
	switch task.kind {
	case assistKindCapture:
		return activityAssistCapture
	case assistKindTraining:
		return activityAssistTraining
	case "":
		switch {
		case task.capture != nil:
			return activityAssistCapture
		case task.training != nil:
			return activityAssistTraining
		}
	}
	return activityAssistOther
}
