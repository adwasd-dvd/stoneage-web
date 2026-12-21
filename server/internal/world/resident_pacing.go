package world

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	residentStepGap      = 1600 * time.Millisecond
	residentIdleDelay    = 30 * time.Second
	residentPulse        = aiTickGap / ResidentMaxIdleSpeed
	residentBatchBudget  = 2 * time.Millisecond
	residentMaxBatch     = 16
	ResidentMaxIdleSpeed = 128

	// The host limit is sampled from the 1-minute load average every 2 s.
	// Load near a threshold flips it between levels, and every drop used to
	// log out up to 16 residents at once, who were readmitted 10 s later
	// (#635). A soft drop now needs sustained pressure and moves 4 at a time.
	// Emergencies still shrink fast: low memory goes straight to the target,
	// and the lowest tier or a fall of two tiers does so after a few samples.
	// Raising waits until the roster has been stable for a while.
	residentAdmissionStep             = 4
	residentAdmissionShrinkSamples    = 15
	residentAdmissionEmergencySamples = 3
	residentAdmissionEmergencyDrop    = 32 // two 16-resident tiers
	residentAdmissionGrowSamples      = 5
	residentAdmissionGrowCooldown     = 10 * time.Minute
)

type residentPacing struct {
	forumChanged      time.Time // invalidate measurements spanning a speed transition
	resumeAt          time.Time
	hostLimit         int
	ticks             uint64
	acceleratedTicks  uint64
	actions           uint64
	moves             uint64
	battleRounds      uint64
	sampleAt          time.Time
	sampleActions     uint64
	sampleMoves       uint64
	sampleRounds      uint64
	sampleMode        string
	nextBatch         time.Time
	admissionLimit    int
	admissionPriority map[string]int
	headroomSamples   int
	pressureSamples   int
	emergencySamples  int
	memoryPressure    bool
	admissionShrunk   time.Time
}

// EnableResidentPacing is configured after loading residents and before Run.
func (w *World) EnableResidentPacing(priorityKeys ...string) {
	w.residentPace = &residentPacing{resumeAt: w.now().Add(residentIdleDelay), hostLimit: 1}
	for _, key := range priorityKeys {
		if key = strings.TrimSpace(key); key != "" {
			if w.residentPace.admissionPriority == nil {
				w.residentPace.admissionPriority = make(map[string]int)
			}
			w.residentPace.admissionPriority[key] = 1
		}
	}
	w.aiActors.residentRescue = true
}

func (w *World) humanPlayers() int {
	count := 0
	for _, e := range w.players {
		if e.aiActor == nil {
			count++
		}
	}
	return count
}

func (w *World) residentIdleSpeed(now time.Time) int {
	p := w.residentPace
	if p == nil || now.Before(p.resumeAt) || w.humanPlayers() != 0 {
		return 1
	}
	return p.hostLimit
}

func (w *World) sharedResidentPace() bool {
	return w.residentPace != nil && w.humanPlayers() != 0
}

func (w *World) residentBattleInterval(shared bool) time.Duration {
	if shared {
		return time.Duration(float64(aiTickGap) * 100 / float64(max(1, w.battleSpeedPct())))
	}
	return aiTickGap
}

// Empty batches advance resident scheduling slots. Native world timers and
// explicit resident waits keep their real deadlines.
func (w *World) runResidentBatch(ctx context.Context) {
	p, now := w.residentPace, w.now()
	limit := w.residentIdleSpeed(now)
	if limit <= 1 || now.Before(p.nextBatch) {
		return
	}
	if limit < 32 {
		p.nextBatch = now.Add(aiTickGap / time.Duration(limit))
	}
	deadline := time.Now().Add(residentBatchBudget)
	for slot := 0; slot < min(residentMaxBatch, max(1, limit/8)); slot++ {
		if ctx.Err() != nil || len(w.cmds) != 0 || len(w.wake) != 0 ||
			len(w.saves) >= cap(w.saves)/4 || time.Now().After(deadline) {
			return
		}
		w.stepAIActors(w.now(), true, true, false)
	}
}

