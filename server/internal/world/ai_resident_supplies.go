package world

import (
	"fmt"
	"math"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func (w *World) healingSpirit(e *entity, missing, mp int, combat, other, economical bool) (slot, cost int, magic *data.Magic) {
	return w.healingSpiritChoice(e, missing, mp, combat, other, economical, "")
}

func (w *World) healingSpiritChoice(e *entity, missing, mp int, combat, other, economical bool, key string) (slot, cost int, magic *data.Magic) {
	return w.pickHealingSpirit(e, missing, mp, combat, other, economical, recoverySelection{key: key})
}

func (w *World) pickHealingSpirit(e *entity, missing, mp int, combat, other, economical bool, choice recoverySelection) (slot, cost int, magic *data.Magic) {
	best := -1
	if !economical {
		best = math.MinInt
	}
	slot = -1
	for i := range data.EquipSlots {
		m, price := w.equipMagic(e, i)
		if !recoverySpirit(m) || price > mp || combat && m.Field == 2 || !combat && m.Field == 1 ||
			other && m.Func != "MAGIC_OtherRecovery" {
			continue
		}
		if choice.key != "" && w.fieldSpiritKey(e.inv[i], m) != choice.key {
			continue
		}
		heal := argNum(" "+m.Option, " ", 0)
		if heal <= 0 {
			continue
		}
		if choice.first {
			return i, price, m
		}
		score := min(heal, missing)*4 - 3*price
		if score > best {
			slot, cost, magic, best = i, price, m, score
		}
	}
	return
}

func recoverySpirit(m *data.Magic) bool {
	return m != nil && (m.Func == "MAGIC_Recovery" || m.Func == "MAGIC_OtherRecovery")
}

func (w *World) itemSpiritValue(def *data.ItemDef, item *Item) int {
	if def == nil || w.game.Battle == nil {
		return 0
	}
	id, cost := def.MagicID, def.MagicMP
	if item != nil && item.Magic != nil {
		id, cost = item.Magic[0], item.Magic[1]
	}
	m := w.game.Battle.Magics[id]
	if !recoverySpirit(m) {
		return 0
	}
	return residentRecoveryValue(m, cost)
}

func residentRecoveryValue(m *data.Magic, cost int) int {
	if !recoverySpirit(m) {
		return 0
	}
	heal := argNum(" "+m.Option, " ", 0)
	if heal <= 0 {
		return 0
	}
	// Keep both the amount restored and the MP burden visible in equipment
	// comparisons. A flat cap made Lv1, Lv2 and Lv3 spirits tie, even though a
	// resident can restore substantially more HP per bottle with the stronger
	// spell. The diminishing MP term avoids letting a zero-MP spirit swamp all
	// ordinary combat stats while still rewarding lower-cost recovery.
	return 28 + heal/4 + 60/max(1, cost+1)
}

// Pick the least wasteful affordable heal from equipped spirits. Field and
// battle actions have separate native availability and target rules.
func (w *World) residentHealingSpirit(e *entity, missing, mp int, combat, other bool) (slot, cost int, magic *data.Magic) {
	return w.healingSpirit(e, missing, mp, combat, other, true)
}

// When a hurt mount has been dismounted, consider its recovered combat
// value before spending supplies on it. Keep the assigned battle pet.
func (w *World) residentRecoveryPetSlots(e *entity) [2]int {
	slots := [2]int{e.pets.Battle, e.pets.Ride}
	if slots[1] >= 0 || slots[0] < 0 || w.game.Ride == nil || e.char.Pig > 0 {
		return slots
	}
	best := w.residentMountValue(e, nil)
	for slot, pet := range e.pets.Pets {
		if slot == slots[0] || !w.residentBattlePetAvailable(e, slot) || w.rideInfo(e, pet) != "ok" {
			continue
		}
		recovered := *pet
		recovered.HP = w.petMaxHP(pet)
		if pet.HP < recovered.HP {
			if value := w.residentMountValue(e, &recovered); value > best {
				best, slots[1] = value, slot
			}
		}
	}
	return slots
}

func (w *World) residentFieldSpirit(e *entity, hp int, traveling bool) bool {
	healthGap, petGap := max(20, hp/4), 3
	if traveling {
		healthGap, petGap = max(1, hp/5), 4
	}
	target, missing := 0, hp-e.char.HP
	if e.char.HP < 0 || missing < healthGap {
		worst := 0
		for _, slot := range w.residentRecoveryPetSlots(e) {
			if slot < 0 || slot >= len(e.pets.Pets) {
				continue
			}
			pet := e.pets.Pets[slot]
			if pet == nil || pet.Away || pet.HP <= 0 {
				continue
			}
			maxHP := w.petMaxHP(pet)
			deficit := maxHP - pet.HP
			if deficit >= max(20, maxHP/petGap) && deficit*100/maxHP > worst {
				target, missing, worst = slot+1, deficit, deficit*100/maxHP
			}
		}
		if target == 0 {
			return false
		}
	}
	slot, cost, magic := w.residentHealingSpirit(e, missing, e.char.MP, false, target != 0)
	if slot < 0 {
		return false
	}
	if w.useDanaRation(e, target, missing, cost) {
		return true
	}
	w.recordResidentSpiritUse(e, magic, cost, "野外续航")
	w.magicUseField(e, slot, target)
	return true
}

// Use a native field ration on a living battle pet or mount when equipped
// spirits cannot heal it. Use a larger health buffer for the sea route.
func (w *World) recoverResidentFieldPet(e *entity) bool {
	minimumDeficit := 50
	r := e.aiActor.resident
	if route := residentNativeRouteByID(r.nativeRouteID); e.floor == 31401 ||
		r.trainingRoute != nil && r.trainingRoute.floor == 31401 || route != nil && route.Approach == "giiru-sea" {
		minimumDeficit = 25
	}
	var target *Pet
	missing, worst := 0, 0
	for _, slot := range w.residentRecoveryPetSlots(e) {
		pet := w.petAt(e, slot)
		if pet == nil || pet.Away || pet.HP <= 0 {
			continue
		}
		maxHP := w.petMaxHP(pet)
		deficit := (maxHP - pet.HP) * 100 / maxHP
		threshold := minimumDeficit
		// A funded departure needs a fit escort. Use the existing field
		// ration before retrying, and only when no other escort qualifies.
		if slot == e.pets.Battle && pet.HP*4 < maxHP*3 && pet.Level+12 >= e.char.Level && w.fundedQuestInVillage(e) &&
			w.residentBattlePetAvailable(e, slot) && w.petLoyalty(e, pet) >= 45 && w.residentQuestTravelPet(e) < 0 {
			threshold = min(threshold, 25)
		}
		if pet == r.practicePet || e.aiActor.goal == residentAbuPetPracticeGoal && slot == e.pets.Battle {
			threshold = min(threshold, 25)
			// A 44–46 group can take a trainee below half HP in one fight.
			if pet == r.practicePet && fordTraining(e, pet) {
				threshold = 15
			}
		}
		if deficit >= threshold && deficit > worst {
			target, missing, worst = pet, maxHP-pet.HP, deficit
		}
	}
	if target == nil {
		return false
	}
	// At the final MM camp we carry an other-target spirit. Use it
	// at the trainee's 15% injury threshold instead of exhausting the
	// return supplies before the normal spirit trigger (25%).
	if target == r.practicePet && e.aiActor.owner == nil && e.aiActor.entity == e && e.party == nil && !e.busy() && e.assistTask == nil && e.window == nil && mmFinalPracticeFloor(e) && target.LimitLevel == 79 && fordTraining(e, target) && target == w.petAt(e, e.pets.Battle) {
		if slot, cost, magic := w.residentHealingSpirit(e, missing, e.char.MP, false, true); slot >= 0 && cost == 0 {
			before := target.HP
			w.magicUseField(e, slot, e.pets.Battle+1)
			if target.HP > before {
				w.recordResidentSpiritUse(e, magic, cost, "野外续航")
				return true
			}
		}
	}
	slot := w.residentRecoverySlotFor(e, true, false, missing)
	if slot < 0 {
		return false
	}
	def := w.itemDef(e.inv[slot])
	before := target.HP
	w.useRecoveryField(e, e, slot, def, target)
	w.recordAIProfile(e.aiActor, "补给", fmt.Sprintf("用%s为%s恢复 %d 点耐久", def.Name, target.displayName(), target.HP-before))
	return true
}

func (w *World) prepareResidentGuardPets(e *entity) bool {
	run := e.aiActor.resident.script
	if run == nil || run.activityID == "" || run.casualtyCost == 0 {
		return false
	}
	active, ridden := w.petAt(e, e.pets.Battle), w.petAt(e, e.pets.Ride)
	for slot, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.Guard || pet != active && pet != ridden &&
			pet != run.entryBattlePet && pet != run.entryMount {
			continue
		}
		if pet == run.entryBattlePet && pet != active && active != nil && active.HP*4 >= 3*w.petMaxHP(active) ||
			pet == run.entryMount && pet != ridden && ridden != nil && ridden.HP*4 >= 3*w.petMaxHP(ridden) {
			continue
		}
		hp := w.petMaxHP(pet)
		if pet.HP*4 >= 3*hp {
			continue
		}
		if magicSlot, cost, magic := w.residentHealingSpirit(e, hp-pet.HP, e.char.MP, false, true); magicSlot >= 0 {
			w.recordResidentSpiritUse(e, magic, cost, "守关前恢复宠物")
			w.magicUseField(e, magicSlot, slot+1)
			return true
		}
		if supply := w.residentRecoverySlotFor(e, true, false, hp-pet.HP); supply >= 0 {
			def := w.itemDef(e.inv[supply])
			w.useRecoveryField(e, e, supply, def, pet)
			w.recordAIProfile(e.aiActor, "补给", "守关前用"+def.Name+"恢复"+pet.displayName())
			return true
		}
	}
	w.improveResidentBattlePet(e)
	w.maintainAIActorMount(e)
	return false
}

