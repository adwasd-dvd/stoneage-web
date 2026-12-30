package world

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const plainWalkRecheck = "这是同地图普通步行，目标不是传送入口。失败次数是暂停前的记录。暂停后已重新找到到达原目标的路线，重试仍由引擎复验，只走原步骤。"

const assistHelpPrompt = "诊断原生脚本当前受阻步骤。只根据给定的游戏事实，从 options 选一个 ID。条件未变且同一动作已失败时选择 keep 或 check。fill 只补当前步骤缺项，retry 只重新检查原步骤。禁止提出其他脚本、消耗授权或更改步骤。只返回 JSON 对象，goal 是所选 ID。"

// A checked landing can also be a same-floor transfer before stairs. A prior
// failed attempt is distinct from the fresh route check in this request.
const verifiedExitPrompt = assistHelpPrompt + " 本次是公开固定入口。failure 和 attempts 是暂停前的历史记录。暂停后引擎已核对入口、脚本下一层、落点和当前可走路线。若 options 含 retry 且没有其他明确阻碍，选 retry 让引擎复验并尝试原入口。仍有冲突才选 check，无法安全继续选 keep。"

func (p assistHelpPlan) prompt() string {
	if p.landing.Floor > 0 && p.Checkpoint.TargetFloor == p.landing.Floor && p.PathReachableNow && slices.Contains(p.Options, "retry") {
		return verifiedExitPrompt
	}
	return assistHelpPrompt
}

const assistHelpDeadline = 8 * time.Second
const aiModelKindScriptHelp = "script_help"

var assistHelpSequence atomic.Uint64

type assistHelpCheckpoint struct {
	Script      string
	Step        int
	Action      string
	Floor       int
	TargetFloor int
	Target      activities.Point
}

const forumFeatherUseNote = "论坛有多名同等级段居民在本地图按现价买过并消耗了同款羽毛，未核实本次路线"

type assistHelpFacts struct {
	ForumFeatherUse  string                `json:"forumFeatherUse,omitempty"`
	ForumFareWarning string                `json:"forumFareWarning,omitempty"`
	Reference        *travelReferenceNotes `json:"publicTravelReference,omitempty"`
	TravelQuote      *TravelFact           `json:"travelQuote,omitempty"`
	featherHistory
	QuestKnowledge   *questKnowledge      `json:"questKnowledge,omitempty"`
	PathRecheck      string               `json:"pathRecheck,omitempty"`
	PathReachableNow bool                 `json:"pathReachableNow,omitempty"`
	LearnedPath      bool                 `json:"learnedPath,omitempty"`
	Checkpoint       assistHelpCheckpoint `json:"checkpoint"`
	Failure          assistTaskReason     `json:"failure"`
	Map              int                  `json:"map"`
	At               activities.Point     `json:"at"`
	Attempts         int                  `json:"attempts"`
	Item             string               `json:"item,omitempty"`
	Need             int                  `json:"need,omitempty"`
	Have             int                  `json:"have,omitempty"`
	FillGold         int                  `json:"fillGold,omitempty"`
	Options          []string             `json:"options"`
}

type assistHelpPlan struct {
	assistHelpFacts
	plainWalk    bool             // internal receipt only, never sent to the model
	landing      assistRoutePoint // verified native exit snapshot
	retryFeather string           // destination key, never a purchase quote
	items        []int
	shop         *entity
}

func (p assistHelpPlan) walkCheckDetail() string {
	target := p.Checkpoint.Target
	if p.PathReachableNow {
		return fmt.Sprintf("已重新找到步行路线。核对目标坐标（%d，%d）后可继续原步骤。", target[0], target[1])
	}
	return fmt.Sprintf("目标坐标为（%d，%d）。步行路线尚未确认，请检查沿途障碍后重试。", target[0], target[1])
}

func (p assistHelpPlan) matches(other assistHelpPlan) bool {
	if p.plainWalk != other.plainWalk || p.retryFeather != other.retryFeather || p.landing != other.landing {
		return false
	}
	if p.retryFeather != "" && p.FillGold == 0 && other.FillGold == 0 {
		p.Have = min(p.Have, p.Need)
		other.Have = min(other.Have, other.Need)
	}
	p.QuestKnowledge = p.QuestKnowledge.forRecheck()
	other.QuestKnowledge = other.QuestKnowledge.forRecheck()
	return p.shop == other.shop && slices.Equal(p.items, other.items) && reflect.DeepEqual(p.assistHelpFacts, other.assistHelpFacts)
}

// Process totals on the world loop. These are overlapping stages, not
// disjoint outcomes. A preview is a selection, never an execution.
type ScriptHelpStats struct {
	FeatherPriceConflict     scriptHelpUsage  `json:"feather_price_conflict,omitzero"`
	FeatherNeedsRecheck      scriptHelpUsage  `json:"feather_needs_recheck,omitzero"`
	WithFeatherProof         uint64           `json:"with_feather_proof,omitempty"`
	AdvancedWithFeatherProof uint64           `json:"advanced_with_feather_proof,omitempty"`
	FeatherProof             scriptHelpUsage  `json:"feather_proof,omitzero"`
	ForumFareWarning         scriptHelpUsage  `json:"forum_fare_warning,omitzero"`
	ForumFeatherUse          scriptHelpUsage  `json:"forum_feather_use,omitzero"`
	TravelReference          scriptHelpUsage  `json:"travel_reference,omitzero"`
	ExchangeGuide            scriptHelpUsage  `json:"exchange_guide,omitzero"`
	Guide                    scriptGuideUsage `json:"guide,omitzero"`
	Requested                uint64           `json:"requested"`
	Valid                    uint64           `json:"valid"`
	Selected                 uint64           `json:"selected"`
	Executed                 uint64           `json:"executed"`
	Advanced                 uint64           `json:"advanced"`
	Timeout                  uint64           `json:"timeout"`
	Handback                 uint64           `json:"handback"`
}

