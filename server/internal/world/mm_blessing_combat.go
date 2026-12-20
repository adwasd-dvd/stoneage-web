package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func (w *World) mmBlessingFight(e *entity, ft *fight) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || ft.room.npc == nil || ft.room.pvp || len(ft.room.members) != 1 || e.floor != 32010 && e.floor != 32020 {
		return false
	}
	r := e.aiActor.resident
	return r.script != nil && r.script.cavePets != nil && r.script.cavePets.stillTravelling(e) && e.aiActor.mmTarget != nil && e.aiActor.mmTarget == w.petAt(e, ft.pet)
}

func (w *World) mmBlessingHeal(e *entity, ft *fight, player *battle.Fighter, enemies int, enabled bool) *battle.Command {
	// An ordinary recovery command targets just one slot. The group
	// spirit must target the caster's whole side, including the escort.
	if !enabled {
		return nil
	}
	pet := ft.b.F[ft.slot+5]
	if !pet.Alive() || player.Status() == battle.StNocast || enemies < 2 || player.MaxHP-player.HP < 60 && pet.MaxHP-pet.HP < 180 {
		return nil
	}
	// The free weapon spirit (#23) selects either whole side. Always
	// choose our own. A stronger paid single-target spell on another
	// slot must not mask it or inherit this group command.
	m, cost := w.equipMagic(e, data.SlotArm)
	if !recoverySpirit(m) || cost != 0 || m.Field == 2 ||
		(m.Target != data.MagicTargetAllMySide && m.Target != data.MagicTargetWholeOtherSide) || !magicTargetValid(m, 20+player.Side(), player.Slot) {
		return nil
	}
	return &battle.Command{Kind: battle.Magic, Target: 20 + player.Side(), Magic: m}
}
