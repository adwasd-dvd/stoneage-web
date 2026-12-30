package world

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	residentLedgerRequestTimeout  = 8 * time.Second
	residentLedgerPlanDeadline    = 30 * time.Second
	residentLedgerPlanRetry       = 15 * time.Second
	residentLedgerPlanGap         = time.Minute
	residentLedgerPlanEventWindow = 10 * time.Minute
	residentLedgerPlanMargin      = .5
)

type ledgerChoicesKey struct{}

// WithLedgerChoices scopes output formatting to this one ledger request.
// Providers never infer permission from a prompt or player-supplied text.
func WithLedgerChoices(ctx context.Context, options []string) context.Context {
	return context.WithValue(ctx, ledgerChoicesKey{}, slices.Clone(options))
}

// LedgerChoices returns a copy. Execution still checks the original offer
// and the current world before applying any choice.
func LedgerChoices(ctx context.Context) []string {
	options, _ := ctx.Value(ledgerChoicesKey{}).([]string)
	return slices.Clone(options)
}

const residentLedgerPlannerPrompt = "台账规划：根据 ledger 里的目标和暂停、ledgerPlanGaps 缺项、ledgerPlanFailure 最近失败与 ledgerPlanFacts 当前游戏事实，选择 options 里的一个完整 ID。action/ 是规则已筛过的下一步，action/supply/ 是按原生来源核对的补给报价；expectedProduces 是脚本声明的预期产物，未知来源或能力缺失仅作诊断。愿望可以选 wish/ 提高已有愿望的优先级。缺项未解决时只能选其他已提供的动作，不得自行指定交易、价格、步骤或新愿望。keep 表示保留规则计划。只输出含 goal 的 JSON。"

type residentLedgerPlanEvents uint8

const (
	ledgerPlanLife residentLedgerPlanEvents = 1 << iota
	ledgerPlanCompleted
	ledgerPlanChanged
	ledgerPlanBlocked
	ledgerPlanReview
	ledgerPlanGapRetry
	ledgerPlanForumRefresh // internal until rechecked at dispatch
	ledgerPlanHuntRefresh
)

func (events residentLedgerPlanEvents) label() string {
	var labels []string
	for i, label := range []string{"本世开始", "目标完成", "重要状态变化", "持续受阻", "定期复盘"} {
		if events&(1<<i) != 0 {
			labels = append(labels, label)
		}
	}
	return strings.Join(labels, "、")
}

// First failing check wins. A callback may carry an empty or invalid reply;
// its arrival only indicates that the model worker has returned.
type ledgerStaleReasons struct {
	Event         uint64 `json:"event"`
	Floor         uint64 `json:"floor"`
	Life          uint64 `json:"life"`
	Goal          uint64 `json:"goal"`
	IntentUntil   uint64 `json:"intent_until"`
	Busy          uint64 `json:"busy"`
	Wish          uint64 `json:"wish"`
	Action        uint64 `json:"action"`
	SupplyNeed    uint64 `json:"supply_need"`
	SupplyQuote   uint64 `json:"supply_quote"`
	TrainingQuote uint64 `json:"training_quote"`
}

// Outcomes are exclusive per model-dispatched script run. No free text
// from the script or character can enter the public status snapshot.
type residentPlanScriptOutcomes struct {
	Useful        uint64 `json:"useful"`
	NoProgress    uint64 `json:"no_progress"`
	BeforeAttempt uint64 `json:"before_attempt"`
	SupplyPause   uint64 `json:"supply_pause"`
	Defeat        uint64 `json:"defeat"`
	Blocked       uint64 `json:"blocked"`
	Interrupted   uint64 `json:"interrupted"`
}

// These three reasons partition Timeout. A known model deadline wins
// when the world also reached the plan deadline before its next tick.
type ledgerTimeoutReasons struct {
	Request        uint64 `json:"request"`
	BeforeCallback uint64 `json:"before_callback"`
	AfterCallback  uint64 `json:"after_callback"`
}

// Elapsed buckets cover callbacks delivered to the world, including
// discarded replies. Neither a callback nor a fast return implies success.
// RequestDeadline and Discarded overlap the buckets and each other.
type ledgerCallbacks struct {
	Under2s         uint64 `json:"under_2s"`
	From2To5s       uint64 `json:"from_2_to_under_5s"`
	From5s          uint64 `json:"from_5s"`
	RequestDeadline uint64 `json:"request_deadline"`
	Discarded       uint64 `json:"discarded"`
}

func (c *ledgerCallbacks) record(elapsed time.Duration, timedOut, discarded bool) {
	switch {
	case elapsed < 2*time.Second:
		c.Under2s++
	case elapsed < 5*time.Second:
		c.From2To5s++
	default:
		c.From5s++
	}
	if timedOut {
		c.RequestDeadline++
	}
	if discarded {
		c.Discarded++
	}
}

// Every successful dispatch starts one action. Outcomes and wish changes
// are separate: a wish can start an action immediately or only change rank.
type ledgerDispatchActions struct {
	FareForage uint64 `json:"fare_forage"`
	Forage     uint64 `json:"forage"`
	Quest      uint64 `json:"quest"`
	Script     uint64 `json:"script"`
	Team       uint64 `json:"team"`
	Help       uint64 `json:"help"`
	Craft      uint64 `json:"craft"`
	Buy        uint64 `json:"buy"`
	Withdraw   uint64 `json:"withdraw"`
	Training   uint64 `json:"training"`
	Other      uint64 `json:"other"`
}

func (s *residentLedgerPlanStats) recordDispatch(action string) {
	s.Dispatched++
	d := &s.DispatchByAction
	switch action {
	case "fare_forage":
		d.FareForage++
	case "forage":
		d.Forage++
	case "quest":
		d.Quest++
	case "script":
		d.Script++
	case "team":
		d.Team++
	case "help":
		d.Help++
	case "craft":
		d.Craft++
	case "buy":
		d.Buy++
	case "withdraw":
		d.Withdraw++
	case "training":
		d.Training++
	default:
		d.Other++
	}
}

const ledgerForageOption = "action/forage//"

// Snapshot only the evidence accompanying the bound forage option. The
// groups can overlap. Neither authorizes a trip or implies why it was chosen.
type ledgerFareEvidence struct {
	peer, ownGap bool
}

func (e ledgerFareEvidence) record(stats *residentLedgerPlanStats, count func(*ledgerFareStats)) {
	if e.peer {
		count(&stats.PeerFare)
	}
	if e.ownGap {
		count(&stats.OwnFareGap)
	}
}

