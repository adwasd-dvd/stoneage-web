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

// #608 after #616: the exchange and decision reserves are independent, and
// each falls back to the shared calls once its own are used.
func TestResidentModelReservesAreIndependent(t *testing.T) {
	b := &AIActorBrain{}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for range aiModelReservedCalls {
		b.spendModelBudget(now, aiModelPoolExchange)
	}
	if !aiModelWindowOpen(b.planningCalls[:], now) || aiModelWindowOpen(b.exchangeCalls[:], now) {
		t.Fatal("the exchange calls should come from its own reserve")
	}
	if _, full := b.modelBudgetFull(now, aiModelPoolStall); full || !aiModelWindowOpen(b.stallCalls[:], now) {
		t.Fatal("a used exchange reserve must not block the decision reserve")
	}
	for range aiModelReservedCalls {
		b.spendModelBudget(now, aiModelPoolStall)
	}
	// Both reserves used: each falls back to the shared calls.
	for i, pool := range []aiModelPool{aiModelPoolExchange, aiModelPoolStall} {
		if _, full := b.modelBudgetFull(now, pool); full {
			t.Fatalf("pool %d should fall back to the shared calls", pool)
		}
		b.spendModelBudget(now, pool)
		used := 0
		for _, at := range b.planningCalls {
			if !at.IsZero() {
				used++
			}
		}
		if used != i+1 {
			t.Fatalf("pool %d fallback took %d shared calls in total, want %d", pool, used, i+1)
		}
	}
	for range aiModelSharedCalls - 2 {
		b.spendModelBudget(now, aiModelPoolShared)
	}
	for _, pool := range []aiModelPool{aiModelPoolShared, aiModelPoolExchange, aiModelPoolStall} {
		if _, full := b.modelBudgetFull(now, pool); !full {
			t.Fatalf("pool %d should be full with all twelve calls used", pool)
		}
	}
}
