package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Only a verified inter-village walk can borrow an accessory. Planning
// checks the native equip rules against a private inventory without moving it.
type walkAccessory struct {
	item     *Item
	from, to int
}

func (w *World) villageWalkGear(e *entity, p *activities.Script) (walkAccessory, bool) {
	var gear walkAccessory
	d := w.importedAssistRoutes[p.ID]
	if d.program != p || !d.verifiedWalk || d.script == nil {
		return gear, false
	}
	preview := *e
	for _, step := range d.script.Steps {
		if step.Action != activities.RoutePause {
			continue
		}
		check := step.SkipPauseIfEquipped
		if w.assistPauseSatisfied(&preview, check) {
			continue
		}
		if gear.item != nil || check == nil || check.Slots != "104-105" || check.Operator != "LIKE" || check.Name != "*太阳神*" || e.busy() || e.window != nil || e.party != nil {
			return walkAccessory{}, false
		}
		to := data.SlotDeco1
		if e.inv[to] != nil {
			to = data.SlotDeco2
		}
		if e.inv[to] != nil {
			return walkAccessory{}, false
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			it := e.inv[i]
			def := w.itemDef(it)
			if def == nil || def.AttachFunc != "ITEM_equipNoenemy" || itemArg(def, "noen") <= 0 || w.canEquip(e, it, to) != nil {
				continue
			}
			bag := *e.inv
			bag[to], bag[i] = it, nil
			preview.inv = &bag
			if w.assistPauseSatisfied(&preview, check) {
				gear = walkAccessory{it, i, to}
				break
			}
		}
		if gear.item == nil {
			return gear, false
		}
	}
	return gear, true
}

// Called at actual dispatch and again at a checkpoint, which can be on
// another map. The trip's objective and source version were checked first.
func (w *World) equipVillageWalk(e *entity, p *activities.Script, run *residentScriptRun) bool {
	if run.travelQuest == "" || !w.importedAssistRoutes[p.ID].verifiedWalk {
		return true
	}
	gear, ok := w.villageWalkGear(e, p)
	if !ok || gear.item == nil {
		return ok
	}
	run.walkGear = gear
	w.ItemMoveLocked(e, gear.from)
	if e.inv[gear.to] != gear.item {
		run.walkGear = walkAccessory{}
		return false
	}
	return true
}

// Never overwrite another item or reconstruct a lost instance. If the bag
// filled during travel, keeping the original equipped is the safe fallback.
func (g walkAccessory) returnToBag(inv *inventory) bool {
	if g.item == nil || inv[g.to] != g.item {
		return false
	}
	slot := g.from
	if inv[slot] != nil {
		for slot = data.EquipSlots; slot < data.ItemSlots && inv[slot] != nil; slot++ {
		}
		if slot == data.ItemSlots {
			return false
		}
	}
	inv[slot], inv[g.to] = g.item, nil
	return true
}

func (w *World) restoreWalkGear(e *entity, run *residentScriptRun) {
	g := run.walkGear
	run.walkGear = walkAccessory{}
	if g.returnToBag(e.inv) {
		w.equipChanged(e, g.item, nil)
		w.itemsChanged(e)
	}
}

// Transactions that replace the inventory cannot retain the exact item
// instance needed to put a borrowed accessory back after a walk.
func activeWalkGear(e *entity) walkAccessory {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return walkAccessory{}
	}
	r := e.aiActor.resident
	if r.startingTransfer != nil && r.startingTransfer.gear.item != nil {
		return r.startingTransfer.gear
	}
	if r.sharedAssist != nil && r.sharedAssist.walkGear.item != nil {
		return r.sharedAssist.walkGear
	}
	if r.script != nil {
		return r.script.walkGear
	}
	return walkAccessory{}
}

// Persist the normal loadout without changing the active walk.
func residentSavedInventory(e *entity) *inventory {
	if gear := activeWalkGear(e); gear.item != nil {
		bag := *e.inv
		gear.returnToBag(&bag)
		return &bag
	}
	return e.inv
}
