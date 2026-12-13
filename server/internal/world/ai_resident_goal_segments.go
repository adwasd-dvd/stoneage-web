package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// residentGoalMinutes bounds one goal segment a resident starts. The plan
// layer chooses again after it ends or is handed back.
const residentGoalMinutes = 45

// residentGoalRetry keeps a resident on its own loop for a while after the
// shared executor refused or handed back the same work.
const residentGoalRetry = 20 * time.Minute

// EnableResidentGoalSegments sends residents' training on native routes and
// their Lv.1 captures through the shared assist executor as goal segments
// (#532, #530 stage 4). Without it the resident-only loops run as before.
// Call after loading the roster, before starting World.Run.
func (w *World) EnableResidentGoalSegments() {
	if w.aiActors != nil {
		w.aiActors.goalSegments = true
	}
}

// residentGoalCondition is what a resident trains for at a route: a battle
// pet that lags the character by more than five levels catches up first,
// otherwise the character gains a level.
func (w *World) residentGoalCondition(e *entity) activities.GoalCondition {
	if pet := w.petAt(e, e.pets.Battle); pet != nil && pet.Level < e.char.Level-5 {
		return activities.GoalCondition{PetBelowChar: 5, Minutes: residentGoalMinutes}
	}
	return activities.GoalCondition{Gain: 1, Minutes: residentGoalMinutes}
}

func (w *World) residentGoalSegmentsReady(e *entity, id string) bool {
	r, now := e.aiActor.resident, w.now()
	return w.aiActors.goalSegments && r.sharedAssist == nil && e.assistTask == nil && e.party == nil &&
		r.script == nil && r.supportRoute == "" && !now.Before(r.sharedGoalRetry) &&
		!(r.sharedAssistHandback.id == id && now.Sub(r.sharedAssistHandback.at) < residentGoalRetry &&
			!w.residentGoalRecovered(e))
}

// residentGoalRecovered reports that the cause of the last handback can be
// restored before the next segment (#532): a bag handback is cleaned by the
// departure check itself (prepareResidentGoalTraining), and a supplies
// handback waits until the resident's own loop has field supplies again
// and is healthy enough to start. The goal segment then runs again at once
// instead of waiting out the retry window.
func (w *World) residentGoalRecovered(e *entity) bool {
	g := e.aiActor.resident.sharedAssistHandback.recover
	if !g.set() {
		return false
	}
	if g.supplies {
		// Judged by the policy the next segment will run with, not the
		// resident's idle one.
		policy := residentGoalFieldRecovery()
		return w.residentCanFieldRecoverWith(e, policy) && !w.belowEncounterHP(e, policy.resumeAt)
	}
	return true
}

// The shared shop planner also serves players. For a resident goal,
// carry the resident's additional protections into the sale plan.
func (w *World) residentGoalSale(e *entity, need int) (residentScriptRemedy, bool) {
	if residentHasFreight(e) || w.now().Before(e.aiActor.resident.nextSupplyRetry) {
		return residentScriptRemedy{}, false
	}
	var keep []activities.ContractItem
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if item := e.inv[slot]; item != nil && w.residentJunk(e, slot) == nil {
			keep = append(keep, activities.ContractItem{ID: item.ID})
		}
	}
	return w.bagRemedy(e, need, w.residentRemedySource(e), keep)
}

// Check the same remedies as departure without changing the inventory.
func (w *World) residentGoalCanClearBag(e *entity, d residentTrainingDestination) bool {
	if !w.residentGoalSegmentsReady(e, d.script.ID) || d.campaign || playerAssistTransport(d) ||
		e.floor == d.floor || e.floor == fishingOutskirts && d.script.Approach == "giiru-sea" {
		return false
	}
	if _, ok := w.playerTrainingDestination(d.script.ID); !ok {
		return false
	}
	if code, _ := w.playerTrainingObstruction(e, d); code != assistReasonBagFull {
		return false
	}
	need := w.playerTrainingBagNeed(e, d)
	if w.residentGoalCanDrop(e, need) {
		return true
	}
	_, ok := w.residentGoalSale(e, need)
	return ok
}

// The list belongs to one training segment. Recheck identity and all
// protections before each drop, even when the same slot is reused.
type residentGoalDrops struct {
	route string
	items map[*Item]bool
}

func (w *World) residentGoalCanDrop(e *entity, need int) bool {
	short := need - w.freeBagSlots(e)
	return short > 0 && len(w.residentGoalJunk(e)) >= short
}

func (w *World) pendingGoalDrops(e *entity, d residentTrainingDestination) []int {
	p := e.goalDrops
	if p == nil || d.script == nil || p.route != d.script.ID {
		return nil
	}
	short := d.script.MinFreeBag - w.freeBagSlots(e)
	if short <= 0 {
		return nil
	}
	var slots []int
	for _, slot := range w.residentGoalJunk(e) {
		if p.items[e.inv[slot]] {
			slots = append(slots, slot)
		}
	}
	if len(slots) < short {
		return nil
	}
	return slots[:short]
}

func (w *World) stepGoalDrops(e *entity, d residentTrainingDestination) {
	if e.goalDrops == nil {
		return
	}
	slots := w.pendingGoalDrops(e, d)
	if len(slots) == 0 {
		e.goalDrops = nil
		return
	}
	item := e.inv[slots[0]]
	if w.recordResidentJunkDrop(e, slots[:1], "途中丢弃%s，腾出背包空位") {
		delete(e.goalDrops.items, item)
		if len(slots) == 1 {
			e.goalDrops = nil
		}
	}
}