// These overlapping counts describe the
// context supplied with the request, never attribution to a particular hint.
type scriptHelpUsage struct {
	// Explicit zeros distinguish current reports from older processes.
	ModelKeep     uint64 `json:"model_keep"`
	ModelCheck    uint64 `json:"model_check"`
	RetryOffered  uint64 `json:"retry_offered"`
	ModelRetry    uint64 `json:"model_retry"`
	FillOffered   uint64 `json:"fill_offered"`
	ModelFill     uint64 `json:"model_fill"`
	RetryExecuted uint64 `json:"retry_executed"`
	RetryAdvanced uint64 `json:"retry_advanced"`
	FillExecuted  uint64 `json:"fill_executed"`
	FillAdvanced  uint64 `json:"fill_advanced"`
	Keep          uint64 `json:"keep,omitempty"`
	Check         uint64 `json:"check,omitempty"`
	Retry         uint64 `json:"retry,omitempty"`
	Fill          uint64 `json:"fill,omitempty"`
	Executed      uint64 `json:"executed,omitempty"`
	Requested     uint64 `json:"requested"`
	Advanced      uint64 `json:"advanced"`
}

type scriptGuideUsage struct {
	scriptHelpUsage
	ExchangeRequested uint64 `json:"exchange_requested"`
	ExchangeAdvanced  uint64 `json:"exchange_advanced"`
}

// Keep the existing totals and the optional offer breakdown in lockstep.
func (q *assistHelpRequest) choiceGroups(yield func(*interpreterChoiceCounts) bool) {
	if q.choices != nil && !yield(q.choices) {
		return
	}
	if q.walk.counts != nil {
		yield(&q.walk.counts.interpreterChoiceCounts)
	}
}

// Use the original evidence even when the reply arrives after a change.
// Groups overlap, so a request can contribute to several of them.
func (q *assistHelpRequest) evidenceGroups(yield func(*scriptHelpUsage) bool) {
	if q.plan.FeatherPriceConflict != "" && !yield(&q.stats.FeatherPriceConflict) {
		return
	}
	if q.plan.FeatherNeedsRecheck != "" && !yield(&q.stats.FeatherNeedsRecheck) {
		return
	}
	if q.plan.ForumFareWarning != "" && !yield(&q.stats.ForumFareWarning) {
		return
	}
	if q.plan.ForumFeatherUse != "" && !yield(&q.stats.ForumFeatherUse) {
		return
	}
	if q.plan.PriorFeatherFlight != "" && !yield(&q.stats.FeatherProof) {
		return
	}
	// The quote can carry an empty lookup. Count matching sections once per request.
	if ref := q.plan.Reference; ref != nil && len(ref.Sections) > 0 && !yield(&q.stats.TravelReference) {
		return
	}
	if k := q.plan.QuestKnowledge; k != nil && yield(&q.stats.Guide.scriptHelpUsage) && k.PastExchange {
		yield(&q.stats.ExchangeGuide)
	}
}

// Count only decoded, offered choices on the model callback. The original
// evidence still applies if either executor rejects the reply as stale.
func (q *assistHelpRequest) recordModelReply(choice string) {
	switch choice {
	case "retry":
		q.recordModelRetry()
	case "fill":
		q.recordModelFill()
	case "keep", "check":
		if !slices.Contains(q.plan.Options, choice) {
			return
		}
		record := func(keep, check *uint64) {
			if choice == "keep" {
				*keep++
			} else {
				*check++
			}
		}
		for g := range q.choiceGroups {
			record(&g.ModelKeep, &g.ModelCheck)
		}
		for g := range q.evidenceGroups {
			record(&g.ModelKeep, &g.ModelCheck)
		}
	}
}

func (q *assistHelpRequest) recordModelRetry() {
	if !slices.Contains(q.plan.Options, "retry") {
		return
	}
	for g := range q.choiceGroups {
		g.ModelRetry++
	}
	for g := range q.evidenceGroups {
		g.ModelRetry++
	}
}

func (q *assistHelpRequest) recordModelFill() {
	if q.fills == nil {
		return
	}
	q.fills.ModelFill++
	for g := range q.evidenceGroups {
		g.ModelFill++
	}
}

func (q *assistHelpRequest) recordRequest() {
	q.stats.Requested++
	if q.fills != nil {
		q.fills.Requested++
	}
	for g := range q.choiceGroups {
		g.Requested++
	}
	retryOffered := slices.Contains(q.plan.Options, "retry")
	for g := range q.evidenceGroups {
		g.Requested++
		if retryOffered {
			g.RetryOffered++
		}
		if q.fills != nil {
			g.FillOffered++
		}
	}
	if q.plan.PriorFeatherFlight != "" {
		q.stats.WithFeatherProof++
	}
	if k := q.plan.QuestKnowledge; k != nil && k.PastExchange {
		q.stats.Guide.ExchangeRequested++
	}
}

// Count only choices accepted after rechecking the original request.
// A player preview may never be confirmed.
func (q *assistHelpRequest) recordChoice(choice string) {
	q.stats.Valid++
	if q.fills != nil {
		switch choice {
		case "fill":
			q.fills.Fill++
		case "keep":
			q.fills.Keep++
		case "check":
			q.fills.Check++
		}
	}
	for g := range q.choiceGroups {
		switch choice {
		case "retry":
			g.Retry++
		case "check":
			g.Check++
		case "keep":
			g.Keep++
		}
	}
	if choice == "fill" || choice == "retry" {
		q.stats.Selected++
	}
	for g := range q.evidenceGroups {
		g.recordChoice(choice)
	}
}

func (g *scriptHelpUsage) recordChoice(choice string) {
	switch choice {
	case "keep":
		g.Keep++
	case "check":
		g.Check++
	case "retry":
		g.Retry++
	case "fill":
		g.Fill++
	}
}

// Fill and retry offers are mutually exclusive. The original fill tracker
// survives settlement, while a retry's choice can change to "walking".
// Reduced payments use their own counters and never enter these totals.
func (q *assistHelpRequest) recordExecution() {
	q.stats.Executed++
	if q.fills != nil {
		q.fills.Executed++
	}
	for g := range q.choiceGroups {
		g.Executed++
	}
	for g := range q.evidenceGroups {
		g.Executed++
		if q.fills != nil {
			g.FillExecuted++
		} else {
			g.RetryExecuted++
		}
	}
}

