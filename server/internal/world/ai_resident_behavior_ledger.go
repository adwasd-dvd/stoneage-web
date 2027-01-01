package world

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Behavior points become spendable (#531). Earned components stay unchanged;
// the ledger records what this life spent, and ranking and reincarnation use
// the net score.

const (
	residentLedgerEntries      = 64
	residentPetExchangeQuotaKV = "resident-pet-exchange:v1:daily"
)

type residentBehaviorSpend struct {
	At      int64   `json:"at"`
	Kind    string  `json:"kind"` // pet or item
	Grade   string  `json:"grade"`
	Price   float64 `json:"price"`
	ID      int     `json:"id"` // pet template or item ID
	Box     int     `json:"box,omitempty"`
	Before  float64 `json:"before"`
	After   float64 `json:"after"`
	Trigger string  `json:"trigger,omitempty"`
	Decider string  `json:"decider,omitempty"`
}

// residentBehaviorLedger covers the current life only. Saves without it spent
// nothing. Counts and Last are keyed by the cap tier, such as pet:A or item:B-.
type residentBehaviorLedger struct {
	Spent     float64              `json:"spent"`
	ItemSpent float64              `json:"itemSpent,omitempty"`
	Counts    map[string]int       `json:"counts,omitempty"`
	Last      map[string]time.Time `json:"last,omitempty"`
	Items     []int                `json:"items,omitempty"`
	GiftStage *int                 `json:"giftStage,omitempty"` // a gift pet is pending: 0 new, n after n reincarnations
	GiftPick  int                  `json:"giftPick,omitempty"`  // template chosen in the previous life's plan
	Marks     []residentScoreMark  `json:"marks,omitempty"`     // net score at recent elimination rounds
	// NegativeSince is when the net score last dropped below zero; it clears
	// when the score returns to zero or above.
	NegativeSince time.Time               `json:"negativeSince,omitzero"`
	Entries       []residentBehaviorSpend `json:"entries,omitempty"`
	// Score is the v2 balance book (#552); nil until v2 is enabled.
	Score *residentScoreBook `json:"score,omitempty"`
}

func (l residentBehaviorLedger) clone() *residentBehaviorLedger {
	if l.Spent == 0 && len(l.Entries) == 0 && len(l.Counts) == 0 && len(l.Last) == 0 && l.GiftStage == nil &&
		l.GiftPick == 0 && len(l.Marks) == 0 && l.NegativeSince.IsZero() && l.Score == nil {
		return nil
	}
	l.Counts = cloneCounts(l.Counts)
	if l.Last != nil {
		last := make(map[string]time.Time, len(l.Last))
		for k, v := range l.Last {
			last[k] = v
		}
		l.Last = last
	}
	l.Items = slices.Clone(l.Items)
	l.Marks = slices.Clone(l.Marks)
	if l.GiftStage != nil {
		stage := *l.GiftStage
		l.GiftStage = &stage
	}
	l.Entries = slices.Clone(l.Entries)
	l.Score = l.Score.clone()
	return &l
}

func cloneCounts(m map[string]int) map[string]int {
	if m == nil {
		return nil
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

type residentReincarnation struct {
	Cause       string    `json:"cause"`
	Reason      string    `json:"reason"`
	At          time.Time `json:"at"`
	PlanPending bool      `json:"planPending,omitempty"`
	LastWords   string    `json:"lastWords,omitempty"`
	Plan        string    `json:"plan,omitempty"`
	Gift        int       `json:"gift,omitempty"` // the gift pet template chosen for the next life
}

func (r *aiResident) earnedPoints() float64 {
	points := r.training.points + float64(r.helpPoints+r.tradeMerit.Points)
	for _, earned := range r.milestones {
		points += float64(earned)
	}
	return points
}

func (r *aiResident) netPoints() float64 {
	if b := r.ledger.Score; b != nil {
		return b.balance() - r.ledger.Spent
	}
	return r.earnedPoints() - r.ledger.Spent
}

// trackNegative updates when the net score went negative. It reports whether
// the tracker changed.
func (r *aiResident) trackNegative(now time.Time) bool {
	switch negative := r.netPoints() < 0; {
	case negative && r.ledger.NegativeSince.IsZero():
		r.ledger.NegativeSince = now
	case !negative && !r.ledger.NegativeSince.IsZero():
		r.ledger.NegativeSince = time.Time{}
	default:
		return false
	}
	return true
}

// ResidentExchangeQuota counts exchanges per cap tier for the current local
// day across every line sharing it.
//
// Every line writes the same KV keys from its own save queue. The shared
// state only grows (counts within a day, the day itself, the known maps), so
// each writer snapshots it at commit time while holding saveMu: commits then
// happen in snapshot order and the last one always carries the newest state.
// A snapshot taken at enqueue time could commit after a newer one and roll
// the saved count back (#549 review).
type ResidentExchangeQuota struct {
	mu     sync.Mutex
	saveMu sync.Mutex
	loaded bool
	// Maps residents have reached, for the server-first exploration bonus.
	Floors       map[int]bool   `json:"-"`
	ExploreSince time.Time      `json:"-"`
	Day          string         `json:"day"`
	Counts       map[string]int `json:"counts,omitempty"`
}

func NewResidentExchangeQuota() *ResidentExchangeQuota { return &ResidentExchangeQuota{} }

// ShareResidentExchangeQuota makes several lines enforce one daily cap. Call
// after loading AI actors; the first line's persisted count seeds it.
func (w *World) ShareResidentExchangeQuota(q *ResidentExchangeQuota) {
	if w.aiActors == nil || q == nil {
		return
	}
	if own := w.aiActors.exchangeQuota; own != nil && own != q {
		day, counts := own.snapshot()
		q.mu.Lock()
		if !q.loaded {
			q.loaded, q.Day, q.Counts = true, day, counts
		}
		q.mu.Unlock()
	}
	w.aiActors.exchangeQuota = q
}

func (q *ResidentExchangeQuota) roll(day string) {
	if q.Day != day {
		q.Day, q.Counts = day, nil
	}
}

func (q *ResidentExchangeQuota) available(day, tier string, limit int) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.roll(day)
	return limit <= 0 || q.Counts[tier] < limit
}

func (q *ResidentExchangeQuota) reserve(day, tier string, limit int) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.roll(day)
	if limit > 0 && q.Counts[tier] >= limit {
		return false
	}
	if q.Counts == nil {
		q.Counts = map[string]int{}
	}
	q.Counts[tier]++
	return true
}

// release returns a slot reserve took when the exchange did not go through
// (#618). A slot from an earlier day is already gone with that day's count.
func (q *ResidentExchangeQuota) release(day, tier string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.Day == day && q.Counts[tier] > 0 {
		q.Counts[tier]--
	}
}

func (q *ResidentExchangeQuota) snapshot() (string, map[string]int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.Day, cloneCounts(q.Counts)
}

func (w *World) loadResidentExchangeQuota(ctx context.Context) (*ResidentExchangeQuota, error) {
	q := &ResidentExchangeQuota{loaded: true}
	raw, err := w.db.GetKV(ctx, residentPetExchangeQuotaKV)
	if err != nil {
		return nil, err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), q); err != nil {
			return nil, fmt.Errorf("read resident exchange quota: %w", err)
		}
	}
	return q, nil
}

