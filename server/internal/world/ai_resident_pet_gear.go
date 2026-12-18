package world

import (
	"slices"

	"sa/server/internal/data"
)

// Make one reversible move from the resident's own bag. Never change pet
// roles to wear equipment, or spend a quest item to improve a stat.
func (w *World) prepareResidentPetGear(e *entity) bool {
	if !isResident(e) || e.pets == nil || e.inv == nil || e.busy() || e.window != nil || e.assistTask != nil || e.party != nil || e.bus != nil || e.char.HP <= 0 {
		return false
	}
	a := e.aiActor
	r := a.resident
	if a.owner != nil || a.entity != e || a.suspended || a.sparring || a.retiring || a.meeting != nil || a.commission.State == "accepted" || r.script != nil || r.sharedAssist != nil || activeWalkGear(e).item != nil || residentHasFreight(e) {
		return false
	}
	slot := e.pets.Battle
	if !w.residentBattlePetAvailable(e, slot) {
		return false
	}
	p := e.pets.Pets[slot]
	if p.Owner != e.char.ID || p.KatanCatch || p.MailItem != nil || p.EventPet || petIsMarefia(p) || (p.Items != nil && len(p.Items) != data.PetItemSlots) {
		return false
	}
	// The spirit king requires a bare target. Don't partially strip a pet
	// when there isn't enough room to keep every piece.
	if hasMatureMarefia(e) && w.petBlessingAdvice(e) == "" {
		if w.checkBlessingPair(e, nil, true) == nil {
			return false
		}
		need, from := 0, -1
		for i, it := range p.Items {
			if it != nil {
				need++
				from = i
			}
		}
		if need == 0 || w.freeBagSlots(e) < need {
			return false
		}
		to := data.EquipSlots + slices.Index(e.inv[data.EquipSlots:data.ItemSlots], nil)
		w.movePetItem(e, slot, from, to)
		if p.item(from) != nil {
			return false
		}
		w.recordAIProfile(a, "宠物装备", "转宠前将主战宠的装备收回背包")
		return true
	}
	best, from, to := 0, -1, -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || it.Crush >= 3 || it.count() != 1 {
			continue
		}
		def := w.itemDef(it)
		if def == nil {
			continue
		}
		target := data.PetEquipSlot(def.Type)
		if target < 0 || w.residentProtectedItem(def) || w.residentProgramItems().recipeInputs[it.ID] || w.materialReservedForWork(e, def, false) {
			continue
		}
		if msg, _ := w.petCanEquip(p, it, target); msg != "" {
			continue
		}
		probe := *p
		probe.Items = slices.Clone(p.Items)
		probe.setItem(target, it)
		before, attr := w.petDerive(p)
		after, nextAttr := w.petDerive(&probe)
		if after.HP < p.HP || attr != nextAttr || before.Resist != after.Resist || before.PhysicalEquipment != after.PhysicalEquipment || before.Parry != after.Parry || before.Sequence != after.Sequence {
			continue
		}
		gain := residentGearValue(after.Atk-before.Atk, after.Def-before.Def, after.Quick-before.Quick, after.HP-before.HP, false)
		if gain > best {
			best, from, to = gain, i, target
		}
	}
	if from < 0 {
		return false
	}
	it := e.inv[from]
	w.movePetItem(e, slot, from, to)
	if p.item(to) != it {
		return false
	}
	w.recordAIProfile(a, "宠物装备", "给"+p.displayName()+"换上"+w.itemName(it))
	return true
}
