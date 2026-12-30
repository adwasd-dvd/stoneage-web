package world

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The resident work ledger (台账, #615) is each resident's to-do book: two or
// three ultimate wishes with weights, long, mid and short lines in fixed
// slots, and a stack of interruptions. The resident still does one thing at a
// time; the ledger remembers what that was when a detour (supplies, the
// clinic, a sale, a defeat) takes it away, so the work can be picked up again
// once the detour ends.
//
// STONEAGE_AI_LEDGER selects the mode: off (default) never creates or changes
// a ledger; shadow keeps the books without changing behaviour; on also
// resumes interrupted work and shows the ledger to the decision-point model.

type residentLedgerMode int

const (
	residentLedgerOff residentLedgerMode = iota
	residentLedgerShadow
	residentLedgerOn
)

func (m residentLedgerMode) String() string {
	switch m {
	case residentLedgerShadow:
		return "shadow"
	case residentLedgerOn:
		return "on"
	}
	return "off"
}

// EnableResidentWorkLedger sets the ledger mode ("", "off", "shadow" or
// "on"). Call before Run.
func (w *World) EnableResidentWorkLedger(mode string) error {
	var m residentLedgerMode
	switch strings.TrimSpace(mode) {
	case "", "off", "0":
		m = residentLedgerOff
	case "shadow":
		m = residentLedgerShadow
	case "on", "1":
		m = residentLedgerOn
	default:
		return fmt.Errorf("unknown ledger mode %q (off, shadow, on)", mode)
	}
	if w.aiActors != nil {
		w.aiActors.workLedger = m
		w.aiActors.workLedgerStats.Mode = m.String()
	}
	return nil
}

func (w *World) residentLedgerMode() residentLedgerMode {
	if w.aiActors == nil {
		return residentLedgerOff
	}
	return w.aiActors.workLedger
}

// Slots and thresholds. They are data, not logic: replays decide whether the
// pools grow (owner, #615: the slot count is Claude's to tune).
var residentLedgerSlots = map[string]int{residentTierLong: 3, residentTierMid: 4, residentTierShort: 4}

const (
	residentTierLong  = "long"
	residentTierMid   = "mid"
	residentTierShort = "short"

	residentLedgerWishMin        = 2
	residentLedgerWishMax        = 3
	residentLedgerStackDepth     = 3
	residentLedgerInterruptLimit = 30 * time.Minute
	residentLedgerResumeWindow   = 10 * time.Minute
	residentLedgerResumeIntent   = 3 * time.Minute
	residentLedgerResumeTries    = 3
	residentLedgerStaleAfter     = 2 * time.Hour
	residentLedgerFailLimit      = 5
	residentLedgerTidyEvery      = 10 * time.Minute
	residentLedgerReviewEvery    = 6 * time.Hour
	residentLedgerWishCooldown   = 24 * time.Hour
	residentLedgerWishLow        = 15 // percent
	residentLedgerWeightStep     = 10 // most one adjustment may move a weight
	residentLedgerWeightFloor    = 5
	residentLedgerWeightNudge    = 2
	residentLedgerGoldWindfall   = 5000
)

// Entry states.
const (
	residentWorkActive  = "active"
	residentWorkPaused  = "paused"
	residentWorkWaiting = "waiting"
	residentWorkDrop    = "drop_candidate"
	residentWorkDone    = "done"
	residentWorkDropped = "dropped"
)

var residentWorkStatusNames = map[string]string{
	residentWorkActive: "进行中", residentWorkPaused: "暂停", residentWorkWaiting: "等待条件",
	residentWorkDrop: "候选放弃", residentWorkDone: "完成", residentWorkDropped: "放弃",
}

type residentWish struct {
	ID     string    `json:"id"`
	Weight int       `json:"weight"` // percent; the wishes sum to 100
	Source string    `json:"source"` // personality, review, reincarnation
	Since  time.Time `json:"since"`
	// Start is the wish's progress when it was chosen in this life, Last at
	// the previous review; -1 until first measured.
	Start float64 `json:"start"`
	Last  float64 `json:"last"`
	Low   int     `json:"low,omitempty"` // consecutive reviews below residentLedgerWishLow
}

type residentWorkEntry struct {
	ID        int          `json:"id"`
	Tier      string       `json:"tier"`
	Key       string       `json:"key"`
	Title     string       `json:"title"`
	Wishes    []string     `json:"wishes,omitempty"`
	Parent    int          `json:"parent,omitempty"`
	Bid       *residentBid `json:"bid,omitempty"`
	Status    string       `json:"status"`
	Pause     string       `json:"pause,omitempty"`
	Progress  float64      `json:"progress,omitempty"`
	Created   time.Time    `json:"created"`
	Touched   time.Time    `json:"touched"`
	Successes int          `json:"successes,omitempty"`
	Failures  int          `json:"failures,omitempty"`
	Drop      string       `json:"drop,omitempty"`
}

// residentWorkFrame is one interruption on the stack.
type residentWorkFrame struct {
	Kind      string      `json:"kind"`
	Entry     int         `json:"entry"`
	Key       string      `json:"key"`
	Title     string      `json:"title"`
	Bid       residentBid `json:"bid"`
	At        time.Time   `json:"at"`
	Resumable bool        `json:"resumable,omitempty"`
}

// residentWorkResume is a popped frame waiting to be picked up again.
type residentWorkResume struct {
	heroBagFare                *residentHeroBagFare
	heroBagReturn              *residentHeroBagReturn
	modelHunt                  *residentEarnGoal
	fareEvidence               ledgerFareEvidence
	marketFare                 *residentEarnGoal // Native market handoff only, never model credit.
	ticketPaid, ticketWakeUsed bool              // admission hint only, never saved or used to authorize a purchase
	paidFeatherID              int               // local purchase evidence, never a spending permission
	ticketReturn               bool
	freightReported            bool
	freightFunded              bool
	freightPaid                bool // first confirmed supply payment on this in-process resume
	materialTrip               string
	// Only the cooldown in force when the gap closed can be bypassed.
	// Like lastScriptUntil, this is local to the running world.
	gapCooldown, gapTrial time.Time
	checkpoint            *residentItemCheckpoint
	Entry                 int         `json:"entry"`
	Key                   string      `json:"key"`
	Title                 string      `json:"title"`
	Bid                   residentBid `json:"bid"`
	Since                 time.Time   `json:"since"`
	Deadline              time.Time   `json:"deadline"`
	Away                  int         `json:"awaySeconds"`
	Tries                 int         `json:"tries,omitempty"`
	NextTry               time.Time   `json:"nextTry,omitzero"`
}

// residentWorkLifeEnd is the ended life's wish progress, kept for a review
// that runs later.
type residentWorkLifeEnd struct {
	Life     int64              `json:"life"`
	At       time.Time          `json:"at"`
	Progress map[string]float64 `json:"progress"`
	Gaps     map[string]string  `json:"gaps,omitempty"`
}

// A deferred wish is not a retry ticket. Keep only the unmet conditions,
// not a work entry, script cursor, or payment permission.
type residentWishDeferral struct {
	Progress   float64           `json:"progress"`
	Gaps       []residentWishGap `json:"gaps,omitempty"`
	QuestCycle int               `json:"questCycle,omitempty"` // Trans + 1; zero is unstamped (legacy)
}

type residentWishGap struct {
	Reason string                  `json:"reason"`
	Gold   int                     `json:"gold,omitempty"`
	Item   activities.ContractItem `json:"item,omitzero"`
	Count  int                     `json:"count,omitempty"`
	Trans  int                     `json:"trans,omitempty"`
	Level  int                     `json:"level,omitempty"`
}

type residentWorkLedger struct {
	Wishes []residentWish `json:"wishes"`
	// Optional and bounded by the fixed template list. Archived closed plan
	// rows are evidence only; they never participate in dispatch or parenting.
	WishDeferred map[string]residentWishDeferral `json:"wishDeferred,omitempty"`
	WishHistory  []residentWorkEntry             `json:"wishHistory,omitempty"`
	WishChanged  time.Time                       `json:"wishChanged,omitzero"`
	Reviewed     time.Time                       `json:"reviewed,omitzero"`
	Tidied       time.Time                       `json:"tidied,omitzero"`
	Trans        int                             `json:"trans"`
	Lesson       string                          `json:"lesson,omitempty"`
	Entries      []residentWorkEntry             `json:"entries,omitempty"`
	Stack        []residentWorkFrame             `json:"stack,omitempty"`
	Resume       *residentWorkResume             `json:"resume,omitempty"`
	// ResumeNext holds goals whose gap closed while another resume was
	// pending (phase 2); they are picked up one at a time, in order.
	ResumeNext  []residentWorkResume `json:"resumeNext,omitempty"`
	NextID      int                  `json:"nextId"`
	RecordedMix string               `json:"recordedMix,omitempty"`
	// Life is the character the ledger belongs to (its ID, distinct for
	// every life even at the same rebirth count). Ended is set when that
	// life ended while the switch was off; the review of the ended life then
	// runs when the switch is on again.
	Life  int64                `json:"life,omitempty"`
	Ended *residentWorkLifeEnd `json:"ended,omitempty"`
	// Blocked goals and their retry times (phase 2, ai_resident_work_blocked.go).
	Blocked []residentWorkBlock `json:"blocked,omitempty"`

	// Per-session observation state; not saved.
	questProof   residentResumeProof
	observed     bool
	wasReturning bool
	current      residentWorkItem
	lastGold     int
	lastPets     int
	planner      residentLedgerPlanState
}

func (l *residentWorkLedger) clone() *residentWorkLedger {
	if l == nil {
		return nil
	}
	c := *l
	c.questProof = residentResumeProof{}
	c.Wishes = slices.Clone(l.Wishes)
	c.WishDeferred = maps.Clone(l.WishDeferred)
	for id, d := range c.WishDeferred {
		d.Gaps = slices.Clone(d.Gaps)
		c.WishDeferred[id] = d
	}
	c.WishHistory = slices.Clone(l.WishHistory)
	for i := range c.WishHistory {
		c.WishHistory[i].Wishes = slices.Clone(c.WishHistory[i].Wishes)
	}
	c.Entries = slices.Clone(l.Entries)
	for i := range c.Entries {
		c.Entries[i].Wishes = slices.Clone(c.Entries[i].Wishes)
		if b := c.Entries[i].Bid; b != nil {
			bid := *b
			c.Entries[i].Bid = &bid
		}
	}
	c.Stack = slices.Clone(l.Stack)
	if l.Ended != nil {
		ended := *l.Ended
		ended.Progress, ended.Gaps = maps.Clone(l.Ended.Progress), maps.Clone(l.Ended.Gaps)
		c.Ended = &ended
	}
	if l.Resume != nil {
		if l.Resume.heroBagReturn != nil && !l.Resume.ticketPaid {
			// An unpaid detour has no authority in a new session.
			c.Resume = nil
		} else {
			resume := *l.Resume
			resume.heroBagFare, resume.heroBagReturn = nil, nil
			c.Resume = &resume
		}
	}
	c.ResumeNext = slices.Clone(l.ResumeNext)
	for i := range c.ResumeNext {
		c.ResumeNext[i].heroBagFare = nil
	}
	c.Blocked = slices.Clone(l.Blocked)
	for i := range c.Blocked {
		c.Blocked[i].heroBagFare = nil
		if f := c.Blocked[i].Filler; f != nil {
			filler := *f
			c.Blocked[i].Filler = &filler
		}
	}
	c.current = residentWorkItem{}
	c.planner = residentLedgerPlanState{}
	return &c
}

func (l *residentWorkLedger) pendingResumes() uint64 {
	if l == nil {
		return 0
	}
	n := uint64(len(l.ResumeNext))
	if l.Resume != nil {
		n++
	}
	return n
}

// Count the full roster, including offline residents. Stack frames have not
// been queued yet. Read actual queues independently of the event counters.
func (a *aiActorRoster) pendingResumes() uint64 {
	var n uint64
	for _, p := range a.profiles {
		if p.resident != nil {
			n += p.resident.workLedger.pendingResumes()
		}
	}
	return n
}

// Only freight dispatched for a selected, underfunded script participates.
// Counters are process-local events, not a cohort or a completion rate.
// SettledAtTarget describes the ending balance, not the sole source of income.
// A purchase requires the exact resume at checkout, so independent
// spending and orders restored without that link are deliberately excluded.
type residentFreightFundingStats struct {
	Started             uint64 `json:"started"`
	SettledAtTarget     uint64 `json:"settled_at_target"`
	Queued              uint64 `json:"queued"`
	Paid                uint64 `json:"paid"`
	ResumedAfterPayment uint64 `json:"resumed_after_payment"`
}

// A matching ledger key alone may describe a walk to the start or a
// different program for the same quest. Count only a live script.
func (w *World) paidFreightScriptRunning(e *entity, res *residentWorkResume, now time.Time) bool {
	r := e.aiActor.resident
	return res.freightFunded && res.freightPaid && now.Before(res.Deadline) &&
		!w.staleFundedActivity(res, now) && (r.script != nil && r.script.entryID == res.Bid.Script ||
		r.sharedAssist != nil && !r.sharedAssist.closed && r.sharedAssist.entity == e && e.assistTask != nil && e.assistTask == r.sharedAssist.task && r.sharedAssist.id == res.Bid.Script)
}

// Only the dispatch that actually starts the executor can claim a payment.
// In particular, an unrelated campaign can start the same quest.
func (w *World) observeFreightDispatch(e *entity, res *residentWorkResume) {
	r := e.aiActor.resident
	if r.workLedger != nil && r.workLedger.Resume == res && !res.freightReported && w.paidFreightScriptRunning(e, res, w.now()) {
		w.aiActors.workLedgerStats.FreightFunding.ResumedAfterPayment++
		res.freightReported = true
	}
}

// Capture an observation separately from the checkout authorization:
// an ordinary script no longer needs a cooldown waiver once it expires.
func (w *World) freightReceipt(e *entity, script string) *residentWorkResume {
	r := e.aiActor.resident
	l := r.workLedger
	if l == nil || l.Resume == nil || r.dispatchReceipt != l.Resume || residentSelectedBid(r.intent).freightProof != l.Resume || !l.Resume.freightFunded || l.Resume.Bid.Script != script || !w.now().Before(l.Resume.Deadline) {
		return nil
	}
	if l.Resume.fundedActivity() {
		if residentSelectedBid(r.intent).fundedDispatch == l.Resume && w.validSupplyResume(e, l.Resume) {
			return l.Resume
		}
	} else if p := w.aiActors.scripts[script]; p != nil && w.freightFundedResume(e, p) {
		return l.Resume
	}
	return nil
}

func (w *World) noteFreightPayment(e *entity, res *residentWorkResume, spent int) {
	if spent <= 0 || res == nil || !res.freightFunded || res.freightPaid {
		return
	}
	r, now := e.aiActor.resident, w.now()
	l, bid := r.workLedger, residentSelectedBid(r.intent)
	if l == nil || l.Resume != res || !now.Before(r.intent.Until) || !now.Before(res.Deadline) ||
		bid.freightProof != res || bid.Goal != res.Bid.Goal || bid.Script != res.Bid.Script || bid.Quest != res.Bid.Quest ||
		res.fundedActivity() && bid.fundedDispatch != res || w.staleFundedActivity(res, now) {
		return
	}
	res.freightPaid = true
	w.aiActors.workLedgerStats.FreightFunding.Paid++
}

// Each missed attempt has exactly one reason. A second detour can requeue
// the same work, so these counters describe attempts, not task outcomes.
type residentResumeMisses struct {
	Blocked         uint64 `json:"blocked"`
	Deadline        uint64 `json:"deadline"`
	ActivityChanged uint64 `json:"activity_changed"`
	Interrupted     uint64 `json:"interrupted"`
	Superseded      uint64 `json:"superseded"`
	Closed          uint64 `json:"closed"`
	QueueFull       uint64 `json:"queue_full"`
	LifeEnded       uint64 `json:"life_ended"`
}

func (m *residentResumeMisses) stale(res *residentWorkResume, now time.Time) {
	if !now.Before(res.Deadline) {
		m.Deadline++
	} else {
		m.ActivityChanged++
	}
}

// ResidentWorkLedgerStats are aggregate ledger counters for the status file.
type ResidentWorkLedgerStats struct {
	FreightFunding residentFreightFundingStats `json:"freight_funding,omitzero"`
	Model          residentLedgerPlanStats     `json:"model,omitzero"`
	Mode           string                      `json:"mode"`
	Interrupts     uint64                      `json:"interrupts"` // work pushed on the stack by a detour
	Resumable      uint64                      `json:"resumable"`  // of those, work the ledger may pick up again
	// Attempts, not distinct tasks: inherited + queued = resumed + failed + pending.
	ResumeInherited uint64                   `json:"resume_inherited"`
	ResumePending   uint64                   `json:"resume_pending"`
	ResumeQueued    uint64                   `json:"resume_queued"`  // detours that ended within the limit with work to resume
	ResumeApplied   uint64                   `json:"resume_applied"` // intents set by the ledger (mode on)
	ResumeQuests    residentResumeQuestStats `json:"resume_quests,omitzero"`
	Resumed         uint64                   `json:"resumed"` // the same work seen running again within the window
	ResumeFailed    uint64                   `json:"resume_failed"`
	ResumeMisses    residentResumeMisses     `json:"resume_misses"`
	// ResumeRequeued counts failed resumes put back on the stack by a new
	// detour; each is queued again when that detour ends.
	ResumeRequeued uint64 `json:"resume_requeued"`
	// Classify the new detour, not the interrupted task. Supply is the
	// default return category and does not imply a specific missing item.
	ResumeRequeuedSupply  uint64 `json:"resume_requeued_supply"`
	ResumeRequeuedFullBag uint64 `json:"resume_requeued_full_bag"`
	Expired               uint64 `json:"expired"`  // detours longer than the limit
	Overflow              uint64 `json:"overflow"` // frames dropped at the depth limit
	Started               uint64 `json:"started"`  // short lines opened
	Completed             uint64 `json:"completed"`
	Failed                uint64 `json:"failed"`
	Dropped               uint64 `json:"dropped"`
	WishChanges           uint64 `json:"wish_changes"`
	Reviews               uint64 `json:"reviews"`
	// Blocked goals (phase 2). Blocks counts blocks begun; the average
	// blocked time is BlockedSeconds / BlockReleases; SwitchedAfterBlock
	// counts blocks during which the resident went on with another goal.
	Blocks             uint64                   `json:"blocks"`
	BlockedByReason    ResidentWorkBlockReasons `json:"blocked_by_reason"`
	BlockReleases      uint64                   `json:"block_releases"`
	BlockedSeconds     uint64                   `json:"blocked_seconds"`
	SwitchedAfterBlock uint64                   `json:"switched_after_block"`
	Fillers            uint64                   `json:"fillers"`        // short filler goals opened (mode on)
	FillersClosed      uint64                   `json:"fillers_closed"` // fillers whose gap closed in time
}

// Wishes: a fixed list (owner, #615). Each one is judged from game state.

type residentWishTemplate struct {
	ID, Title string
	progress  func(w *World, e *entity) (float64, string)
	next      func(w *World, e *entity) string
}

var residentWishTemplates = []residentWishTemplate{
	{ID: "rebirth", Title: "六转满级",
		progress: func(_ *World, e *entity) (float64, string) {
			v := float64(min(e.char.Trans, transMax)*140+min(e.char.Level, 140)) / float64((transMax+1)*140)
			return v, fmt.Sprintf("%d 转 Lv.%d", e.char.Trans, e.char.Level)
		},
		next: func(_ *World, e *entity) string {
			if e.char.Trans >= transMax {
				return "六转后练到 Lv.140"
			}
			if e.char.Level >= transMinLevel {
				return fmt.Sprintf("完成第 %d 次转生", e.char.Trans+1)
			}
			return fmt.Sprintf("练到 Lv.%d 准备转生", transMinLevel)
		}},
	{ID: "main_pet", Title: "养出主力宠",
		progress: func(_ *World, e *entity) (float64, string) {
			best := residentLedgerBestPet(e)
			return float64(best) / 140, fmt.Sprintf("最高宠物 Lv.%d", best)
		},
		next: func(_ *World, e *entity) string {
			return fmt.Sprintf("主力宠练到 Lv.%d", min(140, residentLedgerBestPet(e)/10*10+10))
		}},
	{ID: "wealth", Title: "攒下家底",
		progress: func(_ *World, e *entity) (float64, string) {
			return min(1, float64(max(0, e.char.Gold))/500000), fmt.Sprintf("%d 石币", e.char.Gold)
		},
		next: func(_ *World, e *entity) string {
			return fmt.Sprintf("存到 %d 石币", (max(0, e.char.Gold)/50000+1)*50000)
		}},
	{ID: "quests", Title: "完成主线任务",
		progress: func(_ *World, e *entity) (float64, string) {
			done := residentLedgerQuestsDone(e)
			return float64(done) / float64(len(residentLedgerQuestEvents)), fmt.Sprintf("主线 %d/%d", done, len(residentLedgerQuestEvents))
		},
		next: func(_ *World, e *entity) string {
			// Without a legal bid this is still a progress reminder, not an offer.
			for _, q := range residentLedgerQuestEvents {
				if !e.eventDone(q.event) {
					return "完成" + q.title
				}
			}
			return "补完支线任务"
		}},
	{ID: "helper", Title: "帮助他人",
		progress: func(_ *World, e *entity) (float64, string) {
			points := e.aiActor.resident.helpPoints
			return min(1, float64(points)/200), fmt.Sprintf("帮助点 %d", points)
		},
		next: func(_ *World, e *entity) string {
			return fmt.Sprintf("帮助点达到 %d", (e.aiActor.resident.helpPoints/20+1)*20)
		}},
	{ID: "crafter", Title: "成为工匠",
		progress: func(_ *World, e *entity) (float64, string) {
			n := len(e.aiActor.resident.craftExperience)
			return min(1, float64(n)/10), fmt.Sprintf("做过 %d 种加工", n)
		},
		next: func(_ *World, e *entity) string {
			return fmt.Sprintf("学会第 %d 种加工", len(e.aiActor.resident.craftExperience)+1)
		}},
	{ID: "collector", Title: "收集宠物",
		progress: func(_ *World, e *entity) (float64, string) {
			n := residentLedgerPetKinds(e)
			return min(1, float64(n)/10), fmt.Sprintf("养着 %d 种宠物", n)
		},
		next: func(_ *World, e *entity) string {
			return "抓一只没有的宠物"
		}},
}

var residentLedgerQuestEvents = []struct {
	event int
	title string
}{{4, "成人礼"}, {31, "五兄弟之谜"}, {40, "转生前置任务一"}, {39, "转生前置任务二"}, {46, "转生前置任务三"}, {42, "转生前置任务四"}}

func residentWishTemplateByID(id string) *residentWishTemplate {
	for i := range residentWishTemplates {
		if residentWishTemplates[i].ID == id {
			return &residentWishTemplates[i]
		}
	}
	return nil
}

func residentLedgerBestPet(e *entity) int {
	best := 0
	for _, pet := range e.pets.Pets {
		if pet != nil && !pet.Away {
			best = max(best, pet.Level)
		}
	}
	return best
}

func residentLedgerPetKinds(e *entity) int {
	kinds := map[int]bool{}
	for _, pet := range e.pets.Pets {
		if pet != nil {
			kinds[pet.TempNo] = true
		}
	}
	for _, pet := range e.pets.Pool {
		if pet != nil {
			kinds[pet.TempNo] = true
		}
	}
	return len(kinds)
}

func residentLedgerQuestsDone(e *entity) int {
	done := 0
	for _, q := range residentLedgerQuestEvents {
		if e.eventDone(q.event) {
			done++
		}
	}
	return done
}

// residentWishAffinity scores how much a disposition draws to each wish. The
// model never invents wishes; personality picks from the fixed list.
func residentWishAffinity(d residentDisposition, key string) map[string]float64 {
	s := map[string]float64{"rebirth": 1, "main_pet": 1}
	switch d.Style {
	case "冲级":
		s["rebirth"] += 3
	case "养宠":
		s["main_pet"] += 3
		s["collector"] += 2
	case "做任务":
		s["quests"] += 3
	case "经商":
		s["wealth"] += 3
		s["crafter"] += 1
	case "结伴":
		s["helper"] += 3
	}
	s["rebirth"] += 0.5 * float64(d.Risk)
	s["wealth"] += 0.3 * float64(4-d.Risk)
	s["crafter"] += 0.2 * float64(4-d.Risk)
	s["helper"] += 0.5 * float64(d.Sociability)
	mbti := d.Personality.MBTI
	letter := func(i int, c byte) bool { return len(mbti) > i && mbti[i] == c }
	if letter(0, 'E') {
		s["helper"] += 1
	} else if letter(0, 'I') {
		s["crafter"] += 0.5
	}
	if letter(1, 'S') {
		s["crafter"] += 0.5
		s["wealth"] += 0.5
	} else if letter(1, 'N') {
		s["quests"] += 1
	}
	if letter(2, 'T') {
		s["wealth"] += 0.5
		s["rebirth"] += 0.5
	} else if letter(2, 'F') {
		s["helper"] += 0.5
		s["main_pet"] += 0.5
	}
	if letter(3, 'J') {
		s["rebirth"] += 0.5
		s["quests"] += 0.5
	} else if letter(3, 'P') {
		s["collector"] += 1
	}
	for _, t := range residentWishTemplates {
		h := fnv.New32a()
		_, _ = h.Write([]byte(key + ":" + t.ID))
		s[t.ID] += float64(h.Sum32()%100) / 1000 // stable tie-break
	}
	return s
}

// chooseResidentWishes picks two or three wishes by affinity, skipping held.
func chooseResidentWishes(d residentDisposition, key string, held []string, want int) []residentWish {
	affinity := residentWishAffinity(d, key)
	ids := make([]string, 0, len(residentWishTemplates))
	for _, t := range residentWishTemplates {
		if !slices.Contains(held, t.ID) {
			ids = append(ids, t.ID)
		}
	}
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(affinity[b], affinity[a]) })
	if want <= 0 {
		want = residentLedgerWishMin
		if len(ids) > 2 && affinity[ids[2]] >= 0.6*affinity[ids[0]] {
			want = residentLedgerWishMax
		}
	}
	ids = ids[:min(want, len(ids))]
	wishes := make([]residentWish, len(ids))
	total := 0.0
	for _, id := range ids {
		total += affinity[id]
	}
	for i, id := range ids {
		wishes[i] = residentWish{ID: id, Weight: int(math.Round(100 * affinity[id] / max(total, 1e-9))), Source: "personality",
			Start: -1, Last: -1}
	}
	normalizeResidentWishes(wishes)
	return wishes
}

