package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
)

// Before a native quest starts (#660), the shared planner follows the quest's
// native route from where the character stands, without moving, to the next
// place where the quest itself acts: the far side of every door on the way
// must still have a step. The first step alone is not enough: a resident in
// a village house saw "walk to the street" and started 英雄岛入岛, then found
// no feather to the next village on the street; another left the fishing
// village for 涛之圣石, whose prerequisite has no route from the outskirts.

// activityLookaheadHops bounds the doors followed before the quest's own
// action is reached; native routes in the plans use far fewer.
const activityLookaheadHops = 12

// activityStartGaps lists what the native route ahead is short of, as
// shortfalls the shared planner can try to fill: a travel feather for a
// later leg, free bag slots a later stage needs, and the gold for the
// quest's native fares when budget does not cover them. blocked is set when
// the route ahead cannot be continued at all; nothing can fill that.
// step is the plan's current step, which must not itself be blocked.
func (w *World) activityStartGaps(e *entity, plan activities.Plan, step activities.Step, budget int) (missing []scriptShortfall, blocked string) {
	add := func(s scriptShortfall) {
		if !slices.ContainsFunc(missing, func(o scriptShortfall) bool { return o.key() == s.key() }) {
			missing = append(missing, s)
		}
	}
	if quote := w.playerAssistQuestGoldQuote(e, plan); quote > budget {
		add(scriptShortfall{Kind: shortfallGold, Reason: assistReasonBudget, Have: max(0, budget), Need: quote,
			Detail: fmt.Sprintf("原生航线费用 %d 石币，可用 %d", quote, max(0, budget))})
	}
	probe := *e
	seen := map[assistRoutePoint]bool{{e.floor, e.x, e.y}: true}
	for range activityLookaheadHops {
		route := step.Target
		var landing assistRoutePoint
		switch {
		case route.Action == "walk" && route.Floor == probe.floor && route.To != 0 && route.To != route.Floor:
			warp, ok := w.game.WarpAt(route.Floor, route.At[0], route.At[1])
			if !ok || warp.Free != "" || warp.ToFloor != route.To {
				return missing, ""
			}
			landing = assistRoutePoint{warp.ToFloor, warp.ToX, warp.ToY}
		case route.Action == "feather" && route.To != 0 && route.To != probe.floor:
			// A feather the route lacks is already listed; follow its flight
			// so the legs after it are prepared on the same trip (#683).
			at, ok := w.featherLanding(route.To)
			if !ok {
				return missing, ""
			}
			landing = at
		default:
			return missing, "" // the quest acts here, or the landing is not given by the map
		}
		if seen[landing] {
			break
		}
		seen[landing] = true
		probe.floor, probe.x, probe.y = landing.Floor, landing.X, landing.Y
		if plan.CompletionFloor > 0 && probe.floor == plan.CompletionFloor {
			return missing, ""
		}
		next, ok := w.nativeActivityStep(&probe, plan)
		// The fixed campaign can reach the gate over two public roads.
		// Preview the second leg before the resident owns a running script.
		if plan.ID == "hero-island-entry" && route.Action == "walk" && route.Floor == fishingVillage && probe.floor == fishingOutskirts {
			if road, valid := w.residentHeroEntryWalk(&probe, plan, next, true); valid {
				next, ok = road, true
			}
		}
		if !ok {
			return missing, fmt.Sprintf("走到%s后，「%s」无法从那里接续", w.assistFloorName(landing.Floor), plan.Title)
		}
		if next.Blocked != "" {
			switch {
			case next.Lack != nil:
				add(itemShortfall(*next.Lack, w.contractItemCount(e, *next.Lack)))
				if next.Target.Action == "feather" {
					step = next // look past the flight too
					continue
				}
			case next.BagNeed > 0:
				// The probe still has the outbound feather. For Hekisei the
				// departure check already accounts for its pile and gives
				// humans the option to clear the second slot on arrival.
				if plan.ID == "hekisei-cave" && step.Phase == "accept" && route.Action == "feather" &&
					route.To == plan.StartFeather && step.Blocked == "" && next.Phase == "accept" && next.BagNeed == 2 && w.freeBagSlots(e) == 1 {
					return missing, ""
				}
				free := w.freeBagSlots(e)
				add(scriptShortfall{Kind: shortfallBag, Reason: assistReasonBagFull, Have: free, Need: next.BagNeed,
					Detail: fmt.Sprintf("背包空位不足：需要 %d 格，现有 %d 格", next.BagNeed, free)})
			default:
				return missing, w.assistFloorName(landing.Floor) + "：" + next.Blocked
			}
			break
		}
		step = next
	}
	return missing, ""
}

