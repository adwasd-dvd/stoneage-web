package world

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	wellAxe       = 3003
	wellAxeWalk   = "well-axe-v1"
	wellAxeReturn = "well-axe-return-v1"
)

// A shop visit is only useful for an unarmed resident with the two
// other ingredients. Never recycle an existing weapon or a quest reward.
func (w *World) wellAxePlan(e *entity) (scriptCraftPreparation, bool) {
	var none scriptCraftPreparation
	if e.floor != 1400 && e.floor != 10408 || e.inv[data.SlotArm] != nil || !isResident(e) || w.game.Battle == nil {
		return none, false
	}
	r := e.aiActor.resident
	if r.defeats > 0 || w.now().Before(r.nextCraft) || !w.residentSupplyWalkReady(e) || w.now().Unix()-e.lastMerge < 1 {
		return none, false
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if d := w.itemDef(it); d != nil && data.EquipSlot(d.Type) == data.SlotArm && w.canEquip(e, it, data.SlotArm) == nil {
			return none, false
		}
	}
	f := wellHerb()
	target := w.game.Items[f.Example.Target]
	if target == nil || target.Name != f.Example.Name || len(target.Ings) != len(f.Example.Inputs) || w.canEquip(e, residentEquipmentQuote(target), data.SlotArm) != nil {
		return none, false
	}
	args := []string{strconv.Itoa(target.ID), ""}
	for i, id := range f.Example.Inputs {
		d := w.game.Items[id]
		ing := target.Ings[i]
		if d == nil || d.Type == data.ItemDish || len(d.Ings) != 1 || d.Ings[0] != ing || !w.game.Atoms[ing.Name] || ing.Value != 10 {
			return none, false
		}
		args = append(args, strconv.Itoa(id))
	}
	// Template 112 has a replayed recipe. Other templates without a
	// correction to these three atoms use the native baseline distribution.
	var eligible []string
	for _, p := range e.pets.Pets {
		if p == nil {
			continue
		}
		temp := w.game.Battle.Temps[p.TempNo]
		if temp == nil {
			continue
		}
		if p.TempNo != 112 && slices.ContainsFunc(temp.AtomFix, func(fix data.AtomFix) bool {
			return slices.ContainsFunc(target.Ings, func(i data.Ingredient) bool { return i.Name == fix.Name })
		}) {
			continue
		}
		eligible = append(eligible, strconv.Itoa(p.TempNo))
	}
	pet := w.residentRecipeCrafter(e, eligible)
	if len(eligible) == 0 || pet == nil {
		return none, false
	}
	args[1] = strconv.Itoa(pet.TempNo)
	prep, why := w.prepareScriptCraft(e, args)
	if why != "" || w.freeBagSlots(e) <= len(prep.missing) {
		return none, false
	}
	if len(prep.missing) == 0 {
		return prep, true
	}
	if len(prep.missing) != 1 || prep.missing[0].ID != f.ItemID || w.hasItem(e, f.ItemID) || w.residentDiscretionaryGold(e) < f.UnitGold {
		return none, false
	}
	if !w.wellCraftRoutesReady() || w.sotWellGate(e) == nil || !w.wellAxeOfferReady(e) {
		return none, false
	}
	return prep, true
}

func (w *World) wellAxeOfferReady(e *entity) bool {
	o := w.wellOffer(e)
	return o.shop != nil && o.good.price == wellHerb().UnitGold
}

func (w *World) wellReturnReady() bool {
	exit, ok := w.game.WarpAt(10408, 42, 40)
	if !ok || exit.Free != "" || exit.Period != "" || exit.ToFloor != 1400 || exit.ToX != 79 || exit.ToY != 70 {
		return false
	}
	back := w.importedAssistRoutes[wellReturnID]
	expected := w.appendWellReturn(nil)
	return len(expected) == 1 && w.residentSharedAssistProgram(back.program) && w.aiActors.scripts[wellReturnID] == back.program && experienceSourceVersion(back.program) == experienceSourceVersion(expected[0])
}
func (w *World) wellCraftRoutesReady() bool {
	out := w.importedAssistRoutes[wellRouteID]
	if !w.wellReturnReady() || !w.residentSharedAssistProgram(out.program) || w.aiActors.scripts[wellRouteID] != out.program {
		return false
	}
	if w.aiActors.scripts[wellEntrance] == nil || w.aiActors.scripts[wellInside] == nil {
		return false
	}
	expected := w.withWellRoute([]*activities.Script{w.aiActors.scripts[wellEntrance], w.aiActors.scripts[wellInside]})
	return len(expected) == 3 && experienceSourceVersion(out.program) == experienceSourceVersion(expected[2])
}

