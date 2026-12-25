package world

import "fmt"

// Classify a failed normal STW tick before considering the clinic. Detection
// is read-only unless this campaign has separate consent for early care.
func (w *World) holdTrainingFieldRecovery(e *entity, a fieldRecovery, threshold int, early bool) bool {
	maxHP, maxMP := w.maxHPMP(e)
	if !e.toxicated && w.trainingRecoveryDelay(e, nil, PetSlots+1, e.char.MP) && w.assistMPSlot(e, a, maxMP) >= 0 {
		return true
	}
	if e.toxicated {
		a.spirits = false
	}
	battle, ride := e.pets.Battle, e.pets.Ride
	rideTrigger := a.mountThreshold()
	if battle == ride {
		a.petHP = max(a.petHP, rideTrigger)
		ride = -1
	}
	var reason assistTaskReason
	var conflict string
	check := func(role stwRole, pet *Pet, target, hp, maxHP, trigger int) bool {
		if hp <= 0 || maxHP <= 0 || trigger <= 0 || hp*100 >= threshold*maxHP {
			return false
		}
		setConflict := func(detail string) {
			if conflict == "" {
				reason = assistReasonPetHP
				if pet == nil {
					reason = assistReasonPlayerHP
				}
				conflict = fmt.Sprintf("%s体力%d%%，未到%d%%续练安全线；%s", role, hp*100/maxHP, threshold, detail)
			}
		}
		if w.assistHealingSlot(e, a, pet, maxHP, hp) >= 0 {
			if a.needsHP(hp, maxHP, trigger) {
				return w.trainingRecoveryDelay(e, pet, target, hp)
			}
			if early {
				// Same native choice and per-target delay as the normal tick.
				if w.trainingRecoveryDelay(e, pet, target, hp) {
					return true
				}
				return w.assistHealTarget(e, a, pet, target, maxHP, hp)
			}
			setConflict(fmt.Sprintf("未触发当前%d%%野外补血线", trigger))
			return false
		}
		if a.medicine && a.limitMedicineHP {
			limit := a.medicineHP
			if pet != nil {
				limit = a.petMedicineHP
			}
			if hp*100 >= limit*maxHP && w.pickRecoverySlot(e, true, false, maxHP-hp, recoverySelection{a.hpKey, true}, false) >= 0 {
				setConflict(fmt.Sprintf("现有药品受已设%d%%用药上限限制", limit))
			}
		}
		// Ask the same selector whether a legal, selected spirit would work
		// with full MP, still reserving KeepMP. Only then look for a bottle.
		if !a.spirits || e.char.HP == 0 {
			return false
		}
		reserve := a.mp * maxMP / 100
		slot, cost, _ := w.pickHealingSpirit(e, maxHP-hp, maxMP-reserve, false, pet != nil, false, recoverySelection{a.spiritKey, true})
		needed := reserve + cost
		if slot < 0 || e.char.MP >= needed {
			return false
		}
		mpPolicy := a
		mpPolicy.stwMP = max(a.stwMP, needed)
		if w.assistMPSlot(e, mpPolicy, maxMP) < 0 {
			return false
		}
		if e.char.MP < min(a.stwMP, maxMP) {
			// A normally allowed bottle can already be delayed by the same tick.
			return w.trainingRecoveryDelay(e, nil, PetSlots+1, e.char.MP)
		}
		// Early energy use must be a bottle, not a mixed item that also heals.
		mpPolicy.limitMedicineHP = true
		if early && a.mpKey != "" && w.assistMPSlot(e, mpPolicy, maxMP) >= 0 {
			if w.trainingRecoveryDelay(e, nil, PetSlots+1, e.char.MP) {
				return true
			}
			return w.assistRecoverMP(e, mpPolicy, maxMP)
		}
		setConflict(fmt.Sprintf("气力%d点未低于补气线%d点，但施法并保留%d%%气力至少需%d点；提前补气须在开练前同意并指定气瓶", e.char.MP, a.stwMP, a.mp, needed))
		return false
	}
	if !e.toxicated && check(stwOwner, nil, 0, e.char.HP, maxHP, a.healHP) {
		return true
	}
	for _, role := range [...]struct {
		name          stwRole
		slot, trigger int
	}{{stwBattlePet, battle, a.petHP}, {stwRidePet, ride, rideTrigger}} {
		if pet := w.petAt(e, role.slot); pet != nil && !pet.Away && check(role.name, pet, role.slot+1, pet.HP, w.petMaxHP(pet), role.trigger) {
			return true
		}
	}
	if conflict == "" {
		return false
	}
	w.pausePlayerAssistUntil(e, reason, conflict+"。已原地暂停，未安排付费回诊；请手动恢复或调整设置后继续，也可停止并在重新开练前选择提前恢复。",
		assistResumeCondition{encounterHP: threshold, trainingFieldConflict: true})
	return true
}

func (w *World) trainingRecoveryDelay(e *entity, pet *Pet, target, value int) bool {
	if e.assist.stwAttempts == nil {
		return false
	}
	last := e.assist.stwAttempts[target]
	return last.pet == pet && last.value == value && w.now().Before(last.until)
}