// Enter and the AI tick run on the same world goroutine. Restore the slower
// schedule before the joining player receives a view of this world.
func (w *World) residentHumanArrived() {
	p := w.residentPace
	if p == nil || w.humanPlayers() != 1 {
		return
	}
	now := w.now()
	w.aiActors.nextBattleTick = now.Add(w.residentBattleInterval(true))
	w.aiActors.nextTick = now.Add(min(baseWalkStep, w.residentBattleInterval(true)))
	for _, actor := range w.aiActors.profiles {
		if actor.resident != nil && (actor.nextStep.Equal(actor.pacedStep) || actor.nextStep.Before(now.Add(baseWalkStep))) {
			actor.nextStep = now.Add(baseWalkStep)
			actor.pacedStep = actor.nextStep
		}
	}
	p.forumChanged = now
	p.resumeAt = now.Add(residentIdleDelay)
}

func (w *World) adjustResidentAdmission() (total, paused int) {
	p := w.residentPace
	var candidates, resting []*aiActorProfile
	pending := map[string]bool{}
	for _, actor := range w.aiActors.profiles {
		if actor.resident == nil {
			continue
		}
		total++
		if life := actor.resident.livelihood; life != nil && life.Reincarnate != nil {
			pending[actor.key] = true
		}
		if actor.suspended {
			resting = append(resting, actor)
		} else if w.residentCanPause(actor) {
			candidates = append(candidates, actor)
		}
	}
	target := residentAdmissionTarget(p.hostLimit, total)
	switch {
	case p.admissionLimit == 0:
		p.admissionLimit, p.headroomSamples, p.pressureSamples, p.emergencySamples = target, 0, 0, 0
	case target < p.admissionLimit:
		p.headroomSamples = 0
		p.pressureSamples++
		if p.memoryPressure || p.hostLimit <= 1 || p.admissionLimit-target >= residentAdmissionEmergencyDrop {
			p.emergencySamples++
		} else {
			p.emergencySamples = 0
		}
		limit := p.admissionLimit
		switch {
		case p.memoryPressure || p.emergencySamples >= residentAdmissionEmergencySamples:
			limit = target
		case p.pressureSamples >= residentAdmissionShrinkSamples:
			limit = max(target, limit-residentAdmissionStep)
		}
		if limit != p.admissionLimit {
			p.admissionLimit, p.admissionShrunk = limit, w.now()
			p.pressureSamples, p.emergencySamples = 0, 0
		}
	case target > p.admissionLimit:
		p.pressureSamples, p.emergencySamples = 0, 0
		p.headroomSamples++
		if p.headroomSamples >= residentAdmissionGrowSamples &&
			(p.admissionShrunk.IsZero() || !w.now().Before(p.admissionShrunk.Add(residentAdmissionGrowCooldown))) {
			p.admissionLimit = min(target, p.admissionLimit+residentAdmissionStep)
			p.headroomSamples = 0
		}
	default:
		p.headroomSamples, p.pressureSamples, p.emergencySamples = 0, 0, 0
	}
	// Rotate all queued obligations, including solo careers, so an odd
	// number of available slots cannot permanently split a repayment pair.
	var queue [][2]string
	ranks := map[string]int{}
	if len(pending) > 0 {
		for _, a := range w.aiActors.profiles {
			if a.resident == nil {
				continue
			}
			d := a.resident.credit
			if d.Principal > 0 && d.Lender != "" && (pending[a.key] || pending[d.Lender]) {
				queue = append(queue, [2]string{a.key, d.Lender})
				ranks[a.key], ranks[d.Lender] = 0, 0
			}
		}
		for _, a := range w.aiActors.profiles {
			if _, paired := ranks[a.key]; !paired && pending[a.key] {
				queue = append(queue, [2]string{a.key, a.key})
			}
		}
		turn := int(w.now().Unix() / int64(residentAdmissionGrowCooldown/time.Second))
		for i, pair := range queue {
			priority := len(queue) - (i+len(queue)-turn%len(queue))%len(queue)
			for _, key := range pair {
				ranks[key] = max(ranks[key], priority)
			}
		}
	}
	prioritized := len(p.admissionPriority) > 0 || len(pending) > 0
	rank := func(a *aiActorProfile) int {
		if p.admissionPriority[a.key] != 0 {
			return len(queue) + 1
		}
		return ranks[a.key]
	}
	// Keep time-dependent comparisons stable for the full sort.
	pauseAt := w.now()
	pauseOrder := func(a, b *aiActorProfile) int {
		return w.compareResidentPause(a, b, rank(a), rank(b), pauseAt)
	}
	// Only a confirmed payment on this exact attempt may request a
	// one-time wake. Never take a slot from priority or retirement work.
	var paid *aiActorProfile
	if active := total - len(resting); active <= p.admissionLimit && w.residentLedgerMode() == residentLedgerOn {
		for _, a := range resting {
			l := a.resident.workLedger
			if rank(a) != 0 || l == nil || l.Ended != nil || l.Life != 0 && l.Life != a.char.ID || l.Resume == nil {
				continue
			}
			res := l.Resume
			if res.ticketPaid && !res.ticketWakeUsed && res.fundedActivity() && !w.staleFundedActivity(res, pauseAt) && (paid == nil || res.Deadline.Before(paid.resident.workLedger.Resume.Deadline)) {
				paid = a
			}
		}
	}
	waitOrder := func(a, b *aiActorProfile) int {
		if d := cmp.Compare(rank(b), rank(a)); d != 0 {
			return d
		}
		if a == b {
			return 0
		}
		if a == paid {
			return -1
		}
		if b == paid {
			return 1
		}
		return 0
	}
	paused = len(resting)
	active := total - paused
	switch {
	case active > p.admissionLimit:
		w.rnd.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
		slices.SortStableFunc(candidates, pauseOrder)
		for _, actor := range candidates[:min(len(candidates), active-p.admissionLimit)] {
			actor.suspended = true
			w.removeAIActor(actor)
			paused++
		}
	case active == p.admissionLimit && (prioritized || paid != nil):
		// Match highest priority waiters with lowest priority pausable actors.
		slices.SortStableFunc(resting, waitOrder)
		slices.SortStableFunc(candidates, pauseOrder)
		for i, waiting := range resting {
			if i >= len(candidates) {
				break
			}
			donor := candidates[i]
			if waiting == paid {
				idle := slices.IndexFunc(candidates[i:], func(a *aiActorProfile) bool {
					return rank(a) == 0 && idleForTicketWake(a, pauseAt)
				})
				if idle < 0 {
					break
				}
				donor = candidates[i+idle]
				waiting.resident.workLedger.Resume.ticketWakeUsed = true
			} else if rank(donor) >= rank(waiting) {
				break
			}
			donor.suspended = true
			w.removeAIActor(donor)
			waiting.suspended = false
			waiting.nextStep = w.now()
		}
	case active < p.admissionLimit:
		now := w.now()
		if prioritized || paid != nil {
			slices.SortStableFunc(resting, waitOrder)
		}
		for i, actor := range resting[:min(len(resting), p.admissionLimit-active)] {
			if actor == paid {
				actor.resident.workLedger.Resume.ticketWakeUsed = true
			}
			actor.suspended = false
			actor.nextStep = now.Add(time.Duration(i) * time.Second)
			paused--
		}
	}
	return total, paused
}