func (w *World) wellCraftChoice(e *entity) (scriptCraftPreparation, bool) {
	if e.floor != 1400 {
		return scriptCraftPreparation{}, false
	}
	r := e.aiActor.resident
	switch r.intent.Goal {
	case "", "train", "explore", "craft":
	default:
		return scriptCraftPreparation{}, false
	}
	if w.residentWorkResumePending(e) || w.residentLedgerMode() == residentLedgerOn && r.workLedger != nil && r.workLedger.current.Key != "" {
		return scriptCraftPreparation{}, false
	}
	p, ok := w.wellAxePlan(e)
	if !ok || len(p.missing) == 0 {
		return p, ok
	}
	return p, !w.belowEncounterHP(e, 40) && w.residentScriptStartDistance(e, wellCraftStart()) >= 0
}

func wellCraftStart() aiWaypoint { return aiWaypoint{x: 74, y: 102} }

func (w *World) stepWellCraft(e *entity) bool {
	r := e.aiActor.resident
	if !w.wellCraftSelected(e) {
		return false
	}
	prep, ok := w.wellCraftChoice(e)
	if !ok {
		return false
	}
	if len(prep.missing) == 0 {
		w.makeWellAxe(e, prep)
		w.saveAIActor(e)
		return true
	}
	if at := wellCraftStart(); !at.reached(e.x, e.y) {
		w.walkAIResident(e, at)
		return true
	}
	if !w.startResidentSharedAssist(e, wellRouteID, w.importedAssistRoutes[wellRouteID].program.Title) {
		return false
	}
	r.sharedAssist.wellCraft = true
	r.intent.Until = w.now().Add(10 * time.Minute)
	return true
}

func (w *World) wellCraftSelected(e *entity) bool {
	r := e.aiActor.resident
	return r.intent.Goal == "craft" && residentSelectedBid(r.intent).Recipe == wellAxe && w.now().Before(r.intent.Until)
}

func (w *World) makeWellAxe(e *entity, p scriptCraftPreparation) {
	r := e.aiActor.resident
	r.nextCraft = w.now().Add(5 * time.Minute)
	r.intent.Until, r.nextIntent = w.now(), w.now()
	before := *e.inv
	w.tryResidentCraft(e, p.crafter, p.slots, wellAxe)
	outcome := w.scriptCraftOutcome(e, before, []string{"11800", "11820", "11950"})
	w.recordAIProfile(e.aiActor, "制作", "尝试加工合成斧头1 · "+outcome)
	w.equipResidentLoot(e)
	// Return to prior training only when current health, pet, supplies and
	// other commitments still allow it. Otherwise let the planner reassess.
	prior := r.intent.AfterCraft
	if (prior == "train" || prior == "explore") && !w.residentWorkResumePending(e) && !w.residentWorkBlocked(e, residentBid{Goal: prior}) && w.residentDecisionState(e).canResumeTraining() {
		w.setResidentIntent(e, prior, "加工结束，接着"+residentIntentName(prior))
	}
}

// Install the free return leg before paying. The inventory save caused by
// the purchase must never contain an outbound order that can buy again.
func (w *World) finishWellShopping(e *entity) bool {
	r := e.aiActor.resident
	var offer residentSupplyPurchase
	if w.wellCraftSelected(e) && e.floor == 10408 && e.x == 28 && e.y == 25 {
		if prep, ok := w.wellAxePlan(e); ok && len(prep.missing) == 1 {
			offer = w.wellOffer(e)
		}
	}
	if !w.leaveWellCounter(e) {
		return false
	}
	r.sharedAssist.wellCraft = true
	if offer.shop != nil && chebyshev(e, offer.shop) == 1 && offer.good.price == wellHerb().UnitGold && w.buyActivityShopItem(e, offer) {
		w.recordAIProfile(e.aiActor, "采购", fmt.Sprintf("为加工合成斧头1买一份双子草，花 %d 石币", offer.good.price))
	}
	w.saveAIActor(e)
	return true
}

// Losing a material or the equipment goal on the way home ends this
// attempt. A return checkpoint cannot authorize a replacement purchase.
func (w *World) finishWellCraft(e *entity) bool {
	r := e.aiActor.resident
	if w.wellCraftSelected(e) {
		r.intent.Until, r.nextIntent = w.now(), w.now()
		if e.floor == 1400 {
			if p, ok := w.wellAxePlan(e); ok && len(p.missing) == 0 {
				w.makeWellAxe(e, p)
			}
		}
	}
	w.saveAIActor(e)
	return true
}

// Re-plan only the free public exit. The expired cursor cannot authorize
// a purchase, a processing attempt or any other NPC action.
func (w *World) restartWellExit(e *entity) bool {
	if e.floor != 10408 || !w.residentSupplyWalkReady(e) || !w.wellReturnReady() {
		return false
	}
	d := w.importedAssistRoutes[wellReturnID]
	for i, step := range d.script.Steps {
		if step.Action != activities.RouteWarp || step.Floor != 10408 || step.To != 1400 || step.At != (activities.Point{42, 40}) {
			continue
		}
		goal := nativeRouteWaypoint(step)
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, 96)) == 0 || !w.startResidentSharedAssist(e, wellReturnID, d.program.Title) {
			return false
		}
		e.assistTask.training.step = i
		e.aiActor.resident.sharedAssist.wellCraft = true
		return true
	}
	return false
}
