package world

import (
	"slices"
	"time"

	"sa/server/internal/activities"
)

// These are current-world quotes. An empty option means the gap is evidence
// for planning or script revision only. Contract outputs describe expectations.
type residentLedgerPlanningFacts struct {
	Training   *residentTrainingFact      `json:"trainingPreparation,omitempty"`
	Encounters bool                       `json:"encountersEnabled"`
	DropRate   float64                    `json:"dropRate"`
	ExpRate    float64                    `json:"expRate"`
	BattleGold int                        `json:"battleGold"`
	GoldGaps   []residentLedgerGoldFact   `json:"goldGaps,omitempty"`
	Supply     []residentSupplyOption     `json:"itemSupply,omitempty"`
	Scripts    []residentLedgerScriptFact `json:"scripts,omitempty"`
}

// One witness per resident and quest. A new completion refreshes the
// observation without making a single resident count as several peers.
func (bbs *residentBBS) rememberFareCompletion(author, quest string, program *activities.Script, now time.Time) {
	if author == "" {
		return
	}
	rows := slices.DeleteFunc(bbs.fareWitnesses, func(v residentFareWitness) bool {
		return now.Sub(v.at) >= residentBBSFresh || v.author == author && v.quest == quest
	})
	if len(rows) >= residentBBSRing {
		rows = slices.Delete(rows, 0, 1)
	}
	bbs.fareWitnesses = append(rows, residentFareWitness{author, quest, program, now})
}

func (w *World) peerFareCompletions(e *entity, quest string) int {
	if !w.residentSupplySharingEnabled() || e.aiActor.key == "" {
		return 0
	}
	program := w.aiActors.activityScripts[quest]
	if program == nil || w.aiActors.scripts[program.ID] != program {
		return 0
	}
	seen, now := make(map[string]bool), w.now()
	for _, v := range w.aiActors.bbs.fareWitnesses {
		if v.author != e.aiActor.key && v.quest == quest && v.program == program && !now.Before(v.at) && now.Sub(v.at) < residentBBSFresh {
			seen[v.author] = true
		}
	}
	// A posted witness may also be in the live buffer. Count an author
	// once, including when several reports survive a reload.
	bbs := w.aiActors.bbs
	revision := ""
	for i, p := range bbs.posts {
		if p.Board != "chat" || p.Event == nil || p.Event.Kind != fareCompletionEvent || p.Event.Fare == nil || p.Event.Fare.Quest != quest ||
			p.Version != 1 || p.Line != w.aiActors.line || p.Seq < 0 || !bbs.uniquePostID(i) ||
			p.Training != nil || p.Experience != nil || p.Event.Camp != nil || p.Author == "" || p.Author == e.aiActor.key || seen[p.Author] ||
			p.Created <= 0 || p.Created > now.Unix() || now.Sub(time.Unix(p.Created, 0)) >= residentBBSFresh {
			continue
		}
		if revision == "" {
			revision = residentSupplyRevision(program)
		}
		if p.Event.Fare.Revision == revision && p.Event.Target == residentLedgerQuestTitle(quest) {
			seen[p.Author] = true
		}
	}
	return len(seen)
}

type residentLedgerGoldFact struct {
	LastHuntGap     int    `json:"ownPreviousForageExpiredShortBy,omitempty"`
	PeerCompletions int    `json:"otherResidentsCompletedQuestAfterForageFundingLast6h,omitempty"`
	Work            string `json:"work"`
	Need            int    `json:"need"`
	Shortfall       int    `json:"shortfall"`
	Forage          bool   `json:"forageAvailable"`
	FareOption      string `json:"fareFundingOption,omitempty"`
	SaleQuote       int    `json:"wholeStackSaleQuoteCoveringGap,omitempty"`
}

// Only the bound fare receives automatic handoff after a forage dispatch.
// A sale quote is neither cash on hand nor a guarantee of onward travel.
func (w *World) finalizeLedgerGoldFacts(e *entity, q *residentLedgerPlanRequest, facts *residentLedgerPlanningFacts) {
	q.fareEvidence = ledgerFareEvidence{}
	available := slices.Contains(q.options, ledgerForageOption)
	for i := range facts.GoldGaps {
		g := &facts.GoldGaps[i]
		g.Forage = available
		g.FareOption, g.SaleQuote, g.PeerCompletions = "", 0, 0
		if available && q.hunt != nil && q.hunt.key == g.Work && q.hunt.fare.Target == g.Need && g.Shortfall > 0 && g.Need-e.char.Gold == g.Shortfall {
			g.FareOption = ledgerForageOption
			g.PeerCompletions = w.peerFareCompletions(e, q.hunt.quest)
			q.fareEvidence = ledgerFareEvidence{peer: g.PeerCompletions > 0, ownGap: g.LastHuntGap > 0}
			g.SaleQuote = w.surplusCoveringFare(e, g.Need)
		}
	}
}