func (q *assistHelpRequest) recordAdvance() {
	q.stats.Advanced++
	if q.fills != nil {
		q.fills.Advanced++
	}
	for g := range q.choiceGroups {
		g.Advanced++
	}
	for g := range q.evidenceGroups {
		g.Advanced++
		if q.fills != nil {
			g.FillAdvanced++
		} else {
			g.RetryAdvanced++
		}
	}
	if q.plan.PriorFeatherFlight != "" {
		q.stats.AdvancedWithFeatherProof++
	}
	if k := q.plan.QuestKnowledge; k != nil && k.PastExchange {
		q.stats.Guide.ExchangeAdvanced++
	}
}

// Resident skips are not requests, model failures or rescued steps.
// Only bounded aggregate counters are exported; never include script text.
type scriptHelpSkips struct {
	Limit        uint64 `json:"call_limit,omitempty"`
	Used         uint64 `json:"already_asked"`
	Disabled     uint64 `json:"disabled"`
	Ledger       uint64 `json:"ledger"`
	Cooldown     uint64 `json:"cooldown"`
	Expired      uint64 `json:"expired"`
	Unsupported  uint64 `json:"unsupported"`
	Provider     uint64 `json:"provider"`
	Planning     uint64 `json:"planning"`
	Busy         uint64 `json:"busy"`
	SharedBudget uint64 `json:"shared_budget"`
	ActorBudget  uint64 `json:"actor_budget"`
}

// Separate a diagnosis-only offer from declining an available retry.
// Model counts include offered replies even if the task has changed.
// Keep, Check and Retry require successful revalidation.
type interpreterChoiceCounts struct {
	ModelKeep  uint64 `json:"model_keep"`
	ModelCheck uint64 `json:"model_check"`
	ModelRetry uint64 `json:"model_retry"`
	Requested  uint64 `json:"requested"`
	Keep       uint64 `json:"keep"`
	Check      uint64 `json:"check"`
	Retry      uint64 `json:"retry"`
	Executed   uint64 `json:"executed"`
	Advanced   uint64 `json:"advanced"`
}

type interpreterChoices struct {
	Activity  interpreterChoiceCounts `json:"activity,omitzero"`
	NPC       interpreterChoiceCounts `json:"npc,omitzero"`
	Path      interpreterChoiceCounts `json:"path_without_retry,omitzero"`
	Retryable interpreterChoiceCounts `json:"path_with_retry,omitzero"`
}

// Count decisions before a model request. These are neither unique actors
// nor model outcomes. A shared pause can wait first and be reviewed later.
type scriptHelpRouting struct {
	SharedBudgetWaits        uint64 `json:"shared_budget_waits,omitempty"`
	SharedBudgetSent         uint64 `json:"shared_budget_sent,omitempty"`
	PlayerOffers             uint64 `json:"player_offers,omitempty"`
	PlayerAttempts           uint64 `json:"player_attempts,omitempty"`
	InterpreterRetries       uint64 `json:"interpreter_retries,omitempty"`
	InterpreterItemHandbacks uint64 `json:"interpreter_item_handbacks,omitempty"`
	InterpreterChecks        uint64 `json:"interpreter_checks,omitempty"`
	SharedGatePauses         uint64 `json:"shared_gate_pauses,omitempty"`
	SharedWaits              uint64 `json:"shared_waits,omitempty"`
	SharedUnclassified       uint64 `json:"shared_unclassified,omitempty"`
	SharedChecks             uint64 `json:"shared_checks,omitempty"`
}

// Split WithRetry by the original offer. First steps count requests that
// actually moved. Mixed counts the first switch even on interrupted walks.
// Arrival buckets partition advances by the sources used
// across all successful steps, including replans after a blocked tile.
type pathRetryCounts struct {
	interpreterChoiceCounts
	FirstLearned     uint64 `json:"first_learned"`
	FirstOrdinary    uint64 `json:"first_ordinary"`
	Mixed            uint64 `json:"mixed"`
	AdvancedLearned  uint64 `json:"advanced_learned_only"`
	AdvancedOrdinary uint64 `json:"advanced_ordinary_only"`
	AdvancedMixed    uint64 `json:"advanced_mixed"`
}

type pathRetryWalk struct {
	counts                    *pathRetryCounts
	learned                   bool // source of the currently cached path
	usedLearned, usedOrdinary bool
}

func (p *pathRetryWalk) moved(arrived bool) {
	if p.counts == nil {
		return
	}
	if !p.usedLearned && !p.usedOrdinary {
		if p.learned {
			p.counts.FirstLearned++
		} else {
			p.counts.FirstOrdinary++
		}
	} else if p.learned && !p.usedLearned || !p.learned && !p.usedOrdinary {
		p.counts.Mixed++
	}
	if p.learned {
		p.usedLearned = true
	} else {
		p.usedOrdinary = true
	}
	if arrived {
		switch {
		case p.usedLearned && p.usedOrdinary:
			p.counts.AdvancedMixed++
		case p.usedLearned:
			p.counts.AdvancedLearned++
		default:
			p.counts.AdvancedOrdinary++
		}
	}
}

type sharedPathChoices struct {
	WithRetry     interpreterChoiceCounts `json:"with_retry,omitzero"`
	WithoutRetry  interpreterChoiceCounts `json:"without_retry,omitzero"`
	LearnedHit    pathRetryCounts         `json:"learned_hit,omitzero"`
	OrdinaryOffer pathRetryCounts         `json:"ordinary_offer,omitzero"`
}

func (s *ScriptHelpStatus) trackPathChoices(e *entity, q *assistHelpRequest) {
	g := &s.PlayerPaths
	if e.aiActor != nil {
		g = &s.ResidentPaths
	}
	if !slices.Contains(q.plan.Options, "retry") {
		q.choices = &g.WithoutRetry
		return
	}
	q.choices = &g.WithRetry
	q.walk.counts = &g.OrdinaryOffer
	if q.plan.LearnedPath {
		q.walk.counts = &g.LearnedHit
	}
}

// One row per endpoint, counting requests that offered a priced fill.
// Paid counts the first debit even if the bill shrank or the return was
// interrupted. Executed retains the full-quote settlement definition.
type sharedFillCounts struct {
	Requested uint64 `json:"requested"`
	ModelFill uint64 `json:"model_fill"`
	Keep      uint64 `json:"keep"`
	Check     uint64 `json:"check"`
	Fill      uint64 `json:"fill"`
	Started   uint64 `json:"started"`
	Paid      uint64 `json:"paid"`
	Executed  uint64 `json:"executed"`
	Advanced  uint64 `json:"advanced"`

	// A smaller bill can still resume the original step. These observations
	// never contribute to full-quote execution or knowledge attribution.
	ReducedResumed  uint64 `json:"reduced_resumed"`
	ReducedAdvanced uint64 `json:"reduced_advanced"`
	ReducedPaused   uint64 `json:"reduced_paused"`
}

