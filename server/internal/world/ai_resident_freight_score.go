package world

import (
	"fmt"
	"time"
)

const residentDefaultFreightRoadSeconds = 15 * 60

// Record the cargo deposit at purchase and accumulate actual receipts until
// the last unit is sold. Saves keep the same cost basis through a restart.
type residentFreightAccount struct {
	Cargo   int   `json:"cargo,omitempty"`
	Units   int   `json:"units,omitempty"`
	Deposit int   `json:"deposit,omitempty"`
	Revenue int   `json:"revenue,omitempty"`
	Travel  int   `json:"travel,omitempty"`
	Started int64 `json:"started,omitempty"`
	// The destination clerk can offer a paid return load after outbound delivery.
	ReturnClerk    int  `json:"returnClerk,omitempty"`
	ShuttleLegs    int  `json:"shuttleLegs,omitempty"`
	StartFlight    bool `json:"startFlight,omitempty"`
	LongRoute      bool `json:"jiajiaRoute,omitempty"`
	LongRouteUnits int  `json:"jiajiaUnits,omitempty"`
}

func (w *World) recordResidentCargoSale(e *entity, item, revenue int) {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	account := &e.aiActor.resident.freightAccount
	if account.Cargo != 0 && account.Cargo == item {
		account.Revenue += revenue
	}
}

func residentFreightPoints(net, reserve int) int {
	if net == 0 {
		return 0
	}
	step := max(200, 4*reserve)
	points := min(6, 1+abs(net)/step)
	if net < 0 {
		return -points
	}
	return points
}

func (w *World) settleResidentFreightAccount(e *entity) {
	r := e.aiActor.resident
	if r == nil {
		return
	}
	account := r.freightAccount
	if account.Cargo == 0 || w.countItem(e, account.Cargo) != 0 {
		return
	}
	r.freightAccount = residentFreightAccount{
		ReturnClerk: account.ReturnClerk, ShuttleLegs: account.ShuttleLegs, StartFlight: account.StartFlight, LongRoute: account.LongRoute,
		LongRouteUnits: account.LongRouteUnits,
	}
	net := account.Revenue - account.Deposit - account.Travel
	if run := r.script; run != nil && residentFreightProgram(run.entryID) {
		result := net
		if run.entryID == residentJiajiaFreightScript.ID && run.freightResult != nil {
			result += *run.freightResult
		}
		run.freightResult = &result
	}
	// A return load can settle long after the freight script timed out.
	// Carry only this paid delivery across the depot exit, in memory.
	if net > 0 && !account.LongRoute && account.Cargo == fishingFreight.cargo && e.floor == fishingFreight.floor &&
		account.ReturnClerk == 0 && account.ShuttleLegs == 0 && r.intent.Goal == "freight" {
		if b := w.residentFareBlock(e); b != nil && b.earnQuest == "hero-island-entry" && b.modelFare == nil &&
			b.Filler != nil && b.Filler == residentSelectedBid(r.intent).freightFiller && b.Filler.Frame.Resumable &&
			e.char.Gold > b.Filler.startGold && !w.now().Before(b.RetryAfter) {
			b.freightSale = &residentFareBatch{freight: r.intent.Ranking, goal: r.earnGoal, balance: e.char.Gold}
		}
	}
	points := residentFreightPoints(net, w.residentCashReserve(e))
	now := w.now()
	elapsed := 0
	if account.Started != 0 {
		elapsed = int(now.Sub(time.Unix(0, account.Started)).Seconds())
	}
	// A short local delivery is evidence for the next village retry,
	// not a permanent change to flight pricing or the saved road average.
	if !account.LongRoute && (account.Cargo == fishingFreight.cargo || account.Cargo == samugirFreight.cargo) {
		r.recentFreightAt, r.recentFreightLeg = time.Time{}, 0
		if account.Travel == 0 && net > 0 && elapsed > 0 && elapsed < 8*60 {
			r.recentFreightAt, r.recentFreightLeg = now, time.Duration(elapsed)*time.Second
		}
	}
	if account.Travel == 0 && net > 0 && elapsed >= 8*60 && elapsed <= 35*60 {
		if r.freightRoadSeconds == 0 {
			r.freightRoadSeconds = elapsed
		} else {
			r.freightRoadSeconds = (3*r.freightRoadSeconds + elapsed) / 4
		}
	}
	state := aiActorSave{Contributions: r.contributions}
	points = state.settleContribution("运货", fmt.Sprintf("%d:%d", account.Cargo, account.Started), points, now)
	r.contributions = state.Contributions
	r.tradeMerit.Points += points
	switch {
	case net > 0:
		w.scoreResident(e, residentScoreEvent{Kind: scoreFreight, Points: 10})
	case account.Revenue == 0 && account.Deposit > 0:
		// The cargo left the bag without any payment: lost or abandoned.
		w.scoreResident(e, residentScoreEvent{Kind: scoreNoShow, Points: -30})
	case net < 0:
		w.scoreResident(e, residentScoreEvent{Kind: scoreFreight, Points: -5})
	}
	text := fmt.Sprintf("收款 %d、保证金 %d、交通成本 %d，净收益 %+d 石币",
		account.Revenue, account.Deposit, account.Travel, net)
	if elapsed > 0 {
		text += fmt.Sprintf(" · 耗时 %.1f 分钟", float64(elapsed)/60)
	}
	w.recordAIProfile(e.aiActor, "货运结算", fmt.Sprintf("%s · 行为分 %+d", text, points))
}