// prepareResidentGoalTraining runs the executor's departure checks before
// the segment starts (#653), so it does not start only to pause at once:
//   - the route's battle pet is equipped first, as the resident's own route
//     loop does;
//   - a bag short of the route's free slots is cleaned first: the junk is
//     dropped locally in the field when possible, sold first in town;
//   - a resident too hurt to start and without field supplies, or a route
//     the executor would pause on for another reason, stays with the
//     resident's own loop.
//
// ready reports that the segment may start now; busy that the resident is
// acting on a remedy this tick.
func (w *World) prepareResidentGoalTraining(e *entity, d residentTrainingDestination) (ready, busy bool) {
	route := d.script
	if residentRouteNeedsPet(route) && e.floor != d.floor {
		w.equipResidentRoutePet(e, route)
	}
	code, detail := w.playerTrainingObstruction(e, d)
	switch code {
	case "":
	case assistReasonBagFull:
		need := w.playerTrainingBagNeed(e, d)
		why := d.name + " · " + detail + "，先腾出背包"
		canDrop := w.residentGoalCanDrop(e, need)
		if !canDrop || residentInTown(e) {
			if sale, ok := w.residentGoalSale(e, need); ok && w.holdResidentSupply(e, []supplyLine{sale.supplyLine()}, "目标段准备："+detail+" · "+sale.describe(), nil, nil) {
				w.recordAIProfile(e.aiActor, "目标段准备", why)
				return false, true
			}
		}
		if canDrop {
			if w.dropResidentBagJunk(e) {
				return false, true
			}
			if _, _, ok := w.dropTile(e, false, "item", "gold"); !ok {
				// Defer only the route reserve. A feather purchase still needs a slot now.
				if need == route.MinFreeBag && e.floor != d.floor {
					p := &residentGoalDrops{route: route.ID, items: make(map[*Item]bool)}
					for _, slot := range w.residentGoalJunk(e)[:need-w.freeBagSlots(e)] {
						p.items[e.inv[slot]] = true
					}
					e.goalDrops = p
					reason, _ := w.playerTrainingObstruction(e, d)
					if reason == "" {
						break
					}
					e.goalDrops = nil
					if reason != assistReasonBagFull {
						e.aiActor.resident.sharedGoalRetry = w.now().Add(residentGoalRetry)
						return false, false
					}
				}
				if w.stepResidentBagRemedy(e, 1) {
					return false, true
				}
				e.aiActor.resident.sharedGoalRetry = w.now().Add(residentGoalRetry)
				w.recordAIProfile(e.aiActor, "目标段准备", d.name+" · 地上满了，附近无法挪步")
				return false, false
			}
		}
		e.aiActor.resident.sharedGoalRetry = w.now().Add(residentGoalRetry)
		w.recordAIProfile(e.aiActor, "辅助未启动", d.name+" · "+detail+"，当前无法通过出售或丢弃腾出足够空位")
		return false, false
	default:
		return false, false
	}
	policy := residentGoalFieldRecovery()
	if w.belowEncounterHP(e, policy.pauseBelow) && !w.residentCanFieldRecoverWith(e, policy) {
		return false, false
	}
	return true, false
}

// startResidentGoalTraining hands a training route the resident chose to the
// shared executor, as the human panel runs it. It reports false when the
// resident's own route loop should go on.
func (w *World) startResidentGoalTraining(e *entity, d residentTrainingDestination) bool {
	if d.script == nil || d.campaign || playerAssistTransport(d) || !w.residentGoalSegmentsReady(e, d.script.ID) {
		return false
	}
	if _, ok := w.playerTrainingDestination(d.script.ID); !ok {
		return false
	}
	defer func() {
		if e.aiActor.resident.sharedAssist == nil {
			e.goalDrops = nil
		}
	}()
	if ready, busy := w.prepareResidentGoalTraining(e, d); !ready {
		return busy
	}
	r := e.aiActor.resident
	resumed := r.sharedAssistHandback.id == d.script.ID && r.sharedAssistHandback.recover.set() && w.residentGoalRecovered(e)
	goal := w.residentGoalCondition(e)
	command := proto.AssistTaskControl{ID: d.script.ID, ConfirmTicket: true}
	if !w.startResidentSharedGoal(e, command, d.name, &goal) {
		r.sharedGoalRetry = w.now().Add(residentGoalRetry)
		return false
	}
	if e.goalDrops != nil {
		w.recordAIProfile(e.aiActor, "目标段准备", d.name+" · 地上满了，边走边丢")
	}
	w.pauseResidentTraining(e)
	note := d.name + " · " + goal.Describe()
	if resumed {
		// The handback is used up: the next one is judged on its own.
		r.sharedAssistHandback.recover = residentGoalRecovery{}
		note += " · 补救后继续"
	}
	w.recordAIProfile(e.aiActor, "目标段开始", note)
	return true
}

// startResidentGoalCapture runs a Lv.1 capture the resident chose at a
// public capture spot through the shared executor's capture task.
func (w *World) startResidentGoalCapture(e *entity, anchor aiWaypoint, name string) bool {
	for _, spot := range babyHuntSpots {
		if spot.floor != e.floor || spot.x != anchor.x || spot.y != anchor.y {
			continue
		}
		id := spot.assistID()
		if !w.residentGoalSegmentsReady(e, id) {
			return false
		}
		command := proto.AssistTaskControl{ID: id, ConfirmItems: captureNeeds[spot.temp]}
		if !w.startResidentSharedGoal(e, command, "抓 Lv.1 "+name, nil) {
			e.aiActor.resident.sharedGoalRetry = w.now().Add(residentGoalRetry)
			return false
		}
		w.pauseResidentTraining(e)
		w.recordAIProfile(e.aiActor, "抓宠计划", "寻找 Lv.1 "+name+" · 共用辅助")
		return true
	}
	return false
}
