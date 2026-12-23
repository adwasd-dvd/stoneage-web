package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
)

// Only explicit script selections (set/chpet) survive a pause. A native
// hunt, escort or training session owns its own temporary formation.
type scriptPetOrder struct {
	Slot   int    `json:"slot"` // -1 is a deliberate recall
	Digest string `json:"digest"`
	pet    *Pet   // resolved once when loading this roster, never by name
}

func scriptPetDigest(p *Pet) string {
	raw, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (p *scriptPetOrder) matches(b *petBag, slot int) bool {
	if p == nil {
		return true
	}
	if p.Slot != slot {
		return false
	}
	if slot == -1 {
		return p.pet == nil && (p.Digest == "" || p.Digest == scriptPetDigest(nil))
	}
	return slot >= 0 && slot < PetSlots && p.pet != nil && b.Pets[slot] == p.pet &&
		p.pet.HP > 0 && !p.pet.Away && !p.pet.Guard && p.pet.CommissionID == 0 && !p.pet.incubating() && b.Standby&(1<<slot) == 0
}

func (p *scriptPetOrder) snapshot() *scriptPetOrder {
	if p == nil {
		return nil
	}
	return &scriptPetOrder{Slot: p.Slot, Digest: scriptPetDigest(p.pet), pet: p.pet}
}

// Like a human training checkpoint, bind the saved slot to its actual
// record at login. Never select, mount or reassign a pet on resume.
func (p *scriptPetOrder) bind(b *petBag) {
	if p == nil {
		return
	}
	p.pet = nil
	if p.Slot < 0 || p.Slot >= PetSlots || p.Digest == "" || p.Digest != scriptPetDigest(b.Pets[p.Slot]) {
		return
	}
	// Neither the game nor the save supplies a unique pet identifier.
	// Ambiguous records cannot establish which animal the script selected.
	matches := func(other *Pet) bool { return other != nil && scriptPetDigest(other) == p.Digest }
	for i, other := range b.Pets {
		if i != p.Slot && matches(other) {
			return
		}
	}
	if matches(b.Following) || slices.ContainsFunc(b.Pool, matches) {
		return
	}
	p.pet = b.Pets[p.Slot]
}

func validScriptOrders(b *petBag, battle, ride *scriptPetOrder) bool {
	if battle == nil && ride == nil {
		return true
	}
	return b != nil && (b.Battle < 0 || b.Ride != b.Battle) && battle.matches(b, b.Battle) && ride.matches(b, b.Ride)
}

func (s *residentScriptResume) validScriptPets(b *petBag) bool {
	return validScriptOrders(b, s.BattleOrder, s.RideOrder) &&
		(s.BattleOrder == nil || s.BattleOrder.Digest != "") && (s.RideOrder == nil || s.RideOrder.Digest != "")
}

// Older snapshots did not record explicit choices. Replaying a script
// command to guess a pet by its current name or slot could select a spare.
// An already-returned child is absent from the frame stack. Branches can
// also jump backwards, so checking only the prefix before the current PC
// would miss an earlier selection. Only legacy checkpoints need this scan.
func (w *World) unknownPetOrder(program *activities.Script) bool {
	code, err := script2Code(program, w.aiActors.scripts, 0)
	if err != nil {
		return true
	}
	for _, line := range code {
		switch scriptArg(line, 0) {
		case "chpet":
			return true
		case "set":
			if target := scriptArg(line, 1); target == "锁定战宠" || target == "锁定骑宠" || strings.HasPrefix(target, "@") {
				return true
			}
		}
	}
	return false
}

// Wake-up maintenance and field recovery run before the interpreter gets
// its first slot. Do not let them select a substitute in that gap.
func (w *World) pendingScriptFormation(e *entity) bool {
	if e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.owner != nil || w.aiActors == nil || !w.aiActors.adaptiveTraining {
		return false
	}
	r := e.aiActor.resident
	cp := r.scriptCheckpoint
	return r.script == nil && !r.returning && r.sharedAssist == nil && e.assistTask == nil &&
		cp != nil && cp.Resident != nil && (cp.Resident.BattleOrder != nil || cp.Resident.RideOrder != nil) &&
		!cp.stalled() && !cp.expired(w.now(), residentCheckpointMaxAge) && cp.Resident.validScriptPets(e.pets)
}

func (cp *scriptCheckpoint) recalledBattlePet(b *petBag, now time.Time) bool {
	return cp != nil && cp.Resident != nil && cp.Resident.OrdersKnown && cp.Resident.BattleOrder != nil &&
		cp.Resident.BattleOrder.Slot == -1 && b.Battle == -1 && cp.Resident.BattleOrder.Digest == scriptPetDigest(nil) &&
		!cp.stalled() && !cp.expired(now, residentCheckpointMaxAge)
}
