package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
)

const residentFreightPickupWindow = 4 * time.Minute

var residentFreightScript = activities.Script{
	ID: "native-village-freight", Title: "渔村—萨村双向货运",
	Purpose:  "留足补给金，向长毛象快递缴保证金揽货，沿原生路线交货，按实际收款结算。",
	Category: "生计", RunMinutes: 20, Code: [][]string{{"settle_freight"}},
}

func (w *World) residentFreightScriptReady(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if !w.aiActors.residentRescue || w.aiActors.scripts[residentFreightScript.ID] == nil ||
		r.script != nil || r.credit.FreightStake > 0 || r.freightAccount.Cargo != 0 || residentHasFreight(e) ||
		e.busy() || e.bus != nil || e.aiActor.owner != nil || w.aiActors.activeScriptTrials >= 6 ||
		now.Before(r.nextScriptTrial) || r.lastScript == residentFreightScript.ID && now.Before(r.lastScriptUntil) {
		return false
	}
	_, quote := w.residentFreightOpportunity(e, residentDecisionState{
		Reserve: w.residentCashReserve(e), Spendable: w.residentDiscretionaryGold(e),
	})
	return quote != ""
}

func (w *World) stepResidentFreightScript(e *entity, run *residentScriptRun) bool {
	r := e.aiActor.resident
	carried := residentHasFreight(e)
	floor, x, y, gold := e.floor, e.x, e.y, e.char.Gold
	var acted bool
	if carried {
		acted = w.residentDeliveryStep(e)
	} else if w.now().Sub(run.entryAt) < residentFreightPickupWindow {
		acted = w.stepResidentFreightWork(e, true)
	}
	if run.freightResult != nil {
		r.intent, r.nextIntent = residentIntent{}, time.Time{}
		w.finishResidentScript(e, fmt.Sprintf("本单已结算，扣除保证金和交通成本后净收益 %+d 石币", *run.freightResult), true)
		return true
	}
	if !acted {
		r.intent, r.nextIntent = residentIntent{}, time.Time{}
		reason := "已无可揽的货，重新比较生计机会"
		if carried {
			reason = "当前位置接不上交付路线，已揽货物继续保留"
		} else if w.now().Sub(run.entryAt) >= residentFreightPickupWindow {
			reason = "未能及时揽货，释放本次货运名额"
		}
		w.finishResidentScript(e, reason, false)
		return true
	}
	if e.floor != floor || e.x != x || e.y != y || e.char.Gold != gold {
		run.stagnant = 0
	}
	return true
}
