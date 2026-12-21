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
// a training window. Residents on a route often cross an area in under a
// minute; such short runs at one spot are pooled (their battle time only,
// not the time away) until the pool covers a minute, and the pool then
// counts as one sample.
const (
	residentBBSFieldGap    = 3 * time.Minute // a later battle starts a new run
	residentBBSFieldRunMax = 5 * time.Minute // fold a long run as one sample
)

// residentBBSFieldStart is what the leader saw when a field battle began.
type residentBBSFieldStart struct {
	speed             int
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
	yield    residentBBSYield
	petDowns int
	score    residentTrainingScore
	monsters []string
	extra    time.Duration // pooled time of earlier short runs at this spot
}

// observeResidentBBSFieldBattle notes a field encounter that began outside
// a training window. Only the leader observes, as for windows.
func (w *World) observeResidentBBSFieldBattle(e *entity, area int, enemies []*battle.Fighter) {
	if !w.residentBBSEnabled() || e.aiActor == nil || e.aiActor.resident == nil || e.fight == nil {
		return
	}
	speed := w.residentIdleSpeed(w.now())
	start := residentBBSFieldStart{speed: speed, room: e.fight.room.no, floor: e.floor, area: area, x: e.x, y: e.y,
		party: len(e.fight.room.members), fast: speed > 1}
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
func (w *World) noteResidentBBSFieldBattle(e *entity, room *battleRoom, res *proto.BattleEnd, rawExp, levelBefore int, dead bool, petDowns int) {
	if !w.residentBBSEnabled() || e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	start := r.bbsFieldStart
	r.bbsFieldStart = residentBBSFieldStart{}
	if start.room == 0 || start.room != room.no || room.npc != nil || room.onEnd != nil || room.pvp {
		if start.room != 0 {
			w.bumpSpotDiag("bbs:field_unobserved")
		}
		return
	}
	if dead || res.Result == "lose" {
		w.noteResidentBBSTraining(e, residentBBSWindow{floor: start.floor, area: start.area, unsafe: true, field: true})
		return
	}
	w.bumpSpotDiag("bbs:field_battle")
	now := w.now()
	key := residentBBSSpotKey{floor: start.floor, area: start.area, party: start.party, band: levelBefore / residentBBSLevelBand}
	run := r.bbsField
	if run != nil && (run.key != key || run.fast != start.fast || room.started.Sub(run.last) > residentBBSFieldGap) {
		switch {
		case run.key != key:
			w.bumpSpotDiag("bbs:field_split_spot")
		case run.fast != start.fast:
			w.bumpSpotDiag("bbs:field_split_pace")
		default:
			w.bumpSpotDiag("bbs:field_split_gap")
		}
		w.foldResidentBBSFieldRun(e)
		run = nil
	}
	if run == nil {
		// The plain career stage only picks the score weights; it skips the
		// guardian forecast residentCareer may run, which is too costly to
		// repeat on every field run.
		run = &residentBBSFieldRun{key: key, x: start.x, y: start.y, fast: start.fast, level: levelBefore, start: room.started,
			score: residentTrainingScore{Stage: playerResidentCareer(e).Name}}
		r.bbsField = run
	}
	run.last = now
	// A later encounter may trigger folding long after this run ended.
	// Check the entire run now, including transitions between battles.
	run.yield.bounds.observe(levelBefore, w.stableBBSPace(run.start, now, start.speed))
	run.xp += float64(res.Exp)
	run.yield.add(rawExp, res.Exp, w.game.Battle.NextLevelExp(levelBefore))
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
	if w.now().Sub(run.start) >= residentBBSTallyWindow {
		// A run left open for more than a day is older than any evidence
		// the tally keeps; it neither counts nor joins a pool.
		w.bumpSpotDiag("bbs:field_stale")
		return
	}
	if run.last.Sub(run.start)+run.extra < time.Minute {
		run = r.poolResidentBBSFieldRun(run, w.now())
		if run == nil {
			w.bumpSpotDiag("bbs:field_pooled")
			return
		}
		w.bumpSpotDiag("bbs:field_pool_run")
	} else {
		w.bumpSpotDiag("bbs:field_run")
	}
	elapsed := run.last.Sub(run.start) + run.extra
	score := run.yield.score(run.score, elapsed)
	// Pools still need the check spanning their separate fragments.
	w.noteResidentBBSTraining(e, residentBBSWindow{paceSettled: run.extra == 0, started: run.start, pace: run.yield.bounds.speed, bounds: run.yield.bounds, floor: run.key.floor, area: run.key.area, x: run.x, y: run.y,
		party: run.key.party, level: run.level, xp: run.xp, baseXP: run.yield.base(), minutes: elapsed.Minutes(), score: score.PerMinute,
		battles: score.Wins + score.Escapes, petDowns: run.petDowns, field: true, monsters: run.monsters})
}

// resetBBSEvidence drops all forum evidence for one encounter area: its
// tallies, its field pools and a field run open there. Other areas keep
// theirs.
func (r *aiResident) resetBBSEvidence(floor, area int) {
	for key := range r.bbsTallies {
		if key.floor == floor && key.area == area {
			delete(r.bbsTallies, key)
		}
	}
	for key := range r.bbsFieldPool {
		if key.floor == floor && key.area == area {
			delete(r.bbsFieldPool, key)
		}
	}
	if run := r.bbsField; run != nil && run.key.floor == floor && run.key.area == area {
		r.bbsField = nil
	}
}

// poolResidentBBSFieldRun adds a short run to the pool for its spot and
// returns the pool once it covers a minute of battle time.
func (r *aiResident) poolResidentBBSFieldRun(run *residentBBSFieldRun, now time.Time) *residentBBSFieldRun {
	for key, p := range r.bbsFieldPool {
		if now.Sub(p.start) >= residentBBSTallyWindow {
			delete(r.bbsFieldPool, key)
		}
	}
	p := r.bbsFieldPool[run.key]
	if p == nil {
		if len(r.bbsFieldPool) >= residentBBSTallyKeep {
			var oldest residentBBSSpotKey
			var at time.Time
			found := false
			for key, q := range r.bbsFieldPool {
				if !found || q.last.Before(at) {
					oldest, at, found = key, q.last, true
				}
			}
			delete(r.bbsFieldPool, oldest)
		}
		if r.bbsFieldPool == nil {
			r.bbsFieldPool = make(map[residentBBSSpotKey]*residentBBSFieldRun)
		}
		// A pool keeps all its time in extra; start is when it opened and
		// last when it was last fed.
		p = &residentBBSFieldRun{key: run.key, x: run.x, y: run.y, fast: run.fast, level: run.level,
			start: run.start, score: residentTrainingScore{Stage: run.score.Stage}}
		r.bbsFieldPool[run.key] = p
	}
	p.yield.bounds.include(run.yield.bounds)
	p.extra += run.last.Sub(run.start) + run.extra
	p.last = run.last
	p.xp += run.xp
	p.yield.xp += run.yield.xp
	p.yield.progress += run.yield.progress
	p.yield.missing = p.yield.missing || run.yield.missing
	p.petDowns += run.petDowns
	p.score.Experience += run.score.Experience
	p.score.Wins += run.score.Wins
	p.score.Escapes += run.score.Escapes
	p.score.Levels += run.score.Levels
	p.score.PetLevels += run.score.PetLevels
	p.score.PetDowns += run.score.PetDowns
	for _, name := range run.monsters {
		if len(p.monsters) < 3 && !slices.Contains(p.monsters, name) {
			p.monsters = append(p.monsters, name)
		}
	}
	if p.extra < time.Minute {
		return nil
	}
	delete(r.bbsFieldPool, run.key)
	pooled := *p
	pooled.last = pooled.start // all of its time is in extra
	return &pooled
}
