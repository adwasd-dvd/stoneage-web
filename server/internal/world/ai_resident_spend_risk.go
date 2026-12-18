package world

import (
	"fmt"
	"strings"
	"time"
)

// Spend decisions weigh both risks (#608). Spending lowers the balance and
// the rank, but a resident that stays stuck also loses points to the stall
// charge and can end up last in a cull round. The cull rules themselves are
// unchanged; this file only tells the resident where it stands.

const (
	// residentSpendRiskQuarter: the rank trigger covers the lowest quarter
	// (rounded up) of the ranked residents on the line.
	residentSpendRiskQuarter = 4
	// residentSpendRiskStall is the stall charge over the last 24 hours that
	// counts as stuck: three charged hours, so one charge alone never fires.
	// The stall charge must also exceed what was earned in the same hours.
	residentSpendRiskStall = 3 * residentStallPerHour
	// residentScoreHourKeep is how many clock hours of booked points the
	// score book keeps; the 24 h trend sums the current hour and the 23
	// before it.
	residentScoreHourKeep = 24
)

// residentScoreHour is the points booked in one clock hour.
type residentScoreHour struct {
	At     int64   `json:"at"` // start of the hour, Unix seconds
	Earned float64 `json:"e,omitempty"`
	Stall  float64 `json:"s,omitempty"` // lost to the stall charge, positive
	Other  float64 `json:"o,omitempty"` // other losses, positive
}

func (b *residentScoreBook) noteHour(now time.Time, kind string, points float64) {
	if points == 0 {
		return
	}
	at := now.Truncate(time.Hour).Unix()
	if n := len(b.Hours); n == 0 || b.Hours[n-1].At != at {
		b.Hours = append(b.Hours, residentScoreHour{At: at})
	}
	h := &b.Hours[len(b.Hours)-1]
	switch {
	case points > 0:
		h.Earned += points
	case kind == scoreStall:
		h.Stall -= points
	default:
		h.Other -= points
	}
	cutoff := at - int64(residentScoreHourKeep-1)*3600
	drop := 0
	for drop < len(b.Hours) && b.Hours[drop].At < cutoff {
		drop++
	}
	b.Hours = b.Hours[drop:]
}

// residentScoreTrend sums the current clock hour and the 23 before it.
type residentScoreTrend struct {
	Earned float64 `json:"earned24h"`
	Stall  float64 `json:"stallLost24h"`
	Other  float64 `json:"otherLost24h"`
}

func (b *residentScoreBook) trend(now time.Time) residentScoreTrend {
	var t residentScoreTrend
	if b == nil {
		return t
	}
	cutoff := now.Truncate(time.Hour).Unix() - int64(residentScoreHourKeep-1)*3600
	for _, h := range b.Hours {
		if h.At >= cutoff {
			t.Earned += h.Earned
			t.Stall += h.Stall
			t.Other += h.Other
		}
	}
	return t
}

// netStalled: the stall charge reached the threshold and outweighed the
// points earned in the same 24 hours.
func (t residentScoreTrend) netStalled() bool {
	return t.Stall >= residentSpendRiskStall && t.Stall > t.Earned
}

// residentSpendRisk is the two-sided risk the spend prompt shows. It holds
// counts and points only, never another resident's name.
type residentSpendRisk struct {
	Rank       int     `json:"rank"` // 1 is the top
	Ranked     int     `json:"rankedResidents"`
	AboveLast  float64 `json:"pointsAboveLast"`
	Bottom     bool    `json:"inBottomQuarter"`
	CullOn     bool    `json:"cullRoundsOn"`
	CullRounds int     `json:"cullRoundsPerDay,omitempty"`
	NextCull   int     `json:"minutesToNextCullRound,omitempty"`
	// BottomCull: the next round's last-place cull can include this resident.
	BottomCull bool `json:"bottomCullCoversYou"`
	// CullPool counts the residents the next round ranks for last place;
	// AbovePoolLast is the gap to the lowest of them, when you are one.
	CullPool      int  `json:"lastPlaceCandidates"`
	LastPlaceCull bool `json:"lastPlaceCullNextRound"`
	// CullWarmup: the next round is within the first day of score v2, when
	// no last-place cull runs whatever the pool size.
	CullWarmup    bool    `json:"lastPlaceCullWarmup,omitempty"`
	AbovePoolLast float64 `json:"pointsAboveLastCandidate,omitempty"`
	residentScoreTrend
	Life     int    `json:"life"` // 1 is the first life
	Rebirths int    `json:"reincarnations"`
	NextGift string `json:"nextLifeGift,omitempty"`
	// Trigger: bottom quarter and net stall losses (#608).
	Trigger bool `json:"-"`
}