// Candidates already passed residentCanPause. An unplaced actor can
// have an unfinished trip, so only yield a visibly idle village slot.
func idleForTicketWake(a *aiActorProfile, now time.Time) bool {
	e, r := a.entity, a.resident
	if e == nil || e.floor != fishingVillage || e.assistTask != nil || e.stall != nil || e.follow != nil || residentHasFreight(e) {
		return false
	}
	if r.script != nil || r.sharedAssist != nil || r.returning || r.stockTrip != nil || r.trainingRoute != nil || r.nativeRouteID != "" || r.scriptCheckpoint != nil || r.workLedger.pendingResumes() != 0 {
		return false
	}
	f := r.freightAccount
	return f.Cargo == 0 && f.ReturnClerk == 0 && f.ShuttleLegs == 0 && r.credit.FreightStake == 0 && len(r.path) == 0 && !now.Before(r.intent.Until)
}

// residentAdmissionTarget is the active-roster size the host limit allows.
func residentAdmissionTarget(hostLimit, total int) int {
	switch {
	case hostLimit <= 1:
		return min(total, 16)
	case hostLimit <= 4:
		return min(total, 32)
	case hostLimit <= 16:
		return min(total, 48)
	}
	return total
}

// compareResidentPause only breaks ties within the existing priority.
// A running script or assist can still yield when no other slot is available.
func (w *World) compareResidentPause(a, b *aiActorProfile, rankA, rankB int, now time.Time) int {
	if c := cmp.Compare(rankA, rankB); c != 0 {
		return c
	}
	executing := func(p *aiActorProfile) int {
		r := p.resident
		if p.entity == nil || r == nil {
			return 0
		}
		if r.script != nil || r.sharedAssist != nil || p.entity.assistTask != nil {
			return 1
		}
		// A dispatched quest can be buying or using its ticket before
		// the executor starts. A queued goal alone has no claim on a slot.
		l := r.workLedger
		if l == nil || l.Resume == nil || !now.Before(r.intent.Until) || w.residentLedgerMode() != residentLedgerOn || l.fromPreviousLife(p.entity) {
			return 0
		}
		res, bid := l.Resume, residentSelectedBid(r.intent)
		if bid.fundedDispatch == res && res.fundedActivity() && bid.Goal == res.Bid.Goal && bid.Quest == res.Bid.Quest && bid.Script == res.Bid.Script && !w.staleFundedActivity(res, now) {
			return 1
		}
		return 0
	}
	return cmp.Compare(executing(a), executing(b))
}

