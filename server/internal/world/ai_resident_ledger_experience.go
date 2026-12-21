package world

import (
	"os"
	"slices"
	"strings"
	"time"
)

// These experiences belong to the training decision point. Training is the
// original goal even when the selected action treats a pet or buys equipment.
const residentExperienceTrainingGoal = "goal:train"

func (w *World) residentLedgerExperienceEnabled() bool {
	return w.residentLedgerMode() == residentLedgerOn && os.Getenv("STONEAGE_AI_LEDGER_MODEL") == "on"
}

type residentExperienceLife struct {
	character int64
	trans     int
}

func residentExperienceLifeOf(e *entity) residentExperienceLife {
	return residentExperienceLife{e.char.ID, e.char.Trans}
}

type residentExperienceContext struct {
	goal, reason, gaps, menu, control string
	floor, levelBand, pace            int
	remote                            bool
	expRate                           float64
}

func residentExperienceOption(o residentDecisionOption) string {
	return strings.Join([]string{o.ID, o.Fixes, o.Risk, o.Label, o.experienceTarget}, "\x00")
}

func (w *World) residentExperienceContext(e *entity, p *residentDecisionPending) residentExperienceContext {
	menu := make([]string, 0, len(p.options))
	for _, opt := range p.options {
		menu = append(menu, residentExperienceOption(opt))
	}
	gaps := p.diag.gapNames()
	slices.Sort(menu)
	slices.Sort(gaps)
	control := w.residentFallbackChoice(p.options, p.diag)
	return residentExperienceContext{
		goal: residentExperienceTrainingGoal, reason: p.diag.Reason, gaps: strings.Join(gaps, "\x01"),
		menu: strings.Join(menu, "\x01"), control: residentExperienceOption(p.options[control]),
		floor: e.floor, pace: w.residentIdleSpeed(w.now()), levelBand: (e.char.Level - 1) / 5, remote: p.diag.Remote, expRate: w.Rules.ExpRate,
	}
}

type residentExperienceKey struct {
	context residentExperienceContext
	option  string
}

type residentExperienceResult struct {
	progressed bool
	xpPerHour  float64
	gold       int
	points     float64
}

const (
	residentExperienceWindow = 5
	residentExperienceKeys   = 32
)

type residentExperienceSeries struct {
	recent []residentExperienceResult
	last   uint64
}

type residentDecisionExperience struct {
	life                      residentExperienceLife
	next                      uint64
	supply                    *residentSupplyExperienceAttempt
	supplyWindow, supplyRetry time.Time
	supplyTries               int
	supplyMemory              map[residentSupplyExperienceKey]residentSupplyMemory
	model                     map[residentExperienceKey]residentExperienceSeries
	control                   map[residentExperienceKey]residentExperienceSeries
}

func (dp *residentDecisionPoint) experienceFor(e *entity) *residentDecisionExperience {
	life := residentExperienceLifeOf(e)
	if dp.experience == nil || dp.experience.life != life {
		dp.experience = &residentDecisionExperience{life: life,
			model:   make(map[residentExperienceKey]residentExperienceSeries),
			control: make(map[residentExperienceKey]residentExperienceSeries)}
	}
	return dp.experience
}

func recordResidentExperience(series map[residentExperienceKey]residentExperienceSeries, key residentExperienceKey,
	attempt uint64, result residentExperienceResult) {
	sample := series[key]
	if attempt <= sample.last {
		return
	}
	if sample.last == 0 && len(series) >= residentExperienceKeys {
		var oldest residentExperienceKey
		var first uint64
		for k, s := range series {
			if first == 0 || s.last < first {
				oldest, first = k, s.last
			}
		}
		delete(series, oldest)
	}
	sample.last = attempt
	if len(sample.recent) == residentExperienceWindow {
		sample.recent = sample.recent[1:]
	}
	sample.recent = append(sample.recent, result)
	series[key] = sample
}

type residentExperienceTotals struct {
	progress         int
	xp, gold, points float64
}