// residentRanked reports whether a profile counts in the line's ranking:
// in the world with a started life that is not already ending.
func residentRanked(p *aiActorProfile) bool {
	r := p.resident
	return r != nil && p.entity != nil && r.livelihood != nil && !r.livelihood.Started.IsZero() && r.livelihood.Reincarnate == nil
}

func (w *World) residentSpendRisk(e *entity) residentSpendRisk {
	p, now := e.aiActor, w.now()
	r := p.resident
	roster := w.aiActors
	net := r.netPoints()
	risk := residentSpendRisk{Life: 1}
	lowest, below, above, tied := net, 0, 0, 0
	for _, other := range roster.profiles {
		if other == p || !residentRanked(other) {
			continue
		}
		v := other.resident.netPoints()
		lowest = min(lowest, v)
		switch {
		case v < net:
			below++
		case v > net:
			above++
		default:
			tied++
		}
	}
	if residentRanked(p) {
		// Ties share the better place; a tie at the bottom is in the bottom.
		risk.Ranked = below + above + tied + 1
		risk.Rank, risk.AboveLast = above+1, net-lowest
		quarter := (risk.Ranked + residentSpendRiskQuarter - 1) / residentSpendRiskQuarter
		risk.Bottom = risk.Ranked >= residentEliminationMinPool && below < quarter
	}
	if life := r.livelihood; life != nil {
		risk.Life = max(1, life.Generation)
	}
	risk.Rebirths = risk.Life - 1
	if rung := residentGiftRungFor(w.residentPetCatalog().gifts, risk.Life+1); rung != nil {
		var parts []string
		for _, draw := range rung.Draws {
			parts = append(parts, fmt.Sprintf("%s 共 %d 只", strings.Join(draw.Grades, "/"), draw.Count))
		}
		risk.NextGift = "下一世从 " + strings.Join(parts, " + ") + " 候选中挑 1 只"
	}
	if roster.eliminationEnabled {
		risk.CullOn = true
		risk.CullRounds = len(residentEliminationHours)
		if n := len(roster.eliminationHours); n > 0 {
			risk.CullRounds = n
		}
		next := roster.residentNextEliminationSlot(now)
		risk.NextCull = int(next.Sub(now).Minutes())
		since := roster.elimination.ScoreSince
		waiting := roster.scoreV2 && !since.IsZero() && next.Sub(since) < residentEliminationMinLife
		// The same candidate set the round itself ranks (#608 review).
		pool, lowestPool := 0, net
		for _, other := range roster.profiles {
			if residentBottomCullCandidate(other, next) {
				pool++
				lowestPool = min(lowestPool, other.resident.netPoints())
			}
		}
		risk.CullPool = pool
		risk.CullWarmup = waiting
		risk.LastPlaceCull = !waiting && pool >= residentEliminationMinPool
		if residentBottomCullCandidate(p, next) {
			risk.BottomCull = !waiting && pool >= residentEliminationMinPool
			risk.AbovePoolLast = net - lowestPool
		}
	}
	risk.residentScoreTrend = r.ledger.Score.trend(now)
	risk.Trigger = risk.Bottom && risk.netStalled()
	return risk
}

