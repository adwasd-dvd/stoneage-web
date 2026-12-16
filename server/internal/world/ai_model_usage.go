package world

import (
	"maps"
	"slices"
	"time"
)

// Resident model budget (#608): twelve calls per window across all lines.
// Eight are shared; the stall/decision point and the exchange decisions each
// keep two of their own, so routine planning cannot take them. A reserved
// caller uses its own calls first and then competes for the shared ones.
const (
	aiModelSharedCalls   = 8
	aiModelReservedCalls = 2
)

type aiModelPool int

const (
	aiModelPoolShared   aiModelPool = iota
	aiModelPoolStall                // stall reviews and the training decision point (#523)
	aiModelPoolExchange             // exchange spend and gift decisions (#608, #616)
)

// Model usage kinds reported in ResidentWorldStatus.ModelUsage.
const (
	aiModelKindPlanning      = "planning"
	aiModelKindStall         = "stall"
	aiModelKindDecision      = "decision"
	aiModelKindLedgerPlanner = "ledger_planner"
	aiModelKindExchange      = "exchange"
	aiModelKindBehavior      = "behavior"
	aiModelKindChat          = "chat"
	aiModelKindDialogue      = "dialogue"
)

func aiModelWindowOpen(ring []time.Time, now time.Time) bool {
	return ring[0].IsZero() || !now.Before(ring[0].Add(aiModelWindow))
}

func (b *AIActorBrain) modelRing(pool aiModelPool) []time.Time {
	switch pool {
	case aiModelPoolStall:
		return b.stallCalls[:]
	case aiModelPoolExchange:
		return b.exchangeCalls[:]
	}
	return b.planningCalls[:]
}

// modelBudgetFull reports that the pool's own calls and the shared calls are
// used up, and when the oldest shared call leaves the window.
func (b *AIActorBrain) modelBudgetFull(now time.Time, pool aiModelPool) (time.Time, bool) {
	if pool != aiModelPoolShared && aiModelWindowOpen(b.modelRing(pool), now) {
		return time.Time{}, false
	}
	return b.planningCalls[0], !aiModelWindowOpen(b.planningCalls[:], now)
}

// spendModelBudget records a call after modelBudgetFull allowed it.
func (b *AIActorBrain) spendModelBudget(now time.Time, pool aiModelPool) {
	ring := b.modelRing(pool)
	if !aiModelWindowOpen(ring, now) {
		ring = b.planningCalls[:]
	}
	copy(ring, ring[1:])
	ring[len(ring)-1] = now
}

// ResidentModelUsage counts model calls and provider-reported tokens.
type ResidentModelUsage struct {
	Calls        uint64 `json:"calls"`
	Metered      uint64 `json:"metered_calls"`
	InputTokens  uint64 `json:"input_tokens"` // includes CachedTokens
	CachedTokens uint64 `json:"cached_input_tokens"`
	OutputTokens uint64 `json:"output_tokens"`
}

// gpt-6-luna list prices in US dollars per million tokens (#608). Residents
// run on a subscription; the estimate only tracks usage against the budget.
const (
	aiModelInputUSDPerM       = 0.10
	aiModelCachedInputUSDPerM = 0.01
	aiModelOutputUSDPerM      = 0.50
	// aiModelMonthlyAlertUSD flags a projected month above the approved budget.
	aiModelMonthlyAlertUSD = 40.0
	aiModelSpikeFactor     = 2.0
	aiModelCostDays        = 7
)

func (v ResidentModelUsage) costUSD() float64 {
	cached := min(v.CachedTokens, v.InputTokens)
	return (float64(v.InputTokens-cached)*aiModelInputUSDPerM + float64(cached)*aiModelCachedInputUSDPerM +
		float64(v.OutputTokens)*aiModelOutputUSDPerM) / 1e6
}

func aiModelUsageCost(m map[string]ResidentModelUsage) float64 {
	cost := 0.0
	for _, v := range m {
		cost += v.costUSD()
	}
	return cost
}

