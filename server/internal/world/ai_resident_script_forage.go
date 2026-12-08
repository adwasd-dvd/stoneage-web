package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
)

const (
	residentForageSaleReserve = 4 * time.Minute
	residentForagePartialWait = 8 * time.Minute
)

var residentForageScript = activities.Script{
	ID: "native-forage-and-sell", Title: "打猎卖肉补足诊费",
	Purpose:  "去可达的低风险遇敌区攒肉，按原生店铺报价返回出售，补齐诊费和还款储备。",
	Category: "生计", RunMinutes: 20, Code: [][]string{{"forage_budget"}, {"sell_supply"}},
}

func (w *World) residentForageScriptReady(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if w.aiActors.scripts[residentForageScript.ID] == nil || r.livelihood == nil || !r.livelihood.CashWarning ||
		r.script != nil || e.busy() || e.bus != nil || e.aiActor.owner != nil || w.aiActors.activeScriptTrials >= 6 ||
		now.Before(r.nextScriptTrial) || r.lastScript == residentForageScript.ID && now.Before(r.lastScriptUntil) ||
		w.residentCashShortfall(e) < residentCashMaterialShortfall {
		return false
	}
	hp, _ := w.maxHPMP(e)
	return w.residentForageAvailable(e, decisionHP(e.char.HP, hp))
}

func (w *World) stepResidentForageScript(e *entity, run *residentScriptRun, op string) bool {
	r := e.aiActor.resident
	shortfall := w.residentCashShortfall(e)
	if shortfall <= 0 {
		w.finishResidentScript(e, "补给金和还款储备已齐", true)
		return true
	}
	circuit, side := r.circuit, r.doorOffset
	offer := w.residentMeatOffer(e, circuit.marketFloor, false)
	if op == "forage_budget" {
		now := w.now()
		remaining := run.expires.Sub(now)
		proceeds := offer.cashValue(shortfall)
		partial := now.Sub(run.entryAt) >= residentForagePartialWait &&
			proceeds >= max(residentCashMaterialShortfall, (shortfall+2)/3)
		if proceeds > 0 && (proceeds >= shortfall || residentFullBag(e) || partial || remaining <= residentForageSaleReserve) {
			if proceeds < shortfall {
				w.recordAIProfile(e.aiActor, "脚本调整", fmt.Sprintf("先回村卖现有猎物，预计收 %d 石币，补给还缺 %d 石币", proceeds, shortfall))
			}
			run.advance()
			return false
		}
		if proceeds <= 0 && now.Sub(run.entryAt) >= residentForagePartialWait {
			market, _ := w.residentBestTownSale(e)
			source, _, _ := w.residentWorkOffer(e, true)
			if market.cashValue(shortfall) > 0 || source != nil {
				r.intent, r.nextIntent = residentIntent{}, time.Time{}
				w.finishResidentScript(e, "目前没有可卖猎物，重新比较已有货物、原生货运和其他工作", true)
				return true
			}
		}
		if !w.forageResidentMeat(e) {
			w.finishResidentScript(e, "没有可安全采猎的点，重新评估补给", false)
		} else {
			run.stagnant = 0
		}
		return true
	}
	if offer.shop == nil {
		r.intent, r.nextIntent = residentIntent{}, time.Time{}
		w.finishResidentScript(e, fmt.Sprintf("本趟可卖的物资已处理，补给还缺 %d 石币", shortfall), true)
		return true
	}
	e.aiActor.goal = "走回村里的收购商处卖猎物"
	var goal aiWaypoint
	switch e.floor {
	case circuit.homeFloor:
		goal = circuit.leaveHome[side]
	case fishingOutskirts:
		goal = circuit.returnVillage[side]
	case circuit.villageFloor:
		goal = circuit.enterMarket[side]
	case circuit.marketFloor:
		goal = residentCounter(offer.shop)
		if goal.reached(e.x, e.y) {
			if w.sellResidentMeat(e) {
				run.stagnant = 0
			} else {
				w.retryResidentScript(e, "收购商未接受这批物资", "")
			}
			return true
		}
	default:
		w.finishResidentScript(e, "当前位置接不上村内收购路线", false)
		return true
	}
	floor, x, y := e.floor, e.x, e.y
	w.walkAIResident(e, goal)
	if e.floor != floor || e.x != x || e.y != y {
		run.stagnant = 0
	} else if e.aiActor.nextStep.After(w.now()) && !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
		w.retryResidentScript(e, "找不到去收购商的原生路段", "")
	}
	return true
}