// residentActivityStartCheck is the resident side of the shared planner for
// a native quest whose current step is ready: the remedies that fill the
// route's gaps, in order, or the first gap nothing fills (with blocked set
// when the route cannot be continued at all).
func (w *World) residentActivityStartCheck(e *entity, plan activities.Plan, step activities.Step) ([]residentScriptRemedy, *scriptShortfall) {
	missing, blocked := w.activityStartGaps(e, plan, step, w.residentDiscretionaryGold(e))
	if blocked != "" {
		return nil, &scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable, Detail: blocked}
	}
	for _, gap := range missing {
		if plan.ID == genouQuestID && gap.Kind == shortfallItem && gap.Item.Name == fmt.Sprintf("feather:%d", plan.StartFeather) {
			if offer := w.residentFeatherOffer(e, e.floor, gap.Item.Name, maxGold(e.char.Trans)); offer.shop != nil && offer.good.price > 0 {
				if why := w.genouPaidRetryBlock(e); why != "" {
					return nil, &scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable, Detail: why}
				}
			}
		}
		if gap.Kind == shortfallItem && w.holdHeroEntryFare(e, plan, gap.Item.Name) {
			return nil, &scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable, Detail: "近期已走过英雄岛入岛，暂不重复购买萨村羽毛"}
		}
	}
	src := w.residentRemedySource(e)
	src.transport = func(to int) (residentScriptRemedy, bool) { return w.residentTransportOption(e, plan, to) }
	// A feather one door ahead needs the same working balance as a
	// ticket bought on the street. Held tickets and free rides stay usable.
	if len(missing) == 1 && missing[0].Kind == shortfallItem && strings.HasPrefix(missing[0].Item.Name, "feather:") {
		reserve := w.residentTravelWorkingGold(e, plan) + heroStorageReserve(e, plan)
		src.budget = max(0, src.budget-reserve)
		if _, cheap, ok := choosePrep(w.itemOptions(e, missing[0], src), src.budget); !ok && cheap.kind != "" && cheap.gold > 0 {
			short := w.residentProtectedGold(e) + reserve + cheap.gold - e.char.Gold
			sale, gap := w.residentEarnRemedy(e, short, plan.Title, "备齐羽毛与旅途补给", goalItems(missing))
			if gap != nil {
				return nil, gap
			}
			return []residentScriptRemedy{sale}, nil
		}
	}
	return w.residentShortfallRemedies(e, src, plan.Title, missing, nil, nil)
}

// Reuse the island shopping quote on a paid return after a successful
// entry. Never apply it to a first visit or to human travel.
func (w *World) heroReturnSupplies(e *entity, plan activities.Plan) int {
	if plan.ID != "hero-island-entry" || !isResident(e) || e.eventDone(56) || e.eventDone(64) ||
		!e.aiActor.resident.scriptExperience[residentHeroIslandEntryScript.ID].Useful {
		return 0
	}
	p := w.aiActors.activityScripts[heroWaterStonePlan]
	if p == nil || p != w.aiActors.scripts[p.ID] {
		return 0
	}
	water, ok := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
	if !ok {
		return 0
	}
	return w.heroWaterStoneGoldQuote(e, water)
}

// The shell is reusable. A fresh bid after returning to the village
// must not keep purchasing the same first leg. Walking, a held feather,
// onward quests and the human assistant remain available.
func (w *World) holdHeroEntryFare(e *entity, plan activities.Plan, wanted string) bool {
	if plan.ID != "hero-island-entry" || wanted != "feather:1000" || !isResident(e) {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	id := residentHeroIslandEntryScript.ID
	out := r.scriptExperience[id]
	return now.Before(r.nativeRouteFees[heroEntryFareKey]) || out.InputValue > 0 && now.Before(out.Until) || w.holdHeroGuardFare(e)
}

// A failed first turn is evidence against paying again only while the
// rescue still needs acceptance and the script roster is full. This key
// is never a ticket, a walk authorization or an extension of the fare.
const heroSlotRecallKey = "quest:hero-island-rescue:full-recall"

func (w *World) heroEntrySlotBlocked(e *entity) bool {
	return w.aiActors.activeScriptTrials >= 6 &&
		w.now().Before(e.aiActor.resident.nativeRouteFees[heroSlotRecallKey]) &&
		!e.eventNow(63) && !e.eventDone(63)
}

// This paid leg survives a free re-entry and a restart. Keep it separate
// from the flight route so that other quests can still buy the same feather.
const heroEntryFareKey = "quest:hero-island-entry:feather:1000"

// Advancing a deadline when loading or finishing a script is not a purchase.
func (r *aiResident) paidHeroFare(until time.Time) {
	delete(r.nativeRouteFees, heroSlotRecallKey)
	r.rememberHeroFare(until)
}

func (r *aiResident) rememberHeroFare(until time.Time) {
	if !until.After(r.nativeRouteFees[heroEntryFareKey]) {
		return
	}
	if r.nativeRouteFees == nil {
		r.nativeRouteFees = make(map[string]time.Time)
	}
	r.nativeRouteFees[heroEntryFareKey] = until
}

func (r *aiResident) restoreTravelFees(state *aiActorSave, now time.Time) {
	r.nativeRouteFees = state.NativeRouteFees
	if state.HeroGuard.recent(now) {
		r.heroGuard = state.HeroGuard
	}
	r.quarryPaidRoute = state.QuarryPaidRoute
	// Older saves may have only the last paid outcome. Preserve it before
	// the next (possibly free) visit overwrites that outcome.
	if out := state.ScriptExperience[residentHeroIslandEntryScript.ID]; out.InputValue > 0 && now.Before(out.Until) {
		r.rememberHeroFare(out.Until)
	}
}
