package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
)

// Blocked goals (台账第二步, #615; owner 12-12). When a goal cannot go on, the
// ledger records why and when to try again, the wait doubling on each new
// failure. Until then the resident does other goals; a gap the resident can
// close itself (gold, an item, a weak pet, no training spot) gets a short
// filler goal, and once the gap closes the resident returns to the original
// goal through the ledger's resume.
//
// shadow books the blocks and their statistics only; on also keeps the
// resident away from blocked goals, starts fillers, resumes the original goal
// and shows the blocked list to the decision-point model.

// Block reasons: a closed set.
const (
	residentBlockNoSpot        = "no_spot"
	residentBlockPetWeak       = "pet_weak"
	residentBlockGold          = "gold"
	residentBlockItem          = "item"
	residentBlockQuestLocation = "quest_location"
	residentBlockRoute         = "route"
)

var residentBlockReasonNames = map[string]string{
	residentBlockNoSpot:        "没有合适的练级点",
	residentBlockPetWeak:       "宠物素质不够",
	residentBlockGold:          "缺钱",
	residentBlockItem:          "缺道具",
	residentBlockQuestLocation: "任务在当前地点或条件下接不上",
	residentBlockRoute:         "路线走不通",
}

const (
	residentBlockFirstRetry = 10 * time.Minute
	residentBlockMaxRetry   = 6 * time.Hour
	// A released block that does not come back within this time is
	// forgotten, so the next failure starts from the first wait again.
	residentBlockForget = 6 * time.Hour
	residentBlockLimit  = 8
	// A filler holds the decision point off and may set its intent again for
	// this long; after that the ordinary scoring takes over.
	residentBlockFillerWindow = 10 * time.Minute
	residentBlockFillerTries  = 3
	residentBlockFillerGap    = 3 * time.Minute
	residentBlockFillPrefix   = "fill:"
	residentBlockFillerFrame  = "补缺"
	residentBlockPausePrefix  = "受阻："
)

// In-memory only. A paused useitem can continue on its interruption map
// without making that map a valid start for a new script.
type residentItemCheckpoint struct {
	run        *residentScriptRun
	floor      int
	paidFlight *residentPaidBagFlight
}

func (c *residentItemCheckpoint) valid(e *entity, p *activities.Script, now time.Time) bool {
	return c != nil && c.floor == e.floor && c.run.script == p && now.Before(c.run.expires)
}

func (w *World) residentInterruptedPreparation(e *entity, p *activities.Script) ([]residentScriptRemedy, *scriptShortfall) {
	req := p.Requirements()
	return w.residentShortfallRemedies(e, w.residentRemedySource(e), p.Title, w.contractShortfalls(e, req), req.Items, req.Pet)
}

// residentWorkBlock is one blocked goal.
type residentWorkBlock struct {
	heroBagFare    *residentHeroBagFare
	forumRefresh   *forumPriceRefresh
	fundSearches   int
	nextFundSearch time.Time
	freightFunded  bool
	freightSale    *residentFareBatch // One village stop after a profitable return load.
	earnStartUntil time.Time          // selected script awaiting its first purchase
	huntRechecked  bool
	lastHuntGap    int               // Unfunded at expiry, only for this block in this life.
	modelFare      *residentEarnGoal // Identifies one model-selected trip, never saved.
	fareEvidence   ledgerFareEvidence
	modelFunded    bool
	modelEarned    bool   // First positive credit on this trip, never saved.
	earnQuest      string // native quest that requested this script, valid only during the savings window
	materialRetry  *arrivalRetry
	materialTrip   string
	checkpoint     *residentItemCheckpoint
	paidBag        *residentPaidBagFlight
	Key            string      `json:"key"`
	Title          string      `json:"title"`
	Reason         string      `json:"reason"`
	Detail         string      `json:"detail,omitempty"`
	Bid            residentBid `json:"bid"`
	// Since is the first block of this episode, At the start of the current
	// block, RetryAfter its end. Released is set when the wait ended without
	// the gap closing; the record stays so a new failure waits longer.
	Since      time.Time `json:"since"`
	At         time.Time `json:"at"`
	RetryAfter time.Time `json:"retryAfter"`
	Released   time.Time `json:"released,omitzero"`
	Failures   int       `json:"failures"`
	Switched   bool      `json:"switched,omitempty"`
	Fill       bool      `json:"fillTried,omitempty"`
	// What closes the gap, and the marks taken when it was blocked.
	NeedGold  int                     `json:"needGold,omitempty"`
	NeedItem  activities.ContractItem `json:"needItem,omitzero"`
	NeedCount int                     `json:"needCount,omitempty"`
	Trans     int                     `json:"trans"`
	Level     int                     `json:"level"`
	Exp       int                     `json:"exp"`
	PetLevel  int                     `json:"petLevel,omitempty"`
	Filler    *residentWorkFiller     `json:"filler,omitempty"`
}

// residentWorkFiller is the short goal that closes a block's gap. Frame is
// the 补缺 frame: the original goal the resident returns to.
type residentWorkFiller struct {
	reselected *residentEarnGoal // fresh native dispatch after forage expired, never persisted
	startGold  int               // session only, like the native quest savings window
	Entry      int               `json:"entry"`
	Key        string            `json:"key"`
	Bid        residentBid       `json:"bid"`
	Frame      residentWorkFrame `json:"frame"`
	Until      time.Time         `json:"until"`
	Tries      int               `json:"tries,omitempty"`
	NextTry    time.Time         `json:"nextTry,omitzero"`
}

// residentWorkNeed is what closes a gold or item gap.
type residentWorkNeed struct {
	Gold  int
	Item  activities.ContractItem
	Count int
}

// ResidentWorkBlockReasons counts blocks by reason (aggregate only).
type ResidentWorkBlockReasons struct {
	NoSpot        uint64 `json:"no_spot"`
	PetWeak       uint64 `json:"pet_weak"`
	Gold          uint64 `json:"gold"`
	Item          uint64 `json:"item"`
	QuestLocation uint64 `json:"quest_location"`
	Route         uint64 `json:"route"`
}

// residentBlockRecordOnly reports a reason that is booked (stats, backoff,
// release) but never holds a goal back, fills a gap or reaches the model.
// No training spot is record-only: holding training back cost EXP in
// replay run2 while the wait cap already handles the gate (#677).
func residentBlockRecordOnly(reason string) bool {
	return reason == residentBlockNoSpot
}

func (c *ResidentWorkBlockReasons) add(reason string) {
	switch reason {
	case residentBlockNoSpot:
		c.NoSpot++
	case residentBlockPetWeak:
		c.PetWeak++
	case residentBlockGold:
		c.Gold++
	case residentBlockItem:
		c.Item++
	case residentBlockQuestLocation:
		c.QuestLocation++
	case residentBlockRoute:
		c.Route++
	}
}

func (b *residentWorkBlock) blocked(now time.Time) bool {
	return b.Released.IsZero() && now.Before(b.RetryAfter)
}

func (b *residentWorkBlock) filling(now time.Time) bool {
	return b.Filler != nil && now.Before(b.Filler.Until)
}

// residentBlockRetry is the wait after the n-th failure: 10 minutes,
// doubling, at most 6 hours.
func residentBlockRetry(failures int) time.Duration {
	wait := residentBlockFirstRetry
	for i := 1; i < failures && wait < residentBlockMaxRetry; i++ {
		wait *= 2
	}
	return min(wait, residentBlockMaxRetry)
}