// Count requests, not witnesses. A returned choice can be discarded before
// the engine acts.
type ledgerFareStats struct {
	Requests      uint64 `json:"requests"`
	ForageReplies uint64 `json:"forage_replies"`
	Trips         uint64 `json:"trips"`
	ExpiredShort  uint64 `json:"expired_short,omitempty"`
	Funded        uint64 `json:"funded"`
	Resumed       uint64 `json:"resumed"`
	Completed     uint64 `json:"completed"`
}

type residentLedgerPlanStats struct {
	OwnFareGap         ledgerFareStats       `json:"own_fare_gap,omitzero"`
	PeerFare           ledgerFareStats       `json:"peer_fare,omitzero"`
	DispatchByAction   ledgerDispatchActions `json:"dispatch_by_action,omitzero"`
	DispatchedFromWish uint64                `json:"dispatched_from_wish,omitempty"`
	TimeoutReasons     ledgerTimeoutReasons  `json:"timeout_reasons,omitzero"`
	Callbacks          ledgerCallbacks       `json:"callbacks,omitzero"`

	ScriptOutcomes residentPlanScriptOutcomes `json:"script_outcomes"`

	StaleBeforeCallback ledgerStaleReasons `json:"stale_before_callback"`
	StaleAfterCallback  ledgerStaleReasons `json:"stale_after_callback"`

	ForumTraining ledgerForumTrainingStats `json:"forum_training,omitzero"`

	TrainingOffers       uint64 `json:"training_offers"`
	TrainingPreparations uint64 `json:"training_preparations"`
	TrainingRouteStarts  uint64 `json:"training_route_starts"`
	TrainingPetLevels    uint64 `json:"training_pet_levels"`

	FlightsPaid     uint64 `json:"flights_paid"`
	FlightsAdvanced uint64 `json:"flights_advanced"`

	ForumFlights    ledgerForumFlights    `json:"forum_flights,omitzero"`
	PersonalFlights ledgerPersonalFlights `json:"personal_flights,omitzero"`

	ForageEarned          uint64  `json:"forage_earned,omitempty"`
	ForageExpiredShort    uint64  `json:"forage_expired_short,omitempty"`
	ForageTrips           uint64  `json:"forage_trips,omitempty"`
	ForageBattleFunded    uint64  `json:"forage_battle_funded,omitempty"`
	ForageFunded          uint64  `json:"forage_funded,omitempty"`
	ForageResumed         uint64  `json:"forage_resumed,omitempty"`
	SupplyGold            uint64  `json:"supply_gold"`
	SuppliesBought        uint64  `json:"supplies_bought"`
	SuppliesWithdrawn     uint64  `json:"supplies_withdrawn"`
	SupplyFailed          uint64  `json:"supply_failed"`
	Enabled               bool    `json:"enabled"`
	Calls                 uint64  `json:"calls"`
	Life                  uint64  `json:"life"`
	Completed             uint64  `json:"completed"`
	Changed               uint64  `json:"changed"`
	Blocked               uint64  `json:"blocked"`
	Reviews               uint64  `json:"reviews"`
	BudgetWaits           uint64  `json:"budget_waits,omitempty"`
	FloorRechecksQueued   uint64  `json:"floor_rechecks_queued,omitempty"`
	FloorRechecksSent     uint64  `json:"floor_rechecks_sent,omitempty"`
	BudgetSent            uint64  `json:"budget_sent,omitempty"`
	Budget                uint64  `json:"budget"`
	Timeout               uint64  `json:"timeout"`
	Stale                 uint64  `json:"stale"`
	Invalid               uint64  `json:"invalid"`
	Kept                  uint64  `json:"kept"`
	Wishes                uint64  `json:"wishes"`
	Dispatched            uint64  `json:"dispatched"`
	DispatchFailed        uint64  `json:"dispatch_failed"`
	ScriptCompleted       uint64  `json:"script_completed"`
	ScriptFailed          uint64  `json:"script_failed"`
	AssistCompleted       uint64  `json:"assist_completed"`
	AssistFailed          uint64  `json:"assist_failed"`
	PartiesFormed         uint64  `json:"parties_formed"`
	AidSettled            uint64  `json:"aid_settled"`
	QuestsCompleted       uint64  `json:"quests_completed"`
	ScriptNetGold         int64   `json:"script_net_gold"`
	GoldSpentAtDispatch   uint64  `json:"gold_spent_at_dispatch"`
	PointsSpentAtDispatch float64 `json:"points_spent_at_dispatch"`
}

type residentLedgerPlanState struct {
	waitedForIntent            bool
	withdrawal                 *ledgerWithdrawal
	triggers                   map[string]ledgerGapIdentity
	gapRetry                   *ledgerGapRetry
	flightRetry                *ledgerFlightRecheck
	firstFlightRestored        *ledgerGapRetry
	localFirstFlight           *ledgerLocalFlightWait
	huntRefresh                *ledgerHuntQuote
	refresh                    *forumPriceRefresh
	revisit                    *residentLedgerSupplyQuote
	training                   *residentTrainingReceipt
	events                     residentLedgerPlanEvents
	until, next                time.Time
	pending                    *residentLedgerPlanRequest
	observed                   bool
	trans, level, pets, quests int
	cashReady                  bool
	blocks                     map[string]residentLedgerPlanBlock
	recentFailure              string
	wish                       string
	assist                     *residentSharedAssist
	dispatching                residentLedgerBidID
	beforeDispatch             *residentScriptRun
	script                     *residentScriptRun
}

type residentLedgerPlanGapBrief struct {
	Goal     string `json:"goal"`
	Reason   string `json:"reason"`
	Gold     int    `json:"requiredGold,omitempty"`
	Item     string `json:"item,omitempty"`
	Count    int    `json:"requiredCount,omitempty"`
	Failures int    `json:"failures"`
}

type residentLedgerPlanBlock struct {
	since       time.Time
	reason      string
	gold, count int
}

type ledgerHuntQuote struct {
	key, quest string
	gap        ledgerGapIdentity
	fare       residentEarnGoal
}

func (w *World) ledgerHuntQuote(e *entity) *ledgerHuntQuote {
	// Native forage can start at home after a return. Bind the fare
	// before the first step toward the village door.
	if e.floor != fishingVillage && e.floor != fishingOutskirts && e.floor != fishingCircuit.homeFloor {
		return nil
	}
	b := w.residentFareBlock(e)
	if b == nil || !b.blocked(w.now()) || b.filling(w.now()) {
		return nil
	}
	return &ledgerHuntQuote{b.Key, b.earnQuest, ledgerGapOf(b), *e.aiActor.resident.earnGoal}
}