func (risk residentSpendRisk) text() string {
	return fmt.Sprintf("排名靠后（第 %d／%d 名），最近 24 小时卡住扣 %.0f 分、得分 %.0f", risk.Rank, risk.Ranked, risk.Stall, risk.Earned)
}

// residentNextEliminationSlot is the first scheduled round after now.
func (roster *aiActorRoster) residentNextEliminationSlot(now time.Time) time.Time {
	slot := roster.residentEliminationSlot(now)
	for step := time.Hour; step <= 49*time.Hour; step += time.Hour {
		if next := roster.residentEliminationSlot(slot.Add(step)); next.After(slot) {
			return next
		}
	}
	return slot.Add(24 * time.Hour)
}

// residentSpendBudgetFor is the spending budget now. The rank trigger
// loosens the disposition's cap by one step: cautious 5% to 10%, normal 10%
// to 20%; bold already spends the whole positive balance.
func (w *World) residentSpendBudgetFor(e *entity, risk residentSpendRisk) (float64, string) {
	budget, temper := w.residentSpendBudgetBase(e, risk)
	return w.residentSpendFloor(e, budget, temper)
}

func (w *World) residentSpendBudgetBase(e *entity, risk residentSpendRisk) (float64, string) {
	r := e.aiActor.resident
	net := r.netPoints()
	budget, temper := residentSpendBudget(r.disposition, net)
	if !risk.Trigger || net <= 0 {
		return budget, temper
	}
	switch {
	case r.disposition.Risk <= 1:
		return net * .10, temper + "（排名靠后，放宽一档）"
	case r.disposition.Risk == 2:
		return net * .20, temper + "（排名靠后，放宽一档）"
	}
	return budget, temper
}

// residentSpendFloorShare: the floor applies only while the cheapest pet
// costs at most this share of the net score (owner, #531 option C).
const residentSpendFloorShare = 5

// residentSpendFloor raises a budget below the cheapest pet price to that
// price, so a cautious resident can still afford the lowest tier. It needs a
// net score of at least five times the price, so one floor purchase spends
// at most a fifth of the score and cannot make it negative.
func (w *World) residentSpendFloor(e *entity, budget float64, temper string) (float64, string) {
	floor := float64(w.residentPetCatalog().cheapestPet)
	if floor <= 0 || budget >= floor || e.aiActor.resident.netPoints() < floor*residentSpendFloorShare {
		return budget, temper
	}
	return floor, temper + fmt.Sprintf("（保底 %.0f 分）", floor)
}

// Trigger kinds of the spend funnel; a fixed set.
const (
	spendTriggerNoPet = iota
	spendTriggerWeakPet
	spendTriggerStall
	spendTriggerSurplus
	spendTriggerMountFood
	spendTriggerNone = -1
)

// residentSpendShortfall is what a rule fallback may fix directly: "pet"
// for a missing or lagging battle pet, "training" for stalled earning.
func (w *World) residentSpendShortfall(e *entity, kind int, risk residentSpendRisk) string {
	switch {
	case kind == spendTriggerNoPet || kind == spendTriggerWeakPet:
		return "pet"
	case kind == spendTriggerStall || risk.Trigger:
		return "training"
	}
	return ""
}

// residentSpendFix picks the first candidate that directly fixes the
// shortfall: a pet for a pet shortfall, an experience item for training.
func residentSpendFix(offers []*residentExchangeOffer, shortfall string) *residentExchangeOffer {
	for _, offer := range offers {
		switch {
		case shortfall == "pet" && offer.kind == "pet":
			return offer
		case shortfall == "training" && offer.item != nil:
			if power, _ := residentExperienceItem(offer.item); power > 0 {
				return offer
			}
		}
	}
	return nil
}