type ScriptHelpStatus struct {
	PlayerFills   sharedFillCounts   `json:"player_fills,omitzero"`
	ResidentFills sharedFillCounts   `json:"resident_fills,omitzero"`
	PlayerPaths   sharedPathChoices  `json:"player_paths,omitzero"`
	ResidentPaths sharedPathChoices  `json:"resident_paths,omitzero"`
	Routing       scriptHelpRouting  `json:"routing,omitzero"`
	SharedSkips   scriptHelpSkips    `json:"shared_assist_skips,omitzero"`
	Choices       interpreterChoices `json:"interpreter_choices,omitzero"`
	Skips         scriptHelpSkips    `json:"interpreter_skips,omitzero"`
	Player        ScriptHelpStats    `json:"player"`
	Resident      ScriptHelpStats    `json:"resident"`
}

type assistHelpRequest struct {
	reduced   bool // observe the resumed step without full-quote credit
	fills     *sharedFillCounts
	walk      pathRetryWalk
	choices   *interpreterChoiceCounts // original path or interpreter group, retained through execution
	skips     *scriptHelpSkips
	route     activities.Route
	goal      aiWaypoint
	from      assistRoutePoint
	stats     *ScriptHelpStats
	plan      assistHelpPlan
	deadline  time.Time
	choice    string
	previewID string
	ledger    *residentWorkLedger
}

// A cleared pause (for example after launching a fill) does not create
// a second diagnostic opportunity when control returns to the same step.
type assistHelpDenial uint8

const (
	assistHelpNone assistHelpDenial = iota
	assistHelpUnsupported
	assistHelpLimited
)

type assistHelpState struct {
	budgetAt    time.Time // one wake-up per pause, never a reservation
	countedWait bool      // per pause, independent of the planner patience deadline
	denial      assistHelpDenial
	unresolved  *ScriptHelpStats // survives a failed fill or another pause until handback

	progress        *assistHelpRequest
	pauseID         string
	checkpoint      assistHelpCheckpoint
	target          activities.Route
	failure         assistTaskReason
	attempts, calls int
	request         *assistHelpRequest
	residentAsked   map[assistHelpCheckpoint]bool // retained across retries and resupply for this task
}

func (s *assistHelpState) clearPause() {
	s.pauseID, s.request, s.progress = "", nil, nil
	s.denial = assistHelpNone
	s.countedWait = false
	s.budgetAt = time.Time{}
}

func (w *World) assistHelpCheckpoint(e *entity, task *playerAssistTask) assistHelpCheckpoint {
	route := task.help.target
	if task.reason == assistReasonPath && task.hasRoute {
		route = task.route
	}
	c := assistHelpCheckpoint{Script: task.plan.ID, Step: task.waypoint, Action: route.Action, Floor: e.floor,
		TargetFloor: route.To, Target: route.At}
	if t := task.training; t != nil {
		c.Script, c.Step = playerTrainingID(t.destination), t.step
		if route := t.destination.script; route != nil && t.step >= 0 && t.step < len(route.Steps) {
			step := assistWalkTarget(route.Steps[t.step])
			c.Action, c.TargetFloor, c.Target = step.Action, step.To, step.At
		}
	} else if task.journey != nil {
		c.Script = task.journey.ID
	}
	return c
}

const assistHelpCallLimit = 3

func (w *World) noteAssistHelpPause(e *entity, task *playerAssistTask) {
	s := &task.help
	if q := s.progress; q != nil && q.reduced && q.plan.Checkpoint == w.assistHelpCheckpoint(e, task) {
		q.fills.ReducedPaused++
	}
	s.clearPause()
	s.denial = assistHelpUnsupported
	switch task.reason {
	case assistReasonMissingItem, assistReasonPath, assistReasonNPC, assistReasonAction:
	default:
		return
	}
	if task.care != nil {
		return
	}
	checkpoint := w.assistHelpCheckpoint(e, task)
	if checkpoint == s.checkpoint && task.reason == s.failure {
		s.attempts++
	} else {
		s.checkpoint, s.failure, s.attempts = checkpoint, task.reason, 1
	}
	if s.calls >= assistHelpCallLimit {
		s.denial = assistHelpLimited
		return
	}
	s.denial = assistHelpNone
	s.pauseID = strconv.FormatUint(assistHelpSequence.Add(1), 10)
	if e.aiActor == nil && w.aiActors != nil {
		w.aiActors.scriptHelp.Routing.PlayerOffers++
	}
}

// Snapshot only allowlisted, server-derived fields. In particular, task
// detail can contain NPC dialogue or other free text.
func (w *World) assistHelpPlan(e *entity, task *playerAssistTask) assistHelpPlan {
	p := assistHelpPlan{assistHelpFacts: assistHelpFacts{
		QuestKnowledge: w.assistQuestKnowledge(e, task), Checkpoint: task.help.checkpoint, Failure: task.reason,
		Map: e.floor, At: activities.Point{e.x, e.y}, Attempts: task.help.attempts, Options: []string{"keep", "check"},
	}}
	p.noteSceneryObstacle()
	if s := task.gap; s != nil {
		shortfall := *s
		shortfall.Have = w.contractItemCount(e, s.Item)
		p.Item, p.Need, p.Have = w.contractItemName(s.Item), s.Need, shortfall.Have
		if e.busy() || e.isFollower() || e.window != nil {
			return p
		}
		if shortfall.Have >= s.Need {
			if p.QuestKnowledge != nil && p.QuestKnowledge.Caves != nil && strings.HasPrefix(s.Item.Name, "feather:") {
				p.retryFeather = s.Item.Name
			}
			p.Options = append(p.Options, "retry")
		} else if p.Attempts == 1 && w.rebirthFillAllowed(e, task) && w.genouDepartureBlock(e, task.plan) == "" {
			_, order := w.playerGaps(e, []scriptShortfall{shortfall}, nil)
			if gold := supplyOrderTotal(order); gold > 0 && w.assistHelpCanReturn(e, order[0].shop) &&
				(!isResident(e) || gold <= w.residentAssistHelpBudget(e, task)) {
				p.FillGold, p.items, p.shop = gold, supplyConfirmItems(order), order[0].shop
				p.Options = append(p.Options, "fill")
				if len(order) == 1 {
					if w.nativeTravelKnowledge(&p.assistHelpFacts, e, order[0], p.Need, p.Have) {
						p.ForumFeatherUse = forumFeatherUseNote
					}
				}
			}
		}
	} else if task.reason == assistReasonPath && task.hasRoute && task.route.Floor == e.floor {
		p.plainWalk = w.plainAssistWalk(e, task, p.Checkpoint)
		if p.Attempts == 1 && !e.busy() && !e.isFollower() && e.window == nil {
			w.offerPathRetry(e, task.goal, &p)
			if p.PathReachableNow && p.plainWalk {
				p.PathRecheck = plainWalkRecheck
			} else if landing, ok := w.sealTransferLanding(e, task, p); ok {
				p.landing = landing
				p.PathRecheck = sealTransferRecheck
			} else if p.PathReachableNow && w.sadonApproachConfirmed(e, task, p) {
				p.PathRecheck = sadonApproachRecheck
			}
		}
	}
	return p
}

