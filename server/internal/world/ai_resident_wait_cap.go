package world

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Wait cap (#523, #530). No resident should wait on the same reason forever.
// One ladder, keyed by (resident, normalized wait reason), escalates a wait:
//
//  1. Before remedyAfter the resident keeps the usual rechecks.
//  2. From remedyAfter it tries the existing remedies that match the evidence.
//  3. From alternativeAfter it does other productive work it already supports.
//  4. From modelAfter, or when no alternative exists, it asks the model once
//     through the stall review, with the reason, duration and remedies tried.
//
// Every escalation is written to the resident history with a structured
// marker and counted in the aggregate world status.
//
// Defaults come from the #523 isolated replays (40 min, 48 samples): half of
// the in-village recheck episodes ended within 3 minutes and 75% within 10
// minutes; of those that reached 10 minutes, about 60% were still waiting at
// 20. Every "no reachable training area" episode that lasted a minute lasted
// the whole run. Waiting past 10 minutes is therefore rarely productive, a
// remedy round trip takes a few minutes, and by 20 minutes it is better to do
// something else. The model is asked at 40, once the resident has had time to
// try both and still returns to the same wait.
const (
	residentWaitRemedyAfter       = 10 * time.Minute
	residentWaitAlternativeAfter  = 20 * time.Minute
	residentWaitModelAfter        = 40 * time.Minute
	residentWaitRemedyGap         = 2 * time.Minute
	residentWaitAlternativeGap    = 2 * time.Minute
	residentWaitAlternativeWindow = 10 * time.Minute
	residentWaitModelRetry        = 2 * time.Minute
	// A remedy that restores training keeps the lower-tier rule while the
	// resident is gaining experience with it.
	residentWaitLowerTierHold = 40 * time.Minute
)

type residentWaitStage int

const (
	residentWaitRetry residentWaitStage = iota
	residentWaitRemedy
	residentWaitAlternative
	residentWaitModel
)

func (s residentWaitStage) String() string {
	switch s {
	case residentWaitRemedy:
		return "补救"
	case residentWaitAlternative:
		return "改做别的事"
	case residentWaitModel:
		return "请模型判断"
	}
	return "重试"
}

// residentWaitCapPolicy holds the three thresholds. The zero value uses the
// defaults above; disabled turns the ladder off.
type residentWaitCapPolicy struct {
	remedy, alternative, model time.Duration
	disabled                   bool
}

func (p residentWaitCapPolicy) thresholds() (remedy, alternative, model time.Duration) {
	remedy, alternative, model = p.remedy, p.alternative, p.model
	if remedy <= 0 {
		remedy = residentWaitRemedyAfter
	}
	if alternative <= remedy {
		alternative = max(remedy, residentWaitAlternativeAfter)
	}
	if model <= alternative {
		model = max(alternative, residentWaitModelAfter)
	}
	return remedy, alternative, model
}

// SetResidentWaitCap overrides the wait thresholds. A negative remedy
// threshold disables the ladder. Call before World.Run.
func (w *World) SetResidentWaitCap(remedy, alternative, model time.Duration) {
	if w.aiActors == nil {
		return
	}
	w.aiActors.waitCap = residentWaitCapPolicy{remedy: remedy, alternative: alternative, model: model, disabled: remedy < 0}
}

// ResidentWaitEscalations is the aggregate marker for the dashboard and the
// #525 forum work. It holds counts only.
type ResidentWaitEscalations struct {
	Episodes           uint64            `json:"episodes"`
	Remedies           uint64            `json:"remedies"`
	Alternatives       uint64            `json:"alternatives"`
	NoAlternative      uint64            `json:"no_alternative"`
	ModelAccepted      uint64            `json:"model_accepted"`
	ProgressAfterModel uint64            `json:"progress_after_model"`
	ModelAsks          uint64            `json:"model_asks"`
	ModelUnavailable   uint64            `json:"model_unavailable"`
	Resolved           uint64            `json:"resolved"`
	ByReason           map[string]uint64 `json:"by_reason,omitempty"`
}

// residentWaitMarker is the structured part of a "等待升级" history event.
type residentWaitMarker struct {
	Reason  string   `json:"reason"`
	Stage   int      `json:"stage"`
	Minutes int      `json:"minutes"`
	Action  string   `json:"action,omitempty"`
	Tried   []string `json:"tried,omitempty"`
}

// Pointer identity separates successive waits with identical stall keys.
// Capture a fresh baseline at acceptance, independent of earlier small gains.
type residentWaitReceipt struct {
	accepted          bool
	trans, level, exp int
}

type residentWaitCap struct {
	// Only the exact walk chosen during this wait, never a saved authorization.
	freightWalk    *[13]residentBid
	freightFull    bool
	freightChecked bool

	floor              int
	receipt            *residentWaitReceipt
	reason             string
	since, seen        time.Time
	trans, level, exp  int
	stage              residentWaitStage
	remedies           []string
	alternatives       []string
	nextRemedy         time.Time
	nextAlternative    time.Time
	nextModel          time.Time
	noRemedyNoted      bool
	noAlternative      bool
	noAlternativeNoted bool
	modelAsked         bool
	modelUnavailable   bool
	lowerTierUntil     time.Time
}

type residentWaitCapStatus struct {
	Reason  string `json:"reason"`
	Minutes int    `json:"minutes"`
	Stage   int    `json:"stage"`
}

func (c *residentWaitCap) status(now time.Time) *residentWaitCapStatus {
	if c.reason == "" {
		return nil
	}
	return &residentWaitCapStatus{Reason: c.reason, Minutes: int(now.Sub(c.since) / time.Minute), Stage: int(c.stage)}
}

const residentVillageWait = "在村内多次复查仍无安全练级路线"

// A gate round trip can report two diagnoses for the same training goal.
// Keep the time and attempts, but never carry a pending choice across maps.
func (c *residentWaitCap) crossesTrainingGate(route *aiResidentCircuit, floor int, reason string) bool {
	if route == nil || c.floor == floor {
		return false
	}
	for _, gate := range route.leaveVillage {
		if gate.exitFloor == 0 {
			continue
		}
		if c.floor == route.villageFloor && c.reason == residentVillageWait && floor == gate.exitFloor && reason == residentTrainingRouteStall ||
			c.floor == gate.exitFloor && c.reason == residentTrainingRouteStall && floor == route.villageFloor && reason == residentVillageWait {
			return true
		}
	}
	return false
}

// residentWaitReasonAliases folds wait reasons that describe one wait. The
// gate layover reports its default reason until its first recheck notes the
// in-village stall, and both alternate during the same wait.
var residentWaitReasonAliases = map[string]string{
	"回村后从实际出口复查练级路线": residentVillageWait,
}

func residentWaitReasonKey(reason string) string {
	reason, _, _ = strings.Cut(strings.TrimSpace(reason), " · ")
	if alias, ok := residentWaitReasonAliases[reason]; ok {
		return alias
	}
	return reason
}

// residentWaitProgressed reports real progress since the wait began: a new
// level or rebirth, or at least 1% of the current level's experience. A few
// points from trivial encounters while foraging do not end a wait.
func (w *World) residentWaitProgressed(e *entity, c *residentWaitCap) bool {
	if e.char.Trans != c.trans || e.char.Level != c.level {
		return e.char.Trans > c.trans || e.char.Trans == c.trans && e.char.Level > c.level
	}
	need := 100
	if w.game != nil && w.game.Battle != nil {
		if next := w.game.Battle.NextLevelExp(e.char.Level); next > 0 {
			need = next
		}
	}
	return e.char.Exp-c.exp >= max(1, need/100)
}

func (w *World) residentWaitEscalations() *ResidentWaitEscalations {
	return &w.aiActors.waitEscalations
}

// observeResidentWait updates the episode and reports whether the resident is
// waiting now. An episode ends on progress, on a different reason, or when the
// wait has not been observed for the model threshold. That gap includes time
// spent busy or on an assist task, when the ladder does not observe at all, so
// the same reason seen again after a long gap starts a fresh episode at the
// retry rung with a fresh model request.
func (w *World) observeResidentWait(e *entity, now time.Time) (*residentWaitCap, bool) {
	r := e.aiActor.resident
	c := &r.waitCap
	reason := ""
	if status := trainingWaitStatus(e, now); status != nil {
		reason = residentWaitReasonKey(status.Reason)
		// seekResidentTraining clears the route stall on the first step
		// home. The gate layover starts outside, before the actual warp.
		if r.training.gateLayover && e.floor == fishingOutskirts && reason == residentVillageWait {
			reason = residentTrainingRouteStall
		}
	}
	_, _, lapse := w.aiActors.waitCap.thresholds()
	if c.reason != "" {
		switch {
		case w.residentWaitProgressed(e, c):
			if a := c.receipt; a != nil && a.accepted && now.Sub(c.seen) < lapse &&
				w.residentWaitProgressed(e, &residentWaitCap{trans: a.trans, level: a.level, exp: a.exp}) {
				w.residentWaitEscalations().ProgressAfterModel++
			}
			if now.Before(c.lowerTierUntil) {
				c.lowerTierUntil = now.Add(residentWaitLowerTierHold)
			}
			w.endResidentWait(e, c, now, "经验有进展")
		case now.Sub(c.seen) >= lapse:
			w.endResidentWait(e, c, now, "已不再等待")
		case c.crossesTrainingGate(r.circuit, e.floor, reason):
			c.reason = reason
			w.dropResidentDecisionQuestion(e)
			r.decision.done = false
			if c.receipt != nil && !c.receipt.accepted {
				c.receipt = nil
			}
		case reason != "" && reason != c.reason:
			w.endResidentWait(e, c, now, "等待原因改变")
		}
	}
	if reason == "" {
		return c, false
	}
	if c.reason == "" {
		*c = residentWaitCap{
			reason: reason, since: now, trans: e.char.Trans, level: e.char.Level, exp: e.char.Exp,
			lowerTierUntil: c.lowerTierUntil,
		}
	}
	c.floor, c.seen = e.floor, now
	return c, true
}

func (w *World) endResidentWait(e *entity, c *residentWaitCap, now time.Time, cause string) {
	// There may be no next decision step to retire this episode's question.
	w.dropResidentDecisionQuestion(e)
	if c.stage >= residentWaitRemedy {
		w.residentWaitEscalations().Resolved++
		w.recordResidentWaitEscalation(e, c, now, "结束", cause)
	}
	*c = residentWaitCap{lowerTierUntil: c.lowerTierUntil}
}

func (w *World) recordResidentWaitEscalation(e *entity, c *residentWaitCap, now time.Time, label, action string) {
	p := e.aiActor
	if p == nil || !w.RecordAIHistory {
		return
	}
	minutes := int(now.Sub(c.since) / time.Minute)
	tried := slices.Concat(c.remedies, c.alternatives)
	text := fmt.Sprintf("%s · 已等 %d 分钟 · %s：%s", c.reason, minutes, label, action)
	if len(tried) > 0 {
		text += " · 已试：" + strings.Join(tried, "、")
	}
	p.history = appendAIMilestone(p.history, aiActorMilestone{
		At: now.Unix(), Kind: "等待升级", Text: text,
		Wait: &residentWaitMarker{Reason: c.reason, Stage: int(c.stage), Minutes: minutes, Action: action, Tried: tried},
	})
	w.saveAIActor(e)
}

// residentLowYieldTrainingAllowed extends the fixed campaign's lower-tier
// rule (any positive XP within 20 levels, no danger record) to residents whose
// wait cap chose the lower-tier remedy.
func (w *World) residentLowYieldTrainingAllowed(e *entity) bool {
	if w.fixedResidentLeveling(e) {
		return true
	}
	if e == nil || e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	return w.now().Before(e.aiActor.resident.waitCap.lowerTierUntil)
}

// stepResidentWaitCap runs the ladder. It returns true when it used the step.
func (w *World) stepResidentWaitCap(e *entity) bool {
	if e.assistTask != nil {
		// An assist replaces the decision point's open question.
		w.dropResidentDecisionQuestion(e)
	}
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || w.aiActors.waitCap.disabled ||
		e.aiActor.owner != nil || e.busy() || e.assistTask != nil {
		return false
	}
	if w.residentGateCheckpointPending(e) {
		// Let the checkpoint handler run before any training alternative.
		w.dropResidentDecisionQuestion(e)
		return false
	}
	now := w.now()
	w.settleResidentDecision(e, now, false)
	c, waiting := w.observeResidentWait(e, now)
	if !waiting {
		return false
	}
	// A gate wait can outlive the start of a quest. Let the interpreter
	// advance its current run instead of replacing it and claiming a second slot.
	if run := e.aiActor.resident.script; run != nil {
		w.recheckPaidHeroWalk(e, run, c, now)
		w.dropResidentDecisionQuestion(e)
		return false
	}
	if w.reconsiderWaitFreight(e, c, now) {
		return true
	}
	remedyAfter, alternativeAfter, modelAfter := w.aiActors.waitCap.thresholds()
	elapsed := now.Sub(c.since)
	if elapsed >= remedyAfter {
		// #615: the ledger books "no training spot" as a blocked goal.
		w.blockResidentWork(e, "goal:train", residentBlockNoSpot, c.reason, residentWorkNeed{})
	}
	// The training decision point takes the ladder for its two reasons while
	// it has untried options (ai_resident_decision.go).
	if handled, acted := w.stepResidentTrainingDecision(e, c, now); handled {
		return acted
	}
	if elapsed < remedyAfter {
		return false
	}
	if c.stage < residentWaitRemedy {
		c.stage = residentWaitRemedy
		counts := w.residentWaitEscalations()
		counts.Episodes++
		if counts.ByReason == nil {
			counts.ByReason = make(map[string]uint64)
		}
		counts.ByReason[c.reason]++
	}
	if elapsed < alternativeAfter {
		return w.tryResidentWaitRemedy(e, c, now)
	}
	if c.stage < residentWaitAlternative {
		c.stage = residentWaitAlternative
	}
	acted := w.tryResidentWaitAlternative(e, c, now)
	if elapsed >= modelAfter || c.noAlternative {
		w.askResidentWaitModel(e, c, now)
	}
	return acted
}

type residentWaitRemedyKind struct {
	name     string
	evidence []string
	// try reports whether the remedy applied, and whether it used the step.
	try func(w *World, e *entity, c *residentWaitCap, now time.Time) (applied, acted bool)
}

// residentWaitRemedies reuses existing remedies only. Remedies whose evidence
// matches the wait reason or the recorded checks go first, in table order.
var residentWaitRemedies = []residentWaitRemedyKind{
	{name: "改用低一档练级区", evidence: []string{"练级", "遇敌", "经验", "危险", "等级低于"},
		try: func(w *World, e *entity, c *residentWaitCap, now time.Time) (bool, bool) {
			if now.Before(c.lowerTierUntil) {
				return false, false
			}
			r := e.aiActor.resident
			c.lowerTierUntil = now.Add(residentWaitLowerTierHold)
			r.retryTrainingRoute, r.nextRouteCheck = time.Time{}, time.Time{}
			r.training.gateRecheck, r.training.noPracticeUntil, r.training.nextAdvice = time.Time{}, time.Time{}, time.Time{}
			return true, false
		}},
	{name: "卖杂物腾出背包", evidence: []string{"背包", "练级", "路线"},
		// Land routes keep 1–3 free bag slots (native_routes.json). When bag
		// space alone keeps every one out, the shared planner's sale clears it.
		try: func(w *World, e *entity, c *residentWaitCap, now time.Time) (bool, bool) {
			r := e.aiActor.resident
			if r.returning || e.party != nil || residentHasFreight(e) || r.script != nil {
				return false, false
			}
			need := w.residentRouteBagNeed(e)
			if need == 0 || !w.startResidentBagRemedy(e, need, "等待上限：练级路线需要背包空位") {
				return false, false
			}
			r.retryTrainingRoute, r.nextRouteCheck = time.Time{}, time.Time{}
			return true, true
		}},
	{name: "回村治疗补给", evidence: []string{"体力", "治疗", "HP", "倒下", "背包", "补给", "海路安全"},
		try: func(w *World, e *entity, c *residentWaitCap, now time.Time) (bool, bool) {
			r := e.aiActor.resident
			if r.returning || e.party != nil || residentHasFreight(e) || r.script != nil ||
				!w.residentNeedsClinic(e) && w.freeBagSlots(e) >= 3 {
				return false, false
			}
			r.returning, r.clinicVisited = true, false
			r.training.gateLayover = false
			return true, true
		}},
	{name: "练宠、换宠或找替补", evidence: []string{"战宠", "主宠", "宠物", "忠诚"},
		try: func(w *World, e *entity, c *residentWaitCap, now time.Time) (bool, bool) {
			bid := residentBid{Goal: "pet", Reason: "等待上限：先培养或更换战宠"}
			if !w.runResidentScoredAction(e, bid) {
				return false, false
			}
			w.commitResidentWaitIntent(e, bid, now)
			return true, true
		}},
	{name: "找队友带练", evidence: []string{"海路安全", "危险", "战力", "带练"},
		try: func(w *World, e *entity, c *residentWaitCap, now time.Time) (bool, bool) {
			r := e.aiActor.resident
			if r.returning || e.party != nil || residentHasFreight(e) || r.supportAssembly != nil {
				return false, false
			}
			next := r.nextSocial
			r.nextSocial = time.Time{}
			if w.startResidentSupportAssembly(e, e) {
				return true, true
			}
			r.nextSocial = next
			return false, false
		}},
	{name: "共享辅助执行器",
		try: func(w *World, e *entity, c *residentWaitCap, now time.Time) (bool, bool) {
			ok := w.tryResidentLearnedStallStep(e)
			return ok, ok
		}},
}

func (w *World) residentWaitEvidence(e *entity, c *residentWaitCap, now time.Time) string {
	parts := []string{c.reason}
	if s := e.aiActor.resident.stall; s.ongoing(e, now) {
		for _, attempt := range s.attempts[:s.count] {
			parts = append(parts, attempt.Direction, attempt.Result, attempt.Detail)
		}
	}
	return strings.Join(parts, " ")
}

func (w *World) tryResidentWaitRemedy(e *entity, c *residentWaitCap, now time.Time) bool {
	if now.Before(c.nextRemedy) {
		return false
	}
	c.nextRemedy = now.Add(residentWaitRemedyGap)
	evidence := w.residentWaitEvidence(e, c, now)
	for _, matched := range []bool{true, false} {
		for _, remedy := range residentWaitRemedies {
			if slices.Contains(c.remedies, remedy.name) ||
				slices.ContainsFunc(remedy.evidence, func(s string) bool { return strings.Contains(evidence, s) }) != matched {
				continue
			}
			applied, acted := remedy.try(w, e, c, now)
			if !applied {
				continue
			}
			c.remedies = append(c.remedies, remedy.name)
			w.residentWaitEscalations().Remedies++
			w.recordResidentWaitEscalation(e, c, now, c.stage.String(), remedy.name)
			if acted {
				return true
			}
		}
	}
	if len(c.remedies) == 0 && !c.noRemedyNoted {
		c.noRemedyNoted = true
		w.recordResidentWaitEscalation(e, c, now, c.stage.String(), "没有适用的补救，继续复查")
	}
	return false
}

// commitResidentWaitIntent keeps a chosen remedy or alternative selected for
// a while, so the normal executor continues it after this step.
func (w *World) commitResidentWaitIntent(e *entity, bid residentBid, now time.Time) {
	r := e.aiActor.resident
	ranking := &[13]residentBid{bid}
	marketReturn := bid.Goal == "market" && !bid.bagOnly && r.returning && r.intent.MarketReturn && ordinaryMarketTrip(r.intent)
	r.intent = residentIntent{MarketReturn: marketReturn, Goal: bid.Goal, Reason: bid.Reason, Until: now.Add(residentWaitAlternativeWindow), Ranking: ranking}
	r.nextIntent = r.intent.Until
	r.alternateSpot = false
	r.waitCap.freightWalk, r.waitCap.freightFull, r.waitCap.freightChecked = nil, false, false
	if bid.Goal == "freight" && bid.Script == "" && bid.freightFiller == nil && bid.freightProof == nil && bid.fundedDispatch == nil {
		r.waitCap.freightWalk = ranking
	}
}

// The walk to the counter does not reserve a slot. Keep walking back through
// the gate on rejection. At the village, let the training planner compare
// fresh alternatives once, unless the slot has already reopened.
func (w *World) reconsiderWaitFreight(e *entity, c *residentWaitCap, now time.Time) bool {
	r := e.aiActor.resident
	if !c.freightFull || c.freightChecked || !c.awaitingFreight(e) ||
		!now.Before(r.intent.Until) || e.floor != r.circuit.villageFloor || !r.training.gateLayover ||
		r.trainingRoute != nil || r.sharedAssist != nil || r.gateFare != nil || w.residentDecisionHasPlan(e) {
		return false
	}
	// A different blocker on arrival (e.g. low HP) belongs to its usual handler.
	if _, _, _, reason := w.residentPickupRoute(e, true); reason != residentFreightFull {
		return false
	}
	c.freightChecked = true
	train := false
	if probe, ok := w.residentGateLanding(e); ok && w.Rules.EncounterRate > 0 && w.game.Battle != nil {
		train = w.residentGateRouteOpen(e, probe, nil)
		if !train {
			_, train = w.residentNearbyTrainingAnchor(probe)
		}
	}
	// Only settle this walk's decision. A different activity may already
	// have an observation window of its own.
	a := r.decision.active
	until := r.intent.Until
	if train {
		// The ordinary gate controller still owns the actual departure.
		r.intent = residentIntent{Goal: "train", Reason: residentFreightFull, Until: until}
		c.freightWalk = nil
	} else {
		if !w.startResidentWaitAlternative(e, c, now) {
			return false
		}
		c.nextAlternative = now.Add(residentWaitAlternativeGap)
	}
	if a != nil && a == r.decision.active && a.id == residentOptionActivity+":freight" && a.at.Add(residentWaitAlternativeWindow).Equal(until) {
		w.settleResidentDecision(e, now, true)
	}
	w.recordAIProfileState(e.aiActor, "受阻", residentFreightFull+"，改做"+residentIntentName(r.intent.Goal))
	return !train
}

func (c *residentWaitCap) awaitingFreight(e *entity) bool {
	r := e.aiActor.resident
	return c.freightWalk != nil && r.intent.Ranking == c.freightWalk && r.intent.Goal == "freight" &&
		r.freightAccount == (residentFreightAccount{}) && r.credit.FreightStake == 0 && !residentHasFreight(e)
}

const residentIdleForageReason = "等待上限：在村口低风险遇敌区打猎攒肉，多余的回村卖钱"

// This fallback fills idle time only. A checked training departure takes
// its place without extending the intent or cancelling an earning job.
func (w *World) releaseIdleForage(e *entity, now time.Time) {
	r := e.aiActor.resident
	if r.intent.Goal != "forage" || r.intent.Reason != residentIdleForageReason || !now.Before(r.intent.Until) ||
		w.residentCashShortfall(e) > 0 || w.savingResidentQuestFare(e) || w.residentLedgerActiveBlock(e, residentBlockGold) || r.script != nil || r.gateFare != nil {
		return
	}
	r.intent = residentIntent{Goal: "train", Reason: "已有可行练级路线，结束村口临时打猎", Until: r.intent.Until}
}

// residentWaitAlternatives lists the productive work the resident supports
// now, in the order of its own action ranking. Gathering at the village gate
// stays available even without a cash shortfall.
func (w *World) residentWaitAlternatives(e *entity) []residentBid {
	state := w.residentDecisionState(e)
	var bids []residentBid
	for _, bid := range w.rankResidentActions(e, state) {
		switch bid.Goal {
		case "", "train", "explore", "rest", "team", "build":
			continue
		}
		if w.residentWorkBlocked(e, bid) {
			continue // #615: blocked, waiting for its retry time
		}
		bids = append(bids, bid)
	}
	if !slices.ContainsFunc(bids, func(bid residentBid) bool { return bid.Goal == "forage" }) &&
		w.residentForageAvailable(e, state.HP) && w.residentCampaignGoalAllowed(e, state, "forage", "", false) {
		bid := residentBid{Goal: "forage", Reason: residentIdleForageReason}
		if w.residentForageScriptReady(e) {
			bid.Script = residentForageScript.ID
		}
		if !w.residentWorkBlocked(e, bid) {
			bids = append(bids, bid)
		}
	}
	return bids
}

func (w *World) tryResidentWaitAlternative(e *entity, c *residentWaitCap, now time.Time) bool {
	if now.Before(c.nextAlternative) {
		return false
	}
	c.nextAlternative = now.Add(residentWaitAlternativeGap)
	if w.startResidentWaitAlternative(e, c, now) {
		return true
	}
	c.noAlternative = true
	if !c.noAlternativeNoted {
		c.noAlternativeNoted = true
		w.residentWaitEscalations().NoAlternative++
		w.recordResidentWaitEscalation(e, c, now, residentWaitAlternative.String(), "没有可做的替代活动")
	}
	return false
}

// A timeout can reselect the same walk between using the feather and
// entering the gate. Only the one-shot, non-spending rescue check follows
// that walk. A new ranking cannot extend the original fare deadline.
func (i residentIntent) heroRescueForWait(bid residentBid, floor int, now, fare time.Time) *residentHeroRescue {
	proof := i.heroRescue
	if proof == nil || proof.landed || floor != 1000 || !proof.fare.Equal(fare) || !now.Before(fare) || !now.Before(i.Until) ||
		i.heroFeather != nil || i.heroDeparture != nil || i.heroReload != nil || !i.paidHeroWalk(fare) {
		return nil
	}
	old := residentSelectedBid(i)
	if bid.Goal != "quest" || bid.Quest != "hero-island-entry" || bid.Script != residentHeroIslandEntryScript.ID ||
		old.Goal != bid.Goal || old.Quest != bid.Quest || old.Script != bid.Script {
		return nil
	}
	return proof
}

// Once a ticket has been used, a wait timeout may reselect the same
// walk. Revalidate the ranking without dispatching an action. Only the
// free handoff survives, with neither the intent nor the fare extended.
func (w *World) recheckPaidHeroWalk(e *entity, run *residentScriptRun, c *residentWaitCap, now time.Time) {
	r := e.aiActor.resident
	if run.activityID != "hero-island-entry" || run.entryID != residentHeroIslandEntryScript.ID ||
		r.returning || e.floor != 1000 || r.intent.heroRescue == nil || now.Before(c.nextAlternative) ||
		!now.Before(run.expires) || run.deaths > 0 {
		return
	}
	_, after, _ := w.aiActors.waitCap.thresholds()
	if now.Sub(c.since) < after {
		return
	}
	c.nextAlternative = now.Add(residentWaitAlternativeGap)
	fare := r.nativeRouteFees[heroEntryFareKey]
	for _, bid := range w.residentWaitAlternatives(e) {
		if proof := r.intent.heroRescueForWait(bid, e.floor, now, fare); proof != nil {
			until := r.intent.Until
			w.commitResidentWaitIntent(e, bid, now)
			if until.Before(r.intent.Until) {
				r.intent.Until, r.nextIntent = until, until
			}
			r.intent.heroRescue = proof
			return
		}
	}
}

// A wait alternative acts before it becomes the selected intent. Only
// a purchase made by this call can bind a ticket to the new ranking.
func (w *World) dispatchResidentWaitActivity(e *entity, bid residentBid, now time.Time) bool {
	r := e.aiActor.resident
	// Wait alternatives normally commit after the first action. Storage
	// needs the selected quest before its first walk starts. Probe only
	// from the village, where this step cannot deposit a pet or spend.
	if bid.Goal == "quest" && bid.Quest == "hero-island-entry" && bid.Script == residentHeroIslandEntryScript.ID && e.floor == fishingVillage && needsHeroStorage(e) {
		original := r.intent
		r.intent = residentIntent{Goal: bid.Goal, Ranking: &[13]residentBid{bid}, Until: now.Add(residentWaitAlternativeWindow)}
		started := w.beginRescueStorage(e, bid)
		r.intent = original
		if started {
			w.commitResidentWaitIntent(e, bid, now)
			return true
		}
	}
	previous := r.intent.heroFallback
	rescue := r.intent.heroRescue
	if !w.runResidentFallback(e, bid) {
		return false
	}
	paid := r.intent
	// A recheck at the counter must not restart the wait or issue a receipt.
	if paid.heroSlotWait != nil && bid.Goal == "quest" && bid.Quest == "hero-island-entry" &&
		bid.Script == residentHeroIslandEntryScript.ID && w.heroEntrySlotBlocked(e) {
		return true
	}
	w.commitResidentWaitIntent(e, bid, now)
	if receipt := paid.heroFallback; bid.Goal == "quest" && bid.Quest == "hero-island-entry" && bid.Script == residentHeroIslandEntryScript.ID &&
		receipt != nil && receipt != previous && now.Before(receipt.until) &&
		paid.heroFeather != nil && paid.paidHeroWalk(r.nativeRouteFees[heroEntryFareKey]) {
		r.intent.heroFeather = paid.heroFeather
		r.intent.heroFallback = &residentHeroFallback{ranking: r.intent.Ranking, goal: bid.Goal, until: receipt.until}
	} else if rescue != nil && paid.heroRescue == rescue {
		r.intent.heroRescue = paid.heroRescueForWait(bid, e.floor, now, r.nativeRouteFees[heroEntryFareKey])
	}
	return true
}

func (w *World) startResidentWaitAlternative(e *entity, c *residentWaitCap, now time.Time) bool {
	for _, bid := range w.residentWaitAlternatives(e) {
		if !w.dispatchResidentWaitActivity(e, bid, now) {
			continue
		}
		c.noAlternative = false
		name := residentIntentName(bid.Goal)
		if !slices.Contains(c.alternatives, name) {
			c.alternatives = append(c.alternatives, name)
			w.residentWaitEscalations().Alternatives++
			w.recordResidentWaitEscalation(e, c, now, residentWaitAlternative.String(), name)
		}
		return true
	}
	return false
}

// residentWaitStall gives the stall review the wait as evidence. It reuses the
// ongoing stall for the same reason, or describes the wait on its own.
func (w *World) residentWaitStall(e *entity, c *residentWaitCap, now time.Time) residentStall {
	r := e.aiActor.resident
	stall := r.stall
	if !stall.ongoing(e, now) || residentWaitReasonKey(stall.key.Kind) != c.reason {
		stall = residentStall{
			key: residentStallKey{Kind: c.reason, Floor: e.floor, AreaX: e.x / 16, AreaY: e.y / 16},
			x:   e.x, y: e.y, level: e.char.Level, xp: e.char.Exp,
			firstAttempt: c.since, lastAttempt: now,
		}
		r.stall = stall
	}
	add := func(attempt residentStallAttempt) {
		if i := slices.IndexFunc(stall.attempts[:stall.count], func(a residentStallAttempt) bool {
			return a.Direction == attempt.Direction
		}); i >= 0 {
			stall.attempts[i] = attempt
		} else if stall.count < len(stall.attempts) {
			stall.attempts[stall.count] = attempt
			stall.count++
		}
	}
	add(residentStallAttempt{Direction: "等待上限", Result: "同一原因的等待已超过上限",
		Detail: fmt.Sprintf("已等 %d 分钟", int(now.Sub(c.since)/time.Minute))})
	for _, name := range c.remedies {
		add(residentStallAttempt{Direction: "等待补救 · " + name, Result: "已尝试，仍回到同一等待"})
	}
	for _, name := range c.alternatives {
		add(residentStallAttempt{Direction: "替代活动 · " + name, Result: "已做过，仍回到同一等待"})
	}
	if c.noAlternative {
		add(residentStallAttempt{Direction: "替代活动", Result: "当前没有可做的替代活动"})
	}
	stall.exhausted = stall.exhausted || c.noAlternative
	return stall
}

type residentWaitCapFacts struct {
	Reason       string   `json:"reason"`
	Minutes      int      `json:"minutes"`
	Remedies     []string `json:"remediesTried,omitempty"`
	Alternatives []string `json:"alternativesTried,omitempty"`
	Unavailable  bool     `json:"noAlternative,omitempty"`
}

func (w *World) residentWaitCapFacts(e *entity) *residentWaitCapFacts {
	c := &e.aiActor.resident.waitCap
	if c.reason == "" || c.stage < residentWaitRemedy {
		return nil
	}
	return &residentWaitCapFacts{
		Reason: c.reason, Minutes: int(w.now().Sub(c.since) / time.Minute),
		Remedies: slices.Clone(c.remedies), Alternatives: slices.Clone(c.alternatives), Unavailable: c.noAlternative,
	}
}

// askResidentWaitModel asks the model at most once per wait episode. A call
// refused by the model budget is retried later; without a model the ladder
// records that once and keeps rotating remedies and alternatives.
func (w *World) askResidentWaitModel(e *entity, c *residentWaitCap, now time.Time) {
	if c.modelAsked || now.Before(c.nextModel) {
		return
	}
	c.nextModel = now.Add(residentWaitModelRetry)
	c.stage = residentWaitModel
	if w.aiActors.brain == nil {
		if !c.modelUnavailable {
			c.modelUnavailable = true
			w.residentWaitEscalations().ModelUnavailable++
			w.recordResidentWaitEscalation(e, c, now, c.stage.String(), "没有可用的模型，继续轮换补救和替代活动")
		}
		return
	}
	reason := fmt.Sprintf("等待上限｜%s · 已等 %d 分钟", c.reason, int(now.Sub(c.since)/time.Minute))
	stall := w.residentWaitStall(e, c, now)
	stall.waitReceipt = &residentWaitReceipt{}
	if !w.planAIActorWithStall(e, reason, stall) {
		return
	}
	c.receipt = stall.waitReceipt
	c.modelAsked = true
	w.residentWaitEscalations().ModelAsks++
	w.recordResidentWaitEscalation(e, c, now, c.stage.String(), "已请模型判断")
}