// ResidentSpendFunnel counts spend decisions for the dashboard (#608).
// Every key is a fixed field; nothing names a resident or quotes a reply.
type ResidentSpendFunnel struct {
	Considered       ResidentSpendTriggers `json:"considered"`
	ConsideredByLife ResidentSpendLives    `json:"considered_by_life"`
	NoCandidates     uint64                `json:"no_candidates"`
	NoCandidatesPet  ResidentSpendBlocks   `json:"no_candidates_pet"`  // #531: what stopped the nearest pet offer
	NoCandidatesItem ResidentSpendBlocks   `json:"no_candidates_item"` // #531: what stopped the nearest item offer
	AskedModel       uint64                `json:"asked_model"`
	ReservedCalls    uint64                `json:"reserved_calls"` // asks that used the reserved call
	ModelBusy        uint64                `json:"model_busy"`     // the model was configured but no call was free
	ModelChose       uint64                `json:"model_chose"`
	ModelNone        ResidentSpendNone     `json:"model_none"`
	ModelInvalid     uint64                `json:"model_invalid"` // no usable reply; the rule decided
	Fallback         uint64                `json:"fallback"`      // rule decisions, with or without a model
	FallbackNone     uint64                `json:"fallback_none"` // the rule found no direct fix
	CommitBlocked    uint64                `json:"commit_blocked"`
	RoomQueued       uint64                `json:"room_queued"`     // #531 option A: went to store a pet first
	RoomStored       uint64                `json:"room_stored"`     // a pet was stored to make room
	RoomDropped      uint64                `json:"room_dropped"`    // gave up making room
	FloorRaised      uint64                `json:"floor_raised"`    // #531 option C: checks where the floor raised the budget
	FloorExchanged   uint64                `json:"floor_exchanged"` // exchanges only the floor made affordable
	Exchanged        uint64                `json:"exchanged"`
	ExchangedByLife  ResidentSpendLives    `json:"exchanged_by_life"`
}

// ResidentSpendTriggers: Total counts every check where a trigger held.
// RankRisk can overlap one of the four base kinds.
type ResidentSpendTriggers struct {
	Total     uint64 `json:"total"`
	NoPet     uint64 `json:"no_pet"`
	WeakPet   uint64 `json:"weak_pet"`
	Stall     uint64 `json:"stall"`
	Surplus   uint64 `json:"surplus"`
	MountFood uint64 `json:"mount_food"`
	RankRisk  uint64 `json:"rank_risk"`
}

// ResidentSpendLives groups by life as the gift ladder does.
type ResidentSpendLives struct {
	Life1      uint64 `json:"life_1"`
	Life2      uint64 `json:"life_2"`
	Life3To10  uint64 `json:"life_3_10"`
	Life11Plus uint64 `json:"life_11_plus"`
}

func (l *ResidentSpendLives) add(life int) {
	switch {
	case life <= 1:
		l.Life1++
	case life == 2:
		l.Life2++
	case life <= 10:
		l.Life3To10++
	default:
		l.Life11Plus++
	}
}

// ResidentSpendBlocks splits checks that found no open offer by the first
// failed check of the offer that got furthest (#531). None counts checks
// where the catalog had no offer of that kind.
type ResidentSpendBlocks struct {
	PetsFull uint64 `json:"pets_full"`
	BagFull  uint64 `json:"bag_full"`
	Budget   uint64 `json:"budget"`
	Cooldown uint64 `json:"cooldown"`
	LifeCap  uint64 `json:"life_cap"`
	Taken    uint64 `json:"taken"`
	Unusable uint64 `json:"unusable"`
	Other    uint64 `json:"other"`
	None     uint64 `json:"none"`
}

func (b *ResidentSpendBlocks) add(code int) {
	switch code {
	case spendBlockPetsFull:
		b.PetsFull++
	case spendBlockBagFull:
		b.BagFull++
	case spendBlockBudget:
		b.Budget++
	case spendBlockCooldown:
		b.Cooldown++
	case spendBlockLifeCap:
		b.LifeCap++
	case spendBlockTaken:
		b.Taken++
	case spendBlockUnusable:
		b.Unusable++
	case spendBlockNone:
		b.None++
	default:
		b.Other++
	}
}