func (w *World) saveResidentExchangeQuota() {
	q := w.aiActors.exchangeQuota
	w.enqueue(residentPetExchangeQuotaKV, func() {
		q.saveMu.Lock()
		defer q.saveMu.Unlock()
		day, counts := q.snapshot()
		raw, _ := json.Marshal(struct {
			Day    string         `json:"day"`
			Counts map[string]int `json:"counts,omitempty"`
		}{day, counts})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.db.PutKV(ctx, residentPetExchangeQuotaKV, string(raw)); err != nil {
			w.log.Warn("保存居民兑换全服计数失败", "error", err)
		}
	})
}

func (w *World) residentExchangeDay() string {
	return w.now().Local().Format("2006-01-02")
}

// askResidentModel shares the planning budget and per-resident model spacing.
// It returns false without calling when the model is unavailable or busy.
// pool and kind pick the budget share and the usage counter (#608).
func (w *World) askResidentModel(e *entity, pool aiModelPool, kind, instructions string, input any, deliver func(string, bool)) bool {
	p, brain, now := e.aiActor, w.aiActors.brain, w.now()
	// Exchange/spend and life-review prompts include counterpart data or free-form history.
	// Until they have a restricted projection, use their existing no-model fallback.
	if !brain.acceptsUnscopedResidentPrompt() || p.planning {
		return false
	}
	select {
	case brain.decisions <- struct{}{}:
	default:
		return false
	}
	if _, full := brain.modelBudgetFull(now, pool); full || !p.takeModelCall(now) {
		<-brain.decisions
		return false
	}
	brain.spendModelBudget(now, pool)
	w.aiActors.modelUsage.call(now, kind)
	raw, _ := json.Marshal(input)
	go func() {
		defer func() { <-brain.decisions }()
		metered, usage := WithDialogueTokenUsage(w.aiContext)
		ctx, cancel := context.WithTimeout(metered, 10*time.Second)
		reply, err := brain.model.Reply(ctx, instructions, string(raw))
		ok := err == nil && ctx.Err() == nil
		cancel()
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			w.aiActors.modelUsage.tokens(w.now(), kind, usage)
			if p.entity == e {
				deliver(reply, ok)
			}
		})
	}()
	return true
}