type residentLedgerScriptFact struct {
	ID       string                       `json:"id"`
	Executor string                       `json:"executor"`
	Status   string                       `json:"contractStatus"`
	Requires activities.ContractRequires  `json:"requires"`
	Consumes *activities.ContractConsumes `json:"consumes,omitempty"`
	Missing  []scriptShortfallKind        `json:"missing,omitempty"`
	Produces *activities.ContractProduces `json:"expectedProduces,omitempty"`
}

// Keep the countdown out of the executable quote. Time passes while the
// model is answering, and the world checks the actual deadline on return.
type residentSupplyOption struct {
	Material *materialReference `json:"materialReference,omitempty"`
	residentLedgerSupplyFact
	Reference *travelReferenceNotes     `json:"publicTravelReference,omitempty"`
	Resume    *residentSupplyResumeFact `json:"resumeCandidate,omitempty"`
}

type ledgerQuestOverrun struct {
	Option  string `json:"option"`
	Seconds int    `json:"estimatedQuestSeconds"`
}

type residentSupplyResumeFact struct {
	DeferredQuestSeconds int                 `json:"deferredQuestEstimateSeconds,omitempty"`
	Overrun              *ledgerQuestOverrun `json:"questMayMissCheckout,omitempty"`
	Program              string              `json:"scriptID"`
	Step                 int                 `json:"interruptedUseItemStep"`
	Floor                int                 `json:"interruptionMap"`
	Seconds              int                 `json:"checkoutSecondsLeft"`
	Remaining            int                 `json:"discretionaryGoldAfterPurchase"`
	Unchanged            int                 `json:"forumUsesWithoutConsumption,omitempty"`
}

// Only compare a quest that survived ranking and is actually offered.
// This is a time risk, not a veto or a promise of automatic resumption.
func (facts *residentLedgerPlanningFacts) compareQuestWindow(bid residentBid) {
	if bid.Goal != "quest" || bid.Quest == "" || bid.questSeconds <= 0 {
		return
	}
	for _, s := range facts.Supply {
		if r := s.Resume; r != nil && s.Option != "" && bid.questSeconds >= r.Seconds {
			r.Overrun = &ledgerQuestOverrun{Option: residentLedgerBid(bid).option(), Seconds: bid.questSeconds}
		}
	}
}

// A first peer report cannot authorize automatic checkout after a detour.
// When the only alternative would likely outlast this local ticket offer,
// ask about the interruption first. Keep still hands control to native rules.
func (w *World) focusLedgerFlight(q *residentLedgerPlanRequest, input *actorObservation) {
	facts := input.LedgerPlanFacts
	if !q.blocked || len(q.options) != 3 || len(q.supply) != 1 || len(facts.Supply) != 1 || q.training != nil {
		return
	}
	s := facts.Supply[0]
	r := s.Resume
	if r == nil || r.Overrun == nil || r.Seconds <= 0 || q.options[1] != s.Option || q.options[2] != r.Overrun.Option {
		return
	}
	offer, ok := q.supply[s.Option]
	if !ok || offer.run == nil || offer.attempt == nil || offer.attempt.source != "shared" ||
		s.PriorStep == "" || s.PersonalStep != "" || s.ForumCaution != "" || s.ForumFareWarning != "" ||
		s.FeatherPriceConflict != "" || s.FeatherNeedsRecheck != "" || w.revisitableSupply(offer) ||
		!offer.localFlight(q.floor) || s.Count != 1 || s.Use != "ITEM_useWarp" || s.Gold <= 0 {
		return
	}
	r.DeferredQuestSeconds = r.Overrun.Seconds
	r.Overrun = nil
	input.ScoredOptions = nil
	q.options = q.options[:2:2]
}