func (w *World) residentCanPause(actor *aiActorProfile) bool {
	if actor.resident != nil && actor.resident.recruitmentLeader != nil || w.summonWaking(actor) {
		return false // summoned residents stay online until they arrive or are released
	}
	e := actor.entity
	if e == nil {
		return true
	}
	if actor.owner != nil || actor.planning || actor.chatting || e.busy() || e.party != nil || e.bus != nil {
		return false
	}
	for _, item := range e.inv {
		if def := w.itemDef(item); def != nil && def.DropAtLogout {
			return false
		}
	}
	for _, other := range w.floors[e.floor] {
		if other.kind == "player" && other.aiActor == nil && chebyshev(e, other) <= ViewRadius {
			return false
		}
	}
	return true
}

type ResidentWorldStatus struct {
	ActivityPhases activityPhases `json:"activity_phases"`

	Name              string  `json:"name"`
	Humans            int     `json:"humans"`
	Speed             float64 `json:"speed"`
	WalkSpeed         float64 `json:"walk_speed"`
	ResidentWalkSpeed float64 `json:"resident_walk_speed"`
	BattleSpeed       float64 `json:"battle_speed"`
	ExpRate           float64 `json:"exp_rate"` // rules.expRate, so research data records the battle XP regime
	HostLimit         int     `json:"host_limit"`
	ResumeAt          int64   `json:"resume_at"`
	Ticks             uint64  `json:"ticks"`
	AcceleratedTicks  uint64  `json:"accelerated_ticks"`
	Mode              string  `json:"mode"`
	Actions           uint64  `json:"actions"`
	Moves             uint64  `json:"moves"`
	BattleRounds      uint64  `json:"battle_rounds"`
	ActionsPerSecond  float64 `json:"actions_per_second"`
	MovesPerSecond    float64 `json:"moves_per_second"`
	RoundsPerSecond   float64 `json:"rounds_per_second"`
	RosterSize        int     `json:"roster_size"`
	AdmissionLimit    int     `json:"admission_limit"`
	PausedResidents   int     `json:"paused_residents"`
	RuleDecisions     uint64  `json:"rule_decisions"`
	ModelDecisions    uint64  `json:"model_decisions"`
	AcceptedModels    uint64  `json:"accepted_model_decisions"`
	StallModelCalls   uint64  `json:"stall_model_calls"`
	StallModelMetered uint64  `json:"stall_model_metered_calls"`
	StallInputTokens  uint64  `json:"stall_model_input_tokens"`
	StallOutputTokens uint64  `json:"stall_model_output_tokens"`
	StallProposals    uint64  `json:"stall_proposals"`
	// ModelUsage counts model calls and tokens per kind, in total and for
	// the current UTC day (#608).
	Arrivals          ArrivalStats               `json:"arrivals"`
	SupplyExperience  experienceScriptStatus     `json:"supply_experience"`
	ActivityReviews   ActivityReviewStats        `json:"activity_reviews"`
	ScriptHelp        ScriptHelpStatus           `json:"script_help"`
	ModelUsage        ResidentModelUsageStatus   `json:"model_usage"`
	ExchangeDay       string                     `json:"exchange_day,omitempty"`
	ExchangesToday    map[string]int             `json:"exchanges_today,omitempty"`
	SpendFunnel       ResidentSpendFunnel        `json:"spend_funnel"` // #608, aggregate only
	EliminationRounds []residentEliminationRound `json:"elimination_rounds,omitempty"`
	Residents         []ResidentStatus           `json:"residents"`
	HumanPlayers      []HumanPlayerStatus        `json:"human_players,omitempty"`

	// ScriptResume counts script checkpoints kept, resumed, dropped and
	// handed back (#657).
	ScriptResume residentScriptResumeStats `json:"script_resume"`
	// WaitEscalations counts wait-cap escalations for the dashboard (#523).
	WaitEscalations ResidentWaitEscalations `json:"wait_escalations"`
	// Decisions counts training decision points (#523, #530 phase 5).
	Decisions ResidentDecisionStats `json:"decisions"`
	// PetFusion counts residents' fusion events, aggregate only (#584).
	PetFusion ResidentFusionMetrics `json:"pet_fusion"`
	// WorkLedger counts ledger bookings and resumes, aggregate only (#615).
	WorkLedger *ResidentWorkLedgerStats `json:"work_ledger,omitempty"`
	// MeasuredSpots counts why settled training windows did or did not
	// yield a measured spot, aggregate only (#525).
	MeasuredSpots map[string]uint64 `json:"measured_spots,omitempty"`

	// Summons are aggregate party-summon counters (#495). Sparring residents
	// are reported only here and are excluded from Residents and RosterSize.
	Summons           ResidentSummonStats `json:"summons"`
	SparringResidents int                 `json:"sparring_residents"`
}