// normalizeResidentWishes keeps every weight at or above the floor and the
// total at exactly 100.
func normalizeResidentWishes(wishes []residentWish) {
	if len(wishes) == 0 {
		return
	}
	total := 0
	for i := range wishes {
		wishes[i].Weight = max(wishes[i].Weight, residentLedgerWeightFloor)
		total += wishes[i].Weight
	}
	scaled := 0
	for i := range wishes {
		wishes[i].Weight = max(residentLedgerWeightFloor, wishes[i].Weight*100/total)
		scaled += wishes[i].Weight
	}
	// Put the rounding remainder on the heaviest wish.
	heaviest := 0
	for i := range wishes {
		if wishes[i].Weight > wishes[heaviest].Weight {
			heaviest = i
		}
	}
	wishes[heaviest].Weight += 100 - scaled
}

// adjustWish moves one wish's weight by delta (capped) and renormalizes.
func (l *residentWorkLedger) adjustWish(id string, delta int) bool {
	i := slices.IndexFunc(l.Wishes, func(w residentWish) bool { return w.ID == id })
	if i < 0 || delta == 0 {
		return false
	}
	delta = max(-residentLedgerWeightStep, min(residentLedgerWeightStep, delta))
	l.Wishes[i].Weight = max(residentLedgerWeightFloor, l.Wishes[i].Weight+delta)
	normalizeResidentWishes(l.Wishes)
	return true
}

