package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Charging changes attack from turn to turn. Weight it once, so that
// a wounded front-row opponent is not repeatedly abandoned mid-fight.
func mmGuardFocus(b *battle.Battle, target int) int {
	best := b.F[target]
	for _, foe := range b.F {
		if foe.Alive() && foe.Enemy() && foe.Slot%battle.SideOffset >= battle.SideOffset/2 &&
			foe.Atk*best.HP > best.Atk*foe.HP {
			best = foe
		}
	}
	return best.Slot
}

// Use an actual unreserved ration at the guard, after the normal
// preparation checks. No new purchases or changes to the cave pair.
func (w *World) mmGuardRation(e *entity) bool {
	if e.floor != 32010 && e.floor != 32020 || w.aiActors == nil || !w.aiActors.petFirstCampaign ||
		!residentCampaignProfile(e) || e.aiActor.owner != nil || e.party != nil || e.pets == nil || e.inv == nil ||
		e.busy() || e.window != nil || e.assistTask != nil || e.aiActor.commission.State == "accepted" {
		return false
	}
	r := e.aiActor.resident
	p := e.aiActor.mmTarget
	if r.script == nil || r.script.cavePets == nil || p == nil || p != w.petAt(e, e.pets.Battle) || !r.script.cavePets.stillTravelling(e) {
		return false
	}
	if hp, _ := w.maxHPMP(e); e.char.HP > 0 && e.char.HP*100 < hp*96 {
		return w.useMMRation(e, nil)
	}
	return p.HP > 0 && p.HP*100 < w.petMaxHP(p)*94 && w.useMMRation(e, p)
}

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
	m := w.mmFreeGroupSpirit(e, player)
	if m == nil {
		return nil
	}
	return &battle.Command{Kind: battle.Magic, Target: 20 + player.Side(), Magic: m}
}

func (w *World) mmFreeGroupSpirit(e *entity, player *battle.Fighter) *data.Magic {
	// The free weapon spirit (#23) selects either whole side. Always
	// choose our own. A stronger paid single-target spell on another
	// slot must not mask it or inherit this group command.
	m, cost := w.equipMagic(e, data.SlotArm)
	if !recoverySpirit(m) || cost != 0 || m.Field == 2 ||
		(m.Target != data.MagicTargetAllMySide && m.Target != data.MagicTargetWholeOtherSide) || !magicTargetValid(m, 20+player.Side(), player.Slot) {
		return nil
	}
	return m
}

// With a single wild opponent the bound escort still attacks while the
// hunter casts. Recover before the last target disappears, instead of
// spending MP on a wounded escort after every fight. Do not delay a finish.
func (w *World) mmStoneAid(e *entity, ft *fight, player *battle.Fighter, enabled bool) *battle.Command {
	if !enabled || player.Status() == battle.StNocast || !player.Alive() || !ft.b.F[ft.slot+5].Alive() || ft.room.practiceArea == nil || ft.room.npc != nil || ft.room.pvp || len(ft.room.members) != 1 || e.fight != ft {
		return nil
	}
	pet := ft.b.F[ft.slot+5]
	if player.MaxHP-player.HP < 65 && pet.MaxHP-pet.HP < 90 {
		return nil
	}
	a := e.aiActor
	if a.mmTarget == nil || a.mmBinding.resolve(e) != a.mmTarget || w.petAt(e, ft.pet) != a.mmTarget {
		return nil
	}
	m := w.stoneCampaignTrainee(e)
	if m == nil {
		return nil
	}
	h := w.stoneCampaignTarget(e, m)
	if h.Floor != e.floor || h.X != e.x || h.Y != e.y || ft.room.practiceArea != w.game.Battle.AreaAt(e.floor, e.x, e.y) {
		return nil
	}
	magic := w.mmFreeGroupSpirit(e, player)
	if magic == nil {
		return nil
	}
	return &battle.Command{Kind: battle.Magic, Target: 20 + player.Side(), Magic: magic}
}

// A healthy character can fall in one volley even when the estimate
// for ordinary hits is low. While outnumbered, let the veteran attack
// and guard the player. Finish when possible. Heal once either ally needs more than a top-up.
func mmGuardBurst(player, pet *battle.Fighter, enemies, incoming int) bool {
	if enemies < 3 || !player.Alive() || !pet.Alive() {
		return false
	}
	// A charged attack can take the rider down even after an ordinary
	// group heal. Guard through the spike, then heal on the next lull.
	if player.HP*2 >= player.MaxHP && incoming*2 >= player.HP && pet.HP*3 >= pet.MaxHP {
		return true
	}
	// A bow can thin a large group on a quiet round. Waiting for the
	// escort alone gives charging enemies many more volleys.
	return !(player.Weapon == data.ItemBow && player.AttackMin >= 5) && enemies >= 7 && player.HP*10 >= player.MaxHP*9 && pet.HP*4 >= pet.MaxHP*3
}

// In the final supervised practice fight only, use the weapon's free
// side heal before the next field ration. Keep ordinary finish, retreat
// and capture priorities. Limit this to the opening two orders (Turn starts at zero).
func (w *World) mmFinalPracticeAid(e *entity, ft *fight) bool {
	if !mmFinalPracticeFloor(e) || w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) ||
		ft.b.Turn > 1 || ft != e.fight || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil ||
		ft.room.practiceArea == nil || len(ft.room.members) != 1 || e.party != nil || e.aiActor.owner != nil ||
		e.pets == nil || e.inv == nil || e.pets.Battle != ft.pet || ft.pet < 0 {
		return false
	}
	a := e.aiActor
	m := a.resident.practicePet
	return m != nil && m == w.petAt(e, ft.pet) && m.LimitLevel == 79 && m.Alloc == [4]int{50, 50, 50, 50} &&
		fordTraining(e, m) && !a.mmPracticeOnly && (a.mmCareOnly || a.mmTarget != nil && a.mmBinding.resolve(e) == a.mmTarget)
}