// residentBidWorkKey names a bid the way the ledger names work.
func residentBidWorkKey(bid residentBid) string {
	switch {
	case bid.Quest != "":
		return "quest:" + bid.Quest
	case bid.Script != "":
		return "script:" + bid.Script
	case bid.Goal != "":
		return "goal:" + bid.Goal
	}
	return ""
}

func residentWorkKeyBid(key string) residentBid {
	kind, id, _ := strings.Cut(key, ":")
	switch kind {
	case "quest":
		return residentBid{Goal: "quest", Quest: id}
	case "script":
		return residentBid{Goal: "script", Script: id}
	case "goal":
		return residentBid{Goal: id}
	}
	return residentBid{}
}

// residentBlockReasonFor classifies a script pause. Unclassified pauses (a
// time slice ending, a script the server cannot map) are not blocks.
func residentBlockReasonFor(reason string) string {
	reason, _, _ = strings.Cut(reason, " · ")
	switch {
	case strings.Contains(reason, "原生任务无法在当前地点或条件下接续"), strings.Contains(reason, "前置未满足"):
		return residentBlockQuestLocation
	case strings.Contains(reason, "石币"), strings.Contains(reason, "预算不足"):
		return residentBlockGold
	case strings.Contains(reason, "找不到道具"), strings.Contains(reason, "交易条件不足"), strings.Contains(reason, "拾取"):
		return residentBlockItem
	case strings.Contains(reason, "宠物"), strings.Contains(reason, "战宠"), strings.Contains(reason, "战力"):
		return residentBlockPetWeak
	case strings.Contains(reason, "练级点"), strings.Contains(reason, "练级经验"), strings.Contains(reason, "采猎的点"),
		strings.Contains(reason, "不能走动遇敌"):
		return residentBlockNoSpot
	case strings.Contains(reason, "路线"), strings.Contains(reason, "位置"), strings.Contains(reason, "地点"):
		return residentBlockRoute
	}
	return ""
}

// Only hand off a missing useitem operand that the ledger can actually
// replenish. Native quest and freight controllers retain their own recovery.
func (w *World) residentScriptCanHandBackMissingItem(e *entity, run *residentScriptRun, reason string) bool {
	if w.residentLedgerMode() != residentLedgerOn || run.pc < 0 || run.pc >= len(run.script.Code) ||
		w.aiActors.scripts[run.entryID] != run.script || residentBlockReasonFor(reason) != residentBlockItem {
		return false
	}
	line := run.script.Code[run.pc]
	if scriptArg(line, 0) != "useitem" {
		return false
	}
	work := w.residentCurrentWork(e)
	l := e.aiActor.resident.workLedger
	if !work.Resumable || work.Bid.Goal != "script" || l == nil || l.fromPreviousLife(e) {
		return false
	}
	if entry := l.find(residentTierShort, work.Key); entry == nil || residentWorkClosed(entry.Status) {
		return false
	}
	name := scriptArg(run.args(e, line[1:]), 0)
	if _, item := w.residentScriptNamedItem(e, name); name == "" || item != nil {
		return false
	}
	remedies, _ := w.residentInterruptedPreparation(e, run.script)
	for _, remedy := range remedies {
		if remedy.shortfall.Kind == shortfallItem {
			// The ledger records the first missing contract item.
			return remedy.shortfall.Item.Name == name
		}
	}
	return false
}

// residentShortfallBlock maps a contract shortfall to a block.
func residentShortfallBlock(s *scriptShortfall) (string, residentWorkNeed) {
	switch s.Kind {
	case shortfallGold:
		return residentBlockGold, residentWorkNeed{Gold: s.Need}
	case shortfallItem:
		return residentBlockItem, residentWorkNeed{Item: s.Item, Count: s.Need}
	case shortfallBag:
		return residentBlockItem, residentWorkNeed{}
	case shortfallPet, shortfallPetLevel, shortfallPetLoyalty, shortfallPetHP, shortfallPetSlot:
		return residentBlockPetWeak, residentWorkNeed{}
	}
	return "", residentWorkNeed{}
}

func (l *residentWorkLedger) block(key string) *residentWorkBlock {
	for i := range l.Blocked {
		if l.Blocked[i].Key == key {
			return &l.Blocked[i]
		}
	}
	return nil
}

func (w *World) residentWorkTitle(l *residentWorkLedger, key string) string {
	if x := l.find(residentTierShort, key); x != nil && x.Title != "" {
		return x.Title
	}
	bid := residentWorkKeyBid(key)
	switch {
	case bid.Quest != "":
		return residentLedgerQuestTitle(bid.Quest)
	case bid.Script != "":
		if program := w.aiActors.scripts[bid.Script]; program != nil {
			return program.Title
		}
		return bid.Script
	}
	return residentIntentName(bid.Goal)
}

func (w *World) residentBattlePetLevel(e *entity) int {
	if pet := w.petAt(e, e.pets.Battle); pet != nil {
		return pet.Level
	}
	return 0
}

