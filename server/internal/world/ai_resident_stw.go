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
		if w.aiActors.agentMetrics != nil {
			w.aiActors.agentMetrics.STWDoses++
		}
		return cmd
	}
	// No second inventory scan past the STW window. Residents may still
	// use the healing spirit they selected for the expedition.
	return w.prepareResidentBattleSpirit(e, player)
}

func (w *World) residentSTWTraining(e *entity) bool {
	t := e.soloTraining()
	if t == nil || e.aiActor.owner != nil || e.inv == nil || e.pets == nil || e.fight == nil {
		return false
	}
	ft, r := e.fight, e.aiActor.resident
	run := r.sharedAssist
	if run == nil || run.closed || run.entity != e || run.task != e.assistTask || r.script != nil || r.returning ||
		ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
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

// Restrict autonomous use to ordinary meat and stock recovery medicines
// (itemset6). Never spend an event item just because its text also matches.
func (w *World) residentSTWDose(e *entity, target int, kind string) *battle.Command {
	for slot := data.EquipSlots; slot < data.EquipSlots+15; slot++ {
		it := e.inv[slot]
		d := w.itemDef(it)
		if d == nil || it.QuestReward || !plainPoolItem(it, d) || d.Field == 2 || d.UseFunc != "ITEM_useRecovery" ||
			(e.char.Trans == 0 && e.char.Level < d.Level) || d.Target != 1 || !itemTargetValid(d, target, e.fight.slot) {
			continue
		}
		resource, amount := battle.ItemRecovery(d.Argument)
		if resource != kind || amount <= 0 {
			continue
		}
		if kind == "hp" {
			if !(d.ID >= 1500 && d.ID <= 1507 || residentMeat(d)) || !strings.Contains(d.Memo, "耐久力") {
				continue
			}
		} else if d.ID < 1510 || d.ID > 1514 || !strings.Contains(d.Memo, "气力") || !strings.Contains(d.Memo, "回复") {
			continue
		}
		return &battle.Command{Kind: battle.UseItem, Target: target, ItemSlot: slot, ItemID: d.ID,
			ItemFunc: d.UseFunc, ItemArg: d.Argument, ItemName: d.Name}
	}
	return nil
}
