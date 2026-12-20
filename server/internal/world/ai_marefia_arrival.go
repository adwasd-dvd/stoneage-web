package world

import (
	"fmt"

	"sa/server/internal/activities"
)

// A route completing only proves travel. Check the registered endpoint and
// the actual owner's capped pet before attempting the separate conversation.
func (w *World) residentSceneryArrival(e *entity, program *activities.Script, level int) (string, bool) {
	d := w.importedAssistRoutes[program.ID]
	pick := w.pickSceneryPet(e, level, d.floor, false)
	return w.talkToSceneryPet(e, program, level, pick)
}

// Use the validated candidate throughout the same world tick. A fresh
// first-slot search here could select an ineligible pet during recovery.
func (w *World) talkToSceneryPet(e *entity, program *activities.Script, level int, pick sceneryPick) (string, bool) {
	d := w.importedAssistRoutes[program.ID]
	if d.program != program || e.floor != d.floor || e.x != d.anchor.x || e.y != d.anchor.y ||
		e.aiActor.owner != nil || e.busy() || e.party != nil || e.bus != nil || e.window != nil || e.follow != nil || e.assistTask != nil || e.char.HP == 0 {
		return "", false
	}
	return w.runMMScenery(e, pick)
}

// Both executors reserve the original slot and save the cap and flowers
// together. PET_Talkfunc still decides which dialogue actually runs.
func (w *World) runMMScenery(e *entity, pick sceneryPick) (string, bool) {
	pet, next := pick.pet, pick.next
	if pet == nil || e.pets.Pets[pick.slot] != pet || w.petDropBlock(e, pick.slot) != "" {
		return "", false
	}
	if pet.Level == 65 && w.freeBagSlots(e) < 3 {
		return "MM 对话暂缓，请先留三个道具空位接收三朵花", false
	}
	x, y, ok := w.sceneryDropPosition(e)
	if !ok {
		return "MM 对话暂缓，周围没有空位", false
	}
	// Reserve the original slot throughout this single world-loop call.
	// A normal drop would save an empty slot before the item grant and
	// the pickup. No other command can claim the temporary ground object.
	o := w.putGround(e.floor, x, y, "pet", pet.displayName(), w.petSprite(pet), &ground{pet: pet, owner: e.char.ID})
	defer w.removeGround(o)
	w.face(e, o)
	// EVENTRUN7 gives flowers before updating the cap. The caller saves
	// after both changes, so an intermediate item save cannot duplicate them.
	if e.aiActor != nil {
		e.aiActor.inSceneryTalk = true
		defer func() { e.aiActor.inSceneryTalk = false }()
	} else {
		e.savingFollowTalk = true
		defer func() {
			e.savingFollowTalk = false
			w.petsChanged(e)
		}()
	}
	w.petTalk(e, o, "")
	if win := e.window; win != nil && win.npc == o.id {
		w.dismissWindow(e)
	}
	if pet.LimitLevel == next {
		return fmt.Sprintf("MM 对话已完成，上限升至 %d 级", next), true
	}
	if e.floor == 5578 && pet.Level == 25 {
		return "MM 对话后上限未变，已收回。请在飞龙场再次对话。", false
	}
	return "MM 对话后上限未变，已收回", false
}

func (w *World) sceneryDropPosition(e *entity) (int, int, bool) {
	for i := range MOVE {
		m := MOVE[(e.dir+i)%len(MOVE)]
		x, y := e.x+m[0], e.y+m[1]
		if !w.tileFree(e.floor, x, y, "item", "gold", "pet", "char") {
			continue
		}
		if _, warp := w.game.WarpAt(e.floor, x, y); warp {
			continue
		}
		return x, y, true
	}
	return 0, 0, false
}

func (w *World) sceneryPetAvailable(e *entity, slot, level int) bool {
	pet := e.pets.Pets[slot]
	if pet == nil || (pet.TempNo != transPetRebel && pet.TempNo != transPetRebl2) || pet.Level != level || pet.LimitLevel != level || pet.Owner != e.char.ID ||
		pet.Away || pet.Guard || pet.HP <= 0 || pet.CommissionID != 0 || pet.MailItem != nil || petDropRestriction(e, slot) != "" || !w.canCareForPet(e, pet) {
		return false
	}
	return true
}

// Recheck at dispatch and again on arrival. No pet slot or identity is cached.
func (w *World) residentSceneryPet(e *entity, level, destination int) (*Pet, int) {
	pick := w.pickSceneryPet(e, level, destination, false)
	if pick.pet != nil && e.floor == destination && w.petDropBlock(e, pick.slot) != "" {
		return nil, 0
	}
	return pick.pet, pick.next
}

type sceneryPick struct {
	pet        *Pet
	slot, next int
}

// Only an interrupted task needs quest evidence. Ordinary native visits
// still use the pet dialogue rules, including for a gifted spirit.
func (w *World) pickSceneryPet(e *entity, level, destination int, resuming bool) sceneryPick {
	if resuming && (!e.eventDone(70) || !w.hasItem(e, 19624)) {
		return sceneryPick{}
	}
	for slot, pet := range e.pets.Pets {
		if !w.sceneryPetAvailable(e, slot, level) || resuming && pet.TempNo == transPetRebl2 && !e.eventDone(180) {
			continue
		}
		if floor, next := w.marefiaScenery(pet.TempNo, level, destination); floor == destination && next > level {
			return sceneryPick{pet, slot, next}
		}
	}
	return sceneryPick{}
}

func (w *World) residentSceneryReady(e *entity, program *activities.Script, level int) bool {
	if kinzoCrossing(program.ID) != 0 && !kinzoBattle.ready(w, e) {
		return false
	}
	d := w.importedAssistRoutes[program.ID]
	if w.mmFlightBlock(e, program.ID) != "" || kinzoWrongBank(e, program.ID) || d.program != program || e.aiActor.owner != nil || e.follow != nil || level == 65 && w.freeBagSlots(e) < 3 {
		return false
	}
	if (program.ID == katanSceneryID || program.ID == mmKatanFromCamp) && !katanBattle.ready(w, e) {
		return false
	}
	if program.ID == mineSceneryID {
		if !w.mineReady(e) {
			return false
		}
	}
	pet, _ := w.residentSceneryPet(e, level, d.floor)
	if pet != nil && program.ID == mmQuarryFull && w.beforeQuarry(e) && w.quarryRisk(e) != 0 {
		return false
	}
	return pet != nil
}
