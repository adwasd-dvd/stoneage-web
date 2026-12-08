package world

import (
	"time"

	"sa/server/internal/data"
)

const (
	stayEncounterInterval = 2500 * time.Millisecond
	angelEncounterToken   = 2884 // ANGELITEM in char_base.h.
)

func (w *World) startStayEncounter(e *entity) {
	if !e.stay && e.aiActor == nil {
		e.stayAt = w.now().Add(stayEncounterInterval)
	}
	e.stay = true
}

func (w *World) tickHumanStayEncounters() {
	now := w.now()
	for _, e := range w.players {
		if e.aiActor != nil || !e.stay || now.Before(e.stayAt) {
			continue
		}
		e.stayAt = now.Add(stayEncounterInterval)
		w.tryHumanStayEncounter(e)
	}
}

// CHAR_BattleStayLoop enters through lssproto_EN_recv. It uses the current
// tile's ordinary encounter table and does not use walking encounter odds.
func (w *World) tryHumanStayEncounter(e *entity) {
	if w.game.Battle == nil || e.fight != nil || e.watch != nil || e.stall != nil || e.isFollower() {
		return
	}
	for slot := 0; slot < data.EquipSlots; slot++ {
		if it := e.inv[slot]; it != nil && it.ID == angelEncounterToken {
			return
		}
	}
	if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil {
		w.startBattle(e, area)
	}
}