// blockResidentWork records that a goal is blocked. While the block holds, a
// real obstacle supersedes a record-only observation; a report after the release is a
// new failure and waits twice as long.
func (w *World) blockResidentWork(e *entity, key, reason, detail string, need residentWorkNeed) *residentWorkBlock {
	if w.residentLedgerMode() == residentLedgerOff || key == "" || residentBlockReasonNames[reason] == "" ||
		e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.retiring || e.aiActor.entity != e {
		return nil
	}
	l := w.ensureResidentWorkLedger(e)
	now, stats := w.now(), &w.aiActors.workLedgerStats
	detail = residentLedgerShort(detail)
	b := l.block(key)
	if b != nil && b.blocked(now) {
		if !residentBlockRecordOnly(b.Reason) || residentBlockRecordOnly(reason) {
			if b.Reason == reason {
				b.Detail = detail
				if need.Gold > 0 && b.NeedGold == 0 {
					b.Fill = false
					b.NeedGold = need.Gold
				}
				if need.Count > 0 && b.NeedCount == 0 {
					b.Fill = false
					b.NeedItem, b.NeedCount = need.Item, need.Count
				}
			}
			return b
		}
		// Settle the observation below without charging its backoff to the real failure.
		b.Failures = 0
	}
	if b != nil && b.Released.IsZero() {
		// Its time came but no observation settled it yet (the goal was
		// reported again first in the same round): settle it once now.
		w.endResidentWorkBlock(e, l, b, now, false)
	}
	if b == nil {
		if len(l.Blocked) >= residentBlockLimit {
			// Forget the oldest released block first, else the oldest.
			victim := 0
			for i := range l.Blocked {
				ri, rv := !l.Blocked[i].Released.IsZero(), !l.Blocked[victim].Released.IsZero()
				if ri && !rv || ri == rv && l.Blocked[i].At.Before(l.Blocked[victim].At) {
					victim = i
				}
			}
			if l.Blocked[victim].Released.IsZero() {
				w.endResidentWorkBlock(e, l, &l.Blocked[victim], now, false)
			}
			if f := l.Blocked[victim].paidBag; f != nil {
				w.abandonPaidBagFlight(e, f, "缺格等待记录被替换", "blocked")
			}
			l.Blocked = slices.Delete(l.Blocked, victim, victim+1)
		}
		l.Blocked = append(l.Blocked, residentWorkBlock{Key: key, Since: now})
		b = &l.Blocked[len(l.Blocked)-1]
	}
	b.lastHuntGap, b.huntRechecked = 0, false
	b.modelFare, b.modelFunded, b.modelEarned, b.fareEvidence = nil, false, false, ledgerFareEvidence{}
	b.earnStartUntil, b.earnQuest, b.heroBagFare = time.Time{}, "", nil
	b.fundSearches, b.nextFundSearch = 0, time.Time{}
	b.freightFunded, b.freightSale = false, nil
	if f := b.paidBag; f != nil {
		b.paidBag = nil
		w.abandonPaidBagFlight(e, f, "原步骤的缺格等待被替换", "blocked")
	}
	b.checkpoint, b.materialRetry = nil, nil
	b.forumRefresh = nil
	b.Failures++
	wait := residentBlockRetry(b.Failures)
	b.Reason, b.Detail, b.At, b.RetryAfter, b.Released = reason, detail, now, now.Add(wait), time.Time{}
	b.Switched, b.Fill, b.Filler = false, false, nil
	b.Title = w.residentWorkTitle(l, key)
	b.Bid = residentWorkKeyBid(key)
	if x := l.find(residentTierShort, key); x != nil && x.Bid != nil {
		b.Bid = *x.Bid
	}
	b.NeedGold, b.NeedItem, b.NeedCount = need.Gold, need.Item, need.Count
	b.Trans, b.Level, b.Exp, b.PetLevel = e.char.Trans, e.char.Level, e.char.Exp, w.residentBattlePetLevel(e)
	stats.Blocks++
	stats.BlockedByReason.add(reason)
	minutes := int(wait / time.Minute)
	if !residentBlockRecordOnly(reason) {
		if x := l.find(residentTierShort, key); x != nil && !residentWorkClosed(x.Status) && x.Status != residentWorkDrop {
			x.Status, x.Pause = residentWorkWaiting, fmt.Sprintf("%s%s，%d 分钟后再试", residentBlockPausePrefix, residentBlockReasonNames[reason], minutes)
		}
		if res := l.Resume; res != nil && res.Key == key {
			// The work came back blocked; it is not waiting to be resumed.
			stats.ResumeMisses.Blocked++
			stats.ResumeFailed++
			l.Resume = nil
		}
		if i := slices.IndexFunc(l.ResumeNext, func(q residentWorkResume) bool { return q.Key == key }); i >= 0 {
			stats.ResumeMisses.Blocked++
			stats.ResumeFailed++
			l.ResumeNext = slices.Delete(l.ResumeNext, i, i+1)
		}
	}
	text := fmt.Sprintf("%s · %s", b.Title, residentBlockReasonNames[reason])
	if detail != "" {
		text += "（" + detail + "）"
	}
	w.recordAIProfile(e.aiActor, "受阻", fmt.Sprintf("%s · 第 %d 次，%d 分钟后再试", text, b.Failures, minutes))
	return b
}

// endResidentWorkBlock ends the current block: by its retry time, or because
// the gap closed. A closed gap returns to the original goal.
func (w *World) endResidentWorkBlock(e *entity, l *residentWorkLedger, b *residentWorkBlock, now time.Time, closed bool) {
	stats := &w.aiActors.workLedgerStats
	end := now
	if b.RetryAfter.Before(end) {
		end = b.RetryAfter
	}
	stats.BlockReleases++
	stats.BlockedSeconds += uint64(max(0, end.Sub(b.At)) / time.Second)
	b.Released = now
	if residentBlockRecordOnly(b.Reason) {
		return
	}
	if x := l.find(residentTierShort, b.Key); x != nil && x.Status == residentWorkWaiting && strings.HasPrefix(x.Pause, residentBlockPausePrefix) {
		x.Status, x.Pause = residentWorkPaused, "受阻结束，可以再试"
	}
	f := b.Filler
	b.Filler = nil
	if f == nil {
		return
	}
	if y := l.entry(f.Entry); y != nil && !residentWorkClosed(y.Status) {
		if closed {
			y.Status, y.Pause, y.Touched = residentWorkDone, "", now
			y.Successes++
		} else {
			y.Status, y.Pause = residentWorkWaiting, "到期没有补上"
		}
	}
	if !closed {
		// This single counter visit cannot be funded by unrelated income
		// after a timeout. Do not rebuild a resume from the released block.
		if f.Bid.fareSale {
			b.earnStartUntil, b.earnQuest = time.Time{}, ""
		}
		return
	}
	stats.FillersClosed++
	// A battle can skip the retry observation. Recheck the deadline
	// when settling a pre-start earning frame, even if it was once valid.
	if f.Frame.Entry == 0 && b.Reason == residentBlockGold && !now.Before(b.earnStartUntil) {
		return
	}
	w.queueResidentGapResume(e, l, f.Frame, now, b.Reason)
}

func (w *World) queueResidentGapResume(e *entity, l *residentWorkLedger, frame residentWorkFrame, now time.Time, reason string) {
	stats := &w.aiActors.workLedgerStats
	// The line may have left the short slots meanwhile (fillers take slots
	// too); the frame still names the goal.
	if x := l.entry(frame.Entry); !frame.Resumable || x != nil && residentWorkClosed(x.Status) {
		return
	}
	// Pop the 补缺 frame: the original goal is resumed like an interrupted one.
	// A resume already pending (a detour's, or another gap closed in the
	// same observation) is not overwritten: this one waits its turn.
	res := residentWorkResume{Entry: frame.Entry, Key: frame.Key, Title: frame.Title, Bid: frame.Bid, Since: now,
		Deadline: now.Add(residentLedgerResumeWindow), Away: int(now.Sub(frame.At).Seconds())}
	if reason == residentBlockGold || reason == residentBlockItem {
		r := e.aiActor.resident
		if b := l.block(frame.Key); b != nil {
			if b.earnQuest != "" {
				program := w.aiActors.activityScripts[b.earnQuest]
				bid := residentBid{Goal: "quest", Quest: b.earnQuest, Script: frame.Bid.Script}
				if reason != residentBlockGold || !now.Before(b.earnStartUntil) || w.residentLedgerMode() != residentLedgerOn ||
					program == nil || program != w.aiActors.scripts[bid.Script] || w.residentWorkBlocked(e, bid) {
					return
				}
				if b.modelFunded {
					res.modelHunt, res.fareEvidence = b.modelFare, b.fareEvidence
				} else if g := r.gateFare; g != nil && r.circuit != nil && e.floor == r.circuit.marketFloor &&
					now.Before(r.gateForageUntil) && g.For == residentLedgerQuestTitle(b.earnQuest) &&
					g.Target == b.NeedGold && g.Until.Equal(b.earnStartUntil) && e.char.Gold >= g.Target {
					// Preserve the original trip across the market exit. A quick
					// sale can finish before the failed departure cooldown.
					res.marketFare = g
				}
				res.Key, res.Bid = residentBidWorkKey(bid), bid
				if fare := b.heroBagFare; fare != nil && fare.until.Equal(b.earnStartUntil) {
					res.heroBagFare = fare
				}
				if b.earnStartUntil.Before(res.Deadline) {
					res.Deadline = b.earnStartUntil
				}
				res.Entry = 0 // a script entry cannot stand in for its parent quest
				if x := l.find(residentTierShort, res.Key); x != nil {
					if residentWorkClosed(x.Status) {
						return
					}
					res.Entry = x.ID
				}
			}
			res.checkpoint = b.checkpoint
			if b.freightFunded && now.Before(b.earnStartUntil) {
				res.freightFunded = true
			}
			res.materialTrip = b.materialTrip
		}
		res.gapCooldown, res.gapTrial = r.lastScriptUntil, r.nextScriptTrial
	}
	if l.Resume != nil && l.Resume.Key == res.Key || slices.ContainsFunc(l.ResumeNext, func(q residentWorkResume) bool { return q.Key == res.Key }) {
		return // the same goal is already waiting to be resumed
	}
	stats.ResumeQueued++
	if res.freightFunded {
		stats.FreightFunding.Queued++
	}
	w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("缺口已补上，回到%s", frame.Title))
	// An expired head may already be settled before this observation releases gaps.
	if l.Resume != nil || len(l.ResumeNext) > 0 {
		if len(l.ResumeNext) >= residentLedgerStackDepth {
			evicted := l.ResumeNext[0]
			l.ResumeNext = slices.Delete(l.ResumeNext, 0, 1)
			if f := queuedPaidBagFlight(&evicted); f != nil {
				w.abandonPaidBagFlight(e, f, "已付原步骤接回排队过多", "queue_full")
			} else {
				stats.ResumeMisses.QueueFull++
				w.failResidentWorkResume(l, evicted, "接回排队过多")
			}
		}
		l.ResumeNext = append(l.ResumeNext, res)
		return
	}
	l.Resume = &res
	if w.residentLedgerMode() == residentLedgerOn {
		w.applyResidentWorkResume(e, l, now)
	}
}