// Scheduled elimination (#531): four rounds a day. Each round first
// reincarnates every resident with a negative net score, then the lowest
// ranked eligible resident.
const (
	residentEliminationMinLife   = 24 * time.Hour
	residentNegativeHold         = 2 * time.Hour // negative this long before a round eliminates
	residentEliminationMinPool   = 8
	residentEliminationWarnCount = 5
	residentEliminationPlanWait  = 2 * time.Minute
	residentEliminationKeep      = 28
	residentEliminationGather    = 10 * time.Minute
	residentScoreMarks           = 8
)

// Default round times: 00:00, 06:00, 12:00 and 18:00 in America/Phoenix,
// which keeps UTC-7 all year.
var (
	residentEliminationZone  = time.FixedZone("MST", -7*3600)
	residentEliminationHours = []int{0, 6, 12, 18}
)

type residentScoreMark struct {
	At  time.Time `json:"at"`
	Net float64   `json:"net"`
}

type residentEliminationRound struct {
	At       time.Time `json:"at"`
	Negative int       `json:"negative"`
	Bottom   int       `json:"bottom"`
	Pool     int       `json:"pool"`
	Reprieve bool      `json:"reprieve,omitempty"`
	Recent   int       `json:"recentNegative,omitempty"` // negative for under 2 h, spared this round
	Waiting  bool      `json:"bottomWaiting,omitempty"`  // bottom elimination waits a day after the v2 reset
}

type residentEliminationState struct {
	Last time.Time `json:"last"`
	// ScoreSince is when the v2 score started on this line. Bottom
	// elimination waits a full day after it (#552).
	ScoreSince time.Time                  `json:"scoreSince,omitzero"`
	Rounds     []residentEliminationRound `json:"rounds,omitempty"`
}

func residentEliminationKV(line int) string { return fmt.Sprintf("resident-elimination:v1:%d", line) }

// EnableResidentElimination turns on the scheduled rounds. Call after
// loading the roster, before starting World.Run.
func (w *World) EnableResidentElimination() {
	if w.aiActors != nil {
		w.aiActors.eliminationEnabled = true
	}
}

// ForceResidentEliminationRound makes the latest scheduled round due now.
// For isolated replays only.
func (w *World) ForceResidentEliminationRound() {
	if w.aiActors != nil {
		w.aiActors.elimination.Last = time.Time{}
	}
}