type residentLedgerPlanRequest struct {
	fareEvidence                ledgerFareEvidence
	hunt                        *ledgerHuntQuote
	afterMove                   *ledgerGapRetry
	flightCheck, flightRecheck  *ledgerFlightRecheck
	flightDeferred              *ledgerGapRetry
	localFirstKey               string
	localFirstUntil             time.Time
	blocked                     bool
	training                    *residentTrainingQuote
	deadline, waitUntil         time.Time
	floor, lifeLevel, lifeTrans int
	goal                        residentLedgerBidID
	intentUntil                 time.Time
	options                     []string
	supply                      map[string]residentLedgerSupplyQuote
	reply                       string
	replied, timedOut           bool
}

type residentLedgerBidID struct{ Goal, Quest, Script string }

func residentLedgerBid(bid residentBid) residentLedgerBidID {
	return residentLedgerBidID{bid.Goal, bid.Quest, bid.Script}
}

func (id residentLedgerBidID) option() string {
	return "action/" + id.Goal + "/" + id.Quest + "/" + id.Script
}

// EnableResidentLedgerModel opts in before Run. The planner also requires
// ledger on and the adaptive resident scheduler.
func (w *World) EnableResidentLedgerModel() {
	if w.aiActors != nil {
		w.aiActors.ledgerPlanner = true
	}
}

func (w *World) residentLedgerPlannerEnabled() bool {
	return w.residentLedgerMode() == residentLedgerOn && w.aiActors.adaptiveTraining && w.aiActors.ledgerPlanner
}

func (p *residentLedgerPlanState) queue(events residentLedgerPlanEvents, now time.Time) {
	p.events |= events
	p.until = now.Add(residentLedgerPlanEventWindow)
}

func (w *World) observeResidentLedgerPlanner(e *entity, l *residentWorkLedger, now time.Time) {
	if !w.residentLedgerPlannerEnabled() {
		return
	}
	r := e.aiActor.resident
	p := &l.planner
	w.aiActors.workLedgerStats.Model.Enabled = true
	if c := p.flightRetry; c != nil {
		if why := c.ineligible(w, e, l, now); why != "" {
			w.traceLedgerFlight(e, "clear:"+why, 0)
			p.flightRetry = nil
		}
	}
	pets, quests := residentLedgerPetKinds(e), residentLedgerQuestsDone(e)
	cashReady := e.char.Gold >= w.residentCashReserve(e)+r.credit.Principal
	var events residentLedgerPlanEvents
	if !p.observed {
		p.observed = true
		events |= ledgerPlanLife
	} else {
		if e.char.Trans != p.trans || e.char.Level/5 != p.level/5 || pets != p.pets || cashReady != p.cashReady ||
			e.char.Gold-l.lastGold >= residentLedgerGoldWindfall {
			events |= ledgerPlanChanged
		}
		if quests > p.quests {
			events |= ledgerPlanCompleted
		}
	}
	p.trans, p.level, p.pets, p.quests, p.cashReady = e.char.Trans, e.char.Level, pets, quests, cashReady

	// The training ladder records no_spot only after its own wait threshold.
	// Other blocks qualify after persisting for a minute. Repeated reports of
	// the same gap are deduplicated. A changed forum range after a stale
	// reply gets one check at the normal planning interval.
	for _, block := range l.Blocked {
		if !block.blocked(now) || block.Reason != residentBlockNoSpot && now.Sub(block.Since) < time.Minute {
			continue
		}
		key := residentLedgerPlanBlock{block.Since, block.Reason, block.NeedGold, block.NeedCount}
		if refresh := block.forumRefresh; refresh != nil && !refresh.checked && !now.Before(p.next) && p.pending == nil && w.residentLedgerPlanReady(e, l) {
			refresh.checked = true
			if p.blocks[block.Key] == key && w.forumRefreshValid(e, &block, refresh) {
				p.refresh = refresh
				events |= ledgerPlanForumRefresh
			}
		}
		if p.blocks[block.Key] != key {
			if p.blocks == nil {
				p.blocks = make(map[string]residentLedgerPlanBlock)
			}
			p.blocks[block.Key] = key
			if p.triggers == nil {
				p.triggers = make(map[string]ledgerGapIdentity)
			}
			p.triggers[block.Key] = ledgerGapOf(&block)
			events |= ledgerPlanBlocked
		}
	}
	for key := range p.blocks {
		if l.block(key) == nil {
			delete(p.blocks, key)
			delete(p.triggers, key)
		}
	}
	if events != 0 {
		p.queue(events, now)
	} else if r.earnGoal != nil && p.pending == nil && !now.Before(p.next) && (p.events == 0 || !now.Before(p.until)) {
		w.queueExpiredHuntReview(e, l, now)
	}
}

