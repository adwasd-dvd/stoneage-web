package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// The capture estimate assumes serial attacks. Supervised MM practice
// at the anchor has no protected capture target. Recheck the same groups
// using the equipped bow, without assuming that the trainee can attack.
func (w *World) mmBowPracticeReady(e *entity, area *data.EncountArea, slot int) bool {
	m := w.petAt(e, slot)
	if !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || !mmFinalPracticeFloor(e) ||
		m == nil || m.LimitLevel != 79 || !fordTraining(e, m) || m.Alloc != [4]int{50, 50, 50, 50} ||
		e.aiActor.mmPracticeOnly || (!e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget)) ||
		e.pets.Battle != slot || !w.residentBattlePetAvailable(e, slot) || w.petLoyalty(e, m) < residentSafeBattleLoyalty ||
		w.game.Battle.AreaAt(e.floor, e.x, e.y) != area || !w.mmFinalSupplied(e) {
		return false
	}
	probe := *e
	player := w.playerFighter(&probe, 0)
	if player.Weapon != data.ItemBow || player.AttackMin < 2 || player.AttackMin > player.AttackMax || w.mmFreeGroupSpirit(e, player) == nil {
		return false
	}
	bag, copyPet := *e.pets, *m
	bag.Pets[slot], probe.pets = &copyPet, &bag
	return w.residentSamplePressure(e, area, player, w.petFighter(&probe, slot, 5), mmBowPracticePressure)
}

func mmBowPracticePressure(b *battle.Battle, player, pet *battle.Fighter, enemies []*battle.Fighter) (bool, bool) {
	if len(enemies) > player.AttackMin {
		return residentCaptureFightPressure(b, player, pet, enemies)
	}
	// Each living enemy can retaliate before every volley. No credit for
	// crits, pet damage, magic, or initiative. Keep the same injury limits.
	incomingPlayer, incomingPet := 0, 0
	for _, foe := range enemies {
		hit := b.EstimateNormalHit(player, foe)
		if hit <= 0 {
			return true, true
		}
		rounds := (foe.HP + hit - 1) / hit
		incomingPlayer += rounds * b.EstimateNormalHit(foe, player)
		incomingPet += rounds * b.EstimateNormalHit(foe, pet)
	}
	return residentIncomingPressure(player, pet, incomingPlayer, incomingPet)
}