func (l *residentWorkLedger) wishWeight(id string) int {
	for _, w := range l.Wishes {
		if w.ID == id {
			return w.Weight
		}
	}
	return 0
}

func (l *residentWorkLedger) wishMix() string {
	parts := make([]string, 0, len(l.Wishes))
	for _, w := range l.Wishes {
		title := w.ID
		if t := residentWishTemplateByID(w.ID); t != nil {
			title = t.Title
		}
		parts = append(parts, fmt.Sprintf("%s %d%%", title, w.Weight))
	}
	return strings.Join(parts, "、")
}

// Work items.

// residentWorkItem is what the resident is doing at one step.
type residentWorkItem struct {
	Key, Title string
	Bid        residentBid
	Wishes     []string
	Resumable  bool
}

// residentCurrentWork names the work in progress: a running script or shared
// assist, or a quest the resident is pursuing by intent. Detours themselves
// (supply, clinic and charm scripts) and training are not work items.
func (w *World) residentCurrentWork(e *entity) residentWorkItem {
	r := e.aiActor.resident
	selected := residentSelectedBid(r.intent)
	intentLive := r.intent.Goal != "" && w.now().Before(r.intent.Until)
	if run := r.sharedAssist; run != nil {
		// The two well walks belong to the same equipment decision. Neither
		// leg is an independent order that the ledger may re-dispatch.
		if run.wellCraft {
			return residentWorkItem{}
		}
		if quest := run.transferObjective; quest != "" {
			// Re-score from the current location after interruption. A transport
			// receipt must never authorize resuming the last leg in isolation.
			return residentWorkItem{Key: "quest:" + quest, Title: run.title, Bid: residentBid{Goal: "quest", Quest: quest}, Wishes: residentWorkWishes("quest", false, "")}
		}
		program := w.aiActors.scripts[run.id]
		item := residentWorkItem{Key: "script:" + run.id, Title: run.title, Bid: residentBid{Goal: "script", Script: run.id}}
		item.Wishes = residentWorkWishes(item.Bid.Goal, program != nil && program.Category != "", programCategory(w, run.id))
		item.Resumable = program != nil && w.residentSharedAssistProgram(program) && !residentLedgerSelfResuming(run.id)
		return item
	}
	if run := r.script; run != nil {
		title := run.script.Title
		quest := run.ledgerQuest()
		if quest != "" {
			bid := residentBid{Goal: "quest", Quest: quest}
			return residentWorkItem{Key: "quest:" + quest, Title: title, Bid: bid,
				Wishes: residentWorkWishes("quest", false, ""), Resumable: !residentLedgerSelfResuming(quest)}
		}
		var bid residentBid
		switch {
		case selected.Script == run.entryID && selected.Goal != "":
			bid = residentBid{Goal: selected.Goal, Quest: selected.Quest, Script: selected.Script}
		case w.aiActors.scripts[run.entryID] != nil:
			bid = residentBid{Goal: "script", Script: run.entryID}
		default:
			return residentWorkItem{} // a detour script, not work of its own
		}
		item := residentWorkItem{Key: "script:" + run.entryID, Title: title, Bid: bid,
			Wishes: residentWorkWishes(bid.Goal, true, programCategory(w, run.entryID))}
		// Freight carries its own stake and cargo; it is booked, not resumed.
		item.Resumable = !residentFreightProgram(run.entryID) && bid.Goal != "freight"
		return item
	}
	if intentLive && r.intent.Goal == "quest" && selected.Quest != "" && r.activity == activityQuest {
		return residentWorkItem{Key: "quest:" + selected.Quest, Title: residentLedgerQuestTitle(selected.Quest),
			Bid: residentBid{Goal: "quest", Quest: selected.Quest}, Wishes: residentWorkWishes("quest", false, ""),
			Resumable: !residentLedgerSelfResuming(selected.Quest)}
	}
	return residentWorkItem{}
}

// residentLedgerSelfResumingQuests are booked but never resumed by the
// ledger (#615 plan): the five brothers chain, whose Jiajia crystal, Tear Sea
// and Danna retreats come back to the quest's own native checkpoint.
var residentLedgerSelfResumingQuests = map[string]bool{"five-brothers": true}