func (s residentExperienceSeries) totals() (t residentExperienceTotals) {
	for _, r := range s.recent {
		if r.progressed {
			t.progress++
		}
		t.xp += r.xpPerHour
		t.gold += float64(r.gold)
		t.points += r.points
	}
	return t
}

func (w *World) reuseResidentExperience(e *entity, p *residentDecisionPending, context residentExperienceContext) int {
	bank := e.aiActor.resident.decision.experienceFor(e)
	control := bank.control[residentExperienceKey{context, context.control}]
	if len(control.recent) < residentExperienceWindow {
		return -1
	}
	baseline := control.totals()
	best := -1
	var bestTotals residentExperienceTotals
	for i, opt := range p.options {
		option := residentExperienceOption(opt)
		if opt.run == nil || option == context.control || !residentTrainingOptionKinds[opt.Kind] {
			continue
		}
		model := bank.model[residentExperienceKey{context, option}]
		if len(model.recent) < residentExperienceWindow {
			continue
		}
		t := model.totals()
		if t.progress < max(4, baseline.progress) || t.xp < baseline.xp ||
			t.gold*float64(max(1, baseline.progress)) > baseline.gold*float64(t.progress) ||
			t.points*float64(max(1, baseline.progress)) > baseline.points*float64(t.progress) {
			continue
		}
		if best < 0 || t.progress > bestTotals.progress ||
			t.progress == bestTotals.progress && (t.xp > bestTotals.xp ||
				t.xp == bestTotals.xp && (t.gold < bestTotals.gold || t.gold == bestTotals.gold && t.points < bestTotals.points)) {
			best, bestTotals = i, t
		}
	}
	return best
}

type residentExperienceAttempt struct {
	verifiedXP           float64
	unverified, defeated bool
	bank                 *residentDecisionExperience
	number               uint64
	key                  residentExperienceKey
	source               string
	area                 int
	at                   time.Time
	gold                 int
	level                int
	exp                  int
	spent                float64
}

// Counts only ledger-tracked training decisions. A preparation can be
// followed by progress elsewhere. Only an option naming a training area
// earns target credit, and only evidence from that area can earn it.
type residentTrainingResults struct {
	Started                  uint64 `json:"started"`
	Rejected                 uint64 `json:"rejected"`
	Observed                 uint64 `json:"observed"`
	Failed                   uint64 `json:"failed"`
	Progressed               uint64 `json:"progressed"`
	TargetProgress           uint64 `json:"target_progress"`
	NonDefaultTargetProgress uint64 `json:"non_default_target_progress"`
}

type residentTrainingSources struct {
	Model      residentTrainingResults `json:"model"`
	Experience residentTrainingResults `json:"experience"`
	Rule       residentTrainingResults `json:"rule"`
	Fallback   residentTrainingResults `json:"fallback"`
}

func (s *residentTrainingSources) forChoice(source string) *residentTrainingResults {
	switch source {
	case "model":
		return &s.Model
	case "experience":
		return &s.Experience
	case "rule", "obvious":
		return &s.Rule
	default:
		return &s.Fallback
	}
}

type residentExperienceStats struct {
	Reused      uint64  `json:"reused"`
	Started     uint64  `json:"started"`
	StartFailed uint64  `json:"start_failed"`
	Progressed  uint64  `json:"progressed"`
	Failed      uint64  `json:"failed"`
	Observed    uint64  `json:"observed"`
	GoldCost    int     `json:"net_gold_cost"`
	PointsSpent float64 `json:"points_spent"`
}

func (w *World) beginResidentExperience(e *entity, p *residentDecisionPending, opt residentDecisionOption,
	source string, now time.Time) *residentExperienceAttempt {
	bank := e.aiActor.resident.decision.experienceFor(e)
	bank.next++
	return &residentExperienceAttempt{bank: bank, number: bank.next,
		key:    residentExperienceKey{w.residentExperienceContext(e, p), residentExperienceOption(opt)},
		source: source, area: opt.experienceArea, at: now, gold: e.char.Gold,
		level: e.char.Level, exp: e.char.Exp, spent: e.aiActor.resident.ledger.Spent}
}