func (w *World) residentBattleSpirit(e *entity, player *battle.Fighter) *battle.Command {
	if e.fight == nil || player.Status() == battle.StNocast {
		return nil
	}
	target := player
	hp, mountHP, missing := residentBattleHealthAfterAid(e.fight.room, player)
	mountUrgent := mountHP > 0 && mountHP*5 < player.Ride.MaxHP*2
	if hp*5 >= player.MaxHP*3 && !mountUrgent {
		pet := e.fight.b.F[e.fight.slot+5]
		playerAtRisk := player.HP*4 < player.MaxHP*3 && (e.fight.room.pvp || residentConcentratedPressure(e.fight, player, -1) >= hp)
		if playerAtRisk || !residentBattlePetAtRisk(e.fight, pet) {
			return nil
		}
		target = pet
		_, _, missing = residentBattleHealthAfterAid(e.fight.room, pet)
	}
	if missing <= 0 {
		return nil
	}
	_, cost, magic := w.residentHealingSpirit(e, missing, player.MP, true, target != player)
	if magic == nil {
		return nil
	}
	return &battle.Command{Kind: battle.Magic, Target: target.Slot, Magic: magic, MP: cost}
}

func (w *World) recordResidentSpiritUse(e *entity, magic *data.Magic, cost int, use string) {
	r := e.aiActor.resident
	if w.now().Before(r.nextSpiritNote) {
		return
	}
	r.nextSpiritNote = w.now().Add(time.Minute)
	w.recordAIProfile(e.aiActor, "精灵续航", fmt.Sprintf("%s使用%s，消耗 %d 气力", use, magic.Name, cost))
}

