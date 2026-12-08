package world

import (
	"fmt"
	"sa/server/internal/activities"
)

const spiritKingFloor = 32021

var residentRebirthScript = activities.Script{
	ID: "native-character-rebirth", Title: "精灵王人物转生",
	Purpose:  "核对转生条件、分配剩余点数，与精灵王走完原生对话。",
	Category: "任务", AutoMinLevel: transMinLevel, Code: [][]string{{"rebirth"}},
	Entries: []activities.ScriptEntry{{Floor: spiritKingFloor, Anchor: activities.Point{31, 28}}, {Floor: spiritKingFloor, Anchor: activities.Point{29, 57}}},
}

func residentRebirthCavePlan(id string) bool {
	return id == "dark-cave-entry" || id == "dark-cave-maze" || id == "dark-cave-upper"
}

func (w *World) residentRebirthNPC(e *entity) *entity {
	if e.floor != spiritKingFloor {
		return nil
	}
	npc, _ := w.characterRebirthReadiness(e)
	return npc
}

func (w *World) stepResidentRebirth(e, n *entity) (bool, string) {
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		r := e.aiActor.resident
		if (r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
			return false, "找不到通往精灵王的原生道路"
		}
		w.walkAIResident(e, goal)
		return false, ""
	}
	if n.npc.Function == "WarpMan" {
		if !w.passRebirthGate(e, n) {
			return false, "守门人未放行"
		}
		return false, ""
	}
	w.distributeResidentPoints(e, e.char.Points, e.char.Level)
	if !w.runCharacterRebirthDialogue(e, n) {
		return false, "精灵王没有确认人物转生"
	}
	return true, ""
}

func (w *World) runCharacterRebirthDialogue(e, n *entity) bool {
	before := e.char.Trans
	e.window = nil
	w.talkNPC(e, n)
	for range 8 {
		win := e.window
		if win == nil || win.npc != n.id || win.event != before+1 {
			break
		}
		button := 0
		switch win.seq {
		case seqTransStart:
			button = win.buttons & BtnNext
		case seqTransMain:
			button = win.buttons & BtnOK
		case seqTransEnd:
			button = win.buttons & (BtnOK | BtnNext)
		}
		if button != BtnOK && button != BtnNext {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	e.window = nil
	return e.char.Trans == before+1
}

// Reserve space for the first guardian during a village visit after the four caves.
func (w *World) prepareResidentGuardianSlot(e *entity) bool {
	r := e.aiActor.resident
	if e.char.Trans != 0 || e.char.Level < transMinLevel || e.pets.freeCount() != 0 ||
		r.script != nil || r.returning || e.busy() || e.party != nil || residentHasFreight(e) ||
		(e.floor != r.circuit.villageFloor && e.floor != r.circuit.petShopFloor) {
		return false
	}
	for _, event := range transNeedEvents {
		if !e.eventDone(event) {
			return false
		}
	}
	slot := -1
	for i, pet := range e.pets.Pets {
		if pet.TempNo == transGuardians[0] {
			return false
		}
		if pet.TempNo < 1 || pet.TempNo > 3 || pet.Trans != 0 || pet.EventPet || pet.FreeName != "" ||
			pet.CommissionID != 0 || w.residentDepositSlot(e, pet.Name) != i {
			continue
		}
		if slot < 0 || pet.Level < e.pets.Pets[slot].Level {
			slot = i
		}
	}
	if slot < 0 {
		return false
	}
	name, before := e.pets.Pets[slot].displayName(), e.char.Gold
	stored, reason := w.residentPetPoolStep(e, slot)
	if stored {
		w.recordAIProfile(e.aiActor, "转生准备", fmt.Sprintf("寄放%s，为地守护兽留位，实付 %d 石币", name, before-e.char.Gold))
		w.saveAIActor(e)
	}
	return reason == ""
}