func (q residentLedgerSupplyQuote) modelOption(b *residentWorkBlock, spendable int) residentSupplyOption {
	option := residentSupplyOption{residentLedgerSupplyFact: q.fact, Reference: q.reference}
	if a := q.attempt; a != nil {
		until := a.run.expires
		if q.resumeUntil.Before(until) {
			until = q.resumeUntil
		}
		if b.RetryAfter.Before(until) {
			until = b.RetryAfter
		}
		option.Resume = &residentSupplyResumeFact{Program: a.key.Program, Step: a.key.Step, Floor: a.key.Floor,
			Seconds:   max(0, int(min(until.Sub(a.at), residentLedgerResumeWindow)/time.Second)),
			Remaining: spendable - q.fact.Gold, Unchanged: q.warning.failed}
	}
	return option
}

type residentLedgerSupplyFact struct {
	FreeSlots int `json:"freeSlotsBeforeWithdrawal,omitempty"`
	DrawSlots int `json:"withdrawalSlots,omitempty"`
	Remaining int `json:"missingAfterWithdrawal,omitempty"`
	featherHistory
	Work             string                   `json:"work"`
	Item             activities.ContractItem  `json:"item"`
	Have             int                      `json:"have"`
	Need             int                      `json:"need"`
	Option           string                   `json:"option,omitempty"`
	Method           residentScriptRemedyKind `json:"method,omitempty"`
	Use              string                   `json:"nativeUse,omitempty"`
	ItemID           int                      `json:"sourceItemID,omitempty"`
	Count            int                      `json:"sourceCount,omitempty"`
	Floor            int                      `json:"sourceFloor,omitempty"`
	Gold             int                      `json:"gold"`
	TravelQuote      TravelFact               `json:"travelQuote,omitzero"`
	PersonalStep     string                   `json:"personalStep,omitempty"`
	ForumFeatherUse  string                   `json:"forumFeatherUse,omitempty"`
	ForumFareWarning string                   `json:"forumFareWarning,omitempty"`
	ForumCaution     string                   `json:"forumCaution,omitempty"`
	PriorStep        string                   `json:"priorSamePriceStep,omitempty"`
	Failure          string                   `json:"failure,omitempty"`
}

// Retain the native shop handle to detect a changed source on reply.
type residentLedgerSupplyQuote struct {
	pool        string
	counter     aiWaypoint
	resumeUntil time.Time // display only; checkout independently checks the live cooldown
	reference   *travelReferenceNotes
	// Checkout must stay bound to the interrupted step even when the
	// optional forum trial is disabled, cooling down or out of attempts.
	originFloor int
	run         *residentScriptRun
	pc          int
	revision    string
	levelBand   int
	at          time.Time
	fact        residentLedgerSupplyFact
	remedy      residentScriptRemedy
	attempt     *residentSupplyExperienceAttempt
	memory      residentSupplyMemory
	// Different counterexample counts and price ranges can share one warning.
	warning struct {
		post, failed, minCost, maxCost int
	}
	detour bool // automatic re-entry requires corroboration even at the counter
}