// ResidentSpendNone groups the model's "none" answers by its noneReason code.
type ResidentSpendNone struct {
	RankRisk  uint64 `json:"rank_risk"`
	NotNeeded uint64 `json:"not_needed"`
	Save      uint64 `json:"save"`
	NoFit     uint64 `json:"no_fit"`
	Other     uint64 `json:"other"`
}

func (n *ResidentSpendNone) add(code string) {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "rank_risk":
		n.RankRisk++
	case "not_needed":
		n.NotNeeded++
	case "save":
		n.Save++
	case "no_fit":
		n.NoFit++
	default:
		n.Other++
	}
}

func (f *ResidentSpendFunnel) consider(kind int, risk residentSpendRisk) {
	f.Considered.Total++
	switch kind {
	case spendTriggerNoPet:
		f.Considered.NoPet++
	case spendTriggerWeakPet:
		f.Considered.WeakPet++
	case spendTriggerStall:
		f.Considered.Stall++
	case spendTriggerSurplus:
		f.Considered.Surplus++
	case spendTriggerMountFood:
		f.Considered.MountFood++
	}
	if risk.Trigger {
		f.Considered.RankRisk++
	}
	f.ConsideredByLife.add(risk.Life)
}

// askResidentSpendModel asks on the exchange share of the model budget
// (#608). It reports whether the call started and whether it used one of the
// exchange-reserved calls rather than a shared one.
func (w *World) askResidentSpendModel(e *entity, instructions string, input any, deliver func(string, bool)) (bool, bool) {
	brain := w.aiActors.brain
	reserved := brain != nil && aiModelWindowOpen(brain.exchangeCalls[:], w.now())
	started := w.askResidentModel(e, aiModelPoolExchange, aiModelKindExchange, instructions, input, deliver)
	return started, started && reserved
}

// residentSpendPrompt states the cull rules as they apply on this line now:
// no rounds when culls are off, and no last-place cull when the next round
// has too few candidates (#608 review).
func residentSpendPrompt(risk residentSpendRisk) string {
	cull := "这条线目前没有定时淘汰。"
	switch {
	case risk.CullOn && risk.LastPlaceCull:
		cull = fmt.Sprintf("每天 %d 轮定时淘汰：净分为负满 2 小时的居民结束本生涯，投胎成新角色；下一轮还会淘汰末位候选中分数最低的 1 名居民。不花分而继续卡住，每小时会被扣卡住分，可能掉到末位被淘汰。", risk.CullRounds)
	case risk.CullOn:
		why := "下一轮末位候选不到 8 人"
		if risk.CullWarmup {
			why = "新计分规则启用还不满一天"
		}
		cull = fmt.Sprintf("每天 %d 轮定时淘汰：净分为负满 2 小时的居民结束本生涯，投胎成新角色；", risk.CullRounds) + why + "，下一轮不做末位淘汰。不花分而继续卡住，每小时会被扣卡住分，可能变成负分。"
	}
	return "你是石器村庄的居民，正在考虑用行为分在服务器柜台兑换宠物、宠物盒或道具。" + cull +
		"两边都有风险：花分会马上降低净分和排名；不花分而继续卡住也会掉分。risk 是你的处境：排名、比末位高多少分、离下一轮淘汰还有几分钟、下一轮是否做末位淘汰以及是否算上你、最近 24 小时的得分和卡住扣分、其他扣分，以及你是第几世、下一世投胎能挑的礼物宠物。trigger 是这次考虑的原因，budget 是允许花的上限，candidates 是现在能换、而且你会用的条目，use 说明道具怎么用。权衡：换来的东西能不能让你重新加分、离开末位；花掉之后离末位还有多远，会不会变成负分。下一世礼物更好时，可以多冒一点险。输出 JSON 对象：choice 为候选的 id，或 \"none\" 表示这次不换；不换时 noneReason 取 rank_risk（怕掉排名或变负分）、not_needed（现在不缺）、save（留分以后用）、no_fit（候选都不合适）、other 之一；reason 用一句简短中文说明。"
}
