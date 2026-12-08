package world

import (
	"fmt"
	"strings"

	"sa/server/internal/data"
)

func (w *World) setToxication(e *entity, active bool) {
	e.toxicated = active
	if e.fight != nil {
		if f := e.fight.b.F[e.fight.slot]; f != nil {
			f.Toxicated = active
		}
	}
}

func (w *World) applyToxicationAction(e *entity, arg string) {
	value, ok := data.ArgField(arg, "TOXICATION")
	if !ok {
		return
	}
	e.toxicationTicks = 0
	active := strings.Contains(value, "TRUE")
	w.setToxication(e, active)
	if active {
		if _, ok := data.ArgField(arg, "TOXICATIONMSG"); ok {
			// NPC_EventAction sends the whole configured event string.
			w.sysMsg(e, arg, colorYellow)
		}
	} else if message, ok := data.ArgField(arg, "DETOXIFYMSG"); ok {
		w.sysMsg(e, message, colorYellow)
	}
}

// CHAR_ComToxicationHp is called by the ten-second connection tick.
func (w *World) tickToxication(e *entity) {
	if !e.toxicated || e.fight != nil || e.watch != nil {
		return
	}
	maxHP, _ := w.maxHPMP(e)
	hp := e.char.HP
	if hp < 0 {
		hp = maxHP
	}
	damage := max(1, maxHP/100+1)
	e.toxicationTicks++
	e.char.HP = max(1, hp-damage)
	if hp <= damage {
		w.sysMsg(e, "因中毒严重，昏迷回纪录点。", colorYellow)
		w.leaveParty(e, false)
		h, ok := w.game.Elders[e.char.Elder]
		if !ok || e.char.Elder < 0 {
			h = data.Hometown{Floor: 1006, X: 15, Y: 15}
		}
		w.placeOnFloor(e, h.Floor, h.X, h.Y, e.dir)
		w.setToxication(e, false)
	} else if e.toxicationTicks%10 == 0 || e.char.HP <= (damage+1)*5 {
		w.sysMsg(e, fmt.Sprintf("因中毒，HP剩余%d。", e.char.HP), colorYellow)
	}
	w.sendStatus(e)
	w.saveProgress(e)
}