// QueueAllResidentReincarnations reincarnates every resident once, as each
// next reviews its livelihood. For isolated replays only.
func (w *World) QueueAllResidentReincarnations() {
	if w.aiActors != nil {
		w.aiActors.reincarnateAll = map[string]bool{}
	}
}

// SetResidentEliminationSchedule changes the round times. Call before Run.
func (w *World) SetResidentEliminationSchedule(zone *time.Location, hours []int) {
	if w.aiActors != nil && zone != nil && len(hours) > 0 {
		w.aiActors.eliminationZone, w.aiActors.eliminationHours = zone, slices.Sorted(slices.Values(hours))
	}
}

// residentEliminationSlot is the latest scheduled round at or before now.
func (roster *aiActorRoster) residentEliminationSlot(now time.Time) time.Time {
	zone, hours := cmp.Or(roster.eliminationZone, residentEliminationZone), roster.eliminationHours
	if len(hours) == 0 {
		hours = residentEliminationHours
	}
	local := now.In(zone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	for back := 0; back < 2; back++ {
		for i := len(hours) - 1; i >= 0; i-- {
			if slot := day.AddDate(0, 0, -back).Add(time.Duration(hours[i]) * time.Hour); !slot.After(now) {
				return slot
			}
		}
	}
	return time.Time{}
}

func (w *World) loadResidentElimination(ctx context.Context, roster *aiActorRoster) error {
	raw, err := w.db.GetKV(ctx, residentEliminationKV(roster.line))
	if err != nil {
		return err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &roster.elimination); err != nil {
			return fmt.Errorf("read resident elimination schedule: %w", err)
		}
	}
	if roster.elimination.Last.IsZero() {
		// The first round after the feature arrives is the next scheduled one.
		roster.elimination.Last = roster.residentEliminationSlot(w.now())
	}
	return nil
}

func (w *World) saveResidentElimination() {
	state := w.aiActors.elimination
	state.Rounds = slices.Clone(state.Rounds)
	raw, _ := json.Marshal(state)
	key := residentEliminationKV(w.aiActors.line)
	w.enqueue(key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.db.PutKV(ctx, key, string(raw)); err != nil {
			w.log.Warn("保存居民淘汰轮次失败", "error", err)
		}
	})
}

// residentDayGain is the net score change over the last 24 hours, from the
// marks recorded at each round. Without a day-old mark it scales the life average.
func residentDayGain(r *aiResident, now time.Time) float64 {
	net := r.netPoints()
	for i := len(r.ledger.Marks) - 1; i >= 0; i-- {
		if mark := r.ledger.Marks[i]; !mark.At.After(now.Add(-24 * time.Hour)) {
			return net - mark.Net
		}
	}
	if b := r.ledger.Score; b != nil {
		// Spending is not a loss of form; scale what the v2 book has earned.
		hours := max(1, now.Sub(b.Since).Hours())
		return b.Points * min(1, 24/hours)
	}
	hours := max(1, now.Sub(r.livelihood.Started).Hours())
	return net * min(1, 24/hours)
}

type residentRankEntry struct {
	profile *aiActorProfile
	net     float64
	gain    float64
	stall   time.Duration
}

// residentBottomCullCandidate reports whether a round at `at` ranks this
// resident for the last-place cull: in the world with a started life that
// is not ending, not on the negative-score path, not playing with a human,
// and at least a day into its life. The spend risk (#608) uses the same test.
func residentBottomCullCandidate(p *aiActorProfile, at time.Time) bool {
	if !residentRanked(p) {
		return false
	}
	life := p.resident.livelihood
	if p.resident.netPoints() < 0 && at.Sub(life.Started) >= residentLifeGrace {
		return false
	}
	return p.owner == nil && at.Sub(life.Started) >= residentEliminationMinLife
}