// The dashboard uses character names and public game status for online humans.
type HumanPlayerStatus struct {
	Name, Map, Activity string
	Level, Trans        int
}

// The dashboard combines this live view with the residents' saved histories.
// ResidentScoreStatus is the v2 behavior score (#552) shown on the dashboard.
type ResidentScoreStatus struct {
	Balance    float64  `json:"balance"`
	Earned     float64  `json:"earned"`
	Lost       float64  `json:"lost"`
	StallHours float64  `json:"stallHours"`
	Legacy     *float64 `json:"legacy,omitempty"` // the old score archived at the reset
}

type ResidentStatus struct {
	Profile, Name, Map, Activity, Goal, Decision, Mount, BattlePet string
	PlayStyle                                                      string
	Personality                                                    residentPersonality
	Contacts, EconomyPoints                                        int
	BehaviorSpent                                                  float64              `json:",omitempty"`
	BehaviorExchanges                                              map[string]int       `json:",omitempty"`
	BehaviorScore                                                  *ResidentScoreStatus `json:",omitempty"`
	Level, Trans, Exp, Gold, Floor, X, Y, HP, MaxHP, MP, MaxMP     int
	WaitingForTraining                                             bool                        `json:",omitempty"`
	TrainingWait                                                   *residentTrainingWaitStatus `json:",omitempty"`
	WaitCap                                                        *residentWaitCapStatus      `json:",omitempty"`
	CashReserve, Debt, Spendable                                   int
	LastMovedAt, LastBattleXPAt                                    int64                            `json:",omitempty"`
	LastBattleXP, WaitSeconds                                      int                              `json:",omitempty"`
	ActiveScript                                                   *residentScriptBrief             `json:",omitempty"`
	Livelihood                                                     *residentLivelihood              `json:",omitempty"`
	PetOffer                                                       *residentPetMarketStatus         `json:",omitempty"`
	EncounterRecovery                                              *residentEncounterRecoveryStatus `json:",omitempty"`
	PetFusion                                                      *residentFusionStatus            `json:",omitempty"`
	WorkLedger                                                     *residentWorkLedgerBrief         `json:",omitempty"` // #615
}