// A training checkpoint can name a different step than the active waypoint.
// Only describe a direct walk when all three targets agree.
func (w *World) plainAssistWalk(e *entity, task *playerAssistTask, c assistHelpCheckpoint) bool {
	r, g := task.route, task.goal
	if r.Action != activities.RouteWalk || r.To != 0 || c.Action != r.Action || c.TargetFloor != 0 ||
		c.Floor != e.floor || c.Target != r.At || g != (aiWaypoint{x: r.At[0], y: r.At[1]}) || g.reached(e.x, e.y) {
		return false
	}
	_, warp := w.game.WarpAt(e.floor, g.x, g.y)
	return !warp
}

// The executing walkers use aiResidentPath. Check the same learned
// approaches and visited-node cap here, without a shorter distance limit.
func (w *World) offerPathRetry(e *entity, goal aiWaypoint, p *assistHelpPlan) {
	p.LearnedPath = len(w.learnedAssistPath(e, goal)) > 0
	p.PathReachableNow = p.LearnedPath || len(w.searchAIResidentPath(e, e.x, e.y, goal, 0)) > 0
	if p.PathReachableNow {
		p.PathRecheck = "暂停后已从当前位置重新规划出通往原目标的路线，入口资格仍需核对。重试只恢复原步骤，仍需通过原生校验。"
		p.Options = append(p.Options, "retry")
	}
}

func (w *World) residentAssistHelpBudget(e *entity, task *playerAssistTask) int {
	budget := min(w.residentDiscretionaryGold(e), task.goldRemaining)
	if t := task.training; t != nil {
		budget = min(t.budget, w.residentDiscretionaryGold(e))
		if g := t.goal; g != nil && g.cond.Gold > 0 {
			budget = min(budget, max(0, g.cond.Gold-g.spent))
		}
	}
	return budget
}

func (w *World) AssistHelp(id int, command proto.AssistHelp) {
	w.Do(func() {
		e := w.players[id]
		if e == nil || e.aiActor != nil || e.assistTask == nil {
			return
		}
		task := e.assistTask
		s := &task.help
		if task.state != "paused" || command.PauseID == "" || s.pauseID != command.PauseID {
			return
		}
		if command.PreviewID != "" {
			if q := s.request; q != nil && q.previewID == command.PreviewID {
				s.request = nil
				if w.now().Before(q.deadline) && w.applyAssistHelp(e, task, q) {
					return
				}
				sendAssistHelp(e, s.pauseID, "stale", "条件或报价已变化，原步骤仍暂停。", "")
			}
			return
		}
		if s.request != nil {
			return
		}
		if s.calls >= assistHelpCallLimit {
			sendAssistHelp(e, s.pauseID, "kept", "本次任务的诊断次数已用完，可以继续手动处理。", "")
			return
		}
		if w.aiActors != nil {
			w.aiActors.scriptHelp.Routing.PlayerAttempts++
		}
		if !w.askAssistHelp(e, task) {
			sendAssistHelp(e, s.pauseID, "unavailable", "诊断暂不可用，可以继续手动处理。", "")
		}
	})
}

func sendAssistHelp(e *entity, id, state, detail, previewID string) {
	e.client.Send(&proto.AssistHelpStatus{PauseID: id, State: state, Detail: detail, PreviewID: previewID})
}

func (w *World) askAssistHelp(e *entity, task *playerAssistTask) bool {
	q := &assistHelpRequest{plan: w.assistHelpPlan(e, task)}
	if w.aiActors != nil {
		if isResident(e) {
			q.skips = &w.aiActors.scriptHelp.SharedSkips
		}
		if slices.Contains(q.plan.Options, "fill") {
			q.fills = &w.aiActors.scriptHelp.PlayerFills
			if e.aiActor != nil {
				q.fills = &w.aiActors.scriptHelp.ResidentFills
			}
		} else if q.plan.Failure == assistReasonPath {
			w.aiActors.scriptHelp.trackPathChoices(e, q)
		}
	}
	if !w.requestScriptHelp(e, q, func(choice string, timedOut bool) {
		w.settleAssistHelp(e, task, q, choice, timedOut)
	}) {
		return false
	}
	s := &task.help
	s.unresolved = q.stats
	s.request = q
	s.calls++
	if e.aiActor == nil {
		sendAssistHelp(e, s.pauseID, "pending", "正在诊断当前步骤…", "")
	} else {
		if s.residentAsked == nil {
			s.residentAsked = make(map[assistHelpCheckpoint]bool)
		}
		s.residentAsked[s.checkpoint] = true
	}
	return true
}