// residentLedgerSelfResuming takes a bare quest ID, a ledger work key
// ("quest:five-brothers") or a shared assist ID with the player quest prefix.
func residentLedgerSelfResuming(id string) bool {
	id = strings.TrimPrefix(id, residentLedgerQuestKey)
	id = strings.TrimPrefix(id, playerQuestPrefix)
	return residentLedgerSelfResumingQuests[id]
}

// residentLedgerQuestKey prefixes a quest's ledger work key.
const residentLedgerQuestKey = "quest:"

func programCategory(w *World, id string) string {
	if program := w.aiActors.scripts[id]; program != nil {
		return program.Category
	}
	return ""
}

func residentLedgerQuestTitle(id string) string {
	switch id {
	case radishID:
		return radishTitle
	case radishTradeID:
		return radishTradeTitle
	}
	if id == sigQuest {
		return "伊甸地下通道 · 拉斯基"
	}
	if id == petBlessingQuest {
		return "精灵王 · 主战宠转生"
	}
	if id == skyQuest {
		return "天空之岛 · 四界守护与戒指"
	}
	if id == sealHuntQuest {
		return "封印之间 · 灵力护铠"
	}
	if id == sealQuest {
		return "封印之间 · 前往精灵王大厅"
	}
	if id == shinzoQuest {
		return "精灵王后传 · 找新藏"
	}
	for _, plan := range residentActivities {
		if plan.ID == id {
			return plan.Title
		}
	}
	return id
}

// residentWorkWishes names the wishes a kind of work serves.
func residentWorkWishes(goal string, scripted bool, category string) []string {
	if scripted {
		switch category {
		case "练级":
			return []string{"rebirth"}
		case "抓宠", "宠物转生":
			return []string{"main_pet", "collector"}
		case "合成", "料理":
			return []string{"crafter"}
		case "任务", "跑环", "日常", "声望":
			return []string{"quests"}
		}
	}
	switch goal {
	case "quest":
		return []string{"quests", "rebirth"}
	case "pet":
		return []string{"main_pet", "collector"}
	case "freight", "forage", "market":
		return []string{"wealth"}
	case "craft":
		return []string{"crafter"}
	case "help", "team":
		return []string{"helper"}
	case "train", "explore":
		return []string{"rebirth"}
	}
	return nil
}

// Ledger lifecycle.

func (l *residentWorkLedger) fromPreviousLife(e *entity) bool {
	return l.Ended != nil || l.Life != 0 && l.Life != e.char.ID
}

// ensureResidentWorkLedger returns the resident's ledger, creating it from
// the personality, career and current work when missing (old saves too).
func (w *World) ensureResidentWorkLedger(e *entity) *residentWorkLedger {
	r := e.aiActor.resident
	if l := r.workLedger; l != nil {
		switch {
		case l.fromPreviousLife(e):
			// A ledger from an earlier life (it ended while the switch was
			// off): review that life now; nothing of its stack carries over.
			return w.settleResidentWorkLife(e, l)
		case l.Life == 0:
			l.Life = e.char.ID // a ledger saved before lives were recorded
		}
		return l
	}
	now := w.now()
	l := &residentWorkLedger{Wishes: chooseResidentWishes(r.disposition, e.aiActor.key, nil, 0), Trans: e.char.Trans, NextID: 1,
		Life: e.char.ID}
	for i := range l.Wishes {
		l.Wishes[i].Since = now
	}
	r.workLedger = l
	w.measureResidentWishes(e, l)
	w.rebuildResidentWorkPlan(e, l, now)
	l.Reviewed, l.Tidied = now, now
	l.RecordedMix = l.wishMix()
	w.recordAIProfile(e.aiActor, "台账", "按性格立下愿望："+l.RecordedMix)
	return l
}

// measureResidentWishes fills each wish's starting and last progress once.
func (w *World) measureResidentWishes(e *entity, l *residentWorkLedger) {
	for i := range l.Wishes {
		t := residentWishTemplateByID(l.Wishes[i].ID)
		if t == nil {
			continue
		}
		v, _ := t.progress(w, e)
		if l.Wishes[i].Start < 0 {
			l.Wishes[i].Start = v
		}
		if l.Wishes[i].Last < 0 {
			l.Wishes[i].Last = v
		}
	}
}

func (l *residentWorkLedger) entry(id int) *residentWorkEntry {
	for i := range l.Entries {
		if l.Entries[i].ID == id {
			return &l.Entries[i]
		}
	}
	return nil
}

func (l *residentWorkLedger) find(tier, key string) *residentWorkEntry {
	for i := range l.Entries {
		if l.Entries[i].Tier == tier && l.Entries[i].Key == key {
			return &l.Entries[i]
		}
	}
	return nil
}

func residentWorkClosed(status string) bool {
	return status == residentWorkDone || status == residentWorkDropped
}

// makeRoom keeps a tier within its slots, leaving room free slots: closed
// entries go first, then the oldest entry that is not active.
func (l *residentWorkLedger) makeRoom(tier string, room int, stats *ResidentWorkLedgerStats) {
	limit := residentLedgerSlots[tier]
	for {
		n, victim := 0, -1
		for i, x := range l.Entries {
			if x.Tier != tier {
				continue
			}
			n++
			if x.Status == residentWorkActive {
				continue
			}
			if victim < 0 || residentWorkClosed(x.Status) && !residentWorkClosed(l.Entries[victim].Status) ||
				residentWorkClosed(x.Status) == residentWorkClosed(l.Entries[victim].Status) && x.Touched.Before(l.Entries[victim].Touched) {
				victim = i
			}
		}
		if n+room <= limit || victim < 0 {
			return
		}
		if !residentWorkClosed(l.Entries[victim].Status) && stats != nil {
			stats.Dropped++
		}
		x := l.Entries[victim]
		if residentWorkClosed(x.Status) && (strings.HasPrefix(x.Key, "wish:") || strings.HasPrefix(x.Key, "step:")) {
			// Keep the latest retired plan rows without consuming an active slot.
			if len(l.WishHistory) >= 2*len(residentWishTemplates) {
				l.WishHistory = slices.Delete(l.WishHistory, 0, 1)
			}
			x.Bid = nil
			l.WishHistory = append(l.WishHistory, x)
		}
		l.Entries = slices.Delete(l.Entries, victim, victim+1)
	}
}

func (l *residentWorkLedger) add(entry residentWorkEntry, stats *ResidentWorkLedgerStats) *residentWorkEntry {
	l.makeRoom(entry.Tier, 1, stats)
	entry.ID = l.NextID
	l.NextID++
	l.Entries = append(l.Entries, entry)
	return &l.Entries[len(l.Entries)-1]
}

// parentFor names the mid (else long) line serving the heaviest shared wish.
func (l *residentWorkLedger) parentFor(wishes []string) int {
	best, weight := 0, -1
	for _, tier := range []string{residentTierMid, residentTierLong} {
		for _, x := range l.Entries {
			if x.Tier != tier || residentWorkClosed(x.Status) {
				continue
			}
			for _, id := range x.Wishes {
				if slices.Contains(wishes, id) && l.wishWeight(id) > weight {
					best, weight = x.ID, l.wishWeight(id)
				}
			}
		}
		if best != 0 {
			return best
		}
	}
	return best
}

// currentPlanLine deliberately ignores closed rows even with an identical
// key: a prior choice may have been superseded rather than fulfilled.
func (l *residentWorkLedger) currentPlanLine(tier, key string) *residentWorkEntry {
	for i := range l.Entries {
		x := &l.Entries[i]
		if x.Tier == tier && x.Key == key && !residentWorkClosed(x.Status) {
			return x
		}
	}
	return nil
}

func (l *residentWorkLedger) completedWish(key string) bool {
	for _, rows := range [][]residentWorkEntry{l.Entries, l.WishHistory} {
		for _, x := range rows {
			if x.Key == key && x.Tier == residentTierLong && x.Status == residentWorkDone {
				return true
			}
		}
	}
	return false
}

// rebuildResidentWorkPlan refreshes only live lines, ordered by wish weight.
func (w *World) rebuildResidentWorkPlan(e *entity, l *residentWorkLedger, now time.Time) {
	stats := &w.aiActors.workLedgerStats
	wishes := slices.Clone(l.Wishes)
	slices.SortStableFunc(wishes, func(a, b residentWish) int { return cmp.Compare(b.Weight, a.Weight) })
	type wishPlan struct {
		v         float64
		gap, step string
	}
	plans := make(map[string]wishPlan, len(wishes))
	career := w.residentCareer(e)
	careerKey := "career:" + career.Name
	for _, wish := range wishes {
		if t := residentWishTemplateByID(wish.ID); t != nil {
			v, gap := t.progress(w, e)
			var step string
			// Quote legal offers at runtime, without booking a script gap
			// or settling another goal while rebuilding the wish rows.
			if wish.ID == "quests" && w.residentLedgerPlannerEnabled() && residentLedgerQuestsDone(e) < len(residentLedgerQuestEvents) {
				state := w.residentDecisionState(e)
				_, step = w.residentLedgerMainQuestBid(e, w.evaluateResidentLedgerRanking(e, state, false), state)
			}
			if step == "" {
				step = t.next(w, e)
			}
			plans[wish.ID] = wishPlan{v, gap, step}
		}
	}
	// Retire before allocating so an obsolete active row cannot take a
	// slot or be selected as parent of a fresh step.
	for i := range l.Entries {
		x := &l.Entries[i]
		if residentWorkClosed(x.Status) {
			continue
		}
		switch {
		case x.Tier == residentTierLong && strings.HasPrefix(x.Key, "wish:"):
			if _, held := plans[strings.TrimPrefix(x.Key, "wish:")]; !held {
				x.Status, x.Drop, x.Touched = residentWorkDropped, "愿望已更换", now
			}
		case x.Tier == residentTierMid && strings.HasPrefix(x.Key, "step:"):
			id, _, _ := strings.Cut(strings.TrimPrefix(x.Key, "step:"), ":")
			plan, held := plans[id]
			if held && plan.v < 1 && x.Key == "step:"+id+":"+plan.step {
				continue
			}
			if held && (plan.v >= 1 || plan.v > x.Progress) {
				x.Status = residentWorkDone
			} else {
				x.Status, x.Drop = residentWorkDropped, "步骤已替换，未达成"
			}
			x.Touched = now
		case x.Tier == residentTierMid && strings.HasPrefix(x.Key, "career:") && x.Key != careerKey:
			x.Status, x.Touched = residentWorkDone, now
		}
	}
	parents := make(map[string]int, len(wishes))
	for _, wish := range wishes {
		plan, ok := plans[wish.ID]
		if !ok {
			continue
		}
		key := "wish:" + wish.ID
		x := l.currentPlanLine(residentTierLong, key)
		achieved := l.completedWish(key)
		if x == nil {
			if achieved && plan.v >= 1 {
				continue
			}
			x = l.add(residentWorkEntry{Tier: residentTierLong, Key: key, Wishes: []string{wish.ID}, Status: residentWorkActive,
				Created: now, Touched: now}, stats)
		}
		x.Title = residentWishTitle(wish.ID) + "（" + plan.gap + "）"
		if plan.v > x.Progress {
			x.Touched = now
		}
		x.Progress = plan.v
		if plan.v >= 1 {
			x.Status = residentWorkDone
			if !achieved {
				if w.residentLedgerPlannerEnabled() {
					l.planner.queue(ledgerPlanCompleted, now)
				}
				l.adjustWish(wish.ID, 5)
			}
		} else {
			parents[wish.ID] = x.ID
		}
	}
	if l.currentPlanLine(residentTierMid, careerKey) == nil {
		parent := cmp.Or(parents["rebirth"], parents["quests"])
		l.add(residentWorkEntry{Tier: residentTierMid, Key: careerKey, Title: career.Name + "：" + career.Next,
			Wishes: []string{"rebirth", "quests"}, Status: residentWorkActive, Parent: parent, Created: now, Touched: now}, stats)
	}
	used := 1
	for _, wish := range wishes {
		plan, ok := plans[wish.ID]
		if !ok || plan.v >= 1 {
			continue
		}
		key := "step:" + wish.ID + ":" + plan.step
		x := l.currentPlanLine(residentTierMid, key)
		if used >= residentLedgerSlots[residentTierMid] {
			if x != nil {
				x.Status, x.Pause = residentWorkPaused, "愿望比重低，先让出坑位"
			}
			continue
		}
		used++
		if x == nil {
			x = l.add(residentWorkEntry{Tier: residentTierMid, Key: key, Title: plan.step, Wishes: []string{wish.ID},
				Status: residentWorkActive, Created: now, Touched: now}, stats)
		} else if x.Status == residentWorkPaused && x.Pause == "愿望比重低，先让出坑位" {
			x.Status, x.Pause = residentWorkActive, ""
		}
		x.Parent = parents[wish.ID]
		x.Progress = max(x.Progress, plan.v)
	}
	for _, tier := range []string{residentTierLong, residentTierMid} {
		l.makeRoom(tier, 0, nil)
	}
}