// runResidentEliminationRound runs the latest scheduled round once. A restart
// neither repeats a finished round nor skips the most recent missed one.
func (w *World) runResidentEliminationRound() {
	roster, now := w.aiActors, w.now()
	if !roster.eliminationEnabled {
		return
	}
	slot := roster.residentEliminationSlot(now)
	if slot.IsZero() || !slot.After(roster.elimination.Last) {
		return
	}
	// A round right after a restart waits until every resident is back in
	// the world, at most ten minutes, so it ranks the whole line.
	if roster.eliminationWait.IsZero() {
		roster.eliminationWait = now
	}
	if now.Sub(roster.eliminationWait) < residentEliminationGather {
		for _, p := range roster.profiles {
			if p.resident != nil && !p.retiring && (p.entity == nil || p.resident.livelihood == nil || p.resident.livelihood.Started.IsZero()) {
				return
			}
		}
	}
	roster.eliminationWait = time.Time{}
	roster.elimination.Last = slot
	round := residentEliminationRound{At: slot}
	var pool []residentRankEntry
	for _, p := range roster.profiles {
		r := p.resident
		if r == nil || p.entity == nil || r.livelihood == nil || r.livelihood.Started.IsZero() || r.livelihood.Reincarnate != nil {
			continue
		}
		life, net := r.livelihood, r.netPoints()
		r.trackNegative(now)
		gain := residentDayGain(r, now)
		r.ledger.Marks = append(r.ledger.Marks, residentScoreMark{At: now, Net: net})
		if extra := len(r.ledger.Marks) - residentScoreMarks; extra > 0 {
			r.ledger.Marks = slices.Delete(r.ledger.Marks, 0, extra)
		}
		switch {
		case net < 0 && now.Sub(life.Started) >= residentLifeGrace && now.Sub(r.ledger.NegativeSince) < residentNegativeHold:
			round.Recent++
			w.recordAIProfile(p, "负分淘汰", fmt.Sprintf("净分 %.1f，转负不到 2 小时，本轮暂不淘汰", net))
			w.saveAIActor(p.entity)
		case net < 0 && now.Sub(life.Started) >= residentLifeGrace:
			round.Negative++
			w.markResidentElimination(p, "负分淘汰", fmt.Sprintf("净分 %.1f", net), false)
		case residentBottomCullCandidate(p, now):
			var stall time.Duration
			if b := r.ledger.Score; b != nil {
				stall = now.Sub(b.LastEarn)
			}
			pool = append(pool, residentRankEntry{p, net, gain, stall})
		default:
			w.saveAIActor(p.entity)
		}
	}
	if round.Negative > residentEliminationWarnCount {
		w.log.Warn("本轮负分淘汰人数偏多", "line", roster.line, "count", round.Negative)
	}
	round.Pool = len(pool)
	if since := roster.elimination.ScoreSince; roster.scoreV2 && !since.IsZero() && now.Sub(since) < residentEliminationMinLife {
		round.Waiting = true
	}
	if len(pool) >= residentEliminationMinPool && !round.Waiting {
		// The lowest balance goes; a tie goes to the longest stall.
		slices.SortStableFunc(pool, func(a, b residentRankEntry) int {
			return cmp.Or(cmp.Compare(a.net, b.net), cmp.Compare(b.stall, a.stall), cmp.Compare(a.gain, b.gain))
		})
		gains := make([]float64, len(pool))
		for i, entry := range pool {
			gains[i] = entry.gain
		}
		slices.Sort(gains)
		chosen := pool[0]
		// A bottom resident improving fast (24 h gain above the pool's median,
		// so in the top half) is spared once per round; the next-lowest goes.
		if chosen.gain > gains[(len(gains)-1)/2] {
			round.Reprieve = true
			w.recordAIProfile(chosen.profile, "末尾淘汰", fmt.Sprintf("净分 %.1f 排末位，但 24 小时内增长 %.1f，在本线前一半，本轮免于淘汰", chosen.net, chosen.gain))
			w.saveAIActor(chosen.profile.entity)
			chosen = pool[1]
		}
		round.Bottom = 1
		w.markResidentElimination(chosen.profile, "末尾淘汰",
			fmt.Sprintf("净分 %.1f 排本线末位（共 %d 人），24 小时增长 %.1f", chosen.net, len(pool), chosen.gain), true)
		for _, entry := range pool {
			if entry.profile != chosen.profile && !(round.Reprieve && entry.profile == pool[0].profile) {
				w.saveAIActor(entry.profile.entity)
			}
		}
	} else {
		for _, entry := range pool {
			w.saveAIActor(entry.profile.entity)
		}
	}
	roster.elimination.Rounds = append(roster.elimination.Rounds, round)
	if extra := len(roster.elimination.Rounds) - residentEliminationKeep; extra > 0 {
		roster.elimination.Rounds = slices.Delete(roster.elimination.Rounds, 0, extra)
	}
	w.saveResidentElimination()
}