// ResidentModelUsageStatus holds per-kind totals since start and for the
// current UTC day, with a cost estimate from metered tokens only. The daily
// history is kept in memory and restarts with the server.
type ResidentModelUsageStatus struct {
	Day   string                        `json:"day"`
	Total map[string]ResidentModelUsage `json:"total"`
	Today map[string]ResidentModelUsage `json:"today"`

	CostTodayUSD float64 `json:"cost_today_usd"`
	// CostAvgUSD averages up to seven previous UTC days seen by this process.
	CostAvgUSD        float64 `json:"cost_7day_avg_usd"`
	CostAvgDays       int     `json:"cost_avg_days"`
	ProjectedMonthUSD float64 `json:"projected_month_usd"`
	// UsageSpike: today above twice the average, or a projected month above
	// aiModelMonthlyAlertUSD.
	UsageSpike bool `json:"usage_spike"`
}

type aiModelUsage struct {
	day          string
	total, today map[string]ResidentModelUsage
	pastCosts    []float64 // previous UTC days, oldest first, at most aiModelCostDays
}

func aiModelUsageDay(now time.Time) string { return now.UTC().Format(time.DateOnly) }

func (u *aiModelUsage) add(now time.Time, kind string, f func(*ResidentModelUsage)) {
	if day := aiModelUsageDay(now); day != u.day {
		if u.day != "" {
			u.pastCosts = append(u.pastCosts, aiModelUsageCost(u.today))
			u.pastCosts = u.pastCosts[max(0, len(u.pastCosts)-aiModelCostDays):]
		}
		u.day, u.today = day, nil
	}
	if u.total == nil {
		u.total = map[string]ResidentModelUsage{}
	}
	if u.today == nil {
		u.today = map[string]ResidentModelUsage{}
	}
	for _, m := range []map[string]ResidentModelUsage{u.total, u.today} {
		v := m[kind]
		f(&v)
		m[kind] = v
	}
}

func (u *aiModelUsage) call(now time.Time, kind string) {
	u.add(now, kind, func(v *ResidentModelUsage) { v.Calls++ })
}

func (u *aiModelUsage) tokens(now time.Time, kind string, usage *DialogueTokenUsage) {
	if usage == nil || !usage.Reported {
		return
	}
	u.add(now, kind, func(v *ResidentModelUsage) {
		v.Metered++
		v.InputTokens += usage.Input
		v.CachedTokens += min(usage.Cached, usage.Input)
		v.OutputTokens += usage.Output
	})
}

func (u *aiModelUsage) snapshot(now time.Time) ResidentModelUsageStatus {
	s := ResidentModelUsageStatus{Day: aiModelUsageDay(now), Total: maps.Clone(u.total), Today: map[string]ResidentModelUsage{}}
	if s.Total == nil {
		s.Total = map[string]ResidentModelUsage{}
	}
	past := u.pastCosts
	if u.day == s.Day {
		s.Today = maps.Clone(u.today)
		if s.Today == nil {
			s.Today = map[string]ResidentModelUsage{}
		}
	} else if u.day != "" { // no call yet today: yesterday is history
		past = append(slices.Clone(past), aiModelUsageCost(u.today))
		past = past[max(0, len(past)-aiModelCostDays):]
	}
	s.CostTodayUSD = aiModelUsageCost(s.Today)
	for _, c := range past {
		s.CostAvgUSD += c
	}
	if s.CostAvgDays = len(past); s.CostAvgDays > 0 {
		s.CostAvgUSD /= float64(s.CostAvgDays)
	}
	// Daily rate: the average when there is history, else today so far
	// scaled to a full day (at least one hour elapsed, to damp early noise).
	rate := s.CostAvgUSD
	if s.CostAvgDays == 0 {
		day, _ := time.Parse(time.DateOnly, s.Day)
		elapsed := max(now.UTC().Sub(day), time.Hour)
		rate = s.CostTodayUSD * float64(24*time.Hour) / float64(elapsed)
	}
	s.ProjectedMonthUSD = rate * 30
	s.UsageSpike = (s.CostAvgDays > 0 && s.CostTodayUSD > aiModelSpikeFactor*s.CostAvgUSD) ||
		s.ProjectedMonthUSD > aiModelMonthlyAlertUSD
	return s
}
