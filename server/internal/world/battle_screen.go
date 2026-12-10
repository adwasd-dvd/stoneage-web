package world

import "time"

// The original server leaves a player in BATTLE_CHARMODE_FINAL after
// BATTLE_Exit (battle.c _BATTLE_Exit). The client plays the last round and
// then sends lssproto_EO_recv, whose BattleEncountOut (battle_command.c)
// returns the player to NONE. Walking, EN and CHAR_BattleStayLoop all wait for
// NONE. BattleDone is that EO message, tied to the BattleEnd it answers.
//
// GMSV has no timeout. A client that announced BattleDoneSupport after
// CharEnter, or answered a fight with the matching seq, gets only a long safety
// cap. Any other client gets a deadline sized from the last round.
const (
	battleScreenPerEvent = 4 * time.Second // the client's own per-action fallback
	battleScreenSlack    = 5 * time.Second // 600 ms idle before finish, the fade and the network
	battleScreenMax      = 60 * time.Second
	battleScreenSafety   = 5 * time.Minute // a confirming client that went silent
)

func battleScreenWait(events int) time.Duration {
	return min(time.Duration(max(0, events))*battleScreenPerEvent+battleScreenSlack, battleScreenMax)
}

// holdBattleScreen starts the FINAL period for a player with a real client and
// returns the sequence number the client must echo in BattleDone.
func (w *World) holdBattleScreen(e *entity, room *battleRoom) int {
	if e.aiActor != nil {
		return 0
	}
	wait := battleScreenSafety
	if !e.battleDoneSeen {
		events := 0
		if room != nil {
			events = room.lastEvents
		}
		wait = battleScreenWait(events)
	}
	e.battleScreenSeq++
	e.battleScreenUntil = w.now().Add(wait)
	return e.battleScreenSeq
}

// BattleDone is lssproto_EO_recv: the client has closed the battle screen of
// the fight whose BattleEnd carried seq. A late answer for an earlier fight
// leaves a newer fight's wait alone.
func (w *World) BattleDone(charID, seq int) {
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			w.battleDone(e, seq)
		}
	})
}

// battleDone accepts only the receipt for the awaited fight. A receipt
// without a sequence (an older patch), zero, or any other number changes
// nothing, so it cannot enable the long limit either.
func (w *World) battleDone(e *entity, seq int) {
	if seq <= 0 || seq != e.battleScreenSeq || e.battleScreenUntil.IsZero() {
		return
	}
	e.battleDoneSeen = true
	e.closeBattleScreen()
}

// BattleDoneSupport is sent by the patched client right after CharEnter, so
// the first settlement on a new connection already uses the long limit.
func (w *World) BattleDoneSupport(charID int) {
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			e.battleDoneSeen = true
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

// BattleScreenOpen reports whether the character is still held on its final
// battle screen (BATTLE_CHARMODE_FINAL), waiting for BattleDone.
func (w *World) BattleScreenOpen(charID int) bool {
	open := false
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			open = !e.battleScreenUntil.IsZero()
		}
	})
	return open
}
