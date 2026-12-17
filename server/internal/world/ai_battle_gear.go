package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Only spend an ordinary attack in a solo encounter. Budget two full
// volleys even if a reliable pet might draw some of the attacks.
func (w *World) residentReplaceBrokenGear(e *entity, player *battle.Fighter, command *battle.Command) {
	ft, r := e.fight, e.aiActor.resident
	if e.party != nil || len(ft.room.members) != 1 || ft.room.npc != nil || ft.room.onEnd != nil || ft.rescuePending || e.assistTask != nil ||
		r.script != nil || r.sharedAssist != nil || r.returning || r.intent.Goal == "quest" || r.doctorFirst != nil || r.doctorTraining != nil || r.doctorOut != nil || r.marlon != nil ||
		e.metamo != nil || player.Status() != battle.StNone || player.Pig > 0 || player.HP*2 <= player.MaxHP || residentBattlePetAtRisk(ft, ft.b.F[ft.slot+5]) {
		return
	}
	incoming := 0
	for _, foe := range ft.b.F {
		if foe.Alive() && foe.Enemy() {
			incoming += ft.b.EstimateNormalHit(foe, player)
			if foe.Slot == command.Target && foe.HP <= ft.b.EstimateNormalHit(player, foe) {
				return
			}
		}
	}
	if 2*incoming >= player.HP {
		return
	}
	best := 0
	for from := data.EquipSlots; from < data.ItemSlots; from++ {
		it := e.inv[from]
		def := w.itemDef(it)
		if def == nil || def.Field == 2 || data.EquipSlot(def.Type) < 0 {
			continue
		}
		to := w.autoEquipSlot(e, def)
		if to < 0 || ft.brokenGear&(1<<to) == 0 || e.inv[to] != nil || residentReservesQuestItem(e, it.ID) || w.canEquip(e, it, to) != nil {
			continue
		}
		if it.Mods[data.ModHP] < 0 || it.Mods[data.ModDef] < 0 {
			continue
		}
		if value := w.residentItemValue(it); value > best {
			// A break clears inventory before combat stats refresh. Check the
			// replacement on copies, including lost HP and suit bonuses.
			next := w.residentGearPreview(e, player, from, to)
			after := 0
			for _, foe := range ft.b.F {
				if foe.Alive() && foe.Enemy() {
					after += ft.b.EstimateNormalHit(foe, &next)
				}
			}
			if next.HP <= 2*after {
				continue
			}
			best = value
			*command = battle.Command{Kind: battle.UseItem, Target: ft.slot, ItemName: def.Name, ItemSlot: from, EquipGuard: it.dropGuard(), EquipVacancy: 1 << to}
		}
	}
	// A failed order must not consume turn after turn.
	ft.brokenGear &^= command.EquipVacancy
}

// Mirror the stat-affecting attachment in itemAttach without firing messages.
func (w *World) residentGearPreview(e *entity, player *battle.Fighter, from, to int) battle.Fighter {
	preview, inv, next := *e, *e.inv, *player
	inv[to], inv[from] = inv[from], nil
	preview.inv = &inv
	if w.itemDef(inv[to]).AttachFunc == "ITEM_suitEquip" {
		w.refreshEquipmentSuit(&preview)
	}
	next.ChangeEquipment(w.playerFighter(&preview, player.Slot))
	return next
}