// Normal native frames carry only a quest ID. A funded start pins both
// IDs and retains its original deadline even while another resume runs.
func (res *residentWorkResume) fundedActivity() bool {
	return res.Bid.Goal == "quest" && res.Bid.Quest != "" && res.Bid.Script != "" && res.Key == residentLedgerQuestKey+res.Bid.Quest
}

func (w *World) staleFundedActivity(res *residentWorkResume, now time.Time) bool {
	if !res.fundedActivity() {
		return false
	}
	p := w.aiActors.activityScripts[res.Bid.Quest]
	return !now.Before(res.Deadline) || p == nil || p.ID != res.Bid.Script || w.aiActors.scripts[p.ID] != p
}

// promoteResidentWorkResume picks up the next queued goal once the pending
// resume is settled; its window starts now.
func (w *World) promoteResidentWorkResume(e *entity, l *residentWorkLedger, now time.Time) {
	res := l.ResumeNext[0]
	l.ResumeNext = slices.Delete(l.ResumeNext, 0, 1)
	paid := queuedPaidBagFlight(&res)
	if paid != nil {
		if !now.Before(res.Deadline) {
			w.abandonPaidBagFlight(e, paid, "补购后等待接回超时", "deadline")
			return
		}
		if !paid.canHold(w, e, now) {
			w.abandonPaidBagFlight(e, paid, "补购物品、运行或条件已失效", "")
			return
		}
	}
	if x := l.entry(res.Entry); x != nil && residentWorkClosed(x.Status) {
		w.aiActors.workLedgerStats.ResumeMisses.Closed++
		w.aiActors.workLedgerStats.ResumeFailed++
		return
	}
	if w.staleFundedActivity(&res, now) {
		w.aiActors.workLedgerStats.ResumeMisses.stale(&res, now)
		w.recordStaleResume(e, &res, now)
		w.failResidentWorkResume(l, res, "筹款任务已变更或接回超时")
		return
	}
	if !res.fundedActivity() && paid == nil {
		res.Deadline = now.Add(residentLedgerResumeWindow)
	}
	res.Since, res.Tries, res.NextTry = now, 0, time.Time{}
	l.Resume = &res
	if w.residentLedgerMode() == residentLedgerOn {
		w.applyResidentWorkResume(e, l, now)
	}
}

// failResidentWorkResume settles a queued resume that will not be tried.
func (w *World) failResidentWorkResume(l *residentWorkLedger, res residentWorkResume, why string) {
	w.aiActors.workLedgerStats.ResumeFailed++
	if x := l.entry(res.Entry); x != nil && !residentWorkClosed(x.Status) {
		x.Status, x.Pause = residentWorkWaiting, why
	}
}

// clearResidentWorkBlock forgets a key's block after the work succeeded.
func (w *World) clearResidentWorkBlock(e *entity, l *residentWorkLedger, key string, now time.Time) {
	i := slices.IndexFunc(l.Blocked, func(b residentWorkBlock) bool { return b.Key == key })
	if i < 0 {
		return
	}
	if b := &l.Blocked[i]; b.Released.IsZero() {
		if b.Filler != nil {
			b.Filler.Frame.Resumable = false // the work itself just succeeded
		}
		w.endResidentWorkBlock(e, l, b, now, true)
	}
	l.Blocked = slices.Delete(l.Blocked, i, i+1)
}

// residentWorkGapClosed reports that what blocked the goal is no longer
// missing.
func (w *World) residentWorkGapClosed(e *entity, b *residentWorkBlock) bool {
	levelUp := e.char.Trans != b.Trans || e.char.Level > b.Level
	switch b.Reason {
	case residentBlockGold:
		return b.NeedGold > 0 && e.char.Gold >= b.NeedGold
	case residentBlockItem:
		return b.NeedCount > 0 && w.contractItemCount(e, b.NeedItem) >= b.NeedCount
	case residentBlockPetWeak:
		return w.residentBattlePetLevel(e) > b.PetLevel
	case residentBlockQuestLocation:
		return levelUp
	case residentBlockNoSpot:
		if levelUp {
			return true
		}
		need := 100
		if w.game != nil && w.game.Battle != nil {
			if next := w.game.Battle.NextLevelExp(e.char.Level); next > 0 {
				need = next
			}
		}
		return e.char.Exp-b.Exp >= max(1, need/100)
	}
	return false
}

// A selected quest can miss a temporary earning opportunity. Retry only
// empty searches, within the original block and the same savings goal.
// Once booked, the filler owns its own retry budget.
func (b *residentWorkBlock) searchDue(g *residentEarnGoal, now time.Time) bool {
	if !b.Fill {
		return true
	}
	return b.Reason == residentBlockGold && b.earnQuest != "" && b.Filler == nil &&
		b.fundSearches > 0 && b.fundSearches < residentBlockFillerTries && !now.Before(b.nextFundSearch) &&
		g != nil && g.Target == b.NeedGold && g.For == residentLedgerQuestTitle(b.earnQuest) &&
		g.Until.Equal(b.earnStartUntil) && now.Before(g.Until)
}

// A sale on the way home can cross the fare target just before the nurse
// takes payment. Only release a funded quest if the scheduled treatment
// still leaves enough. This neither spends money nor extends either timer.
func (w *World) residentGapReadyForRelease(e *entity, b *residentWorkBlock, now time.Time) bool {
	if !w.residentWorkGapClosed(e, b) {
		return false
	}
	r := e.aiActor.resident
	if b.Reason != residentBlockGold || b.earnQuest == "" || !now.Before(b.earnStartUntil) ||
		w.residentLedgerMode() != residentLedgerOn || !r.returning || r.clinicVisited || r.circuit == nil {
		return true
	}
	for _, n := range w.floors[r.circuit.clinicFloor] {
		if n.npc == nil || n.npc.Function != "WindowHealer" {
			continue
		}
		hp, mp := w.residentClinicTreatment(e, n)
		if (hp || mp) && e.char.Gold-healerCost(e, n, hp, mp) < b.NeedGold {
			return false
		}
	}
	return true
}