func (w *World) forumRefreshValid(e *entity, b *residentWorkBlock, refresh *forumPriceRefresh) bool {
	if refresh == nil || b == nil || b.forumRefresh != refresh || !b.blocked(w.now()) || b.Reason != residentBlockItem {
		return false
	}
	state := w.residentDecisionState(e)
	best := w.residentLedgerPlanRanking(e, state)[0]
	safe := residentLedgerPlanSafe(best, state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
	fresh := w.ledgerSupplyQuote(e, b, safe)
	return fresh.attempt != nil && fresh.attempt.key == refresh.key && fresh.warning.post == refresh.post && fresh.warning.failed == 0
}

// A concurrent ordinary event must survive a withdrawal. Keep the separate
// bit until we actually get a model slot, even when earlier attempts waited.
func (w *World) ledgerDispatchEvents(e *entity, l *residentWorkLedger) residentLedgerPlanEvents {
	p := &l.planner
	events := p.events &^ (ledgerPlanForumRefresh | ledgerPlanHuntRefresh)
	if p.events&ledgerPlanHuntRefresh != 0 {
		if h := w.ledgerHuntQuote(e); h != nil && p.huntRefresh != nil && *h == *p.huntRefresh && l.block(h.key).lastHuntGap > 0 {
			events |= ledgerPlanBlocked
		}
	}
	if p.events&ledgerPlanForumRefresh != 0 {
		if p.refresh != nil && w.forumRefreshValid(e, l.block("script:"+p.refresh.key.Program), p.refresh) {
			events |= ledgerPlanBlocked
		} else {
			p.events = events
			p.refresh = nil
		}
	}
	return events
}

func (w *World) residentLedgerPlanReady(e *entity, l *residentWorkLedger) bool {
	r := e.aiActor.resident
	return !e.aiActor.retiring && e.aiActor.owner == nil && e.aiActor.entity == e && !e.busy() &&
		!r.returning && r.defeats == 0 && e.assistTask == nil && r.sharedAssist == nil &&
		r.script == nil && r.nativeRouteID == "" && r.trainingRoute == nil &&
		l.Resume == nil && len(l.ResumeNext) == 0 && !w.residentWorkFillerPending(e)
}

const residentLedgerSafeHP = 75

func residentLedgerPlanSafe(best residentBid, state residentDecisionState) bool {
	return best.Goal != "rest" && best.Goal != "build" && state.HP >= residentLedgerSafeHP
}

// Allow a wider range of scored alternatives when a real goal is blocked.
// In particular it cannot set a training destination, suppress rest or
// emergency earnings, spend behavior points, or authorize an exchange.
func (w *World) residentLedgerPlanBidAllowed(e *entity, bid, best residentBid, state residentDecisionState) bool {
	if !residentLedgerPlanSafe(best, state) || bid.Rate <= 0 ||
		w.residentWorkBlocked(e, bid) {
		return false
	}
	if state.Gold < state.Reserve+state.Debt || state.ReviewShortfall > 0 {
		return bid.Goal == "forage" && w.residentLedgerForageAvailable(e, state)
	}
	if bid.Goal == "forage" && w.residentLedgerActiveBlock(e, residentBlockGold) {
		return w.residentLedgerForageAvailable(e, state)
	}
	if bid.Rate < best.Rate-residentLedgerPlanMargin && !w.residentLedgerActiveBlock(e, "") {
		return false
	}
	switch bid.Goal {
	case "team":
		return e.party == nil && !noPartyFloor(e.floor) && !residentHasFreight(e) && w.residentSocialPeer(e) != nil
	case "help", "craft":
		return true
	case "quest":
		return bid.Quest != "" && !w.residentActivityRouteGap(e, bid.Quest)
	case "script":
		program := w.aiActors.scripts[bid.Script]
		if program == nil || program.ID == residentRebirthScript.ID || residentScriptIsTransport(program) ||
			residentFreightProgram(bid.Script) || residentDepositSpecies(program) != "" {
			return false
		}
		remedies, blocked := w.residentScriptPreparation(e, program)
		return blocked == nil && len(remedies) == 0
	}
	return false
}

func (l *residentWorkLedger) residentLedgerPlanWishAllowed(id string) bool {
	x := l.find(residentTierLong, "wish:"+id)
	return l.wishWeight(id) > 0 && residentWishTemplateByID(id) != nil && (x == nil || !residentWorkClosed(x.Status))
}

func (l *residentWorkLedger) residentLedgerPlanPreferredWish() string {
	id := l.planner.wish
	if id == "" {
		return ""
	}
	weight := l.wishWeight(id)
	if !l.residentLedgerPlanWishAllowed(id) {
		id, weight = "", 0
	}
	for _, wish := range l.Wishes {
		if wish.Weight > weight && l.residentLedgerPlanWishAllowed(wish.ID) {
			id, weight = wish.ID, wish.Weight
		}
	}
	return id
}

func (w *World) residentLedgerPlanWishBid(e *entity, l *residentWorkLedger, id string, ranking *[13]residentBid, state residentDecisionState) int {
	if !l.residentLedgerPlanWishAllowed(id) {
		return -1
	}
	return slices.IndexFunc(ranking[:], func(bid residentBid) bool {
		return w.residentLedgerPlanBidAllowed(e, bid, ranking[0], state) &&
			slices.Contains(residentWorkWishes(bid.Goal, bid.Script != "", programCategory(w, bid.Script)), id)
	})
}

func promoteResidentLedgerBid(ranking *[13]residentBid, i int) {
	bid := ranking[i]
	copy(ranking[1:i+1], ranking[:i])
	ranking[0] = bid
}

// Preserve a queued question through the last two verified steps to a
// different map. Only defer after real movement. A stopped or diverted
// resident gets another planning opportunity on the next tick.
func (w *World) ledgerExitNext(e *entity, oldX, oldY int) bool {
	r := e.aiActor.resident
	if (e.x == oldX && e.y == oldY) || len(r.path) == 0 || len(r.path) > 2 || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y {
		return false
	}
	goal := r.destination
	if goal.exitFloor == 0 || goal.exitFloor == e.floor {
		return false
	}
	if len(r.path) == 2 {
		// Don't add a tick to short-lived retries or expiring requests.
		p := &r.workLedger.planner
		if p.events&(ledgerPlanGapRetry|ledgerPlanForumRefresh) != 0 || !w.now().Add(3*residentStepGap).Before(p.until) {
			return false
		}
	}
	x, y := e.x, e.y
	for i, dir := range r.path {
		if dir < 0 || dir >= len(MOVE) {
			return false
		}
		x, y = x+MOVE[dir][0], y+MOVE[dir][1]
		warp, ok := w.game.WarpAt(e.floor, x, y)
		if i == len(r.path)-1 {
			return ok && goal.reached(x, y) && w.waypointExit(e, warp, goal) && w.warpClosedReason(warp) == "" && !w.blockedByGround(e.floor, x, y)
		}
		if ok || !w.residentWalkable(e, x, y) {
			return false
		}
	}
	return false
}

// Keep committed trips out of model arbitration. The trip controllers
// themselves still use residentLedgerPlanReady to recheck safety.
func (w *World) ledgerQuestionReady(e *entity, l *residentWorkLedger) bool {
	r := e.aiActor.resident
	return r.stockTrip == nil && r.packedForage == nil && r.captureStorage == nil && r.gateForageUntil.IsZero() && w.residentLedgerPlanReady(e, l)
}

func (w *World) stepResidentLedgerPlanner(e *entity) bool {
	if !w.residentLedgerPlannerEnabled() {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	l := r.workLedger
	if l == nil || l.fromPreviousLife(e) {
		return false
	}
	p := &l.planner
	w.pruneRestoredFirstFlight(e, l, now)
	stats := &w.aiActors.workLedgerStats.Model
	if q := p.pending; q != nil {
		w.traceLedgerFlight(e, "pending", 0)
		if q.flightDeferred != nil {
			defer func() {
				if p.pending != q && r.workLedger == l && !l.fromPreviousLife(e) {
					w.restoreLedgerFlightTriggers(e, l, q.flightDeferred, now)
				}
			}()
		}
		// The model has its own wall-clock timeout. A fast simulation can
		// exhaust the resident's decision window first. Once we fall back
		// a late answer must not take over the replacement action.
		expiredWait := !q.replied && !q.waitUntil.IsZero() && !now.Before(q.waitUntil)
		if !now.Before(q.deadline) || q.timedOut || expiredWait {
			p.pending = nil
			w.traceLedgerFlight(e, "retire:timeout", 0)
			stats.Timeout++
			switch {
			case q.timedOut:
				stats.TimeoutReasons.Request++
			case q.replied:
				stats.TimeoutReasons.AfterCallback++
			default:
				stats.TimeoutReasons.BeforeCallback++
			}
			return false
		}
		reasons := &stats.StaleBeforeCallback
		if q.replied {
			reasons = &stats.StaleAfterCallback
		}
		recheckGap := false
		switch {
		case p.events != 0:
			reasons.Event++
			w.traceLedgerFlight(e, "retire:event", 0)
			recheckGap = true
		case q.floor != e.floor:
			reasons.Floor++
			w.traceLedgerFlight(e, "retire:floor", 0)
			// Keep only the original block identities. Drop the old reply,
			// choices and quotes even if the actor returns to this map.
			if check := q.afterMove; check != nil && p.next.Before(check.until) && check.valid(w, e, l, now) {
				p.gapRetry, p.events = check, ledgerPlanGapRetry
				stats.FloorRechecksQueued++
			}
		case q.lifeLevel != e.char.Level || q.lifeTrans != e.char.Trans:
			reasons.Life++
			w.traceLedgerFlight(e, "retire:life", 0)
		case q.goal != residentLedgerBid(residentSelectedBid(r.intent)):
			reasons.Goal++
			w.traceLedgerFlight(e, "retire:goal", 0)
			recheckGap = true
		case !q.intentUntil.Equal(r.intent.Until):
			reasons.IntentUntil++
			w.traceLedgerFlight(e, "retire:intent", 0)
			recheckGap = true
		case !w.ledgerQuestionReady(e, l) || q.blocked && decisionHP(e.char.HP, w.stats(e).MaxHP) < residentLedgerSafeHP:
			reasons.Busy++
			w.traceLedgerFlight(e, "retire:busy_or_hp", 0)
		case q.flightRecheck != nil && !q.flightRecheck.live(w, e, l, now):
			reasons.SupplyNeed++
			w.traceLedgerFlight(e, "retire:gap", 0)
		case q.replied:
			p.pending = nil
			return w.applyResidentLedgerPlan(e, l, q)
		default:
			// Only a pending recovery owns this optional rule-action step.
			// The world, safety checks and committed trips keep running.
			return now.Before(q.waitUntil)
		}
		p.pending = nil
		stats.Stale++
		if recheckGap {
			w.queueLedgerFlightRecheck(e, l, q, now)
		}
		return false
	}
	w.wakeLocalLedgerFirstFlight(e, l, now)
	switch {
	case p.events == 0 && p.flightRetry == nil:
		w.traceLedgerFlight(e, "no_trigger", 0)
		return false
	case now.Before(p.next):
		w.traceLedgerFlight(e, "cadence", 0)
		return false
	case !w.ledgerQuestionReady(e, l):
		if w.aiActors.ledgerFlightTrace != nil {
			w.traceLedgerFlight(e, "not_idle:"+ledgerFlightBusy(e, l), 0)
		}
		return false
	}
	if !now.Before(p.until) {
		p.clearQueuedPlan()
		if p.flightRetry == nil {
			return false
		}
	}
	if b := w.ledgerFirstFlightGap(e, l, now); b != nil && b.checkpoint.floor != e.floor && p.events == ledgerPlanBlocked {
		// A sole unrelated-floor gap has nothing to ask yet. A mixed
		// event goes through normal cadence, without its away-floor gap.
		w.traceLedgerFlight(e, "first_flight:away", 0)
		return false
	}
	// chooseResidentIntent runs before this step. A normal rerank changes
	// the intent deadline even if it selects the same goal, invalidating
	// any pending reply. Wait at most once without delaying rule actions
	// or spending a model slot. Keep short-lived rechecks on their schedule.
	if p.flightRetry == nil && !p.waitedForIntent && p.events&(ledgerPlanGapRetry|ledgerPlanForumRefresh) == 0 && r.intent.Goal != "" {
		due := r.intent.Until
		if r.nextIntent.After(due) {
			due = r.nextIntent
		}
		if due.After(now) && due.Sub(now) <= residentLedgerRequestTimeout && due.Add(residentLedgerPlanDeadline).Before(p.until) {
			p.next, p.waitedForIntent = due, true
			w.traceLedgerFlight(e, "intent_due", 0)
			return false
		}
	}
	if p.flightRetry != nil {
		w.traceLedgerFlight(e, "recheck_due_idle", 0)
	}
	w.askResidentLedgerPlanner(e, l, now)
	return false
}

func (w *World) askResidentLedgerPlanner(e *entity, l *residentWorkLedger, now time.Time) {
	actor, brain := e.aiActor, w.aiActors.brain
	p := &l.planner
	first := w.ledgerFirstFlightGap(e, l, now)
	p.next = now.Add(residentLedgerPlanRetry)
	if brain == nil {
		if p.flightRetry != nil {
			w.traceLedgerFlight(e, "clear:no_brain", 0)
		}
		p.flightRetry = nil
		p.clearQueuedPlan()
		return
	}
	if actor.planning {
		w.traceLedgerFlight(e, "actor_planning", 0)
		return
	}
	select {
	case brain.decisions <- struct{}{}:
	default:
		w.traceLedgerFlight(e, "decision_slot", 0)
		return
	}
	events := w.ledgerDispatchEvents(e, l) &^ ledgerPlanGapRetry
	var deferred *ledgerGapRetry
	var skipOwners bool
	if b := first; b != nil {
		if b.checkpoint.floor != e.floor {
			// The independent request carries no quote or floor-retry
			// authority for the away step. Restore only its original live
			// identity on retirement, never its answer or an earlier clock.
			if events&^ledgerPlanBlocked == 0 {
				<-brain.decisions
				return
			}
			until := p.until
			if old := p.firstFlightRestored; old != nil && old.gaps[b.Key] == ledgerGapOf(b) {
				until = minLedgerFlightTime(until, old.until)
			}
			deferred = &ledgerGapRetry{afterMove: true, firstFlight: true, level: e.char.Level, trans: e.char.Trans,
				gaps: p.triggers, until: until, deadline: until}
			events &^= ledgerPlanBlocked
			skipOwners = true
		} else if !w.ledgerFirstFlightUncommitted(e, b) || !w.ledgerFirstFlightQuotable(e, b) {
			// The request may consider native alternatives. Keep the live
			// original gap outside that request, without a quote or answer.
			w.parkLocalLedgerFirstFlight(e, l, b)
			skipOwners = true
		}
	}
	retry := p.gapRetry
	if retry != nil && retry.valid(w, e, l, now) {
		events |= ledgerPlanBlocked
	} else {
		retry = nil
	}
	recheck := p.flightRetry
	var fresh residentLedgerSupplyQuote
	var state residentDecisionState
	var ranking *[13]residentBid
	if recheck != nil {
		p.flightRetry = nil // at most one eligible recheck, even at a denied budget
		why := recheck.ineligible(w, e, l, now)
		if why == "" {
			w.traceLedgerFlight(e, "checkpoint_eligible", 0)
			state = w.residentDecisionState(e)
			ranking = w.residentLedgerPlanRanking(e, state)
			best := ranking[0]
			safe := residentLedgerPlanSafe(best, state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
			fresh = w.ledgerSupplyQuote(e, l.block(recheck.key), safe)
		}
		if !recheck.matches(fresh) {
			switch {
			case why != "":
				w.traceLedgerFlight(e, "clear:"+why, 0)
			case fresh.fact.Failure != "":
				w.traceLedgerFlight(e, "clear:quote:"+fresh.fact.Failure, 0)
			default:
				w.traceLedgerFlight(e, "clear:quote_identity", 0)
			}
			recheck = nil
		} else {
			w.traceLedgerFlight(e, "quote_eligible", fresh.fact.Gold)
			events |= ledgerPlanBlocked
		}
	}
	if events == 0 {
		p.clearQueuedPlan()
		<-brain.decisions
		return
	}
	stats := &w.aiActors.workLedgerStats.Model
	pool := aiModelPoolShared
	if events&ledgerPlanBlocked != 0 {
		pool = aiModelPoolStall
	}
	if _, full := brain.modelBudgetFull(now, pool); full || !actor.takeModelCall(now) {
		if recheck != nil {
			w.traceLedgerFlight(e, "clear:budget_denied", 0)
		}
		if full {
			w.traceLedgerFlight(e, "budget_pool", 0)
		} else {
			w.traceLedgerFlight(e, "budget_actor", 0)
		}
		at := brain.residentBudgetAtLocked(actor, now)
		<-brain.decisions
		stats.Budget++
		// One chance per original blockage. Only a new trigger can arm
		// another wait, even if somebody else used the predicted slot.
		wait := ledgerGapRetry{gaps: p.triggers, refresh: p.refresh, until: p.until, deadline: now.Add(30 * time.Second)}
		if hold := p.localFirstFlight; skipOwners && hold != nil && wait.gaps[hold.key] == hold.gap {
			wait.gaps = nil // This sole gap already has its own no-quote wait.
		}
		if old := p.firstFlightRestored; old != nil {
			wait.until = minLedgerFlightTime(wait.until, old.until)
			wait.localFirstKey = old.localFirstKey
		}
		p.clearQueuedPlan()
		w.restoreLedgerFlightTriggers(e, l, deferred, now)
		if events&ledgerPlanBlocked != 0 && (len(wait.gaps) > 0 || wait.refresh != nil) {

			if at.After(now) && !at.After(wait.deadline) && at.Before(wait.until) && wait.valid(w, e, l, now) {
				p.events, p.next, p.gapRetry = ledgerPlanGapRetry, at, &wait
				stats.BudgetWaits++
			}
		}
		return
	}
	brain.spendModelBudget(now, pool)
	actor.planning = true
	if retry != nil {
		if retry.afterMove {
			stats.FloorRechecksSent++
		} else {
			stats.BudgetSent++
		}
	}
	// A retry has no fresh triggers of its own, so repeated crossings
	// cannot create a chain of new requests.
	var afterMove *ledgerGapRetry
	window := p.until
	var localFirstKey string
	var localFirstUntil time.Time
	if old := p.firstFlightRestored; !skipOwners && old != nil {
		window = minLedgerFlightTime(window, old.until)
		localFirstKey, localFirstUntil = old.localFirstKey, window
	} else if retry != nil {
		localFirstKey, localFirstUntil = retry.localFirstKey, retry.until
	}
	if recheck == nil && !skipOwners && len(p.triggers) > 0 {
		check := &ledgerGapRetry{afterMove: true, localFirstKey: localFirstKey, level: e.char.Level, trans: e.char.Trans, gaps: p.triggers, until: window, deadline: window}
		if check.valid(w, e, l, now) {
			afterMove = check
		}
	}
	var owners map[string]ledgerGapIdentity
	if p.events&ledgerPlanBlocked != 0 && !skipOwners {
		owners = p.triggers
	}
	var refresh *forumPriceRefresh
	if p.events&ledgerPlanForumRefresh != 0 {
		refresh = p.refresh // ledgerDispatchEvents has already checked it
	}
	if recheck != nil {
		deferred = parkLedgerFlightTriggers(p, recheck.key, now)
	}
	p.clearQueuedPlan()
	p.next = now.Add(residentLedgerPlanGap)
	if ranking == nil {
		state = w.residentDecisionState(e)
		ranking = w.residentLedgerPlanRanking(e, state)
	}
	q := &residentLedgerPlanRequest{
		hunt: w.ledgerHuntQuote(e), afterMove: afterMove, flightDeferred: deferred, localFirstKey: localFirstKey, localFirstUntil: localFirstUntil, blocked: events&ledgerPlanBlocked != 0, deadline: now.Add(residentLedgerPlanDeadline), floor: e.floor, lifeLevel: e.char.Level, lifeTrans: e.char.Trans,
		goal: residentLedgerBid(residentSelectedBid(actor.resident.intent)), intentUntil: actor.resident.intent.Until, options: []string{"keep"},
	}
	input := w.actorObservation(e)
	input.Name, input.Position, input.ActiveScript, input.NearbyScripts = "", [2]int{}, nil, nil
	input.LedgerPlanFacts, q.supply = w.residentLedgerPlanFacts(e, l, ranking, state)
	if recheck == nil {
		w.scopeLedgerFlightOffers(e, l, input.LedgerPlanFacts, q.supply, owners, retry, refresh, p.localFirstFlight)
	}
	q.options = append(q.options, slices.Sorted(maps.Keys(q.supply))...)
	if recheck == nil {
		q.training = w.ledgerTrainingQuote(e, l, ranking[0], state)
	}
	if q.training != nil {
		input.LedgerPlanFacts.Training = &q.training.fact
		if option := q.training.fact.Option; option != "" {
			q.options = append(q.options, option)
			stats.TrainingOffers++
			if stages := stats.ForumTraining.stages(q.training); stages != nil {
				stages.Offers++
			}
		}
	}
	input.Reason, input.Ledger = events.label(), w.residentWorkLedgerBrief(e)
	input.Goal = cmp.Or(l.current.Title, residentIntentName(actor.resident.intent.Goal))
	input.ScoredOptions = new([13]residentBid)
	// A training block with a verified remedy is a preparation decision.
	// Keep native fallback and any confirmed supply offers, without diverting
	// this request to unrelated quests or long-term wish changes.
	if recheck == nil && (skipOwners || !q.blocked || q.training == nil || q.training.fact.Option == "") {
		n := 0
		for _, bid := range ranking {
			if w.residentLedgerPlanBidAllowed(e, bid, ranking[0], state) {
				q.options = append(q.options, residentLedgerBid(bid).option())
				input.ScoredOptions[n] = bid
				input.LedgerPlanFacts.compareQuestWindow(bid)
				n++
			}
		}
		for _, wish := range l.Wishes {
			if l.residentLedgerPlanWishAllowed(wish.ID) && (!q.blocked || w.residentLedgerPlanWishBid(e, l, wish.ID, ranking, state) >= 0) {
				q.options = append(q.options, "wish/"+wish.ID)
			}
		}
	}
	if recheck != nil {
		q.flightRecheck = recheck
		q.deadline = minLedgerFlightTime(q.deadline, recheck.until)
		q.options = []string{"keep", recheck.option}
		q.supply = map[string]residentLedgerSupplyQuote{recheck.option: fresh}
		input.LedgerPlanFacts.Supply = []residentSupplyOption{fresh.modelOption(l.block(recheck.key), w.residentDiscretionaryGold(e))}
		input.ScoredOptions = nil
		// The native scheduler observes after this step. If the original
		// gap just reached its minute threshold, that is not a new event:
		// this question already includes that exact live episode.
		if p.blocks == nil {
			p.blocks = make(map[string]residentLedgerPlanBlock)
		}
		p.blocks[recheck.key] = recheck.gap.episode
	} else {
		if !skipOwners && events == ledgerPlanBlocked && len(owners) <= 1 {
			w.focusLedgerFlight(q, &input)
		}
		q.flightCheck = w.ledgerFlightRecheck(e, l, q, window)
	}
	p.revisit = nil // A new decision supersedes any earlier detour.
	if q.blocked && !skipOwners {
		q.waitUntil = now.Add(residentLedgerRequestTimeout)
	}
	p.pending = q
	if recheck != nil {
		w.traceLedgerFlight(e, "reasked", fresh.fact.Gold)
	} else {
		w.traceLedgerFlight(e, "asked", 0)
	}
	input.Options = q.options
	w.finalizeLedgerGoldFacts(e, q, input.LedgerPlanFacts)
	// An ordinary request carrying this evidence also consumes its one review.
	if q.hunt != nil {
		if b := l.block(q.hunt.key); b != nil && b.lastHuntGap > 0 && ledgerGapOf(b) == q.hunt.gap {
			b.huntRechecked = true
		}
	}
	var forum, personal bool
	q.fareEvidence.record(stats, func(s *ledgerFareStats) { s.Requests++ })
	for _, offer := range q.supply {
		forum = forum || offer.forumFlight()
		personal = personal || offer.personalFlight()
	}
	if forum {
		stats.ForumFlights.Requests++
	}
	if personal {
		stats.PersonalFlights.Requests++
	}
	input.LedgerPlanFailure = p.recentFailure
	for _, b := range l.Blocked {
		if !b.blocked(now) {
			continue
		}
		if target, gap := b.goldGap(e.char.Gold); target > 0 && gap == 0 {
			continue
		}
		item := ""
		if b.NeedCount > 0 {
			item = b.NeedItem.Label()
		}
		input.LedgerPlanGaps = append(input.LedgerPlanGaps, residentLedgerPlanGapBrief{
			Goal: b.Title, Reason: residentBlockReasonNames[b.Reason], Gold: b.NeedGold,
			Item: item, Count: b.NeedCount, Failures: b.Failures,
		})
	}
	stats.Calls++
	if events&ledgerPlanLife != 0 {
		stats.Life++
	}
	if events&ledgerPlanCompleted != 0 {
		stats.Completed++
	}
	if events&ledgerPlanChanged != 0 {
		stats.Changed++
	}
	if events&ledgerPlanBlocked != 0 {
		stats.Blocked++
	}
	if events&ledgerPlanReview != 0 {
		stats.Reviews++
	}
	w.aiActors.modelUsage.call(now, aiModelKindLedgerPlanner)
	go func() {
		defer func() { <-brain.decisions }()
		started := time.Now()
		deadline, cancel := context.WithTimeout(w.aiContext, residentLedgerRequestTimeout)
		defer cancel()
		ctx, usage := WithDialogueTokenUsage(deadline)
		reply := w.askAIActor(WithLedgerChoices(ctx, input.Options), brain, residentLedgerPlannerPrompt, input)
		timedOut := deadline.Err() == context.DeadlineExceeded
		elapsed := time.Since(started)
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			w.aiActors.modelUsage.tokens(w.now(), aiModelKindLedgerPlanner, usage)
			current := actor.entity == e && actor.resident.workLedger == l && p.pending == q
			stats.Callbacks.record(elapsed, timedOut, !current)
			choice := strings.TrimSpace(reply.Goal)
			if offer, ok := q.supply[choice]; ok {
				if offer.forumFlight() {
					stats.ForumFlights.Replies++
				} else if offer.personalFlight() {
					stats.PersonalFlights.Replies++
				}
			}
			if stages := stats.ForumTraining.stages(q.training); stages != nil && choice == q.training.fact.Option {
				stages.Replies++
			}
			if choice == ledgerForageOption {
				q.fareEvidence.record(stats, func(s *ledgerFareStats) { s.ForageReplies++ })
			}
			if actor.entity != e {
				return
			}
			actor.planning = false
			if current {
				q.reply, q.replied, q.timedOut = choice, true, timedOut
			}
		})
	}()
}

func (w *World) applyResidentLedgerPlan(e *entity, l *residentWorkLedger, q *residentLedgerPlanRequest) bool {
	stats := &w.aiActors.workLedgerStats.Model
	switch {
	case !slices.Contains(q.options, q.reply):
		stats.Invalid++
		return false
	case q.reply == "keep":
		stats.Kept++
		return false
	}
	state := w.residentDecisionState(e)
	ranking := w.residentLedgerPlanRanking(e, state)
	if q.training != nil && q.reply == q.training.fact.Option && q.reply != "" {
		return w.applyLedgerTraining(e, l, q.training, ranking[0], state)
	}
	if offered, ok := q.supply[q.reply]; ok {
		if q.localFirstKey != "" && offered.fact.Work == q.localFirstKey && !w.now().Before(q.localFirstUntil) {
			stats.StaleAfterCallback.SupplyNeed++
			stats.Stale++
			return false
		}
		started := w.applyResidentLedgerSupply(e, l, offered, ranking[0], state)
		if started {
			if offered.forumFlight() {
				stats.ForumFlights.Dispatched++
			} else if offered.personalFlight() {
				stats.PersonalFlights.Dispatched++
			}
		}
		return started
	}
	i := -1
	if id, wish := strings.CutPrefix(q.reply, "wish/"); wish {
		at := slices.IndexFunc(l.Wishes, func(w residentWish) bool { return w.ID == id && w.Weight > 0 })
		if at < 0 || !l.residentLedgerPlanWishAllowed(id) || q.blocked && w.residentLedgerPlanWishBid(e, l, id, ranking, state) < 0 {
			stats.StaleAfterCallback.Wish++
			stats.Stale++
			return false
		}
		best := 0
		for j := range l.Wishes {
			if l.Wishes[j].Weight > l.Wishes[best].Weight {
				best = j
			}
		}
		l.Wishes[best].Weight, l.Wishes[at].Weight = l.Wishes[at].Weight, l.Wishes[best].Weight
		l.planner.wish = id
		w.recordAIProfile(e.aiActor, "台账", "规划优先愿望："+residentWishTitle(id))
		w.rebuildResidentWorkPlan(e, l, w.now())
		w.saveAIActor(e)
		stats.Wishes++
		i = w.residentLedgerPlanWishBid(e, l, id, ranking, state)
		if i < 0 {
			return false
		}
	} else {
		i = slices.IndexFunc(ranking[:], func(bid residentBid) bool {
			return residentLedgerBid(bid).option() == q.reply && w.residentLedgerPlanBidAllowed(e, bid, ranking[0], state)
		})
		if i < 0 {
			stats.StaleAfterCallback.Action++
			stats.Stale++
			return false
		}
	}

	r := e.aiActor.resident
	hunt := q.hunt != nil && q.reply == ledgerForageOption
	if hunt {
		if current := w.ledgerHuntQuote(e); current == nil || *current != *q.hunt || !w.ledgerQuestionReady(e, l) {
			stats.StaleAfterCallback.Action++
			stats.Stale++
			return false
		}
	}
	oldIntent, oldAlternate := r.intent, r.alternateSpot
	promoteResidentLedgerBid(ranking, i)
	bid := ranking[0]
	if !w.setResidentIntentRanking(e, bid.Goal, "台账规划 · "+bid.Reason, ranking, &state) {
		stats.DispatchFailed++
		return false
	}
	gold, points := e.char.Gold, r.ledger.Spent
	party, aid, quests := e.party, r.helpPoints, residentLedgerQuestsDone(e)
	// An action may finish synchronously or replace a running script with
	// another run of the same program. Do not attribute the old one to it.
	previous := r.script
	l.planner.beforeDispatch = previous
	l.planner.dispatching = residentLedgerBid(bid)
	acted := w.runResidentScoredAction(e, bid)
	l.planner.dispatching = residentLedgerBidID{}
	l.planner.beforeDispatch = nil
	stats.GoldSpentAtDispatch += uint64(max(0, gold-e.char.Gold))
	stats.PointsSpentAtDispatch += max(0, r.ledger.Spent-points)
	if acted {
		action := bid.Goal
		if hunt {
			if b := w.residentFareBlock(e); b != nil && b.Key == q.hunt.key && ledgerGapOf(b) == q.hunt.gap {
				r.gateFare = &q.hunt.fare
				b.lastHuntGap = 0
				b.modelFare, b.modelEarned, b.modelFunded = r.gateFare, false, false
				w.recordAIProfile(e.aiActor, "模型筹款", fmt.Sprintf("%s · 派出采猎，还差 %d 石币", r.gateFare.For, b.NeedGold-e.char.Gold))
				if e.fight != nil {
					e.fight.residentHunt = r.gateFare
				}
				r.gateSaleStopped = false
				w.allowQuestHunt(e)
				stats.ForageTrips++
				b.fareEvidence = q.fareEvidence
				b.fareEvidence.record(stats, func(s *ledgerFareStats) { s.Trips++ })
				action = "fare_forage"
			}
		}
		stats.recordDispatch(action)
		if strings.HasPrefix(q.reply, "wish/") {
			stats.DispatchedFromWish++
		}
		if q.blocked && bid.Goal == "quest" && len(q.supply) == 1 {
			for _, offer := range q.supply {
				if w.revisitableSupply(offer) {
					l.planner.revisit = &offer
				}
			}
		}
		if bid.Goal == "team" && party == nil && residentOwnTeam(e) {
			stats.PartiesFormed++
		}
		if bid.Goal == "help" && r.helpPoints > aid {
			stats.AidSettled++
		}
		if bid.Goal == "quest" && residentLedgerQuestsDone(e) > quests {
			stats.QuestsCompleted++
		}
		if r.script != nil && r.script != previous && residentBidWorkKey(bid) == w.residentCurrentWork(e).Key {
			l.planner.script = r.script
		}
		if r.sharedAssist != nil && r.sharedAssist.id == bid.Script {
			l.planner.assist = r.sharedAssist
		}
		return true
	}
	stats.DispatchFailed++
	l.planner.recentFailure = residentIntentName(bid.Goal) + "：执行器当前未受理"
	r.intent, r.alternateSpot = oldIntent, oldAlternate
	w.saveAIActor(e)
	// This action was already attempted in this scheduling slot.
	return true
}

// The caller captures the matching, still underfunded block before credit.
// Record the first positive credit once per trip, then the payment that
// crosses the threshold. A partial credit is not a failed quest.
func (w *World) noteHuntFunding(e *entity, b *residentWorkBlock, before int, battle bool) {
	if b == nil || b.modelFare == nil || b.modelFunded || before >= b.NeedGold || e.char.Gold <= before {
		return
	}
	r := e.aiActor.resident
	if b.modelFare != r.gateFare || !w.now().Before(r.gateForageUntil) {
		return
	}
	stats := &w.aiActors.workLedgerStats.Model
	source := "卖店"
	if battle {
		source = "战斗"
	}
	first := !b.modelEarned
	if first {
		b.modelEarned = true
		stats.ForageEarned++
	}
	if e.char.Gold < b.NeedGold {
		if first {
			w.recordAIProfile(e.aiActor, "模型筹款", fmt.Sprintf("%s · %s首次到账 %d 石币，还差 %d", b.modelFare.For, source, e.char.Gold-before, b.NeedGold-e.char.Gold))
		}
		return
	}
	w.recordAIProfile(e.aiActor, "模型筹款", fmt.Sprintf("%s · %s到账 %d 石币，已筹足", b.modelFare.For, source, e.char.Gold-before))
	b.modelFunded = true
	stats.ForageFunded++
	b.fareEvidence.record(stats, func(s *ledgerFareStats) { s.Funded++ })
	if battle {
		stats.ForageBattleFunded++
	}
}
