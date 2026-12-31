package world

import (
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func (w *World) prepareResidentBattleSpirit(e *entity, player *battle.Fighter) *battle.Command {
	command := w.residentBattleSpirit(e, player)
	if command != nil {
		w.recordResidentSpiritUse(e, command.Magic, command.MP, "战斗中准备")
	}
	return command
}

// Only the live shared campaign owns this routine. Travel, capture, guards,
// emergency aid and the pet's independent command keep their existing policy.
func (w *World) residentTurnRecovery(e *entity, player *battle.Fighter, safeTraining bool) *battle.Command {
	if !safeTraining || !w.residentSTWTraining(e) {
		return w.residentBattleRecovery(e, player)
	}
	if cmd := w.residentSTWMedicine(e, player); cmd != nil {
		return cmd
	}
	// No second inventory scan past the STW window. Residents may still
	// use the healing spirit they selected for the expedition.
	return w.prepareResidentBattleSpirit(e, player)
}

// The in-town kit and the safe battle turn must belong to the same live
// resident campaign. A dormant or different task doesn't opt into STW stock.
func (e *entity) residentSTWTrainingTask() *playerAssistTraining {
	t := e.soloTraining()
	if t == nil || t.clinic || e.aiActor.owner != nil || e.inv == nil || e.pets == nil {
		return nil
	}
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil || run.closed || run.entity != e || run.task != e.assistTask || r.script != nil || r.returning {
		return nil
	}
	return t
}

func (w *World) residentSTWTraining(e *entity) bool {
	t := e.residentSTWTrainingTask()
	if t == nil || e.fight == nil {
		return false
	}
	ft := e.fight
	if ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
		ft.room.practiceArea == nil || ft.room.practiceArea.Floor != e.floor ||
		ft.pet != e.pets.Battle || t.destination.petPair && w.selectedTrainingPair(e) != t.pair {
		return false
	}
	_, training := w.playerAssistWildPolicy(e, ft.room.practiceArea)
	return training
}

// STW #130: absolute MP, then strictly below the item threshold in order
// of owner, deployed pet, mount. Native recovery distributes a rider's dose.
func (w *World) residentSTWMedicine(e *entity, player *battle.Fighter) *battle.Command {
	if player.MP < 20 && player.MP < player.MaxMP {
		if cmd := w.residentSTWDose(e, player.Slot, "mp"); cmd != nil {
			return cmd
		}
	}
	pet := e.fight.b.F[player.Slot+5]
	switch {
	case player.HP*100 < player.MaxHP*60:
		return w.residentSTWDose(e, player.Slot, "hp")
	case pet.Alive() && pet.HP*100 < pet.MaxHP*70:
		return w.residentSTWDose(e, pet.Slot, "hp")
	case player.Ride != nil && !player.Ride.Fell && player.Ride.HP > 0 && player.Ride.HP*100 < player.Ride.MaxHP*70:
		return w.residentSTWDose(e, player.Slot, "hp")
	}
	return nil
}

// residentTrainingDose is the resident's inventory policy, not a storage,
// trade or drop permission. Use battle's existing effect parser; Memo is not
// an effect. The shared planner counts only doses this path could select.
func (w *World) residentTrainingDose(e *entity, slot int) (*data.ItemDef, string) {
	it := e.inv[slot]
	d := w.itemDef(it)
	if d == nil || it.QuestReward || d.Field == 2 || d.UseFunc != "ITEM_useRecovery" ||
		data.EquipSlot(d.Type) >= 0 || (e.char.Trans == 0 && e.char.Level < d.Level) || d.Target != 1 ||
		d.ID == 2456 || w.reserveHaroHerb(e, d.ID) || w.protectedPersonalMaterial(e, slot) {
		return nil, ""
	}
	kind, amount := battle.ItemRecovery(it.argument(d))
	singleMeatRecipe := d.ID >= 12888 && d.ID <= 12897 && d.CanMergeTo && len(d.Ings) == 1 && d.Ings[0].Name == "肉"
	// Keep the former automatic meat scope, plus the approved single-meat
	// recipes. The old memo requirement only preserves that scope; actual HP
	// still comes from the native effect. A plain copy of mixed food is not
	// new automatic stock just because its name contains 肉.
	allowedMeat := residentMeat(d) && (singleMeatRecipe || strings.Contains(d.Memo, "耐久力"))
	if amount <= 0 || !(kind == "hp" && (d.ID >= 1500 && d.ID <= 1507 || allowedMeat) ||
		kind == "mp" && d.ID >= 1510 && d.ID <= 1514) {
		return nil, ""
	}
	plain := *it
	if plain.Merged {
		// petMerge marks these ordinary single-ingredient cooking results;
		// that alone must not disqualify their *use*. Keep every other
		// custom-instance exclusion and leave the real item untouched.
		if kind != "hp" || !singleMeatRecipe {
			return nil, ""
		}
		plain.Merged = false
	}
	if !plainPoolItem(&plain, d) || it.inlayArgumentCleared {
		return nil, ""
	}
	return d, kind
}

// Kit restocking is measured in usable units, not the MP-total heuristic
// used by standalone supply and quest scripts.
func (w *World) residentSTWTrainingBottles(e *entity) int {
	n := 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if _, kind := w.residentTrainingDose(e, slot); kind == "mp" {
			n += e.inv[slot].count()
		}
	}
	return n
}

// Use only the original target and native consumption path. No selection
// consumes a stack; resolveTurn applies and settles the dose.
func (w *World) residentSTWDose(e *entity, target int, kind string) *battle.Command {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		d, resource := w.residentTrainingDose(e, slot)
		if d == nil || resource != kind || !itemTargetValid(d, target, e.fight.slot) {
			continue
		}
		return &battle.Command{Kind: battle.UseItem, Target: target, ItemSlot: slot, ItemID: d.ID,
			ItemFunc: d.UseFunc, ItemArg: e.inv[slot].argument(d), ItemName: d.Name}
	}
	return nil
}