func (w *World) residentHasHealingSpirit(e *entity) bool {
	for slot := range data.EquipSlots {
		if m, _ := w.equipMagic(e, slot); recoverySpirit(m) {
			return true
		}
	}
	return false
}

type residentSupplyPurchase struct {
	shop  *entity
	good  shopGood
	count int
}

const residentGearPreparationLevel = 42

func (w *World) residentSupplyAt(e *entity, floor int, energy bool) residentSupplyPurchase {
	var best residentSupplyPurchase
	free := w.freeBagSlots(e)
	if free == 0 {
		return best
	}
	if !energy {
		shops := make([]*entity, 0, len(w.floors[floor]))
		for _, n := range w.floors[floor] {
			shops = append(shops, n)
		}
		return w.residentEquipmentPurchase(e, shops)
	}
	// Energy medicine only feeds a recovery spirit: buy below half energy,
	// enough for one trip and at most two, from an eighth of spare gold.
	budget := w.residentDiscretionaryGold(e) / 8
	_, maxMP := w.maxHPMP(e)
	if budget <= 0 || !w.residentHasHealingSpirit(e) || free < 8 || e.char.MP*2 >= maxMP {
		return best
	}
	return w.energySupplyOffer(e, floor, budget, w.energyShortfall(e, maxMP-e.char.MP), 6)
}