// Both executors use the same per-actor and shared model budgets, prompt,
// cooldown and counters. Apply replies only on the world loop.
func (w *World) requestScriptHelp(e *entity, q *assistHelpRequest, settle func(string, bool)) bool {
	if w.aiActors == nil || w.aiActors.brain == nil || w.aiContext == nil || w.aiContext.Err() != nil ||
		(w.aiActors.brain.residentOnly && !isResident(e)) {
		if q.skips != nil {
			q.skips.Provider++
		}
		return false
	}
	brain, actor, now := w.aiActors.brain, e.aiActor, w.now()
	if actor != nil && actor.planning {
		if q.skips != nil {
			q.skips.Planning++
		}
		return false
	}
	select {
	case brain.decisions <- struct{}{}:
	default:
		if q.skips != nil {
			q.skips.Busy++
		}
		return false
	}
	// Keep ordinary diagnoses on shared capacity. A stalled resident
	// can also use the same reserved slots as a blocked ledger review.
	pool := aiModelPoolShared
	if _, full := brain.modelBudgetFull(now, pool); full && isResident(e) {
		pool = aiModelPoolStall
	}
	if _, full := brain.modelBudgetFull(now, pool); full {
		if q.skips != nil {
			q.skips.SharedBudget++
		}
		<-brain.decisions
		return false
	}
	if actor != nil && !actor.takeModelCall(now) {
		if q.skips != nil {
			q.skips.ActorBudget++
		}
		<-brain.decisions
		return false
	}
	brain.spendModelBudget(now, pool)
	w.aiActors.modelUsage.call(now, aiModelKindScriptHelp)
	if actor != nil {
		actor.planning = true
	}
	q.deadline = now.Add(assistHelpDeadline)
	q.stats = &w.aiActors.scriptHelp.Player
	if actor != nil {
		q.stats = &w.aiActors.scriptHelp.Resident
		q.ledger = actor.resident.workLedger
		actor.resident.nextScriptHelp = now.Add(4 * time.Minute)
	}
	q.recordRequest()
	go func() {
		defer func() { <-brain.decisions }()
		deadline, cancel := context.WithTimeout(w.aiContext, assistHelpDeadline)
		defer cancel()
		ctx, usage := WithDialogueTokenUsage(deadline)
		var reply actorDecision
		if brain.residentOnly {
			reply = askScopedResidentHelp(ctx, brain, q.plan)
		} else {
			reply = askActorModel(ctx, brain, q.plan.prompt(), q.plan.assistHelpFacts)
		}
		timedOut := deadline.Err() != nil
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			w.aiActors.modelUsage.tokens(w.now(), aiModelKindScriptHelp, usage)
			if actor != nil && actor.entity == e {
				actor.planning = false
			}
			q.recordModelReply(reply.Goal)
			settle(reply.Goal, timedOut)
		})
	}()
	return true
}

// Render after the model snapshot has been rechecked. Inventory or shops
// may differ from the original pause. Keep player remedies out of history.
func (w *World) itemHelpDetail(e *entity, task *playerAssistTask, p assistHelpPlan) string {
	if task.gap == nil || p.Item == "" || p.Need <= 0 {
		return "请核对当前步骤的缺项和原生补给来源，补齐后继续。"
	}
	if p.Have >= p.Need {
		return fmt.Sprintf("「%s」已备齐，可继续原步骤。", p.Item)
	}
	detail := fmt.Sprintf("「%s」还缺 %d 件。", p.Item, p.Need-p.Have)
	if e.aiActor != nil {
		return detail + "交回台账核对补给。"
	}
	s := *task.gap
	s.Have = p.Have
	gaps, _ := w.playerGaps(e, []scriptShortfall{s}, nil)
	return detail + w.taskItemRemedy(e, task, s, gaps[0].remedy) + p.playerFeatherNote()
}

func (w *World) settleAssistHelp(e *entity, task *playerAssistTask, q *assistHelpRequest, choice string, timedOut bool) {
	s := &task.help
	if w.players[e.id] != e || e.assistTask != task || task.state != "paused" || s.request != q || q.choice != "" {
		return
	}
	state, detail, confirmable := "kept", "保留当前暂停，处理条件后继续原步骤。", false
	switch {
	case timedOut || !w.now().Before(q.deadline):
		if q.stats != nil {
			q.stats.Timeout++
		}
		state, detail = "timeout", "诊断超时，已保留原步骤。"
	case !q.plan.matches(w.assistHelpPlan(e, task)):
		state, detail = "stale", "当前条件已变化，请重新诊断。"
	case !slices.Contains(q.plan.Options, choice):
		state, detail = "unavailable", "未得到可用建议，已保留原步骤。"
	default:
		if q.stats != nil {
			q.recordChoice(choice)
		}
		q.choice = choice
		switch choice {
		case "keep":
			// A verified next step is useful even when the model declines to retry.
			// Retain the pause and all normal authorization checks.
			if q.plan.PathRecheck == sealTransferRecheck {
				detail += " " + sealTransferRecheck
			}
			if k := q.plan.QuestKnowledge; k != nil && (k.Phase == "pet-approach" || task.start.ID == marjuApproachID || task.shinzoGuide() != "" || task.sceneryGuide() != "" || (heroGuidePlan(task.plan.ID) || classicGuidePlan(task.plan.ID))) {
				detail += " " + k.summary()
			}
		case "fill":
			state, confirmable = "preview", true
			if e.aiActor == nil {
				detail = w.itemHelpDetail(e, task, q.plan) + fmt.Sprintf("（最多支付 %d 石币，确认后补齐并继续原步骤）", q.plan.FillGold)
			}
		case "retry":
			state, detail, confirmable = "preview", "重新检查当前条件并从原步骤继续。", true
			if q.plan.PathRecheck == sealTransferRecheck {
				detail = sealTransferRecheck
			}
		case "check":
			switch q.plan.Failure {
			case assistReasonMissingItem:
				detail = w.itemHelpDetail(e, task, q.plan)
			case assistReasonPath:
				detail = "请核对入口和所在地图，绕开障碍后继续。"
				if q.plan.plainWalk {
					detail = q.plan.walkCheckDetail()
				} else if q.plan.PathRecheck == sealTransferRecheck {
					detail = sealTransferRecheck
				} else if q.plan.PathRecheck == sadonApproachRecheck {
					detail = "已找到走近老人萨顿的路线，请核对接取条件后继续。"
				} else if q.plan.PathReachableNow {
					detail = "已找到通往原目标的路线，继续时仍会核对入口条件。"
				}
				if k := q.plan.QuestKnowledge; k != nil {
					detail = k.summary() + " " + detail
				}
			case assistReasonNPC, assistReasonAction:
				if k := q.plan.QuestKnowledge; k != nil {
					detail = k.summary()
				} else if q.plan.Failure == assistReasonNPC {
					detail = "请在游戏中核对通关员及其任务前置条件，满足后继续。"
				}
			}
		}
	}
	if e.aiActor != nil {
		if confirmable && w.residentLedgerPlannerEnabled() && q.ledger != nil &&
			e.aiActor.resident.workLedger == q.ledger && !q.ledger.fromPreviousLife(e) && w.applyAssistHelp(e, task, q) {
			if choice == "fill" {
				detail = fmt.Sprintf("已安排补给「%s」×%d，等待回到原步骤。", q.plan.Item, q.plan.Need-q.plan.Have)
			}
			w.recordAIProfile(e.aiActor, "脚本求助回执", detail)
			return
		}
		if confirmable {
			detail = "原步骤恢复条件已变化，交回台账处理。"
		}
		// The resident step owns the handback and records it once.
		q.choice = "keep"
		w.recordAIProfile(e.aiActor, "脚本求助回执", detail)
		return
	}
	if confirmable {
		q.deadline = w.now().Add(30 * time.Second)
		q.previewID = strconv.FormatUint(assistHelpSequence.Add(1), 10)
	} else {
		s.request = nil
	}
	sendAssistHelp(e, s.pauseID, state, detail, q.previewID)
}

