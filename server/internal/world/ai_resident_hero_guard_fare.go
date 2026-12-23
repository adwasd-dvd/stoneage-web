package world

import (
	"slices"
	"time"
)

// The rescue can run inside a different script. Attribute the loss to the
// actual guardian, not to the script that happened to bring us there.
func heroRescueGuard(n *entity) bool {
	return n != nil && n.floor == 5510 && n.npc != nil && slices.Contains(n.npc.Args, "file:poru/boss.arg")
}

// Immutable negative evidence. This never carries a ticket or authorizes a purchase.
type heroGuardLoss struct {
	At    time.Time
	Build residentTrainingLoadout
}

func (w *World) noteHeroGuardOutcome(e *entity, ft *fight, result string) {
	if !isResident(e) || e.aiActor.owner != nil || !heroRescueGuard(ft.room.npc) {
		return
	}
	r := e.aiActor.resident
	if result == "win" {
		r.heroGuard = nil
		return
	}
	if result == "lose" && ft.initialTrainingLoadout != nil && len(ft.room.members) == 1 && e.eventNow(63) && !e.eventDone(63) {
		r.heroGuard = &heroGuardLoss{At: w.now(), Build: *ft.initialTrainingLoadout}
	}
}

func (loss *heroGuardLoss) recent(now time.Time) bool {
	return loss != nil && now.Before(loss.At.Add(residentScriptFailMemory))
}

// Called only for a missing paid entry feather. Preserve free attempts.
// A small gear purchase alone must not count as a safer party.
func (w *World) holdHeroGuardFare(e *entity) bool {
	loss, now := e.aiActor.resident.heroGuard, w.now()
	if !loss.recent(now) || !e.eventNow(63) || e.eventDone(63) {
		return false
	}
	if now.Before(loss.At.Add(residentScriptDeathHold)) {
		return true
	}
	return !w.residentTrainingLoadout(e).saferForPaidRetry(loss.Build)
}

func (current residentTrainingLoadout) saferForPaidRetry(previous residentTrainingLoadout) bool {
	return current.improvesOn(previous) && current.clearlyStrongerThan(previous)
}