// Only native quest handbacks with a measurable, initially unmet condition.
// Counts are per run, not per resident. Tracked includes unfinished runs.
// ModelForage identifies a matching funded dispatch, not causal attribution.
type residentResumeQuestStats struct {
	Tracked              uint64 `json:"tracked"`
	Completed            uint64 `json:"completed"`
	ModelForageTracked   uint64 `json:"model_forage_tracked"`
	ModelForageCompleted uint64 `json:"model_forage_completed"`
}

type residentResumeProof struct {
	run          *residentScriptRun
	plan         *activities.Plan
	trans        int
	modelForage  bool
	fareEvidence ledgerFareEvidence
	fareProgram  *activities.Script
}

func (w *World) recordResidentWorkResume(e *entity, l *residentWorkLedger, work residentWorkItem) {
	if res := l.Resume; res != nil && res.Key == work.Key {
		if r := e.aiActor.resident; r.unpaidHeroBagReturn() == res {
			return // walking toward the unpaid counter is not a resumed script
		}
		stats := &w.aiActors.workLedgerStats
		stats.Resumed++
		w.trackResumeQuest(e, l, res)
		if res.modelHunt != nil {
			stats.Model.ForageResumed++
			w.recordAIProfile(e.aiActor, "模型筹款", res.modelHunt.For+" · 已接回原任务")
		}
		l.Resume = nil
		w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("接回%s（离开 %d 分钟）", work.Title, (res.Away+59)/60))
	}
}

func (w *World) trackResumeQuest(e *entity, l *residentWorkLedger, res *residentWorkResume) {
	r := e.aiActor.resident
	run := r.script
	if run == nil || r.sharedAssist != nil || run.activityID == "" || res.Bid.Goal != "quest" ||
		run.activityID != res.Bid.Quest || res.Key != residentLedgerQuestKey+run.activityID ||
		res.Bid.Script != "" && res.Bid.Script != run.entryID || l.questProof.run == run || l.fromPreviousLife(e) {
		return
	}
	for i := range residentActivities {
		plan := &residentActivities[i]
		if plan.ID != run.activityID {
			continue
		}
		if (plan.Event <= 0 && plan.CompletionFloor <= 0 && plan.CompletionItem <= 0) || w.nativeActivityComplete(e, *plan) {
			return
		}
		model := res.modelHunt != nil && res.fundedActivity() && residentSelectedBid(r.intent).fundedDispatch == res
		l.questProof = residentResumeProof{run: run, plan: plan, trans: e.char.Trans, modelForage: model}
		if model && w.residentSupplySharingEnabled() && run.script != nil && run.script.ID == run.entryID && w.aiActors.activityScripts[plan.ID] == run.script && w.aiActors.scripts[run.entryID] == run.script {
			l.questProof.fareProgram = run.script
		}
		stats := &w.aiActors.workLedgerStats.ResumeQuests
		stats.Tracked++
		if model {
			stats.ModelForageTracked++
			l.questProof.fareEvidence = res.fareEvidence
			res.fareEvidence.record(&w.aiActors.workLedgerStats.Model, func(s *ledgerFareStats) { s.Resumed++ })
		}
		return
	}
}

func (w *World) settleResumeQuest(e *entity, l *residentWorkLedger, run *residentScriptRun, complete bool) {
	proof := l.questProof
	if proof.run != run {
		return
	}
	l.questProof = residentResumeProof{}
	if !complete || run != e.aiActor.resident.script || proof.trans != e.char.Trans || l.fromPreviousLife(e) ||
		run.activityID != proof.plan.ID || !w.nativeActivityComplete(e, *proof.plan) {
		return
	}
	stats := &w.aiActors.workLedgerStats.ResumeQuests
	stats.Completed++
	if proof.modelForage {
		stats.ModelForageCompleted++
		proof.fareEvidence.record(&w.aiActors.workLedgerStats.Model, func(s *ledgerFareStats) { s.Completed++ })
		w.recordAIProfile(e.aiActor, "模型筹款", residentLedgerQuestTitle(proof.plan.ID)+" · 原任务完成")
		if program := proof.fareProgram; program != nil && w.residentSupplySharingEnabled() && w.aiActors.activityScripts[proof.plan.ID] == program && w.aiActors.scripts[run.entryID] == program {
			w.aiActors.bbs.rememberFareCompletion(e.aiActor.key, proof.plan.ID, program, w.now())
			w.postResidentBBSEvent(e, "chat", &ResidentBBSEvent{Kind: fareCompletionEvent, Target: residentLedgerQuestTitle(proof.plan.ID),
				Fare: &residentFareReport{Quest: proof.plan.ID, Revision: residentSupplyRevision(program)}})
		}
	}
}

// observeResidentWorkLedger runs after every resident step. It books the work
// in progress, detects detours by the returning flag and resumes the
// interrupted work when the detour ends (mode on).
func (w *World) observeResidentWorkLedger(e *entity) {
	mode := w.residentLedgerMode()
	if mode == residentLedgerOff || e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.retiring ||
		e.aiActor.entity != e {
		return
	}
	r, now := e.aiActor.resident, w.now()
	l := w.ensureResidentWorkLedger(e)
	stats := &w.aiActors.workLedgerStats
	work := w.residentCurrentWork(e)
	if res := r.unpaidHeroBagReturn(); res != nil && r.sharedAssist != nil && w.canKeepHeroBagFare(e, l, res) {
		// This exact clinic run is a leg of the return, not a new work
		// item that can replace the original dispatch on the next frame.
		work = residentWorkItem{}
	}
	if l.questProof.run != nil && (r.script != l.questProof.run || r.returning || r.sharedAssist != nil) {
		l.questProof = residentResumeProof{}
	}
	if !l.observed {
		w.measureResidentWishes(e, l)
		l.observed, l.wasReturning, l.current = true, r.returning, work
		w.observeResidentLedgerPlanner(e, l, now)
		l.lastGold, l.lastPets = e.char.Gold, residentLedgerPetKinds(e)
		if !r.returning && len(l.Stack) > 0 {
			// Restored mid-detour after the detour ended; settle it now.
			w.popResidentWork(e, l, now)
		}
		return
	}
	if !r.returning && l.wasReturning {
		w.popResidentWork(e, l, now)
	}
	// Settle before a new detour can requeue an expired attempt.
	// Check the original entry before a same-key start can replace it.
	// Evicted entries and pre-start funding frames may legitimately
	// have no entry. A missed handback is not a failed script attempt.
	if res := l.Resume; res != nil {
		if x := l.entry(res.Entry); x != nil && residentWorkClosed(x.Status) {
			stats.ResumeMisses.Closed++
			stats.ResumeFailed++
			l.Resume = nil
		} else if !now.Before(res.Deadline) || w.staleFundedActivity(res, now) {
			stats.ResumeMisses.stale(res, now)
			w.recordStaleResume(e, res, now)
			w.failResidentWorkResume(l, *res, "打断后没能接回")
			l.Resume = nil
		}
	}
	if res := r.unpaidHeroBagReturn(); res != nil {
		if !w.canKeepHeroBagFare(e, l, res) {
			w.recordResumeInterrupted(e, res, "卸货返村条件变化")
			l.Resume = nil
		} else if !r.returning {
			res.heroBagReturn.returned = true
		}
	} else if res := l.Resume; res != nil && res.ticketReturn {
		// The original attempt is still ticking. Do not revive it after a
		// lost ticket, defeat, new intent or a longer trip than authorized.
		if !w.canHoldPaidReturn(e, l, res) {
			w.recordResumeInterrupted(e, res, "返村条件变化")
			l.Resume = nil
		} else if !r.returning {
			res.ticketReturn = false
		}
	} else if r.returning && !l.wasReturning {
		if res := l.Resume; res != nil && w.canHoldPaidReturn(e, l, res) {
			res.ticketReturn = true
		} else {
			w.pushResidentWork(e, l, now)
		}
	}
	if work.Key != "" && !r.returning {
		x := l.find(residentTierShort, work.Key)
		if x == nil || residentWorkClosed(x.Status) {
			if x != nil {
				l.Entries = slices.DeleteFunc(l.Entries, func(y residentWorkEntry) bool { return y.ID == x.ID })
			}
			bid := work.Bid
			x = l.add(residentWorkEntry{Tier: residentTierShort, Key: work.Key, Title: work.Title, Wishes: work.Wishes,
				Parent: l.parentFor(work.Wishes), Bid: &bid, Created: now}, stats)
			stats.Started++
		}
		for i := range l.Entries {
			if y := &l.Entries[i]; y.Tier == residentTierShort && y.Status == residentWorkActive && y.ID != x.ID &&
				!strings.HasPrefix(y.Key, residentBlockFillPrefix) {
				y.Status, y.Pause = residentWorkPaused, "换做别的事"
			}
		}
		x.Status, x.Pause, x.Touched = residentWorkActive, "", now
		w.recordResidentWorkResume(e, l, work)
	}
	l.current = work
	w.releaseResidentWorkBlocks(e, l, work)
	if res := l.Resume; res != nil && res.heroBagReturn == nil && mode == residentLedgerOn && !r.returning && r.script == nil && r.sharedAssist == nil &&
		res.Tries < residentLedgerResumeTries && !now.Before(res.NextTry) &&
		!(r.intent.Goal == res.Bid.Goal && now.Before(r.intent.Until) && residentSelectedBid(r.intent).Quest == res.Bid.Quest &&
			residentSelectedBid(r.intent).Script == res.Bid.Script) {
		w.applyResidentWorkResume(e, l, now)
	}
	if l.Resume == nil && len(l.ResumeNext) > 0 && !r.returning && r.script == nil && r.sharedAssist == nil {
		w.promoteResidentWorkResume(e, l, now)
	}
	// Upward influence from windfalls: a new kind of pet, a large income.
	if kinds := residentLedgerPetKinds(e); kinds > l.lastPets {
		l.adjustWish("collector", residentLedgerWeightNudge)
		l.adjustWish("main_pet", residentLedgerWeightNudge)
		l.lastPets = kinds
	} else if kinds < l.lastPets {
		l.lastPets = kinds
	}
	if e.char.Gold-l.lastGold >= residentLedgerGoldWindfall {
		l.adjustWish("wealth", residentLedgerWeightNudge)
	}
	w.observeResidentLedgerPlanner(e, l, now)
	l.lastGold = e.char.Gold
	if e.char.Trans != l.Trans || now.Sub(l.Reviewed) >= residentLedgerReviewEvery {
		w.reviewResidentWorkLedger(e, l, now, "")
	} else if now.Sub(l.Tidied) >= residentLedgerTidyEvery {
		w.tidyResidentWorkLedger(e, l, now)
	}
	l.wasReturning = r.returning
}