func (w *World) applyAssistHelp(e *entity, task *playerAssistTask, q *assistHelpRequest) bool {
	if !slices.Contains(q.plan.Options, q.choice) || !q.plan.matches(w.assistHelpPlan(e, task)) {
		return false
	}
	q.from = assistRoutePoint{e.floor, e.x, e.y}
	q.route, q.goal = task.route, task.goal
	switch q.choice {
	case "retry":
		// Recompute the path while keeping the cursor on the blocked route.
		// The native executor still selects a new cursor if the route changes.
		keepRoute := task.reason == assistReasonPath && task.hasRoute
		w.resumePlayerAssistTask(e, task, "条件复核通过，继续原步骤")
		task.hasRoute = keepRoute
		if q.stats != nil {
			q.recordExecution()
			task.help.progress = q
		}
	case "fill":
		s := *task.gap
		s.Have = q.plan.Have
		cmd := proto.AssistTaskControl{FillItems: q.plan.items, FillGold: q.plan.FillGold}
		origin := assistRoutePoint{e.floor, e.x, e.y}
		fill, why := w.startGapFill(e, cmd, []scriptShortfall{s}, nil, gapFollowUp{resume: task, returnTo: &origin, help: q})
		if why != "" {
			return false
		}
		if counts := q.fills; counts != nil {
			counts.Started++
			supply := fill.care.supply
			supply.onBought = func(_ *World, _ *entity, _ supplyLine, spent int) {
				if spent > 0 {
					counts.Paid++
					supply.onBought = nil
				}
			}
		}
	default:
		return false
	}
	return true
}

// Used only where the resident would otherwise hand the paused script back.
func (w *World) stepResidentAssistHelp(e *entity, task *playerAssistTask) bool {
	if w.aiActors == nil || e.assistTask != task {
		return false
	}
	// Only classify a fresh handback. A pending or settled request already
	// belongs to the model counters even if the planner was disabled meanwhile.
	if task.help.pauseID == "" && task.help.denial == assistHelpNone {
		if task.help.request == nil {
			w.aiActors.scriptHelp.Routing.SharedUnclassified++
		}
		return false
	}
	if task.help.request == nil && task.help.budgetAt.IsZero() {
		w.aiActors.scriptHelp.Routing.SharedChecks++
	}
	skips := &w.aiActors.scriptHelp.SharedSkips
	l := e.aiActor.resident.workLedger
	switch {
	case !w.residentLedgerPlannerEnabled():
		if task.help.request == nil {
			skips.Disabled++
		}
		return false
	case task.help.denial == assistHelpLimited:
		skips.Limit++
		return false
	case task.help.denial == assistHelpUnsupported:
		skips.Unsupported++
		return false
	case l == nil || l.fromPreviousLife(e):
		if task.help.request == nil {
			skips.Ledger++
		}
		return false
	}
	if q := task.help.request; q != nil {
		if q.choice != "" {
			return false
		}
		if w.now().Before(q.deadline) {
			return true
		}
		q.choice = "keep"
		if q.stats != nil {
			q.stats.Timeout++
		}
		w.recordAIProfile(e.aiActor, "脚本求助回执", "诊断超时，交回台账处理。")
		return false
	}
	if task.help.residentAsked[task.help.checkpoint] {
		skips.Used++
		return false
	}
	if w.now().Before(e.aiActor.resident.nextScriptHelp) {
		skips.Cooldown++
		return false
	}
	now := w.now()
	if task.help.budgetAt.IsZero() {
		if at := w.residentHelpBudgetAt(e.aiActor, now); at.After(now) && at.Sub(now) <= 30*time.Second {
			task.help.budgetAt = at
			w.aiActors.scriptHelp.Routing.SharedBudgetWaits++
			return true
		}
	} else if now.Before(task.help.budgetAt) {
		return true
	}
	// Rebuild current options and acquire capacity normally. If another caller
	// won the slot, hand back immediately instead of waiting another window.
	sent := w.askAssistHelp(e, task)
	if sent && !task.help.budgetAt.IsZero() {
		w.aiActors.scriptHelp.Routing.SharedBudgetSent++
	}
	return sent
}

// A resident needs one of the two eligible pools AND personal capacity.
// Exchange slots are never available for diagnostics.
func (w *World) residentHelpBudgetAt(p *aiActorProfile, now time.Time) time.Time {
	b := w.aiActors.brain
	if b == nil || p.planning || w.aiContext == nil || w.aiContext.Err() != nil {
		return time.Time{}
	}
	select {
	case b.decisions <- struct{}{}:
		defer func() { <-b.decisions }()
	default:
		return time.Time{}
	}
	return b.residentBudgetAtLocked(p, now)
}

