package world

import (
	"time"

	"sa/server/internal/activities"
)

// A short-lived offer, never saved as permission to move in a later life.
type residentTransfer struct {
	gear        walkAccessory
	owner       *entity
	first, last *activities.Script
	objective   string
	until       time.Time
}

// Only source-pinned village walks can fill in missing legacy endpoints.
// Keep the original contract intact (it participates in the source hash).
func (w *World) villagePlanPart(p *activities.Script) *activities.Script {
	d := w.importedAssistRoutes[p.ID]
	if d.program != p || !d.verifiedWalk || p.Contract == nil || p.Contract.Produces.At != nil || p.Category != "交通" || d.script == nil {
		return p
	}
	part, c := *p, *p.Contract
	end := d.script.Destination
	c.Produces.At = &activities.ContractPlace{Floor: end.Floor, Anchor: end.At}
	part.Contract = &c
	return &part
}

func (w *World) residentTransferLeg(e *entity, p *activities.Script) (walkAccessory, bool) {
	d := w.importedAssistRoutes[p.ID]
	if !d.verifiedWalk || d.program != p || d.script == nil || d.script.TravelBudget != 0 || d.script.Destination.Encounter != 0 ||
		p.Category != "交通" || p.Floor != e.floor || p.Contract == nil || p.Contract.Consumes.Gold != 0 || p.Goal != nil ||
		w.aiActors.scripts[p.ID] != p || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) || w.residentItemContinuation(e, p) != nil ||
		len(w.scriptShortfalls(e, p)) != 0 {
		return walkAccessory{}, false
	}
	for _, step := range d.script.Steps {
		switch step.Action {
		case activities.RouteWalk, activities.RouteWarp, activities.RouteEscapeWild, activities.RoutePause:
		default:
			return walkAccessory{}, false
		}
	}
	if _, ok := w.residentScriptStart(e, p); !ok {
		return walkAccessory{}, false
	}
	return w.villageWalkGear(e, p)
}

func (w *World) residentTransferOffer(e *entity, state residentDecisionState) (*residentTransfer, float64) {
	r := e.aiActor.resident
	if e.busy() || e.window != nil || e.bus != nil || e.party != nil || e.assistTask != nil || r.sharedAssist != nil || r.script != nil || r.returning || e.aiActor.owner != nil || residentHasFreight(e) || w.fixedResidentReadyForRebirth(e) || r.workLedger != nil && r.workLedger.Resume != nil {
		return nil, 0
	}
	var best *residentTransfer
	var score float64
	for _, quest := range residentActivities {
		if quest.Event <= 0 || !e.eventNow(quest.Event) || e.eventDone(quest.Event) {
			continue
		}
		if local, ok := w.residentActivityStep(e, quest); ok && local.Blocked == "" {
			continue
		}
		for _, a := range w.aiActors.scriptStarts[e.floor] {
			first := a.program
			if _, ok := w.residentTransferLeg(e, first); !ok {
				continue
			}
			via := w.importedAssistRoutes[first.ID]
			mid := *e
			mid.floor, mid.x, mid.y = via.floor, via.anchor.x, via.anchor.y
			if step, ok := w.residentActivityStep(&mid, quest); ok && step.Blocked == "" {
				continue
			}
			for _, b := range w.aiActors.scriptStarts[mid.floor] {
				last := b.program
				end := w.importedAssistRoutes[last.ID]
				if !end.verifiedWalk || end.floor == e.floor || end.floor == mid.floor {
					continue
				}
				after := mid
				after.floor, after.x, after.y = end.floor, end.anchor.x, end.anchor.y
				step, ok := w.residentActivityStep(&after, quest)
				if !ok || step.Blocked != "" || !w.walkQuestReady(&after, quest, step) {
					continue
				}
				if _, ok := w.residentTransferLeg(&mid, last); !ok {
					continue
				}
				direct := false
				for _, entry := range w.aiActors.scriptStarts[e.floor] {
					if d := w.importedAssistRoutes[entry.program.ID]; d.verifiedWalk && d.floor == end.floor {
						if _, ok := w.residentTransferLeg(e, entry.program); !ok {
							continue
						}
						projected := *e
						projected.floor, projected.x, projected.y = d.floor, d.anchor.x, d.anchor.y
						directStep, ok := w.residentActivityStep(&projected, quest)
						if !ok || directStep.Blocked != "" || !w.walkQuestReady(&projected, quest, directStep) {
							continue
						}
						direct = true
						break
					}
				}
				if direct {
					continue
				}
				value := w.residentQuestOpportunity(&after, quest, step, state).value / (1 + float64(len(first.Code)+len(last.Code))/500)
				if value > score {
					best = &residentTransfer{owner: e, first: first, last: last, objective: quest.ID, until: w.now().Add(30 * time.Second)}
					score = value
				}
			}
		}
	}
	return best, score
}

func (w *World) startResidentTransfer(e *entity, bid residentBid) bool {
	grant := bid.transfer
	if grant.owner != e || !w.now().Before(grant.until) || grant.last.ID != bid.Script {
		return false
	}
	current, _ := w.residentTransferOffer(e, w.residentDecisionState(e))
	if current == nil || current.first != grant.first || current.last != grant.last || current.objective != grant.objective {
		return false
	}
	parts := []string{grant.first.ID, grant.last.ID}
	plan := w.previewAssistScriptParts(e, parts)
	if plan.Gap != "" || plan.Preview.Reason != "" || len(plan.Preview.Missing) != 0 || plan.Preview.GoldBudget != 0 || !w.transferEntriesReachable(e, plan) {
		return false
	}
	gear, _ := w.villageWalkGear(e, grant.first)
	if gear.item == nil {
		mid := *e
		d := w.importedAssistRoutes[grant.first.ID]
		mid.floor, mid.x, mid.y = d.floor, d.anchor.x, d.anchor.y
		gear, _ = w.villageWalkGear(&mid, grant.last)
	}
	// ItemMoveLocked saves immediately, before the executor has a handle.
	r := e.aiActor.resident
	current.gear = gear
	r.startingTransfer = current
	defer func() { r.startingTransfer = nil }()
	if gear.item != nil {
		w.ItemMoveLocked(e, gear.from)
		if e.inv[gear.to] != gear.item {
			return false
		}
	}
	task, _ := w.startAssistScriptPlan(e, parts, false, func(id string) bool { return id == grant.first.ID || id == grant.last.ID }, 0)
	if task == nil {
		w.restoreWalkGear(e, &residentScriptRun{walkGear: gear})
		return false
	}
	run := e.aiActor.resident.sharedAssist
	run.id, run.transferObjective, run.walkGear = grant.last.ID, grant.objective, gear
	run.title = grant.first.Title + " → " + grant.last.Title
	return true
}

// Called only during synchronous launch. The executor will still recheck
// these conditions at the bridge; unconditional pauses remain manual.
func (w *World) residentTransferPausesReady(e *entity, d *residentTrainingDestination) bool {
	if d == nil || e.aiActor.resident == nil {
		return false
	}
	g := e.aiActor.resident.startingTransfer
	if g == nil || g.owner != e || d.program == nil || d.script == nil || len(d.program.Segments) != 2 || d.program.Segments[0] != g.first.ID || d.program.Segments[1] != g.last.ID {
		return false
	}
	for _, step := range d.script.Steps {
		if step.Action == activities.RoutePause && !w.assistPauseSatisfied(e, step.SkipPauseIfEquipped) {
			return false
		}
	}
	return true
}