func (w *World) recordStaleResume(e *entity, res *residentWorkResume, now time.Time) {
	why := "接回超时"
	if now.Before(res.Deadline) {
		why = "接回前任务已变更"
	}
	w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("%s · %s（已派发 %d 次）", why, res.Title, res.Tries))
}

// Keep a paid pre-start attempt in place only while the same dispatch
// and its ticket are live. No new frame, retries or deadline are granted.
func (w *World) canHoldPaidReturn(e *entity, l *residentWorkLedger, res *residentWorkResume) bool {
	r := e.aiActor.resident
	if res.paidFeatherID <= 0 || !res.fundedActivity() || len(l.Stack) != 0 || l.current.Key != "" ||
		r.defeats > 0 || e.char.HP == 0 || e.inv == nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil ||
		residentSelectedBid(r.intent).fundedDispatch != res || !w.validSupplyResume(e, res) {
		return false
	}
	return slices.ContainsFunc(e.inv[data.EquipSlots:], func(it *Item) bool { return it != nil && it.ID == res.paidFeatherID })
}

func (w *World) recordResumeInterrupted(e *entity, res *residentWorkResume, kind string) {
	stats := &w.aiActors.workLedgerStats
	stats.ResumeMisses.Interrupted++
	w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("再次打断 · %s（%s，已派发 %d 次）", res.Title, kind, res.Tries))
	stats.ResumeFailed++
}

// pushResidentWork books the work a detour interrupted.
func (w *World) pushResidentWork(e *entity, l *residentWorkLedger, now time.Time) {
	r, stats := e.aiActor.resident, &w.aiActors.workLedgerStats
	kind := "补给"
	switch {
	case r.defeats > 0 || e.char.HP == 0:
		kind = "倒下"
	case residentFullBag(e):
		kind = "背包"
	}
	item := l.current
	// A funded quest is a time-limited purchase authorization. A detour
	// frame has no deadline, so leave a fresh decision to the planner.
	requeue := l.Resume != nil && item.Key == "" && !l.Resume.fundedActivity()
	if l.Resume != nil {
		// Interrupted again before the earlier work was picked up: that
		// resume failed. If still eligible and idle, it goes back on the
		// stack and is queued again when this detour ends, so the counters
		// reconcile even if the earlier attempt was inherited.
		w.recordResumeInterrupted(e, l.Resume, kind)
		if requeue {
			item = residentWorkItem{Key: l.Resume.Key, Title: l.Resume.Title, Bid: l.Resume.Bid, Resumable: true}
		}
	}
	l.Resume = nil
	if item.Key == "" {
		return
	}
	x := l.find(residentTierShort, item.Key)
	if x == nil {
		return
	}
	frame := residentWorkFrame{Kind: kind, Entry: x.ID, Key: item.Key, Title: item.Title, Bid: item.Bid, At: now,
		// A defeat or a failed run is not simply resumed: the rules and the
		// decision point weigh it again.
		Resumable: item.Resumable && kind != "倒下" && x.Status != residentWorkWaiting && x.Status != residentWorkDrop}
	if !residentWorkClosed(x.Status) {
		x.Status, x.Pause = residentWorkPaused, "打断："+kind
	}
	stats.Interrupts++
	if frame.Resumable {
		stats.Resumable++
	}
	if len(l.Stack) >= residentLedgerStackDepth {
		bottom := l.Stack[0]
		l.Stack = slices.Delete(l.Stack, 0, 1)
		stats.Overflow++
		if y := l.entry(bottom.Entry); y != nil && !residentWorkClosed(y.Status) {
			y.Status, y.Pause = residentWorkWaiting, "打断层数过多"
		}
	}
	l.Stack = append(l.Stack, frame)
	if requeue && frame.Resumable {
		stats.ResumeRequeued++
		switch frame.Kind {
		case "背包":
			stats.ResumeRequeuedFullBag++
		case "补给":
			stats.ResumeRequeuedSupply++
		}
	}
}

// popResidentWork ends the top detour and queues the interrupted work.
func (w *World) popResidentWork(e *entity, l *residentWorkLedger, now time.Time) {
	stats := &w.aiActors.workLedgerStats
	if len(l.Stack) == 0 {
		return
	}
	frame := l.Stack[len(l.Stack)-1]
	l.Stack = l.Stack[:len(l.Stack)-1]
	x := l.entry(frame.Entry)
	if !frame.Resumable || x == nil || residentWorkClosed(x.Status) {
		return
	}
	if now.Sub(frame.At) > residentLedgerInterruptLimit {
		stats.Expired++
		if x.Status == residentWorkPaused {
			x.Status, x.Pause = residentWorkWaiting, "打断超过 30 分钟"
		}
		return
	}
	// A restored detour can supersede an attempt saved alongside it.
	if l.Resume != nil {
		stats.ResumeMisses.Superseded++
		stats.ResumeFailed++
	}
	l.Resume = &residentWorkResume{Entry: frame.Entry, Key: frame.Key, Title: frame.Title, Bid: frame.Bid, Since: now,
		Deadline: now.Add(residentLedgerResumeWindow), Away: int(now.Sub(frame.At).Seconds())}
	stats.ResumeQueued++
	if w.residentLedgerMode() == residentLedgerOn {
		w.applyResidentWorkResume(e, l, now)
	}
}

// applyResidentWorkResume sets the interrupted work's bid as the intent, so
// the ordinary scored action runs it (walking to its start, preparing what
// its contract requires).
func (w *World) applyResidentWorkResume(e *entity, l *residentWorkLedger, now time.Time) {
	res := l.Resume
	bid := res.Bid
	if res.freightFunded {
		bid.freightProof = res
	}
	if res.fundedActivity() {
		bid.fundedDispatch = res
	}
	if w.deferHeroFeatherDispatch(e, bid) {
		return
	}
	bid.Reason = "接回：" + res.Title
	bid.Rate = 1
	ranking := &[13]residentBid{bid}
	if !w.setResidentIntentRanking(e, bid.Goal, bid.Reason, ranking, nil) {
		return
	}
	// A gap may close mid-return. A refused intent must not consume an
	// attempt or delay the first eligible dispatch past the fare deadline.
	res.Tries++
	res.NextTry = now.Add(residentLedgerResumeIntent)
	until := now.Add(residentLedgerResumeIntent)
	if res.fundedActivity() && res.Deadline.Before(until) {
		until = res.Deadline
	}
	e.aiActor.resident.intent.Until = until
	w.aiActors.workLedgerStats.ResumeApplied++
}

// residentWorkResumePending reports a resume the decision point should leave
// alone (mode on).
func (w *World) residentWorkResumePending(e *entity) bool {
	if w.residentLedgerMode() != residentLedgerOn {
		return false
	}
	l := e.aiActor.resident.workLedger
	return l != nil && !l.fromPreviousLife(e) && (l.Resume != nil && w.now().Before(l.Resume.Deadline) || w.residentWorkFillerPending(e))
}