type residentTrainingWaitStatus struct {
	Reason    string                 `json:"reason"`
	Checks    []residentStallAttempt `json:"checks,omitempty"`
	RecheckAt int64                  `json:"recheckAt,omitempty"`
}

func trainingWaitStatus(e *entity, now time.Time) *residentTrainingWaitStatus {
	r := e.aiActor.resident
	ongoing := r.stall.ongoing(e, now)
	if residentTrainingRecoveryActive(e, now) || !r.training.gateLayover && !ongoing {
		return nil
	}
	status := &residentTrainingWaitStatus{}
	if ongoing {
		status.Reason = r.stall.key.Kind
		status.Checks = slices.Clone(r.stall.attempts[:r.stall.count])
	}
	if r.training.gateLayover {
		if status.Reason == "" {
			status.Reason = "回村后从实际出口复查练级路线"
		}
		if check := r.training.nextGateCheck(); check.After(now) {
			status.RecheckAt = check.Unix()
		}
	} else if r.training.nextAdvice.After(now) && r.stall.key.Kind == residentTrainingRouteStall {
		status.RecheckAt = r.training.nextAdvice.Unix()
	}
	return status
}

type residentPetMarketStatus struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
	Price int    `json:"price"`
}

func (w *World) ResidentStatus(hostLimit int) ResidentWorldStatus {
	return w.ResidentStatusUnder(hostLimit, false)
}