// Retain a settled personal sample before the area's rolling cache replaces
// it. Taking the best eligible window also makes a second read idempotent.
func (a *residentExperienceAttempt) observeSample(area int, sample residentTrainingSample) {
	if a == nil || a.number == 0 {
		return
	}
	end := sample.MeasuredAt
	duration := time.Duration(sample.Minutes * float64(time.Minute))
	if area <= 0 || a.area != 0 && area != a.area || sample.Shared || sample.Avoid ||
		sample.Spot == nil || sample.Spot.XPPerMinute <= 0 || duration < time.Minute ||
		!end.After(a.at) || end.After(a.at.Add(residentDecisionOutcomeAfter)) || end.Add(-duration).Before(a.at) {
		return
	}
	if sample.ExpRate != a.key.context.expRate || sample.Base == nil || sample.Base.Pace != a.key.context.pace || sample.Base.XPPerMinute <= 0 {
		a.unverified = true
		return
	}
	a.verifiedXP = max(a.verifiedXP, sample.Base.XPPerMinute*sample.Minutes/residentDecisionOutcomeAfter.Hours())
}

// Only defeat in a fight on the chosen training route proves a failed
// attempt. An empty window, an escape or an unrelated fight proves nothing.
func (a *residentExperienceAttempt) observeDefeat(area int, start, end time.Time) {
	if a != nil && a.number != 0 && a.area > 0 && area == a.area && !start.Before(a.at) && !end.Before(start) && !end.After(a.at.Add(residentDecisionOutcomeAfter)) {
		a.defeated = true
	}
}

// finish consumes the attempt before inspecting the result. A repeated
// settlement or a receipt from a previous life has no effect.
func (w *World) finishResidentExperience(e *entity, a *residentExperienceAttempt, now time.Time, started, full bool) {
	if a == nil || a.number == 0 {
		return
	}
	number := a.number
	defer func() { a.number = 0 }()
	if !w.residentLedgerExperienceEnabled() || a.bank.life != residentExperienceLifeOf(e) ||
		a.bank != e.aiActor.resident.decision.experience {
		return
	}
	r := e.aiActor.resident
	result := residentExperienceResult{gold: max(0, a.gold-e.char.Gold), points: max(0, r.ledger.Spent-a.spent)}
	decisions := w.residentDecisionStats()
	bySource := decisions.TrainingBySource.forChoice(a.source)
	stats := &decisions.Experience
	stats.GoldCost += result.gold
	stats.PointsSpent += result.points
	switch {
	case !started:
		stats.StartFailed++
		bySource.Rejected++
		// Keep synchronous costs and rejection counts, but only compare executed choices.
		return
	case !full || now.After(a.at.Add(residentDecisionOutcomeAfter+time.Minute)) || w.residentCurrentWork(e).Key != "" || e.assistTask != nil ||
		w.Rules.ExpRate != a.key.context.expRate || w.stableBBSPace(a.at, now, a.key.context.pace) == 0:
		stats.Observed++
		bySource.Observed++
		return
	default:
		for area, sample := range r.training.known {
			a.observeSample(area, sample)
		}
		result.xpPerHour = a.verifiedXP
		result.progressed = result.xpPerHour > 0
		if result.progressed && !a.defeated {
			stats.Progressed++
			bySource.Progressed++
			if a.area > 0 {
				bySource.TargetProgress++
				if a.key.option != a.key.context.control {
					bySource.NonDefaultTargetProgress++
				}
			}
		} else if !a.defeated || result.progressed || a.unverified || e.char.Level != a.level || e.char.Exp != a.exp {
			// Missing or conflicting evidence stays out of both comparison groups.
			stats.Observed++
			bySource.Observed++
			return
		} else {
			stats.Failed++
			bySource.Failed++
		}
	}
	switch a.source {
	case "model", "experience":
		recordResidentExperience(a.bank.model, a.key, number, result)
	case "rule", "obvious", "fallback":
		if a.key.option == a.key.context.control {
			recordResidentExperience(a.bank.control, a.key, number, result)
		}
	}
}
