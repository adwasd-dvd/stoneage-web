package world

import "sa/server/internal/activities"

const spiritKingFloor = 32021

var residentRebirthScript = activities.Script{
	ID: "native-character-rebirth", Title: "精灵王人物转生",
	Purpose:  "核对转生条件、分配剩余点数，与精灵王走完原生对话。",
	Category: "任务", AutoMinLevel: transMinLevel, Code: [][]string{{"rebirth"}},
	Entries: []activities.ScriptEntry{{Floor: spiritKingFloor, Anchor: activities.Point{31, 28}}},
}

func (w *World) residentRebirthNPC(e *entity) *entity {
	if e.floor != spiritKingFloor || e.char.Trans >= transMax || transVillage(e) < 0 {
		return nil
	}
	if status, _ := w.transRequirements(e); status != e.char.Trans {
		return nil
	}
	for _, pet := range e.pets.Pets {
		// Native dialogue switches to pet rebirth at 79 and can remove
		// an over-levelled Marefia. Keep those choices separate.
		if pet != nil && pet.Level >= 79 && (pet.TempNo == transPetRebel || pet.TempNo == transPetRebl2) {
			return nil
		}
	}
	for _, n := range w.floors[e.floor] {
		if n.npc != nil && n.npc.Function == "Transmigration" && !n.hidden() {
			return n
		}
	}
	return nil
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
	w.distributeResidentPoints(e, e.char.Points, e.char.Level)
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
	if e.char.Trans != before+1 {
		return false, "精灵王没有确认人物转生"
	}
	return true, ""
}