func (w *World) ledgerSupplyQuote(e *entity, b *residentWorkBlock, safe bool) residentLedgerSupplyQuote {
	have := w.contractItemCount(e, b.NeedItem)
	q := residentLedgerSupplyQuote{at: b.At, fact: residentLedgerSupplyFact{Work: b.Key, Item: b.NeedItem, Have: have, Need: b.NeedCount}}
	if have >= b.NeedCount {
		q.fact.Failure = "gap_closed"
		return q
	}
	if !safe || residentHasFreight(e) {
		q.fact.Failure = "safety_or_budget_priority"
		return q
	}
	s := itemShortfall(b.NeedItem, have)
	s.Need = b.NeedCount
	remedy, ok := w.itemRemedy(e, s, w.residentRemedySource(e))
	if !ok {
		q.fact.Failure = "no_reachable_affordable_source"
		if w.freeBagSlots(e) < s.Need-s.Have {
			q.fact.Failure = "bag_space_or_source"
		}
		return q
	}
	if remedy.kind == remedyBuy {
		q.fact.ItemID, q.fact.Use = remedy.good.def.ID, remedy.good.def.UseFunc
		q.fact.Gold = remedy.count * remedy.good.price
		q.fact.Count = remedy.count
		c, side := w.supplyCircuit(e)
		lines := []supplyLine{remedy.supplyLine()}
		if w.now().Before(e.aiActor.resident.nextSupplyRetry) || w.supplyStartBlock(e, c, side, lines) != "" ||
			len(w.contractShortfalls(e, supplyOrderContract(lines).Requires)) > 0 {
			q.fact.Failure = "supply_unavailable"
			return q
		}
	} else {
		if remedy.kind != remedyWithdraw || !w.quoteLedgerWithdrawal(e, &q, remedy.npc) {
			q.fact.Failure = "storage_unavailable"
			return q
		}
	}
	q.fact.Option, q.fact.Method, q.fact.Floor = "action/supply/"+b.Key, remedy.kind, remedy.npc.floor
	q.remedy = remedy
	if c := b.checkpoint; c != nil {
		p := w.aiActors.scripts[b.Bid.Script]
		if !e.aiActor.resident.canResumeScriptGap(b.Key, w.now()) || p == nil || p.Unavailable != "" || b.Key != "script:"+p.ID || c.run == nil || !c.valid(e, p, w.now()) || c.run.pc < 0 || c.run.pc >= len(p.Code) {
			q.fact.Option, q.fact.Failure = "", "stale_checkpoint"
			return q
		}
		if remedy.kind == remedyWithdraw {
			line := p.Code[c.run.pc]
			if c.run.entryID != p.ID || scriptArg(line, 0) != "useitem" || len(line) < 2 || b.NeedItem.Name == "" || scriptArg(c.run.args(e, line[1:]), 0) != b.NeedItem.Name {
				q.fact.Option, q.fact.Failure = "", "stale_checkpoint"
				return q
			}
		}
		q.originFloor = c.floor
		q.resumeUntil = e.aiActor.resident.lastScriptUntil
		q.run, q.pc, q.revision, q.levelBand = c.run, c.run.pc, residentSupplyRevision(p), (e.char.Level-1)/5
	}
	if remedy.kind == remedyBuy {
		// Snapshot the current offer by value so callback equality also
		// checks the landing, seller location and single/group semantics.
		travel, notes, history, forum := w.travelKnowledgeFor(e, remedy.supplyLine(), b.NeedCount, have)
		if travel != nil {
			q.fact.TravelQuote = *travel
			q.reference = notes
			q.fact.featherHistory = history
			q.fact.ForumFareWarning = forum.warning
			q.fact.ForumFeatherUse = forum.useNote(history)
		}
		q.attempt = w.plannerSupplyExperience(e, b, remedy)
		if q.attempt != nil {
			w.addLedgerSupplyEvidence(&q)
		}
	}
	return q
}

// Match receipts only after the planner has established a legal current
// purchase. A warning is never credited as an adopted forum recommendation.
func (w *World) addLedgerSupplyEvidence(q *residentLedgerSupplyQuote) {
	a := q.attempt
	if m, ok := a.bank.recentSupply(a.key, a.at); ok {
		q.memory = m
		q.fact.PersonalStep = "本人上次在同版同一步补给后使用了该道具，背包数量未减少。"
		if m.progressed {
			q.fact.PersonalStep = "本人上次在同版同一步补给并消耗了该道具。"
		}
		if m.paid != a.quote {
			q.fact.PersonalStep += "上次实付与当前报价不同。"
		}
	}
	post := w.residentSupplyExperiencePost(a.key, a.at)
	if post == nil {
		return
	}
	if post.Failed > 0 {
		q.fact.ForumCaution = "同版同一步有使用后背包数量未减少的记录，不能据此认定任务失败。"
		if post.Failed >= 2 {
			q.fact.ForumCaution += "此类记录已有多次，暂不采信该攻略。"
		}
	}
	if post.supplyPriceDiffers(a.quote) {
		q.fact.ForumCaution += "论坛记录存在异价，以本次报价为准。"
	}
	if q.fact.ForumCaution != "" {
		q.warning.post, q.warning.failed = post.ID, post.Failed
		q.warning.minCost, q.warning.maxCost = post.Experience.MinCost, post.Experience.MaxCost
	}
	if a.post != 0 {
		if post.ID == a.post && post.Succeeded > 0 && q.fact.ForumCaution == "" {
			q.fact.PriorStep = "论坛线索：同版同一步曾按现价补给并消耗该道具，尚待独立复验。"
			if post.Experience.Reliable {
				q.fact.PriorStep = "论坛经验：同版同一步按现价补给并消耗该道具，已有多名居民独立验证。"
			}
		} else {
			// A purchase can still be tested, but it cannot be credited to
			// a forum suggestion that the planner never received.
			a.source, a.post = "exploration", 0
		}
	}
}

