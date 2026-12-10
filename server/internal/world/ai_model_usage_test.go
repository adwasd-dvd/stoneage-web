package world

import (
	"math"
	"testing"
	"time"
)

func TestResidentModelUsageCostAndSpike(t *testing.T) {
	var u aiModelUsage
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	// 1M input (half cached) + 0.1M output a day: 0.05 + 0.005 + 0.05 = $0.105.
	daily := &DialogueTokenUsage{Input: 1_000_000, Cached: 500_000, Output: 100_000, Reported: true}
	for d := range 3 {
		u.tokens(start.AddDate(0, 0, d), aiModelKindPlanning, daily)
	}
	s := u.snapshot(start.AddDate(0, 0, 2))
	if math.Abs(s.CostTodayUSD-0.105) > 1e-9 || s.CostAvgDays != 2 || math.Abs(s.CostAvgUSD-0.105) > 1e-9 ||
		math.Abs(s.ProjectedMonthUSD-3.15) > 1e-9 || s.UsageSpike {
		t.Fatalf("steady usage = %+v", s)
	}
	if got := s.Today[aiModelKindPlanning].CachedTokens; got != 500_000 {
		t.Fatalf("cached tokens = %d", got)
	}
	// Two more days' worth today: more than twice the average.
	u.tokens(start.AddDate(0, 0, 2), aiModelKindStall, daily)
	u.tokens(start.AddDate(0, 0, 2), aiModelKindStall, daily)
	if s := u.snapshot(start.AddDate(0, 0, 2)); !s.UsageSpike {
		t.Fatalf("triple usage should flag a spike: %+v", s)
	}
	// Without history, a projected month above $40 flags too.
	var fresh aiModelUsage
	fresh.tokens(start, aiModelKindPlanning, &DialogueTokenUsage{Output: 3_000_000, Reported: true}) // $1.50 by noon
	if s := fresh.snapshot(start); s.CostAvgDays != 0 || math.Abs(s.ProjectedMonthUSD-90) > 1e-9 || !s.UsageSpike {
		t.Fatalf("projected month = %+v", s)
	}
	// Seven days of history at most.
	for d := range 10 {
		u.call(start.AddDate(0, 0, 3+d), aiModelKindChat)
	}
	if len(u.pastCosts) != aiModelCostDays {
		t.Fatalf("history = %d days", len(u.pastCosts))
	}
}