// releaseResidentWorkBlocks runs from observeResidentWorkLedger: it ends
// blocks whose retry time came or whose gap closed, forgets old ones, notes a
// switch to other work, and starts or keeps up fillers (mode on).
func (w *World) releaseResidentWorkBlocks(e *entity, l *residentWorkLedger, work residentWorkItem) {
	if len(l.Blocked) == 0 {
		return
	}
	r, now, stats := e.aiActor.resident, w.now(), &w.aiActors.workLedgerStats
	var returnKey string
	// First settle every block whose time came or whose gap closed, so a
	// resume queued here is known before any filler is considered.
	for i := 0; i < len(l.Blocked); {
		b := &l.Blocked[i]
		w.settleInvalidPaidBagFlight(e, b, now)
		// An outbound receipt may still fund a return load. Don't count
		// that cash as available for the quest until freight settles.
		if b.earnQuest != "" && now.Before(b.earnStartUntil) && (r.freightAccount.ReturnClerk != 0 || residentHasFreight(e)) {
			i++
			continue
		}
		if !b.Released.IsZero() {
			if b.freightSale != nil && w.freightSaleExit(e, b) {
				// Resolve by key after all deletions in this pass.
				returnKey = b.Key
			}
			// A ten-minute retry releases the block, not the longer savings
			// goal. Observe late funding without extending the block or
			// settling its filler and statistics a second time.
			if now.Before(b.earnStartUntil) && w.residentGapReadyForRelease(e, b, now) && w.residentLedgerMode() == residentLedgerOn {
				if l.find(residentTierShort, b.Key) == nil && w.aiActors.scripts[b.Bid.Script] != nil {
					frame := residentWorkFrame{Key: b.Key, Title: b.Title, Bid: b.Bid, At: b.At, Resumable: true}
					w.queueResidentGapResume(e, l, frame, now, b.Reason)
				}
				l.Blocked = slices.Delete(l.Blocked, i, i+1)
				continue
			}
			if now.Sub(b.Released) >= residentBlockForget {
				l.Blocked = slices.Delete(l.Blocked, i, i+1)
				continue
			}
			i++
			continue
		}
		if closed := w.residentGapReadyForRelease(e, b, now); closed || !now.Before(b.RetryAfter) {
			// Loot can be visible a tick before the gathering interpreter
			// finishes. Bind the resume to the cooldown installed at settlement.
			if closed && b.Filler != nil && r.script != nil && r.script.arrival != nil && r.script.arrival.item != 0 && b.Filler.Bid.Script == r.script.entryID {
				i++
				continue
			}
			// A paused script may receive its item or gold directly, without a filler.
			direct := closed && b.Filler == nil && w.residentLedgerMode() == residentLedgerOn && b.Bid.Goal == "script" &&
				(b.Reason == residentBlockGold || b.Reason == residentBlockItem)
			w.endResidentWorkBlock(e, l, b, now, closed)
			if direct {
				x := l.find(residentTierShort, b.Key)
				if x != nil && x.Status == residentWorkPaused || x == nil && now.Before(b.earnStartUntil) && w.aiActors.scripts[b.Bid.Script] != nil {
					entry := 0
					if x != nil {
						entry = x.ID
					}
					frame := residentWorkFrame{Entry: entry, Key: b.Key, Title: b.Title, Bid: b.Bid, At: b.At, Resumable: true}
					w.queueResidentGapResume(e, l, frame, now, b.Reason)
				}
			}
			if closed {
				l.Blocked = slices.Delete(l.Blocked, i, i+1)
				continue
			}
		}
		i++
	}
	var pending []string
	var active, reselected *residentWorkBlock
	for i := range l.Blocked {
		b := &l.Blocked[i]
		if !b.blocked(now) {
			continue
		}
		if !b.Switched && !r.returning {
			other := work.Key
			if other == "" && r.intent.Goal != "" && now.Before(r.intent.Until) {
				other = residentBidWorkKey(residentSelectedBid(r.intent))
			}
			// Even in shadow mode, the native activity and its script
			// describe one goal, not a switch to another livelihood.
			sameQuest := false
			if b.Reason == residentBlockGold && strings.HasPrefix(other, residentLedgerQuestKey) {
				p := w.aiActors.activityScripts[strings.TrimPrefix(other, residentLedgerQuestKey)]
				sameQuest = p != nil && b.Key == "script:"+p.ID
			}
			if other != "" && other != b.Key && !sameQuest {
				b.Switched = true
				stats.SwitchedAfterBlock++
			}
		}
		switch {
		case b.filling(now):
			if active == nil {
				active = b
			}
		case b.Filler != nil && b.Filler.reselected != nil:
			// Do not carry a one-off selection across a busy observation.
			if b.Filler.reselected == r.earnGoal {
				reselected = b
			}
			b.Filler.reselected = nil
		case b.searchDue(r.earnGoal, now) && !residentLedgerSelfResuming(b.Key) && !residentBlockRecordOnly(b.Reason):
			pending = append(pending, b.Key)
		}
	}
	// Fillers (mode on) run one at a time, in the order the blocks were
	// booked, and never over a resume that is waiting: the resumed goal
	// goes first (Codex review of #677).
	if w.residentLedgerMode() != residentLedgerOn || r.returning || r.script != nil || r.sharedAssist != nil ||
		l.Resume != nil && now.Before(l.Resume.Deadline) || len(l.ResumeNext) > 0 {
		return
	}
	if active.fillerDue(r, now) {
		w.reconsiderForageFunding(e, active, now)
		w.applyResidentWorkFiller(e, active, now)
		return
	}
	if active != nil {
		return
	}
	if returnKey != "" && w.startFreightFareSale(e, l.block(returnKey)) {
		return
	}
	// A long block can outlive its ten-minute earning action. Only a new
	// selected dispatch can replace that expired hunt, never a reload.
	if b := reselected; b != nil {
		f := b.Filler
		if f.Frame.Resumable && now.Add(residentBlockFillerWindow).Before(b.RetryAfter) {
			if bid := w.forageFreightBid(e, b, now, true); bid.Goal != "" {
				w.bookWorkFiller(e, l, b, now, bid)
				return
			}
		}
	}
	// Filling scores the actions, which may book new blocks and move
	// l.Blocked; each block is found again by key.
	for _, key := range pending {
		if b := l.block(key); b != nil && b.blocked(now) && b.searchDue(r.earnGoal, now) {
			b.Fill = true
			if b.earnQuest != "" {
				b.fundSearches++
				b.nextFundSearch = now.Add(residentBlockFillerGap)
			}
			if w.fillResidentWorkGap(e, l, b, now) {
				return
			}
		}
	}
}

// fillerDue reports an active filler whose intent should be set again.
func (b *residentWorkBlock) fillerDue(r *aiResident, now time.Time) bool {
	if b == nil || b.Filler == nil {
		return false
	}
	f := b.Filler
	return f.Tries < residentBlockFillerTries && !now.Before(f.NextTry) &&
		!(r.intent.Goal == f.Bid.Goal && now.Before(r.intent.Until) && residentBidWorkKey(residentSelectedBid(r.intent)) == f.Key)
}

