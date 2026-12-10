package world

import "time"

// The original server leaves a player in BATTLE_CHARMODE_FINAL after
// BATTLE_Exit. The client plays the last round and the result window, then
// sends lssproto_EO_recv (BattleEncountOut), which returns the player to
// BATTLE_CHARMODE_NONE. Walking, EN and CHAR_BattleStayLoop all wait for
// NONE. BattleDone is that EO message. GMSV has no timeout; the deadline here
// only covers a client that never sends it. It allows the client's own
// per-action fallback (4 s in BattleScreen) so a slow client is not cut short.
const (
	battleScreenPerEvent = 4 * time.Second
	battleScreenSlack    = 5 * time.Second // 600 ms idle before finish, the fade and the network
	battleScreenMax      = 60 * time.Second
)

func battleScreenWait(events int) time.Duration {
	return min(time.Duration(max(0, events))*battleScreenPerEvent+battleScreenSlack, battleScreenMax)
}

// holdBattleScreen starts the FINAL period for a player with a real client.
func (w *World) holdBattleScreen(e *entity, room *battleRoom) {
	if e.aiActor != nil {
		return
	}
	events := 0
	if room != nil {
		events = room.lastEvents
	}
	e.battleScreenUntil = w.now().Add(battleScreenWait(events))
}

// BattleDone is lssproto_EO_recv: the client has closed the battle screen.
func (w *World) BattleDone(charID int) {
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			e.closeBattleScreen()
		}
	})
}

func (e *entity) closeBattleScreen() {
	e.battleScreenUntil = time.Time{}
}

// battleScreenOpen reports whether e, or anyone in e's party, is still
// watching the end of a battle. Server-driven walking and encounters wait for
// it, the way GMSV waits for every member to leave BATTLE_CHARMODE_FINAL.
func (w *World) battleScreenOpen(e *entity) bool {
	now := w.now()
	if e.party == nil {
		return now.Before(e.battleScreenUntil)
	}
	for _, m := range e.party.slots {
		if m != nil && now.Before(m.battleScreenUntil) {
			return true
		}
	}
	return false
}
