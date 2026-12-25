package world

import (
	"crypto/sha256"
	"time"

	"sa/server/internal/proto"
)

// A restart may recover a resident's goal, never a pending purchase,
// an in-flight battle, a paid quest or a player's consent. Match the save
// exactly. Once loaded, ongoing identity checks use the actual pet objects.
type trioResume struct {
	Pets                [32]byte `json:"pets"`
	Character           int64    `json:"character"`
	Floor, Level, Trans int
	Until               time.Time
}

func (w *World) freeForPairTraining(e *entity, id string) bool {
	r := e.aiActor.resident
	return !e.aiActor.retiring && !e.aiActor.sparring && e.aiActor.owner == nil &&
		e.party == nil && !residentHasFreight(e) && e.bus == nil && r.scriptCheckpoint == nil && r.script == nil &&
		r.trainingRoute == nil && !r.returning && r.nativeRouteID == "" && r.practicePet == nil && r.abuPracticePet == nil &&
		r.intent.heroDeparture == nil && r.intent.heroFeather == nil && w.residentTripCommitment(e) == "" &&
		!w.residentWorkResumePending(e) && !w.residentWorkBlocked(e, residentBid{Goal: "pet", Script: id})
}

func (w *World) trainingResume(e *entity, pets string) *trioResume {
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil {
		return r.trio
	}
	if run.id != trioTrainingID || run.entity != e || e.assistTask != run.task || run.task == nil || run.task.after != nil || !w.freeForPairTraining(e, trioTrainingID) {
		return nil
	}
	t := e.soloTraining()
	if t == nil || t.goal != nil || t.hub != nil || len(t.chain) != 0 || run.task.resumed != nil ||
		run.transferObjective != "" || run.afterSupply != nil || !t.destination.trio || t.destination.stage != 0 || t.pairDown || t.pair != w.selectedTrainingPair(e) || w.trainingLevel(e, t.destination) >= MaxLevel {
		return nil
	}
	return &trioResume{Pets: sha256.Sum256([]byte(pets)), Character: e.char.ID, Floor: e.floor, Level: e.char.Level, Trans: e.char.Trans, Until: w.now().Add(24 * time.Hour)}
}

func (w *World) resumeTrio(e *entity) bool {
	if !isResident(e) {
		return false
	}
	r := e.aiActor.resident
	cp := r.trio
	r.trio = nil
	if cp == nil || !w.now().Before(cp.Until) || cp.Character != e.char.ID || cp.Floor != e.floor || cp.Level != e.char.Level || cp.Trans != e.char.Trans ||
		cp.Pets != sha256.Sum256([]byte(e.pets.String())) ||
		!w.freeForPairTraining(e, trioTrainingID) || r.sharedAssist != nil || e.assistTask != nil || e.busy() ||
		w.aiActors == nil || !w.aiActors.expeditions || !w.aiActors.adaptiveTraining {
		return false
	}
	return w.startResidentSharedGoalWithTravel(e, proto.AssistTaskControl{ID: trioTrainingID}, "续练人物与双宠", nil, false)
}