// ResidentStatusUnder also takes whether the host is short of memory, which
// shrinks the resident roster at once instead of after sustained load.
func (w *World) ResidentStatusUnder(hostLimit int, memoryPressure bool) (status ResidentWorldStatus) {
	w.Do(func() {
		p := w.residentPace
		if p == nil {
			return
		}
		limit := min(ResidentMaxIdleSpeed, max(1, hostLimit))
		if p.hostLimit != limit {
			if now := w.now(); !now.Before(p.resumeAt) && w.humanPlayers() == 0 {
				p.forumChanged = now
			}
			p.hostLimit = limit
		}
		p.memoryPressure = memoryPressure
		total, paused := w.adjustResidentAdmission()
		now := w.now()
		humans := w.humanPlayers()
		mode := "idle-limited"
		switch {
		case humans != 0:
			mode = "shared"
		case now.Before(p.resumeAt):
			mode = "idle-grace"
		case p.hostLimit > 1:
			mode = "idle-batch"
		}
		status = ResidentWorldStatus{
			Name: w.Name, Humans: humans, Speed: 1,
			WalkSpeed: w.walkSpeed(), ResidentWalkSpeed: 1, BattleSpeed: float64(w.battleSpeedPct()) / 100, ExpRate: w.Rules.ExpRate,
			HostLimit: p.hostLimit, ResumeAt: p.resumeAt.Unix(), Ticks: p.ticks,
			AcceleratedTicks: p.acceleratedTicks, Residents: []ResidentStatus{},
			Mode: mode, Actions: p.actions, Moves: p.moves, BattleRounds: p.battleRounds,
			RosterSize: total, AdmissionLimit: p.admissionLimit, PausedResidents: paused,
			RuleDecisions: w.aiActors.ruleDecisions, ModelDecisions: w.aiActors.modelDecisions,
			AcceptedModels: w.aiActors.acceptedModelDecisions, StallModelCalls: w.aiActors.stallModelDecisions,
			StallProposals: w.aiActors.stallProposals, StallModelMetered: w.aiActors.stallModelMetered,
			StallInputTokens: w.aiActors.stallModelInput, StallOutputTokens: w.aiActors.stallModelOutput,
			WaitEscalations: w.aiActors.waitEscalations, ModelUsage: w.aiActors.modelUsage.snapshot(now),
			ScriptResume:     w.aiActors.scriptResume,
			ScriptHelp:       w.aiActors.scriptHelp,
			ActivityReviews:  w.aiActors.activityReviews,
			SupplyExperience: experienceScriptStatus{Enabled: w.experienceLearningEnabled(), Usage: w.experienceUsage},
			Arrivals:         w.aiActors.arrivals,
			PetFusion:        w.aiActors.fusion.snapshot(),
			MeasuredSpots:    w.aiActors.spotDiagSnapshot(),
			Summons:          w.aiActors.summons, SparringResidents: len(w.aiActors.sparring),
		}
		status.SpendFunnel = w.aiActors.spendFunnel
		if q := w.aiActors.exchangeQuota; q != nil {
			status.ExchangeDay, status.ExchangesToday = q.snapshot()
		}
		if rounds := w.aiActors.elimination.Rounds; len(rounds) > 0 {
			status.EliminationRounds = slices.Clone(rounds[max(0, len(rounds)-4):])
		}
		status.WaitEscalations.ByReason = maps.Clone(w.aiActors.waitEscalations.ByReason)
		status.Decisions = w.aiActors.decisions.clone()
		if w.residentLedgerMode() != residentLedgerOff {
			stats := w.aiActors.workLedgerStats
			stats.ResumePending = w.aiActors.pendingResumes()
			status.WorkLedger = &stats
		}
		wall := time.Now()
		if elapsed := wall.Sub(p.sampleAt).Seconds(); p.sampleMode == mode && elapsed > 0 {
			status.ActionsPerSecond = float64(p.actions-p.sampleActions) / elapsed
			status.MovesPerSecond = float64(p.moves-p.sampleMoves) / elapsed
			status.RoundsPerSecond = float64(p.battleRounds-p.sampleRounds) / elapsed
		}
		p.sampleAt, p.sampleMode = wall, mode
		p.sampleActions, p.sampleMoves, p.sampleRounds = p.actions, p.moves, p.battleRounds
		for _, e := range w.players {
			if e.aiActor != nil {
				continue
			}
			player := HumanPlayerStatus{Name: e.name, Level: e.char.Level, Trans: e.char.Trans, Activity: "在线"}
			if floor := w.game.Floors[e.floor]; floor != nil {
				player.Map = floor.Name
			}
			if e.fight != nil {
				player.Activity = "战斗"
			}
			status.ActivityPhases.Humans.observe(e, nil, false)
			status.HumanPlayers = append(status.HumanPlayers, player)
		}
		for _, actor := range w.aiActors.profiles {
			e := actor.entity
			if actor.resident == nil || e == nil {
				continue
			}
			s := ResidentStatus{
				Profile: actor.key, Name: e.name, Level: e.char.Level, Trans: e.char.Trans, Exp: e.char.Exp,
				Gold: e.char.Gold, Floor: e.floor, X: e.x, Y: e.y, Activity: actor.goal,
				Goal: actor.goal, Decision: actor.resident.intent.Reason,
				CashReserve: w.residentCashReserve(e), Debt: actor.resident.credit.Principal,
				PlayStyle: actor.resident.disposition.Style, Personality: actor.resident.disposition.Personality, Contacts: len(actor.resident.contacts),
				EconomyPoints:     actor.resident.tradeMerit.Points,
				BehaviorSpent:     actor.resident.ledger.Spent,
				BehaviorExchanges: cloneCounts(actor.resident.ledger.Counts),
				EncounterRecovery: e.residentEncounterRecoveryStatus(),
			}
			if w.residentFusionOn() {
				s.PetFusion = w.residentFusionStatusFor(e)
			}
			s.WorkLedger = w.residentWorkLedgerBrief(e)
			s.Spendable = max(0, s.Gold-s.CashReserve-s.Debt)
			if b := actor.resident.ledger.Score; b != nil {
				s.BehaviorScore = &ResidentScoreStatus{Balance: b.balance() - actor.resident.ledger.Spent, Earned: b.Earned, Lost: b.Lost,
					StallHours: max(0, now.Sub(b.LastEarn).Hours())}
				if b.Legacy != nil {
					s.BehaviorScore.Legacy = &b.Legacy.Net
				}
			}
			if life := actor.resident.livelihood; life != nil {
				copy := *life
				s.Livelihood = &copy
			}
			if run := actor.resident.script; run != nil {
				brief := run.status(now)
				s.ActiveScript = &brief
				s.Activity = "跑脚本"
			} else if brief := residentNativeRouteStatus(actor.resident); brief != nil {
				s.ActiveScript = brief
				s.Activity = "跑原生路线"
			} else if s.Activity == "" {
				s.Activity = "准备下一步"
			}
			if offer := w.residentPetMarketOffer(e); offer != nil {
				s.PetOffer = &residentPetMarketStatus{Name: offer.pet.displayName(), Level: offer.pet.Level, Price: offer.price}
			}
			if !e.busy() {
				s.TrainingWait = trainingWaitStatus(e, now)
				s.WaitingForTraining = s.TrainingWait != nil && actor.resident.training.gateLayover
			}
			s.WaitCap = actor.resident.waitCap.status(now)
			if r := actor.resident; !r.lastMoved.IsZero() {
				s.LastMovedAt = r.lastMoved.Unix()
			}
			if r := actor.resident; !r.lastXPAt.IsZero() {
				s.LastBattleXPAt, s.LastBattleXP = r.lastXPAt.Unix(), r.lastBattleXP
			}
			if goal := actor.resident.intent.Goal; goal != "" && now.Before(actor.resident.intent.Until) {
				s.Goal = residentIntentName(goal)
			} else {
				s.Decision = ""
			}
			switch {
			case actor.resident.returning:
				s.Goal, s.Decision = "回村补给", ""
			case s.ActiveScript != nil:
				s.Goal, s.Decision = s.ActiveScript.Title, s.ActiveScript.Purpose
			case residentHasFreight(e):
				s.Goal, s.Decision = "交付手头货物", "按已接货物的目的地完成运送"
			}
			if f := w.game.Floors[e.floor]; f != nil {
				s.Map = f.Name
			}
			switch {
			case e.fight != nil:
				s.Activity = "战斗"
			case e.trade != nil:
				s.Activity = "交易"
			case actor.resident.returning:
				s.Activity = "回村补给"
			case actor.goal == "rest" && !now.Before(actor.nextStep):
				s.Activity = "准备出发"
			case actor.goal == "rest":
				s.Activity = "短暂休整"
				s.WaitSeconds = int((actor.nextStep.Sub(now) + time.Second - 1) / time.Second)
			}
			s.MaxHP, s.MaxMP = w.maxHPMP(e)
			s.HP, s.MP = e.char.HP, e.char.MP
			if s.HP < 0 {
				s.HP = s.MaxHP
			}
			if w.rideSprite(e) != 0 {
				s.Mount = e.pets.Pets[e.pets.Ride].displayName()
			}
			if slot := e.pets.Battle; slot >= 0 && e.pets.Pets[slot] != nil {
				s.BattlePet = e.pets.Pets[slot].displayName()
			}
			status.ActivityPhases.Residents.observe(e, &s, actor.resident.script == nil)
			status.Residents = append(status.Residents, s)
		}
	})
	return status
}