func (w *World) itemGapBid(e *entity, b *residentWorkBlock, now time.Time) residentBid {
	var bid residentBid
	// The program's own preparation (prepareResidentScript) buys or
	// withdraws what is missing when a source is now in reach.
	if b.Bid.Goal == "script" {
		if program := w.aiActors.scripts[b.Bid.Script]; program != nil {
			prepare := w.residentScriptPreparation
			if b.checkpoint.valid(e, program, now) {
				prepare = w.residentInterruptedPreparation
			}
			if remedies, blocked := prepare(e, program); blocked == nil && len(remedies) > 0 {
				bid = residentBid{Goal: "script", Script: program.ID}
			}
		}
	}
	if bid.Goal == "" {
		bid = w.arrivalGapBid(e, b)
	}
	return bid
}

// fillResidentWorkGap opens a short filler goal for a gap the resident can
// close itself (缺什么补什么) under a 补缺 frame for the original goal.
func (w *World) fillResidentWorkGap(e *entity, l *residentWorkLedger, b *residentWorkBlock, now time.Time) bool {
	blockKey := b.Key
	var bid residentBid
	pick := func(goals ...string) {
		for _, c := range w.rankResidentActions(e, w.residentDecisionState(e)) {
			if slices.Contains(goals, c.Goal) && !w.residentWorkBlocked(e, c) {
				bid = c
				return
			}
		}
	}
	switch b.Reason {
	case residentBlockGold:
		if b.NeedGold <= 0 {
			return false
		}
		if r := e.aiActor.resident; now.Before(r.intent.Until) && residentSelectedBid(r.intent).Quest == b.earnQuest && w.heroFareSaleReady(e, b) {
			bid = residentBid{Goal: "market", fareSale: true}
		} else {
			pick("forage", "freight", "market")
		}
		if bid.Goal == "" && w.residentForageAvailable(e, w.residentDecisionState(e).HP) {
			bid = residentBid{Goal: "forage"}
			if w.residentForageScriptReady(e) {
				bid.Script = residentForageScript.ID
			}
		}
	case residentBlockItem:
		if b.NeedCount <= 0 {
			return false
		}
		bid = w.itemGapBid(e, b, now)
	case residentBlockPetWeak:
		pick("pet")
	}
	// Scoring may have booked other blocks and moved l.Blocked.
	if b = l.block(blockKey); b == nil || bid.Goal == "" {
		return false
	}
	w.bookWorkFiller(e, l, b, now, bid)
	return true
}

func (w *World) bookWorkFiller(e *entity, l *residentWorkLedger, b *residentWorkBlock, now time.Time, bid residentBid) {
	bid.Reason = fmt.Sprintf("补缺：%s，补上后回到%s", residentBlockReasonNames[b.Reason], b.Title)
	bid.Rate = 1
	key := residentBidWorkKey(bid)
	parent := 0
	frame := residentWorkFrame{Kind: residentBlockFillerFrame, Key: b.Key, Title: b.Title, Bid: b.Bid, At: now}
	if x := l.find(residentTierShort, b.Key); x != nil && !residentWorkClosed(x.Status) {
		parent, frame.Entry = x.ID, x.ID
		frame.Resumable = !strings.HasPrefix(b.Key, "goal:")
	} else if x == nil && (b.Reason == residentBlockItem || now.Before(b.earnStartUntil)) && b.Bid.Goal == "script" && b.Bid.Script != "" && b.Key != key && w.aiActors.scripts[b.Bid.Script] != nil {
		// An unmet prerequisite may precede the first short entry. Resume
		// the original script by key, as for an evicted frame, never a closed one.
		frame.Resumable = true
	}
	stats := &w.aiActors.workLedgerStats
	fillKey := residentBlockFillPrefix + b.Reason + ":" + b.Key
	if old := l.find(residentTierShort, fillKey); old != nil {
		l.Entries = slices.DeleteFunc(l.Entries, func(y residentWorkEntry) bool { return y.ID == old.ID })
	}
	if parent == 0 {
		parent = l.parentFor(residentWorkWishes(bid.Goal, false, ""))
	}
	fillBid := bid
	y := l.add(residentWorkEntry{Tier: residentTierShort, Key: fillKey,
		Title:  fmt.Sprintf("补缺：%s（为了%s）", residentBlockReasonNames[b.Reason], b.Title),
		Wishes: residentWorkWishes(bid.Goal, false, ""), Parent: parent, Bid: &fillBid,
		Status: residentWorkActive, Created: now, Touched: now}, stats)
	b.Filler = &residentWorkFiller{startGold: e.char.Gold, Entry: y.ID, Key: key, Bid: bid, Frame: frame, Until: now.Add(residentBlockFillerWindow)}
	stats.Fillers++
	w.recordAIProfile(e.aiActor, "台账", bid.Reason)
	if bid.fareSale {
		// Neither a retry nor a reload may turn this into an ordinary market
		// order. Only the final native receipt can arm the original frame.
		b.Filler.Until = now.Add(residentLedgerResumeIntent)
		if b.earnStartUntil.Before(b.Filler.Until) {
			b.Filler.Until = b.earnStartUntil
		}
		b.Filler.Frame.Resumable = false
	}
	w.applyResidentWorkFiller(e, b, now)
}

// A closed depot may reopen between attempts. Compare actual wallet growth
// (including treatment) with a complete round trip, not gross cargo receipts.
// Replace only the earning action; the original frame and retry budget survive.
func (w *World) reconsiderForageFunding(e *entity, b *residentWorkBlock, now time.Time) {
	bid := w.forageFreightBid(e, b, now, false)
	if bid.Goal == "" {
		return
	}
	f := b.Filler
	r := e.aiActor.resident
	// A village sale renews the hunt even if the proceeds are tiny.
	// Release the exact trip only after its replacement has passed all
	// checks. Later freight receipts must not be credited to the hunt.
	if now.Before(r.gateForageUntil) && r.gateFare != nil && r.gateFare == b.modelFare {
		r.gateFare, r.gateForageUntil = nil, time.Time{}
		b.modelFare, b.modelEarned, b.fareEvidence = nil, false, ledgerFareEvidence{}
	}
	y := r.workLedger.entry(f.Entry)
	f.Bid, f.Key = bid, residentBidWorkKey(bid)
	y.Bid, y.Wishes, y.Touched = &bid, residentWorkWishes(bid.Goal, false, ""), now
	w.recordAIProfile(e.aiActor, "台账", bid.Reason)
}