// noteResidentWorkScriptEnd books a script's end on its short line.
func (w *World) noteResidentWorkScriptEnd(e *entity, run *residentScriptRun, reason string, complete, useful bool) {
	if w.residentLedgerMode() == residentLedgerOff {
		return
	}
	r := e.aiActor.resident
	l := r.workLedger
	if l == nil || run == nil {
		return
	}
	w.settleResumeQuest(e, l, run, complete)
	key := "script:" + run.entryID
	if quest := run.ledgerQuest(); quest != "" {
		key = "quest:" + quest
	}
	x := l.find(residentTierShort, key)
	now := w.now()
	// Capacity, danger or a fruitless search can end a field trip before
	// the resident has even tried a capture. Keep it paused, not failed.
	// A pickup cancelled before accepting cargo is not a failed delivery.
	// Its display text must not create a route or item block.
	// A player standing on the next tile prevents testing the route.
	beforeAttempt := !complete && run.deaths == 0 && (run.occupiedPaused || run.gateRetryPaused || run.freightPickupPaused || run.arrival != nil && run.huntAttempts == 0)
	if w.residentLedgerPlannerEnabled() && !run.ledgerPlanNoted {
		run.ledgerPlanNoted = complete
		if complete && useful {
			l.planner.queue(ledgerPlanCompleted, now)
		} else if !complete && !beforeAttempt && !strings.HasPrefix(reason, "先处理补给") {
			l.planner.recentFailure = residentLedgerShort(reason)
		}
		// Only the bound run, or a new live run ending inside dispatch,
		// can settle a receipt. A matching task name alone is insufficient.
		d := l.planner.dispatching
		synchronous := d.Goal != "" && r.script == run && run != l.planner.beforeDispatch &&
			residentBidWorkKey(residentBid{Goal: d.Goal, Quest: d.Quest, Script: d.Script}) == key
		if !run.ledgerOutcomeNoted && (l.planner.script == run || synchronous) {
			run.ledgerOutcomeNoted = true
			if l.planner.script == run {
				l.planner.script = nil
			}
			stats := &w.aiActors.workLedgerStats.Model
			stats.ScriptNetGold += int64(e.char.Gold - run.entryGold)
			// Preserve the historical counters for old readers.
			if complete && useful {
				stats.ScriptCompleted++
			} else if !beforeAttempt {
				stats.ScriptFailed++
			}
			outcome := &stats.ScriptOutcomes
			switch {
			case complete && useful:
				outcome.Useful++
			case complete:
				outcome.NoProgress++
			case beforeAttempt:
				outcome.BeforeAttempt++
			case run.deaths > 0:
				outcome.Defeat++
			case strings.HasPrefix(reason, "先处理补给"):
				outcome.SupplyPause++
			case residentBlockReasonFor(reason) != "":
				outcome.Blocked++
			default:
				outcome.Interrupted++
			}
		}
	}
	// Blocked goals (phase 2): success clears a block; a classified pause or
	// a defeat blocks the work with a growing retry time.
	work := strings.HasPrefix(key, "quest:") || x != nil || w.aiActors.scripts[run.entryID] != nil
	// A successful delivery can fund a previously selected script even
	// after its initial ten-minute retry. Only this delivery's cooldown
	// may be borrowed, and only once the cargo has actually settled.
	if complete && useful && run.freightParent != "" && run.entryID == residentFreightScript.ID && run.freightResult != nil && *run.freightResult > 0 {
		b := l.block(run.freightParent)
		if b != nil && b.Reason == residentBlockGold && now.Before(b.earnStartUntil) && !run.entryAt.Before(b.At) &&
			run.entryGold < b.NeedGold && e.char.Gold >= b.NeedGold {
			if !b.freightFunded {
				w.aiActors.workLedgerStats.FreightFunding.SettledAtTarget++
			}
			b.freightFunded = true
		}
	}
	switch {
	case complete && useful:
		w.clearResidentWorkBlock(e, l, key, now)
	case beforeAttempt || !work || strings.HasPrefix(reason, "先处理补给"):
	case run.deaths > 0:
		w.blockResidentWork(e, key, residentBlockPetWeak, "战斗倒下", residentWorkNeed{})
	case !complete:
		if why := residentBlockReasonFor(reason); why != "" {
			detail, _, _ := strings.Cut(reason, " · ")
			var need residentWorkNeed
			if why == residentBlockGold || why == residentBlockItem {
				if program := cmp.Or(run.script, w.aiActors.scripts[run.entryID]); program != nil {
					for _, gap := range w.contractShortfalls(e, program.Requirements()) {
						if kind, n := residentShortfallBlock(&gap); kind == why && (n.Gold > 0 || n.Count > 0) {
							need = n
							break
						}
					}
				}
			}
			w.blockResidentWork(e, key, why, detail, need)
		}
	}
	if x = l.find(residentTierShort, key); x == nil || residentWorkClosed(x.Status) {
		return
	}
	stats := &w.aiActors.workLedgerStats
	switch {
	case complete && useful:
		x.Status, x.Pause, x.Touched = residentWorkDone, "", now
		x.Successes++
		stats.Completed++
		for _, id := range x.Wishes {
			l.adjustWish(id, residentLedgerWeightNudge)
		}
		if p := l.entry(x.Parent); p != nil {
			p.Successes++
			p.Touched = now
		}
	case beforeAttempt:
		x.Status, x.Pause = residentWorkPaused, residentLedgerShort(reason)
	case !complete && run.deaths == 0 && strings.HasPrefix(reason, "先处理补给"):
		x.Status, x.Pause = residentWorkPaused, "打断：补给"
	default:
		x.Failures++
		stats.Failed++
		if x.Status != residentWorkWaiting || !strings.HasPrefix(x.Pause, residentBlockPausePrefix) {
			x.Status, x.Pause = residentWorkPaused, residentLedgerShort(reason)
		}
		if run.deaths > 0 {
			x.Status, x.Pause = residentWorkWaiting, "战斗倒下"
			for _, id := range x.Wishes {
				l.adjustWish(id, -residentLedgerWeightNudge)
			}
		}
		if p := l.entry(x.Parent); p != nil {
			p.Failures++
		}
		if x.Failures >= residentLedgerFailLimit {
			x.Status, x.Drop = residentWorkDrop, fmt.Sprintf("连续失败 %d 次", x.Failures)
		}
	}
}

func residentLedgerShort(text string) string {
	runes := []rune(text)
	if len(runes) > 40 {
		return string(runes[:40]) + "…"
	}
	return text
}

// tidyResidentWorkLedger marks lines that stopped moving.
func (w *World) tidyResidentWorkLedger(e *entity, l *residentWorkLedger, now time.Time) {
	l.Tidied = now
	for i := range l.Entries {
		x := &l.Entries[i]
		if x.Tier == residentTierLong || residentWorkClosed(x.Status) || x.Status == residentWorkDrop || x.Status == residentWorkActive && x.Tier == residentTierMid {
			continue
		}
		if now.Sub(x.Touched) >= residentLedgerStaleAfter {
			x.Status, x.Drop = residentWorkDrop, "超过 2 小时没有推进"
		}
	}
}

// reviewResidentWorkLedger is the rule review: it drops candidate lines,
// lets wishes that stalled give way (with a cooldown), and rebuilds the plan.
func (w *World) reviewResidentWorkLedger(e *entity, l *residentWorkLedger, now time.Time, why string) {
	stats := &w.aiActors.workLedgerStats
	stats.Reviews++
	if w.residentLedgerPlannerEnabled() {
		event := ledgerPlanReview
		if e.char.Trans != l.Trans {
			event = ledgerPlanChanged
		}
		l.planner.queue(event, now)
	}
	w.tidyResidentWorkLedger(e, l, now)
	if e.char.Trans != l.Trans {
		why = cmp.Or(why, fmt.Sprintf("第 %d 次转生", e.char.Trans))
		l.Trans = e.char.Trans
	}
	l.Reviewed = now
	var dropped []string
	for i := range l.Entries {
		x := &l.Entries[i]
		if x.Status == residentWorkDrop {
			x.Status = residentWorkDropped
			stats.Dropped++
			dropped = append(dropped, x.Title+"（"+x.Drop+"）")
			// Expiry retires old plans without judging the wish. Only a
			// failed short task reached the retry limit itself. Parent
			// entries can accumulate failures from unrelated children.
			if x.Tier != residentTierShort || x.Failures < residentLedgerFailLimit {
				continue
			}
			for _, id := range x.Wishes {
				l.adjustWish(id, -residentLedgerWeightNudge)
			}
		}
	}
	if len(dropped) > 0 {
		w.recordAIProfile(e.aiActor, "台账", "放弃："+strings.Join(dropped, "；"))
	}
	// Upward influence: progress since the last review raises a wish.
	for i := range l.Wishes {
		t := residentWishTemplateByID(l.Wishes[i].ID)
		if t == nil {
			continue
		}
		v, _ := t.progress(w, e)
		if l.Wishes[i].Last >= 0 && v > l.Wishes[i].Last+0.01 {
			l.adjustWish(l.Wishes[i].ID, residentLedgerWeightNudge)
		}
		l.Wishes[i].Last = v
		if l.Wishes[i].Weight < residentLedgerWishLow {
			l.Wishes[i].Low++
		} else {
			l.Wishes[i].Low = 0
		}
	}
	// A wish may give way after two low reviews, or when all its lines are
	// stuck, at most once per cooldown.
	if l.WishChanged.IsZero() || now.Sub(l.WishChanged) >= residentLedgerWishCooldown {
		for i := range l.Wishes {
			stuck := l.wishStuck(l.Wishes[i].ID)
			if l.Wishes[i].Low < 2 && !stuck {
				continue
			}
			held := make([]string, len(l.Wishes))
			for j := range l.Wishes {
				held[j] = l.Wishes[j].ID
			}
			for _, t := range residentWishTemplates {
				if !w.residentWishReeligible(e, l, t) {
					held = append(held, t.ID)
				}
			}
			next := chooseResidentWishes(e.aiActor.resident.disposition, e.aiActor.key, held, 1)
			if len(next) == 0 {
				break
			}
			old := l.Wishes[i]
			if t := residentWishTemplateByID(old.ID); t != nil {
				if l.WishDeferred == nil {
					l.WishDeferred = make(map[string]residentWishDeferral)
				}
				l.WishDeferred[old.ID] = w.residentWishDeferral(e, l, *t)
			}
			delete(l.WishDeferred, next[0].ID)
			cause := "比重连续两次复盘低于 15%"
			if stuck {
				cause = "下面的条目全部卡住"
			}
			nw := next[0]
			nw.Weight, nw.Source, nw.Since = old.Weight, "review", now
			l.Wishes[i] = nw
			l.WishChanged = now
			stats.WishChanges++
			w.measureResidentWishes(e, l)
			w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("换愿望：%s → %s（%s）",
				residentWishTitle(old.ID), residentWishTitle(nw.ID), cause))
			break
		}
	}
	w.rebuildResidentWorkPlan(e, l, now)
	if mix := l.wishMix(); mix != l.RecordedMix {
		text := "愿望比重：" + mix
		if why != "" {
			text = why + " · " + text
		}
		w.recordAIProfile(e.aiActor, "台账", text)
		l.RecordedMix = mix
	}
}

func (w *World) residentWishDeferral(e *entity, l *residentWorkLedger, t residentWishTemplate) residentWishDeferral {
	v, _ := t.progress(w, e)
	d := residentWishDeferral{Progress: v}
	if t.ID == "quests" {
		d.QuestCycle = e.char.Trans + 1
	}
	for _, b := range l.Blocked {
		line := l.find(residentTierShort, b.Key)
		if line == nil || !slices.Contains(line.Wishes, t.ID) {
			continue
		}
		g := residentWishGap{Reason: b.Reason}
		switch b.Reason {
		case residentBlockGold:
			if b.NeedGold <= 0 {
				continue
			}
			g.Gold = b.NeedGold
		case residentBlockItem:
			if b.NeedCount <= 0 {
				continue
			}
			g.Item, g.Count = b.NeedItem, b.NeedCount
		case residentBlockQuestLocation:
			g.Trans, g.Level = b.Trans, b.Level
		default:
			continue // no proven positive clearance condition here
		}
		if !w.residentWishGapCleared(e, g) {
			d.Gaps = append(d.Gaps, g)
		}
	}
	return d
}

func (w *World) residentWishGapCleared(e *entity, g residentWishGap) bool {
	return w.residentWorkGapClosed(e, &residentWorkBlock{Reason: g.Reason,
		NeedGold: g.Gold, NeedItem: g.Item, NeedCount: g.Count, Trans: g.Trans, Level: g.Level})
}

