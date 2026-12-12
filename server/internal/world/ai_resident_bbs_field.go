package world

import (
	"slices"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// Field runs (#651). Most resident battles happen outside formal training
// windows: on the way to a job, while gathering, or on a delivery route.
// Consecutive field battles in one encounter area at one party size and
// pace form a run, timed from the first battle's start to the last one's
// end, so walking between encounters counts as it does in a window. A run
// that reaches residentBBSFieldRunMax, or ends because the next battle is
// elsewhere or too late, is folded into the forum tally for that spot like
// a training window. A run shorter than a minute does not count.
const (
	residentBBSFieldGap    = 3 * time.Minute // a later battle starts a new run
	residentBBSFieldRunMax = 5 * time.Minute // fold a long run as one sample
)

// residentBBSFieldStart is what the leader saw when a field battle began.
type residentBBSFieldStart struct {
	room              int // battleRoom.no
	floor, area, x, y int
	party             int
	fast              bool
	monsters          []string
}

type residentBBSFieldRun struct {
	key      residentBBSSpotKey
	x, y     int
	fast     bool
	level    int
	start    time.Time
	last     time.Time
	xp       float64
	petDowns int
	score    residentTrainingScore
	monsters []string
}

// observeResidentBBSFieldBattle notes a field encounter that began outside
// a training window. Only the leader observes, as for windows.
func (w *World) observeResidentBBSFieldBattle(e *entity, area int, enemies []*battle.Fighter) {
	if !w.residentBBSEnabled() || e.aiActor == nil || e.aiActor.resident == nil || e.fight == nil {
		return
	}
	start := residentBBSFieldStart{room: e.fight.room.no, floor: e.floor, area: area, x: e.x, y: e.y,
		party: len(e.fight.room.members), fast: w.residentIdleSpeed(w.now()) > 1}
	for _, enemy := range enemies {
		if len(start.monsters) >= 3 {
			break
		}
		if enemy.Name != "" && !slices.Contains(start.monsters, enemy.Name) {
			start.monsters = append(start.monsters, enemy.Name)
		}
	}
	e.aiActor.resident.bbsFieldStart = start
}

// noteResidentBBSFieldBattle folds a finished field battle into the
// resident's current field run.
func (w *World) noteResidentBBSFieldBattle(e *entity, room *battleRoom, res *proto.BattleEnd, levelBefore int, dead bool, petDowns int) {
	if !w.residentBBSEnabled() || e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	start := r.bbsFieldStart
	r.bbsFieldStart = residentBBSFieldStart{}
	if start.room == 0 || start.room != room.no || room.npc != nil || room.onEnd != nil || room.pvp {
		return
	}
	if dead || res.Result == "lose" {
		r.bbsField = nil
		w.noteResidentBBSTraining(e, residentBBSWindow{floor: start.floor, area: start.area, unsafe: true, field: true})
		return
	}
	now := w.now()
	key := residentBBSSpotKey{floor: start.floor, area: start.area, party: start.party, band: levelBefore / residentBBSLevelBand}
	run := r.bbsField
	if run != nil && (run.key != key || run.fast != start.fast || room.started.Sub(run.last) > residentBBSFieldGap) {
		w.foldResidentBBSFieldRun(e)
		run = nil
	}
	if run == nil {
		run = &residentBBSFieldRun{key: key, x: start.x, y: start.y, fast: start.fast, level: levelBefore, start: room.started,
			score: residentTrainingScore{Stage: w.residentCareer(e).Name}}
		r.bbsField = run
	}
	run.last = now
	run.xp += float64(res.Exp)
	run.petDowns += petDowns
	run.score.battle(res.Exp, w.game.Battle.NextLevelExp(levelBefore), res.LevelUp, res.Result, dead)
	run.score.PetDowns += petDowns
	for _, pet := range res.Pets {
		run.score.PetLevels += pet.LevelUp
	}
	for _, name := range start.monsters {
		if len(run.monsters) < 3 && !slices.Contains(run.monsters, name) {
			run.monsters = append(run.monsters, name)
		}
	}
	if run.last.Sub(run.start) >= residentBBSFieldRunMax {
		w.foldResidentBBSFieldRun(e)
	}
}

// foldResidentBBSFieldRun ends the current field run and counts it toward
// the forum tally if it measured a rate.
func (w *World) foldResidentBBSFieldRun(e *entity) {
	r := e.aiActor.resident
	run := r.bbsField
	r.bbsField = nil
	if run == nil {
		return
	}
	elapsed := run.last.Sub(run.start)
	score := run.score.settle(elapsed)
	w.noteResidentBBSTraining(e, residentBBSWindow{floor: run.key.floor, area: run.key.area, x: run.x, y: run.y,
		party: run.key.party, level: run.level, xp: run.xp, minutes: elapsed.Minutes(), score: score.PerMinute,
		battles: score.Wins + score.Escapes, petDowns: run.petDowns, field: true, monsters: run.monsters})
}