func (w *World) forageFreightBid(e *entity, b *residentWorkBlock, now time.Time, reselected bool) residentBid {
	f, r := b.Filler, e.aiActor.resident
	if f.Bid.Goal != "forage" || w.residentFareBlock(e) != b || e.floor != fishingVillage ||
		r.stockTrip != nil || r.trainingRoute != nil || r.nativeRouteID != "" || r.freightAccount.ReturnClerk != 0 ||
		!w.residentFreightScriptReady(e) {
		return residentBid{}
	}
	// A paid leg can be compared at the next scheduled village retry.
	// Leave an untried hunt, pending unloading and a new order alone.
	if now.Before(r.gateForageUntil) && (reselected || r.packedForage != nil || r.gateSaleStopped || !b.filling(now) || !b.modelEarned || b.modelFunded ||
		r.gateFare == nil || r.gateFare != b.modelFare || !w.gateFareMatches(e, r.gateFare) || w.gateSaleDue(e)) {
		return residentBid{}
	}
	y := r.workLedger.entry(f.Entry)
	if y == nil || residentWorkClosed(y.Status) {
		return residentBid{}
	}
	home, away, back := w.residentWorkOffer(e, true)
	if home == nil || back {
		return residentBid{}
	}
	plan, _, _ := w.residentFreightShuttlePlan(e, home, away)
	gap := b.NeedGold - e.char.Gold
	elapsed := int(now.Sub(f.Frame.At).Seconds())
	seconds := plan.legs * residentFreightFlightSeconds
	returnSeconds := residentFreightFlightSeconds
	if plan.legs == 0 {
		_, plan.net, seconds = w.residentFreightReturnQuote(e, home, away)
		if seconds == 0 && !reselected && now.Before(r.gateForageUntil) && home == &fishingFreight && away == &samugirFreight &&
			r.recentFreightLeg > 0 && !now.Before(r.recentFreightAt) && now.Sub(r.recentFreightAt) < saDay*time.Second &&
			r.credit.FreightStake == 0 && w.residentFreightFeatherSlot(e, home) < 0 && w.residentFreightFeatherSlot(e, away) < 0 {
			// Use only the current load and cash for both quotes. Do not count
			// outbound earnings towards the return deposit or spend a feather.
			_, out, _ := w.residentFreightLoad(e, w.freightClerk(home), away)
			_, back, _ := w.residentFreightLoad(e, w.freightClerk(away), home)
			_, _, outMargin := w.residentFreightQuote(w.freightClerk(home), away)
			_, _, backMargin := w.residentFreightQuote(w.freightClerk(away), home)
			if out > 0 && back > 0 && out*outMargin+back*backMargin <= maxGold(e.char.Trans)-1-e.char.Gold {
				plan.net = out*outMargin + back*backMargin
				returnSeconds = int(max(4*time.Minute, r.recentFreightLeg) / time.Second)
				seconds = 2 * returnSeconds
			}
		}
	}
	// A live hunt has a measured alternative. A partial round trip
	// can still beat it, but a restored order has no opening balance
	// and must cover the entire gap as before.
	if plan.net <= 0 || reselected && plan.net < gap || seconds <= 0 || elapsed <= 0 {
		return residentBid{}
	}
	// An open departure desk is not enough: arriving after morning
	// strands the deposit and cargo until the next game day.
	if plan.legs == 0 {
		for _, stop := range []*residentFreightStop{away, home} {
			door, ok := w.freightEntrance(stop)
			arrival := seconds
			if stop == away {
				arrival -= returnSeconds
			}
			// Morning lasts longer than the pickup window. Both ends
			// must fit, even if the clerk takes the entire window.
			first := now.Add(time.Duration(arrival) * time.Second)
			last := first.Add(residentFreightPickupWindow)
			if !ok || door.Period == "M" && (lsSection(saHourAt(first)) != 1 || lsSection(saHourAt(last)) != 1) {
				return residentBid{}
			}
		}
	}
	duration := time.Duration(seconds)*time.Second + residentFreightPickupWindow
	bid := residentBid{Goal: "freight", Script: residentFreightScript.ID, Rate: 1}
	// An expired hunt has no reliable opening balance after reload.
	if !reselected {
		gain := e.char.Gold - f.startGold
		if int64(gain)*int64(duration/time.Second) >= int64(min(plan.net, gap))*int64(elapsed) {
			return residentBid{}
		}
		if plan.net < gap {
			bid.Reason = fmt.Sprintf("为%s改跑往返货运，预计净赚 %d 石币，结算后还需筹约 %d 石币", b.Title, plan.net, gap-plan.net)
		} else {
			bid.Reason = fmt.Sprintf("筹款期间净增 %d 石币，改跑往返货运，预计净赚 %d 石币后继续%s", gain, plan.net, b.Title)
		}
	}
	if !now.Add(duration).Before(b.earnStartUntil) {
		return residentBid{}
	}
	if w.residentWorkBlocked(e, bid) {
		return residentBid{}
	}
	return bid
}

func (w *World) applyResidentWorkFiller(e *entity, b *residentWorkBlock, now time.Time) {
	f := b.Filler
	f.Tries++
	f.NextTry = now.Add(residentBlockFillerGap)
	if f.Bid.fareSale {
		f.NextTry = f.Until
	}
	ranking := &[13]residentBid{f.Bid}
	if f.Bid.Goal == "freight" && b.Reason == residentBlockGold && now.Before(b.earnStartUntil) {
		ranking[0].freightFiller = f
	}
	if w.setResidentIntentRanking(e, f.Bid.Goal, f.Bid.Reason, ranking, nil) {
		r := e.aiActor.resident
		r.intent.Until = now.Add(residentLedgerResumeIntent)
		if f.Bid.fareSale {
			w.beginHeroFareSale(e, b, ranking, f.Until)
		}
	}
}

// residentWorkBlocked reports a bid the ledger keeps the resident away from
// (mode on). A filler's own bid is not held back while it runs.
func (w *World) residentWorkBlocked(e *entity, bid residentBid) bool {
	if w.residentLedgerMode() != residentLedgerOn || bid.Goal == "" || e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	l := e.aiActor.resident.workLedger
	if l == nil || len(l.Blocked) == 0 {
		return false
	}
	key, now := residentBidWorkKey(bid), w.now()
	if residentLedgerSelfResuming(key) {
		return false // booked only, like its resume (#615 plan)
	}
	for i := range l.Blocked {
		b := &l.Blocked[i]
		if b.Key != key || !b.blocked(now) || residentBlockRecordOnly(b.Reason) {
			continue
		}
		return !(b.filling(now) && b.Filler.Key == key)
	}
	return false
}

// residentWorkFillerPending reports a filler the decision point should leave
// alone (mode on).
func (w *World) residentWorkFillerPending(e *entity) bool {
	l := e.aiActor.resident.workLedger
	if l == nil {
		return false
	}
	now := w.now()
	for i := range l.Blocked {
		if l.Blocked[i].blocked(now) && l.Blocked[i].filling(now) {
			return true
		}
	}
	return false
}

// deferBlockedResidentBids moves blocked bids behind the others, keeping
// their order, so the resident does other goals while they wait.
func (w *World) deferBlockedResidentBids(e *entity, ranking *[13]residentBid) {
	if w.residentLedgerMode() != residentLedgerOn {
		return
	}
	n := slices.IndexFunc(ranking[:], func(b residentBid) bool { return b.Goal == "" })
	if n < 0 {
		n = len(ranking)
	}
	var open, held []residentBid
	for _, bid := range ranking[:n] {
		if w.residentWorkBlocked(e, bid) {
			if b := e.aiActor.resident.workLedger.block(residentBidWorkKey(bid)); b != nil {
				bid.Reason += " · 受阻：" + residentBlockReasonNames[b.Reason]
			}
			held = append(held, bid)
		} else {
			open = append(open, bid)
		}
	}
	if len(held) == 0 {
		return
	}
	copy(ranking[:n], append(open, held...))
}

// Only a selected dispatch, never a quote or a fallback, can ask to
// return to a program that has not started. Native quests book the price
// against the script but must return through the quest's normal checks.
func (w *World) rememberFundedStart(e *entity, p *activities.Script, quest, title string, gap *scriptShortfall) {
	intent := e.aiActor.resident.intent
	if w.now().Before(intent.Until) {
		w.rememberSelectedFare(e, residentSelectedBid(intent), p, quest, title, gap)
	}
}