type residentReincarnationPlan struct {
	LastWords string `json:"lastWords"`
	Plan      string `json:"plan"`
	Choice    any    `json:"giftChoice"`
}

const residentEliminationPrompt = "你是石器村庄的居民，本轮按行为分排名被末尾淘汰，即将再投胎：现在的角色完整归档，新角色从 1 级重新开始，名字和履历保留，并获赠一只宠物。写下遗言和投胎计划：新生涯的能力点分配和玩法打算，并从 giftCandidates 中选下一世的礼物宠物。输出 JSON 对象：lastWords 和 plan 各一两句简短中文，giftChoice 为候选的 id。"

// markResidentElimination queues a reincarnation. A bottom elimination asks
// the resident for its last words and plan, waiting briefly for the reply.
func (w *World) markResidentElimination(p *aiActorProfile, cause, reason string, plan bool) {
	r, e, now := p.resident, p.entity, w.now()
	life := r.livelihood
	life.Reincarnate = &residentReincarnation{Cause: cause, Reason: reason, At: now}
	w.recordAIProfile(p, cause, reason+"，结束本生涯后再投胎")
	w.saveAIActor(e)
	if !plan || w.aiActors.brain == nil {
		return
	}
	stage := life.Generation
	pool := w.residentGiftCandidates(w.residentPetCatalog(), stage)
	candidates := make([]residentSpendCandidate, len(pool))
	for i, offer := range pool {
		candidates[i] = residentSpendCandidate{ID: fmt.Sprintf("pet:%d", offer.template), Kind: "pet", Grade: offer.grade,
			Name: offer.giftEnemy.Name}
	}
	input := struct {
		Observation actorObservation         `json:"observation"`
		Reason      string                   `json:"reason"`
		Candidates  []residentSpendCandidate `json:"giftCandidates"`
	}{w.actorObservation(e), reason, candidates}
	queued := life.Reincarnate
	if w.askResidentModel(e, aiModelPoolShared, aiModelKindBehavior, residentEliminationPrompt, input, func(raw string, ok bool) {
		if life.Reincarnate != queued {
			return
		}
		queued.PlanPending = false
		var d residentReincarnationPlan
		if !ok || DecodeAIObject(raw, &d) != nil {
			return
		}
		queued.LastWords, queued.Plan = strings.TrimSpace(d.LastWords), strings.TrimSpace(d.Plan)
		pick := strings.TrimSpace(fmt.Sprint(d.Choice))
		for i, offer := range pool {
			if candidates[i].ID == pick {
				queued.Gift = offer.template
			}
		}
		w.recordAIProfile(p, "遗言", fmt.Sprintf("%s · 投胎计划：%s", cmp.Or(queued.LastWords, "没有留言"), cmp.Or(queued.Plan, "没有说明")))
	}) {
		queued.PlanPending = true
	}
}

// reviewResidentReincarnation carries out a queued reincarnation once the
// resident's obligations allow. It returns true when the career was replaced.
func (w *World) reviewResidentReincarnation(e *entity) bool {
	life, now := e.aiActor.resident.livelihood, w.now()
	why := life.Reincarnate
	if why == nil || why.PlanPending && now.Sub(why.At) < residentEliminationPlanWait {
		return false
	}
	return w.replaceResidentCareer(e, e.aiActor.resident.netPoints())
}
