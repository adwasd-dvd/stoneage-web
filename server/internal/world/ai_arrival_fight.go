package world

import (
	"slices"

	"sa/server/internal/battle"
)

func (run *residentScriptRun) huntTarget(foe *battle.Fighter) bool {
	if run != nil && run.arrival != nil && run.fish != nil {
		return run.fish.matches(foe)
	}
	if run == nil || foe == nil || foe.Level != 1 {
		return false
	}
	if run.arrival != nil {
		return run.arrival.pet != "" && foe.Name == run.arrival.pet
	}
	return run.entryID == residentCaptureScript.ID && foe.Name == run.catchNames
}

// A directed hunt only changes solo wild encounters. Plan both commands
// together so the pet cannot retarget the baby after another enemy dies.
func (w *World) commandArrivalCapture(e *entity, run *residentScriptRun, player *battle.Fighter) bool {
	ft := e.fight
	room := ft.room
	if room.practiceArea == nil || room.pvp || room.onEnd != nil || room.npc != nil ||
		len(room.members) != 1 || e.party != nil || slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
		return false
	}
	pet := ft.b.F[ft.slot+5]
	guardPet := pet.Alive() && ft.pet >= 0 && ft.petCmd == nil
	if guardPet {
		defer func() {
			if ft.petCmd == nil {
				ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
			}
		}()
	}
	if ft.cmd != nil || !player.Alive() {
		return true
	}
	ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
	if !w.katanHuntValid(e, run) || !run.isPatrolEncounter(room.practiceArea) || run.huntCaught || e.aiActor.resident.returning || player.HP*2 < player.MaxHP ||
		e.pets.free() < 0 || ft.babyCaptureAttempts >= 4 || residentBattlePetMayFall(ft, pet) {
		return true
	}
	var baby, other *battle.Fighter
	for _, foe := range ft.b.F {
		if !foe.Alive() || !foe.Enemy() {
			continue
		}
		if run.huntTarget(foe) && foe.Seed != nil && foe.Seed.Capture && w.canCapture(e, foe) {
			baby = foe
		} else if other == nil || foe.HP < other.HP {
			other = foe
		}
	}
	if baby == nil {
		return true
	}
	_, incoming, _, _, _ := w.residentCombatTarget(e, player, baby.Slot)
	if w.residentShouldRetreat(e, player, incoming, false) || incoming >= player.HP {
		return true
	}
	// BATTLE_TargetAdjust can redirect a capture to another surviving enemy.
	// At a verified destination, lock the catch instead of fighting the pack.
	if other != nil && run.arrival == nil {
		if player.NormalMelee() {
			ft.cmd = &battle.Command{Kind: battle.Attack, Target: other.Slot}
		}
		return true
	}
	if other == nil && guardPet && ft.b.Turn < 4 {
		if mercy := w.residentCaptureMercy(e, baby.Slot); mercy != nil {
			ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
			ft.petCmd = mercy
			run.noteFordCapture(e, baby, true)
			return true
		}
	}
	if run.fish != nil && battle.CaptureRate(player, baby) <= 1 && player.NormalMelee() && ft.b.Turn < 8 {
		ft.cmd = &battle.Command{Kind: battle.Attack, Target: baby.Slot}
		return true
	}
	if battle.CaptureRate(player, baby) > 1 {
		ft.cmd = &battle.Command{Kind: battle.Capture, Target: baby.Slot}
		if run.arrival != nil {
			ft.cmd.CaptureOnly = baby
		}
		ft.babyCaptureAttempts++
		run.noteFordCapture(e, baby, true)
	} else {
		run.noteFordCapture(e, baby, false)
	}
	return true
}