// The village decision can quote all three tickets before accepting Shinku.
// Only a fresh, unbooked shortfall belongs to this dispatch. Existing orders
// and interrupted scripts retain their own authorization and retry windows.
func (w *World) rememberShinkuDecisionFare(e *entity, bid residentBid, before *residentEarnGoal) {
	r := e.aiActor.resident
	g, l := r.earnGoal, r.workLedger
	if bid.Goal != "quest" || bid.Quest != "shinku-cave" || e.floor != fishingVillage || e.eventNow(40) || e.eventDone(40) ||
		w.residentLedgerMode() != residentLedgerOn || l == nil || r.script != nil || r.sharedAssist != nil ||
		g == nil || g == before || g.For != residentLedgerQuestTitle(bid.Quest) || g.Target <= e.char.Gold || !w.now().Before(g.Until) {
		return
	}
	p := w.aiActors.activityScripts[bid.Quest]
	key := "script:" + bid.Script
	if p == nil || p != w.aiActors.scripts[bid.Script] || l.block(key) != nil || l.find(residentTierShort, key) != nil {
		return
	}
	w.rememberSelectedFare(e, bid, p, bid.Quest, g.For, &scriptShortfall{Kind: shortfallGold, Need: g.Target, Detail: g.For + "：出发资金不足"})
}

func (w *World) rememberSelectedFare(e *entity, bid residentBid, p *activities.Script, quest, title string, gap *scriptShortfall) {
	r, now := e.aiActor.resident, w.now()
	l, goal := r.workLedger, r.earnGoal
	if gap.Kind != shortfallGold || l == nil || w.residentLedgerMode() == residentLedgerOff || l.fromPreviousLife(e) ||
		goal == nil || goal.For != title || goal.Target != gap.Need {
		return
	}
	if quest == "" {
		if bid.Goal != "script" || bid.Script != p.ID {
			return
		}
	} else if bid.Goal != "quest" || bid.Quest != quest || bid.Script != p.ID ||
		residentLedgerSelfResuming(quest) || w.aiActors.activityScripts[quest] != p {
		return
	}
	key := "script:" + p.ID
	b := l.block(key)
	if quest != "" && (b == nil || !b.blocked(now)) {
		// A village-counter dispatch can reach the travel quote before
		// the interpreter's normal script preflight.
		b = w.blockResidentWork(e, key, residentBlockGold, gap.Detail, residentWorkNeed{Gold: gap.Need})
	}
	if w.residentLedgerMode() != residentLedgerOn || b == nil || b.Reason != residentBlockGold {
		return
	}
	if b.NeedGold != gap.Need {
		// A saved preflight block retains the old fare but loses its
		// session-only binding. Only a fresh native dispatch can replace
		// that estimate. Never restart its backoff or an active trip.
		f := b.Filler
		if quest == "" || gap.Need <= e.char.Gold || !b.earnStartUntil.IsZero() || b.earnQuest != "" ||
			b.Bid.Goal != "script" || b.Bid.Script != p.ID || w.aiActors.scripts[p.ID] != p ||
			r.freightAccount.ReturnClerk != 0 || residentHasFreight(e) {
			return
		}
		if f == nil {
			// A restart can fall between the quote and the first funding
			// search. Never adopt a paused script as a preflight order.
			if b.Fill || l.find(residentTierShort, key) != nil || !now.Before(goal.Until) {
				return
			}
		} else if f.Bid.Goal != "forage" || b.filling(now) || !f.Frame.Resumable ||
			f.Frame.Entry != 0 || f.Frame.Key != key {
			return
		}
		b.NeedGold, b.Detail = gap.Need, residentLedgerShort(gap.Detail)
	}
	if quest == heroBagReturnQuest && b.earnStartUntil.IsZero() {
		b.heroBagFare = w.quoteHeroBagFare(e, p, goal.Until, gap.Need)
	}
	b.earnStartUntil, b.earnQuest = goal.Until, quest
	if f := b.Filler; quest != "" && f != nil && f.Bid.Goal == "forage" && !b.filling(now) && b.blocked(now) {
		f.reselected = goal
	}
}

// noteResidentWorkSkip books a program skipped for a shortfall the resident
// cannot prepare now (noteResidentScriptSkip).
func (w *World) noteResidentWorkSkip(e *entity, p *activities.Script, s *scriptShortfall) {
	if w.residentLedgerMode() == residentLedgerOff || p == nil || s == nil || e.aiActor.resident.workLedger == nil {
		return
	}
	if reason, need := residentShortfallBlock(s); reason != "" {
		// Scoring the same unmet prerequisite while a partial trip cools down
		// is not another attempt at the parent.
		key := "script:" + p.ID
		l := e.aiActor.resident.workLedger
		if b := l.block(key); b != nil && b.materialRetry != nil && b.materialRetry.trip != "" &&
			reason == residentBlockItem && need.Item.ID == b.NeedItem.ID && need.Count == b.NeedCount &&
			w.residentLedgerMode() == residentLedgerOn && !l.fromPreviousLife(e) && w.now().Before(b.materialRetry.ready.Add(residentBlockFillerWindow)) &&
			w.countItem(e, need.Item.ID) >= b.materialRetry.stock && !w.residentWorkGapClosed(e, b) {
			return
		}
		w.blockResidentWork(e, key, reason, s.Detail, need)
	}
}

// Model view.

type residentWorkBlockBrief struct {
	Title         string `json:"title"`
	Reason        string `json:"reason"`
	RetryIn       int    `json:"retryInMinutes"`
	Filling       string `json:"filling,omitempty"`
	GoldTarget    int    `json:"goldTarget,omitempty"`
	GoldShortfall int    `json:"goldShortfall,omitempty"`
}

// NeedGold is the target balance used by residentWorkGapClosed. Do not
// subtract the spending reserve again. Zero target means no known price.
func (b *residentWorkBlock) goldGap(balance int) (target, shortfall int) {
	if b.Reason != residentBlockGold || b.NeedGold <= 0 {
		return 0, 0
	}
	return b.NeedGold, max(0, b.NeedGold-balance)
}

func (w *World) residentWorkBlockBriefs(l *residentWorkLedger, balance int) []residentWorkBlockBrief {
	now := w.now()
	var out []residentWorkBlockBrief
	for i := range l.Blocked {
		b := &l.Blocked[i]
		if !b.blocked(now) || residentBlockRecordOnly(b.Reason) {
			continue
		}
		brief := residentWorkBlockBrief{Title: b.Title, Reason: residentBlockReasonNames[b.Reason],
			RetryIn: int((b.RetryAfter.Sub(now) + time.Minute - 1) / time.Minute)}
		brief.GoldTarget, brief.GoldShortfall = b.goldGap(balance)
		if brief.GoldTarget > 0 && brief.GoldShortfall == 0 {
			continue
		}
		if b.filling(now) {
			brief.Filling = b.Filler.Bid.Reason
		}
		out = append(out, brief)
	}
	return out
}

// residentLedgerBlockedPromptNote is added to the decision-point prompt when
// the ledger is on and a goal is blocked.
const residentLedgerBlockedPromptNote = "blocked 是暂时受阻的目标：reason 是受阻原因，retryInMinutes 分钟内不要再选同一件事，filling 是正在补的缺口；请按居民的性格从其他能推进的目标里挑，能补上缺口的选项优先。"