func (w *World) plannerSupplyExperience(e *entity, b *residentWorkBlock, r residentScriptRemedy) *residentSupplyExperienceAttempt {
	p := w.aiActors.scripts[b.Bid.Script]
	if p == nil || b.Key != "script:"+p.ID || !b.checkpoint.valid(e, p, w.now()) || b.NeedCount != 1 {
		return nil
	}
	a := w.supplyExperienceAt(e, p, r, b.checkpoint)
	if a == nil {
		return nil
	}
	wanted := scriptArg(p.Code[a.run.pc], 1)
	if wanted == "" || !scriptItemMatches(r.good.def, r.good.def.Name, wanted) {
		return nil
	}
	return a
}

// Even an initial trial with no previous witnesses belongs to one run.
func (q residentLedgerSupplyQuote) sameGuide(other residentLedgerSupplyQuote) bool {
	a, b := q.attempt, other.attempt
	if a == nil || b == nil {
		return a == b && q.originFloor == other.originFloor && q.run == other.run && q.pc == other.pc && q.revision == other.revision && q.levelBand == other.levelBand
	}
	return q.memory == other.memory && q.warning == other.warning && a.run == b.run && a.key == b.key && a.post == b.post && a.bank == b.bank
}

func (w *World) residentLedgerActiveBlock(e *entity, reason string) bool {
	l := e.aiActor.resident.workLedger
	return l != nil && slices.ContainsFunc(l.Blocked, func(b residentWorkBlock) bool {
		return (reason == "" || b.Reason == reason) &&
			b.blocked(w.now()) && !w.residentWorkGapClosed(e, &b)
	})
}

func (w *World) residentLedgerForageAvailable(e *entity, state residentDecisionState) bool {
	return (w.Rules.DropRate > 0 || w.Rules.BattleGold > 0) && w.residentForageAvailable(e, state.HP)
}

func (w *World) residentLedgerPlanRanking(e *entity, state residentDecisionState) *[13]residentBid {
	return w.evaluateResidentLedgerRanking(e, state, true)
}

func (w *World) evaluateResidentLedgerRanking(e *entity, state residentDecisionState, observe bool) *[13]residentBid {
	ranking := w.evaluateResidentActions(e, state, observe)
	// The ordinary scorer offers emergency foraging only below its own
	// reserve threshold. A recorded script gold requirement can be higher.
	if w.residentLedgerActiveBlock(e, residentBlockGold) && w.residentLedgerForageAvailable(e, state) &&
		!slices.ContainsFunc(ranking[:], func(b residentBid) bool { return b.Goal == "forage" }) {
		if i := slices.IndexFunc(ranking[:], func(b residentBid) bool { return b.Goal == "" }); i > 0 {
			ranking[i] = residentBid{Goal: "forage", Rate: 1, Reason: "在安全的原生遇敌区采猎，补充口粮并筹措石币"}
		}
	}
	return ranking
}