func (w *World) residentWishReeligible(e *entity, l *residentWorkLedger, t residentWishTemplate) bool {
	v, _ := t.progress(w, e)
	if v >= 1 {
		return false
	}
	d, deferred := l.WishDeferred[t.ID]
	if !deferred {
		return true
	}
	for _, g := range d.Gaps {
		if !w.residentWishGapCleared(e, g) {
			return false
		}
	}
	// Transmigration clears the main quest flags. Progress from a prior
	// cycle is no floor for the new one; actual gaps still gate it above.
	if t.ID == "quests" && d.QuestCycle > 0 && e.char.Trans+1 > d.QuestCycle {
		return true
	}
	// Time, review count, and a falling resource do not clear a deferral.
	// A formerly fulfilled wish can legitimately need work after a loss.
	return len(d.Gaps) > 0 || v > d.Progress || d.Progress >= 1
}

func residentWishTitle(id string) string {
	if t := residentWishTemplateByID(id); t != nil {
		return t.Title
	}
	return id
}

// wishStuck reports a wish with lines, all of which wait or await dropping.
func (l *residentWorkLedger) wishStuck(id string) bool {
	lines, stuck := 0, 0
	for _, x := range l.Entries {
		if x.Tier == residentTierLong || residentWorkClosed(x.Status) || !slices.Contains(x.Wishes, id) {
			continue
		}
		lines++
		if x.Status == residentWorkWaiting || x.Status == residentWorkDrop {
			stuck++
		}
	}
	return lines >= 2 && stuck == lines
}

// reincarnateResidentWorkLedger reviews the life that ended and hands the
// successor its wishes: kept where they progressed, re-chosen where they
// stalled, weights moved halfway toward an even split, lines cleared. The
// 24-hour wish cooldown does not apply here; nothing here triggers a
// reincarnation.
func (w *World) reincarnateResidentWorkLedger(e *entity, successor residentDisposition, key string, life int64) (*residentWorkLedger, string) {
	old := e.aiActor.resident.workLedger
	if old == nil {
		return nil, ""
	}
	if w.residentLedgerMode() == residentLedgerOff {
		// Off keeps an existing ledger as it is (Codex review of #663): the
		// successor carries it unreviewed with the ended life's progress,
		// and the review runs once the switch is on again.
		kept := old.clone()
		if kept.Ended == nil {
			if kept.Life == 0 {
				kept.Life = e.char.ID
			}
			end := &residentWorkLifeEnd{Life: kept.Life, At: w.now(), Progress: map[string]float64{}, Gaps: map[string]string{}}
			for _, wish := range old.Wishes {
				if t := residentWishTemplateByID(wish.ID); t != nil {
					end.Progress[wish.ID], end.Gaps[wish.ID] = t.progress(w, e)
				}
			}
			kept.Ended = end
		}
		return kept, ""
	}
	next, lesson := w.reviewResidentWorkLife(old, func(t *residentWishTemplate) (float64, string) { return t.progress(w, e) }, successor, key)
	next.Life = life
	return next, lesson
}

// settleResidentWorkLife reviews a life that ended while the switch was off,
// from the progress recorded at its end, and starts the current life's
// ledger. The old stack, resume and blocks stay with the old life.
func (w *World) settleResidentWorkLife(e *entity, old *residentWorkLedger) *residentWorkLedger {
	r := e.aiActor.resident
	progress := func(t *residentWishTemplate) (float64, string) {
		if old.Ended != nil {
			if v, ok := old.Ended.Progress[t.ID]; ok {
				return v, old.Ended.Gaps[t.ID]
			}
		}
		for _, wish := range old.Wishes { // no end record: the last review
			if wish.ID == t.ID {
				return max(wish.Last, wish.Start, 0), ""
			}
		}
		return 0, ""
	}
	generation := 0
	if r.livelihood != nil {
		generation = r.livelihood.Generation
	}
	next, lesson := w.reviewResidentWorkLife(old, progress, r.disposition, fmt.Sprintf("%s:career:%d", e.aiActor.key, generation))
	next.Life, next.Trans = e.char.ID, e.char.Trans
	w.aiActors.workLedgerStats.endLifeResumes(old)
	r.workLedger = next
	now := w.now()
	w.measureResidentWishes(e, next)
	w.rebuildResidentWorkPlan(e, next, now)
	next.Reviewed, next.Tidied = now, now
	w.recordAIProfile(e.aiActor, "台账", lesson)
	return next
}

// reviewResidentWorkLife reviews an ended life (progress gives each wish's
// final progress) and returns the next life's ledger and the lesson.
func (w *World) reviewResidentWorkLife(old *residentWorkLedger, progress func(*residentWishTemplate) (float64, string),
	successor residentDisposition, key string) (*residentWorkLedger, string) {
	var notes []string
	var keep []residentWish
	var stalled []string
	freed := 0
	for _, wish := range old.Wishes {
		t := residentWishTemplateByID(wish.ID)
		if t == nil {
			continue
		}
		v, gap := progress(t)
		start := max(0, wish.Start)
		if v-start < 0.02 {
			stalled = append(stalled, wish.ID)
			freed += wish.Weight
			notes = append(notes, fmt.Sprintf("%s停滞（%s）", t.Title, gap))
			continue
		}
		notes = append(notes, fmt.Sprintf("%s %d%%→%d%%", t.Title, int(start*100), int(v*100)))
		keep = append(keep, wish)
	}
	failures := 0
	for _, x := range old.Entries {
		failures += x.Failures
	}
	if failures > 0 {
		notes = append(notes, fmt.Sprintf("失败 %d 次", failures))
	}
	held := make([]string, 0, len(old.Wishes))
	for _, wish := range old.Wishes {
		held = append(held, wish.ID)
	}
	want := max(residentLedgerWishMin, len(old.Wishes)) - len(keep)
	if want > 0 {
		// New wishes share the weight the stalled ones held.
		fresh := chooseResidentWishes(successor, key, held, want)
		for i := range fresh {
			fresh[i].Weight = max(residentLedgerWeightFloor, freed/len(fresh))
		}
		keep = append(keep, fresh...)
	}
	if len(keep) == 0 {
		keep = chooseResidentWishes(successor, key, nil, 0)
	}
	even := 100 / len(keep)
	for i := range keep {
		keep[i].Weight = (keep[i].Weight + even) / 2
		keep[i].Start, keep[i].Last, keep[i].Low = -1, -1, 0
		keep[i].Since = w.now()
		if slices.Contains(stalled, keep[i].ID) || keep[i].Source == "personality" && !slices.ContainsFunc(old.Wishes,
			func(o residentWish) bool { return o.ID == keep[i].ID }) {
			keep[i].Source = "reincarnation"
		}
	}
	normalizeResidentWishes(keep)
	lesson := "上一世：" + strings.Join(notes, "；")
	if len(stalled) > 0 {
		names := make([]string, len(stalled))
		for i, id := range stalled {
			names[i] = residentWishTitle(id)
		}
		lesson += " · 重选：" + strings.Join(names, "、")
	} else {
		lesson += " · 保留愿望"
	}
	next := &residentWorkLedger{Wishes: keep, WishChanged: old.WishChanged, Lesson: lesson, NextID: 1}
	next.RecordedMix = next.wishMix()
	return next, lesson + " · 愿望比重：" + next.RecordedMix
}

// Model view.

type residentWishBrief struct {
	Title    string `json:"title"`
	Weight   int    `json:"weightPercent"`
	Progress int    `json:"progressPercent"`
	Now      string `json:"now"`
}

type residentWorkLineBrief struct {
	Tier   string   `json:"tier"`
	Title  string   `json:"title"`
	Status string   `json:"status"`
	Pause  string   `json:"pause,omitempty"`
	Wishes []string `json:"wishes,omitempty"`
}

// residentWorkLedgerBrief is the ledger as the model and the status file see
// it: wishes, open lines and the interrupted work.
type residentWorkLedgerBrief struct {
	Wishes      []residentWishBrief     `json:"wishes"`
	Lines       []residentWorkLineBrief `json:"lines,omitempty"`
	Interrupted string                  `json:"interrupted,omitempty"`
	Lesson      string                  `json:"lastLifeLesson,omitempty"`
	// Blocked lists the goals waiting out a block (phase 2).
	Blocked []residentWorkBlockBrief `json:"blocked,omitempty"`
}

var residentTierNames = map[string]string{residentTierLong: "长线", residentTierMid: "中线", residentTierShort: "短线"}

func (w *World) residentWorkLedgerBrief(e *entity) *residentWorkLedgerBrief {
	if w.residentLedgerMode() == residentLedgerOff {
		return nil
	}
	l := e.aiActor.resident.workLedger
	if l == nil {
		return nil
	}
	b := &residentWorkLedgerBrief{Lesson: l.Lesson}
	for _, wish := range l.Wishes {
		t := residentWishTemplateByID(wish.ID)
		if t == nil {
			continue
		}
		v, gap := t.progress(w, e)
		b.Wishes = append(b.Wishes, residentWishBrief{Title: t.Title, Weight: wish.Weight, Progress: int(v * 100), Now: gap})
	}
	for _, tier := range []string{residentTierLong, residentTierMid, residentTierShort} {
		for _, x := range l.Entries {
			if x.Tier != tier || residentWorkClosed(x.Status) {
				continue
			}
			wishes := make([]string, 0, len(x.Wishes))
			for _, id := range x.Wishes {
				if l.wishWeight(id) > 0 {
					wishes = append(wishes, residentWishTitle(id))
				}
			}
			b.Lines = append(b.Lines, residentWorkLineBrief{Tier: residentTierNames[tier], Title: x.Title,
				Status: residentWorkStatusNames[x.Status], Pause: x.Pause, Wishes: wishes})
		}
	}
	switch {
	case l.Resume != nil:
		b.Interrupted = l.Resume.Title + "（打断结束，待接回）"
	case len(l.Stack) > 0:
		top := l.Stack[len(l.Stack)-1]
		b.Interrupted = top.Title + "（因" + top.Kind + "暂停）"
	}
	b.Blocked = w.residentWorkBlockBriefs(l, e.char.Gold)
	return b
}

// residentLedgerPromptNote is appended to the decision-point prompt when the
// ledger is on.
const residentLedgerPromptNote = "ledger 是居民的个人台账：wishes 是按性格选定的终极愿望和比重，lines 是长线、中线、短线目标及状态，interrupted 是被打断、待接回的事。收益接近时，优先选服务于比重高的愿望、或能接回被打断之事的选项。"

func (s *ResidentWorkLedgerStats) endLifeResumes(l *residentWorkLedger) {
	n := l.pendingResumes()
	s.ResumeMisses.LifeEnded += n
	s.ResumeFailed += n
}

// The checkpoint's travel objective can designate a follow-up script.
// Credit the flight separately; only native capture can finish the hunt.
func (run *residentScriptRun) ledgerQuest() string {
	if run.entryID == jiajiaMountFlight && run.travelQuest == jiajiaMountHunt {
		return run.activityID
	}
	return cmp.Or(run.activityID, run.travelQuest)
}