func (w *World) residentFreightOpportunity(e *entity, state residentDecisionState) (float64, string) {
	source, target, backhaul := w.residentWorkOffer(e, true)
	if source == nil {
		return 0, ""
	}
	clerk := w.freightClerk(source)
	_, count := w.residentFreightOffer(e, clerk, target)
	_, _, margin := w.residentFreightQuote(clerk, target)
	profit := count * margin
	seconds := residentFreightRoadSeconds(e.aiActor.resident)
	units := fmt.Sprintf("%d 件", count)
	if cost, ok := w.residentFreightFeatherCost(e, target); ok && residentFreightFlightPays(profit, cost, seconds) {
		profit -= cost
		seconds = residentFreightFlightSeconds
	}
	if !backhaul {
		if plan, _, _ := w.residentFreightShuttlePlan(e, source, target); plan.legs > 0 {
			profit, seconds = plan.net, plan.legs*residentFreightFlightSeconds
			units = fmt.Sprintf("连飞 %d 趟，每趟 %d 件", plan.legs, plan.units)
		}
	}
	return w.residentFreightQuoteValue(e, state, profit, seconds, units, backhaul)
}

func (w *World) residentFreightQuoteValue(e *entity, state residentDecisionState, profit, seconds int, units string, backhaul bool) (float64, string) {
	minutes := float64(seconds) / 60
	goldPerMinute := float64(profit) / minutes
	used, total := 0, 0
	cutoff := w.now().Add(-time.Hour)
	for _, receipt := range e.aiActor.resident.contributions {
		if receipt.Points > 0 && receipt.At.After(cutoff) {
			total += receipt.Points
			if receipt.Kind == "运货" {
				used += receipt.Points
			}
		}
	}
	points := min(residentFreightPoints(profit, state.Reserve), residentContributionHeadroom(used, total))
	// Cash can fund later actions. Its marginal value falls as the
	// resident's spendable balance grows. It is not paid out as points.
	cashUnit := float64(max(250, 4*state.Reserve, state.Spendable/4))
	cashValue := min(24, 2.5*float64(profit)/cashUnit)
	reason := fmt.Sprintf("长毛象货运：%s · 预计 %.0f 石币/分（净赚 %d，用时约 %.0f 分钟）· 按当前额度预计 +%d 行为分，补给资金折合 %.1f 决策分",
		units, goldPerMinute, profit, minutes, points, cashValue)
	if !backhaul {
		reason += " · 交货后在对村另核算返程载货"
	}
	return (float64(points) + cashValue) / minutes, reason
}

const residentFreightFlightSeconds = 2 * 60

func residentFreightRoadSeconds(r *aiResident) int {
	if r.freightRoadSeconds > 0 {
		return r.freightRoadSeconds
	}
	return residentDefaultFreightRoadSeconds
}

func residentFreightFlightPays(margin, fee, roadSeconds int) bool {
	return margin > fee && (roadSeconds == 0 || (margin-fee)*roadSeconds > margin*residentFreightFlightSeconds)
}