func (w *World) residentLedgerPlanFacts(e *entity, l *residentWorkLedger, ranking *[13]residentBid, state residentDecisionState) (*residentLedgerPlanningFacts, map[string]residentLedgerSupplyQuote) {
	facts := &residentLedgerPlanningFacts{Encounters: w.Rules.EncounterRate > 0, DropRate: w.Rules.DropRate, ExpRate: w.Rules.ExpRate, BattleGold: w.Rules.BattleGold}
	quotes := make(map[string]residentLedgerSupplyQuote)
	var scripts []string
	for _, b := range l.Blocked {
		if !b.blocked(w.now()) {
			continue
		}
		scripts = append(scripts, b.Bid.Script)
		if target, gap := b.goldGap(e.char.Gold); gap > 0 {
			facts.GoldGaps = append(facts.GoldGaps, residentLedgerGoldFact{LastHuntGap: b.lastHuntGap, Work: b.Key, Need: target, Shortfall: gap, Forage: slices.ContainsFunc(ranking[:], func(b residentBid) bool {
				return b.Goal == "forage" && w.residentLedgerPlanBidAllowed(e, b, ranking[0], state)
			})})
		}
		if b.Reason == residentBlockItem && b.NeedCount > 0 {
			safe := residentLedgerPlanSafe(ranking[0], state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
			q := w.ledgerSupplyQuote(e, &b, safe)
			option := q.modelOption(&b, w.residentDiscretionaryGold(e))
			option.Material = w.materialForGap(e, &b)
			if ref := option.Material; ref != nil && ref.Assigned != "" {
				scripts = append(scripts, ref.Assigned)
			}
			facts.Supply = append(facts.Supply, option)
			if q.fact.Option != "" {
				quotes[q.fact.Option] = q
			}
		}
	}
	for _, bid := range ranking {
		scripts = append(scripts, bid.Script)
	}
	slices.Sort(scripts)
	for _, id := range slices.Compact(scripts) {
		p := w.aiActors.scripts[id]
		if p == nil {
			continue
		}
		fact := residentLedgerScriptFact{ID: id, Executor: "resident", Status: "unknown", Requires: p.Requirements()}
		switch {
		case p.Unavailable != "" || p.Goal != nil && !w.aiActors.goalSegments:
			fact.Executor = "unavailable"
		case w.residentUsesSharedExecutor(e, p):
			fact.Executor = "shared_assist"
		case p.Goal != nil:
			fact.Executor = "unavailable"
		}
		if p.Contract != nil {
			if p.Contract.Status != "" {
				fact.Status = p.Contract.Status
			}
			fact.Consumes, fact.Produces = &p.Contract.Consumes, &p.Contract.Produces
		}
		for _, gap := range w.scriptShortfalls(e, p) {
			if !slices.Contains(fact.Missing, gap.Kind) {
				fact.Missing = append(fact.Missing, gap.Kind)
			}
		}
		facts.Scripts = append(facts.Scripts, fact)
	}
	return facts, quotes
}

// One new observation per interrupted order. Keep only the evidence key,
// never a callable order or a reference to the previous script run.
type forumPriceRefresh struct {
	key     residentSupplyExperienceKey
	post    int
	checked bool
}

func (old residentLedgerSupplyQuote) widerForumRange(current residentLedgerSupplyQuote) bool {
	a, b := old.warning, current.warning
	if a.post == 0 || a.post != b.post || a.failed != 0 || b.failed != 0 ||
		old.attempt == nil || current.attempt == nil || old.run == nil || old.run != current.run ||
		!old.at.Equal(current.at) || old.remedy.npc != current.remedy.npc || old.fact != current.fact ||
		b.minCost > a.minCost || b.maxCost < a.maxCost || a == b {
		return false
	}
	old.warning = b
	return old.sameGuide(current)
}

// Bind even an empty history when this counter was in scope at dispatch.
// Pre-start purchases on another floor do not consult local lessons.
func (q *residentLedgerSupplyQuote) localFlight(floor int) bool {
	return q.fact.TravelQuote.Source == "current-quote" && q.fact.Floor == floor && q.fact.Need == 1 && q.fact.Have == 0
}

func (q *residentLedgerSupplyQuote) checkoutLine(floor int) supplyLine {
	line := q.remedy.supplyLine()
	if q.run != nil || q.localFlight(floor) {
		line.ledgerOrder = q
	}
	return line
}

func (w *World) applyResidentLedgerSupply(e *entity, l *residentWorkLedger, offered residentLedgerSupplyQuote, best residentBid, state residentDecisionState) bool {
	stats := &w.aiActors.workLedgerStats.Model
	b := l.block(offered.fact.Work)
	if b == nil || !b.blocked(w.now()) || b.Reason != residentBlockItem || b.NeedCount <= 0 || !w.residentLedgerPlanReady(e, l) {
		stats.StaleAfterCallback.SupplyNeed++
		stats.Stale++
		return false
	}
	safe := residentLedgerPlanSafe(best, state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
	current := w.ledgerSupplyQuote(e, b, safe)
	if !current.sameSource(offered) || !offered.sameGuide(current) {
		if b.forumRefresh == nil && offered.widerForumRange(current) {
			b.forumRefresh = &forumPriceRefresh{key: current.attempt.key, post: current.warning.post}
		}
		stats.StaleAfterCallback.SupplyQuote++
		stats.Stale++
		return false
	}
	r := current.remedy
	if r.kind == remedyBuy {
		var started bool
		line := current.checkoutLine(e.floor)
		started = w.holdResidentSupply(e, []supplyLine{line}, "台账规划 · 补给",
			func(w *World, e *entity, line supplyLine, spent int) {
				w.noteLedgerFlight(e, current, spent)
				w.noteResidentSupplyExperiencePurchase(e, current.attempt, line, spent)
				w.aiActors.workLedgerStats.Model.SupplyGold += uint64(spent)
				w.aiActors.workLedgerStats.Model.SuppliesBought++
			},
			func(w *World, e *entity, _ string) {
				// A synchronous refusal is counted below as a dispatch failure.
				if !started {
					return
				}
				w.abandonResidentSupplyExperience(e, current.attempt, "supply_incomplete")
				w.aiActors.workLedgerStats.Model.SupplyFailed++
				l.planner.recentFailure = "supply_failed"
			})
		w.registerResidentSupplyExperience(current.attempt, started)
		if started {
			stats.recordDispatch("buy")
			return true
		}
	} else if r.kind == remedyWithdraw && l.planner.withdrawal == nil {
		l.planner.withdrawal = &ledgerWithdrawal{offer: current, gap: ledgerGapOf(b), intent: e.aiActor.resident.intent, until: w.now().Add(90 * time.Second), level: e.char.Level, trans: e.char.Trans}
		if w.stepLedgerWithdrawal(e, l) {
			stats.recordDispatch("withdraw")
			return true
		}
	}
	stats.DispatchFailed++
	l.planner.recentFailure = "supply_dispatch_failed"
	return false
}

// Only a matching personal receipt or independent corroboration merits a
// second look. A first report is still available to the model as a lead.
func (w *World) revisitableSupply(offer residentLedgerSupplyQuote) bool {
	a := offer.attempt
	if a == nil || offer.fact.ForumCaution != "" {
		return false
	}
	if offer.memory.purchased {
		return offer.memory.progressed && offer.memory.paid == a.quote
	}
	post := w.residentBBSPost(a.post)
	return offer.fact.PriorStep != "" && post != nil && post.Experience != nil && post.Experience.Reliable
}

// At the next idle scoring turn after a quest detour, reconsider a single
// proven useitem gap. Never replay a model order or extend the checkpoint.
func (w *World) revisitLedgerSupply(e *entity, l *residentWorkLedger, best residentBid, state residentDecisionState) bool {
	old := l.planner.revisit
	if old == nil || l.planner.pending != nil {
		return false
	}
	l.planner.revisit = nil
	now := w.now()
	b := l.block(old.fact.Work)
	if b == nil || !b.blocked(now) || b.Reason != residentBlockItem || !b.At.Equal(old.at) || !b.Fill || b.filling(now) {
		return false
	}
	program := w.aiActors.scripts[b.Bid.Script]
	if b.Bid.Goal != "script" || program == nil || program.Unavailable != "" || !b.checkpoint.valid(e, program, now) {
		return false
	}
	x := l.find(residentTierShort, b.Key)
	if x == nil || (x.Status != residentWorkWaiting && x.Status != residentWorkPaused) || e.party != nil {
		return false
	}
	safe := residentLedgerPlanSafe(best, state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
	fresh := w.ledgerSupplyQuote(e, b, safe)
	if fresh.fact != old.fact || !old.sameGuide(fresh) || fresh.remedy.npc != old.remedy.npc || !w.revisitableSupply(fresh) {
		return false
	}
	// Never widen a single ticket/item to a batch, sale or another trip.
	remedies, blocked := w.residentInterruptedPreparation(e, b.checkpoint.run.script)
	if blocked != nil || len(remedies) != 1 {
		return false
	}
	r := remedies[0]
	if r.kind != remedyBuy || r.count != 1 || r.npc != fresh.remedy.npc || r.good.def != fresh.remedy.good.def || r.good.price != fresh.fact.Gold {
		return false
	}
	if f := b.Filler; f != nil && (f.Key != b.Key || f.Frame.Entry != x.ID || !f.Frame.Resumable || f.Tries >= residentBlockFillerTries) {
		return false
	}
	// Start just this line. Do not revive the old filler or its retry loop.
	line := fresh.remedy.supplyLine()
	fresh.detour = true
	line.ledgerOrder = &fresh
	started := w.holdResidentSupply(e, []supplyLine{line}, "接回原步骤 · 补给",
		func(w *World, e *entity, line supplyLine, spent int) {
			w.noteResidentSupplyExperiencePurchase(e, fresh.attempt, line, spent)
		},
		func(w *World, e *entity, _ string) {
			w.abandonResidentSupplyExperience(e, fresh.attempt, "supply_incomplete")
		}, program)
	w.registerResidentSupplyExperience(fresh.attempt, started)
	return started
}

// The resident can spend several ticks walking to the counter. Recheck the
// interruption and its evidence there, in addition to the shop's price check.
func (w *World) validLedgerCheckout(e *entity, line supplyLine) bool {
	q := line.ledgerOrder
	if !isResident(e) || !w.residentLedgerPlannerEnabled() || q == nil || (q.attempt != nil && !w.residentSupplyExperienceCurrent(e, q.attempt)) || e.party != nil || residentHasFreight(e) {
		return false
	}
	l, now, a := e.aiActor.resident.workLedger, w.now(), q.attempt
	if l == nil || l.fromPreviousLife(e) || l.Resume != nil || len(l.ResumeNext) != 0 || line.shop != q.remedy.npc || line.good.def == nil || line.good.def.ID != q.fact.ItemID || line.good.price != q.remedy.good.price || line.count != q.fact.Count || q.fact.Gold > w.residentDiscretionaryGold(e) || (a != nil && a.quote > w.residentDiscretionaryGold(e)/10) {
		return false
	}
	if line.category != supplyItem || line.item.Name != q.fact.Item.Name || line.item.ID != q.fact.Item.ID || line.item.Need() != q.fact.Item.Need() || line.need != q.remedy.supplyLine().need || line.good.def.UseFunc != q.fact.Use || line.shop.hidden() || line.shop.floor != q.fact.Floor || e.floor != q.fact.Floor {
		return false
	}
	if travel := line.travelQuote(); travel != nil {
		if *travel != q.fact.TravelQuote {
			return false
		}
		// An empty local history is also a snapshot. A trip from another
		// floor could not see this counter's lessons when it was quoted.
		if q.run == nil || q.originFloor == e.floor {
			_, _, history, forum := w.travelKnowledgeFor(e, line, q.fact.Need, q.fact.Have)
			if history != q.fact.featherHistory || forum.warning != q.fact.ForumFareWarning || forum.useNote(history) != q.fact.ForumFeatherUse {
				return false
			}
		} else if q.fact.featherHistory != (featherHistory{}) || q.fact.ForumFareWarning != "" || q.fact.ForumFeatherUse != "" {
			return false
		}
	} else if q.fact.TravelQuote != (TravelFact{}) {
		return false
	}
	b, x := l.block(q.fact.Work), l.find(residentTierShort, q.fact.Work)
	if b == nil || !b.blocked(now) || !b.At.Equal(q.at) || b.Reason != residentBlockItem || b.NeedCount != q.fact.Need || b.NeedItem != q.fact.Item || x == nil || (x.Status != residentWorkWaiting && x.Status != residentWorkPaused) {
		return false
	}
	// Pre-start shortages have no interrupted step. They can still cite a
	// flight, so require the same live shortage and evidence at payment.
	if q.run == nil {
		return b.checkpoint == nil && q.attempt == nil && q.localFlight(e.floor)
	}
	// A village shop can be on another floor. At checkout the resident
	// must be at the quoted shop, while the original return floor stays
	// bound to the checkpoint. Resume still requires returning there.
	p := w.aiActors.scripts[b.Bid.Script]
	if !e.aiActor.resident.canResumeScriptGap(b.Key, now) || p == nil || p.Unavailable != "" || b.checkpoint == nil || b.checkpoint.run != q.run || b.checkpoint.floor != q.originFloor || q.run.script != p || !now.Before(q.run.expires) || q.run.pc != q.pc || residentSupplyRevision(p) != q.revision || (e.char.Level-1)/5 != q.levelBand {
		return false
	}
	if a == nil {
		return !q.detour
	}
	copyAttempt := *a
	copyAttempt.at = now
	fresh := residentLedgerSupplyQuote{attempt: &copyAttempt}
	w.addLedgerSupplyEvidence(&fresh)
	// An explicit decision can try an unverified lead, but must still see
	// the same evidence at checkout. A detour has no new model decision.
	if !q.sameGuide(fresh) || q.fact.PriorStep != fresh.fact.PriorStep ||
		q.fact.PersonalStep != fresh.fact.PersonalStep || q.fact.ForumCaution != fresh.fact.ForumCaution {
		return false
	}
	return !q.detour || w.revisitableSupply(fresh)
}