// All lines share the budget rings. The caller must hold b.decisions.
func (b *AIActorBrain) residentBudgetAtLocked(p *aiActorProfile, now time.Time) time.Time {
	at := now
	if _, full := b.modelBudgetFull(now, aiModelPoolStall); full {
		oldest := b.planningCalls[0]
		if b.stallCalls[0].Before(oldest) {
			oldest = b.stallCalls[0]
		}
		at = oldest.Add(aiModelWindow)
	}
	if personal := p.modelCalls[0].Add(aiModelWindow); !p.modelCalls[0].IsZero() && personal.After(at) {
		at = personal
	}
	return at
}

func (w *World) cancelResidentAssistHelpFill(e *entity, original *playerAssistTask) {
	if fill := e.assistTask; fill != nil && fill.after != nil && fill.after.resume == original {
		w.cancelAssistTask(e, fill)
	}
}

// A diagnosis can offer a purchase only if the existing supply route can
// bring the actor back to the original floor. A blocked return holds the
// original step and never starts another purchase.
func (w *World) assistHelpCanReturn(e, shop *entity) bool {
	c, side := w.supplyCircuit(e)
	probe := &entity{floor: shop.floor, x: shop.x, y: shop.y, aiActor: e.aiActor}
	for range 3 {
		if probe.floor == e.floor {
			return true
		}
		if c == nil {
			return false
		}
		goal, why := supplyLeg(probe, c, side, e.floor)
		if why != "" || goal.exitFloor == 0 || goal.exitFloor == probe.floor {
			return false
		}
		probe.floor = goal.exitFloor
	}
	return false
}

func (w *World) stepAssistHelpReturn(e *entity, fill *playerAssistTask) bool {
	if fill.after == nil || fill.after.returnTo == nil {
		return false
	}
	to := *fill.after.returnTo
	// A new route handles its own approach once back in the village.
	// Only a suspended step needs its exact position restored.
	if e.floor == to.Floor && (fill.after.start != nil || (e.x == to.X && e.y == to.Y)) {
		return false
	}
	goal := aiWaypoint{x: to.X, y: to.Y}
	if e.floor != to.Floor {
		if c := fill.care.circuit; c != nil {
			goal, _ = supplyLeg(e, c, fill.care.side, to.Floor)
		}
		if goal.exitFloor == 0 {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "请回到原步骤的位置后继续")
			return true
		}
	}
	fill.sendStatus(e, "running", "补给已处理，返回原步骤的位置", false)
	w.walkPlayerAssistRoute(e, fill, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
	return true
}

// A second pause invalidates progress, but the resident may still hand
// the unresolved request back to its planner.
func (s *assistHelpState) advance() {
	if q := s.progress; q != nil {
		s.progress = nil
		s.unresolved = nil
		if q.reduced {
			q.fills.ReducedAdvanced++
			return
		}
		q.recordAdvance()
	}
}

// Called only after an actual movement by the script executor, including
// paced steps between regular ticks. Never infer progress from a later tick.
func (task *playerAssistTask) helpMoved(e *entity, route activities.Route, goal aiWaypoint, from assistRoutePoint, landed bool) {
	q := task.help.progress
	if q == nil {
		return
	}
	if q.from != from {
		task.help.progress = nil
		return
	}
	q.from = assistRoutePoint{e.floor, e.x, e.y}
	floor := from.Floor
	c := q.plan.Checkpoint
	// A path retry targets the exact navigation goal, including intermediate
	// checkpoints before a later warp and the approach to an NPC.
	if q.plan.Failure == assistReasonPath {
		if !samePlayerAssistRoute(q.route, route) || goal != q.goal || c.Floor != floor ||
			c != task.help.checkpoint {
			task.help.progress = nil
			return
		}
		arrived := goal.exitFloor != 0 && e.floor == goal.exitFloor && landed ||
			goal.exitFloor == 0 && floor == e.floor && goal.reached(e.x, e.y)
		q.walk.moved(arrived)
		if arrived {
			task.help.advance()
		}
		return
	}
	if t := task.training; t != nil {
		d := t.destination
		if c.Script != playerTrainingID(d) {
			task.help.progress = nil
			return
		}
		if c.Step < 0 && c.Action == "" {
			if route.Action == activities.RouteWalk && route.At == (activities.Point{d.anchor.x, d.anchor.y}) && playerAssistTransport(d) && d.floor == e.floor && d.anchor.reached(e.x, e.y) &&
				(q.plan.Map != d.floor || !d.anchor.reached(q.plan.At[0], q.plan.At[1])) {
				task.help.advance()
			}
			return
		}
		if c.Step >= 0 && t.step != c.Step {
			task.help.progress = nil
			return
		}
	} else if task.waypoint != c.Step {
		task.help.progress = nil
		return
	}
	if c.Floor != floor || c.TargetFloor != route.To || c.Action != route.Action || c.Target != route.At {
		task.help.progress = nil
		return
	}
	if route.To != 0 && e.floor == route.To && floor != e.floor ||
		route.To == 0 && e.floor == floor && goal.reached(e.x, e.y) && route.Action == "walk" {
		task.help.advance()
	}
}

func (w *World) useAssistHelpFeather(e *entity, task *playerAssistTask, slot int, item *Item, destination int) {
	q := task.help.progress
	if q != nil && (q.plan.Checkpoint != w.assistHelpCheckpoint(e, task) || e.floor == destination || q.plan.Checkpoint.TargetFloor != destination) {
		task.help.progress = nil
	}
	w.useWarp(e, slot, w.itemDef(item))
	if e.floor == destination {
		task.help.advance()
	}
}

// A path retry needs independent movement evidence even when an external
// inventory change lets the training cursor skip a collection step.
func (s *assistHelpState) trainingAdvanced(q *assistHelpRequest, action string) {
	if s.progress == q && q.plan.Failure != assistReasonPath && action != activities.RouteWalk {
		s.advance()
	}
}

func (p *assistHelpPlan) noteSceneryObstacle() {
	// A sightseeing guide describes the destination. Preserve the
	// immediate obstacle both in the model snapshot and in its receipt.
	if k := p.QuestKnowledge; k != nil && k.SceneryLevel > 0 {
		switch p.Failure {
		case assistReasonNPC:
			k.Next = "请先核对通关员的对话和任务前置条件，满足后再继续。景点提示：" + k.Next
		case assistReasonAction:
			k.Next = "请先核对当前步骤的操作条件。景点提示：" + k.Next
		}
	}
}
