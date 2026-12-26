package world

import "time"

// Test-only bridge. Keep this in package world (no dependency on server).
// The same-directory world_test exercises this exact *World through Server.
func FreightWSClock2735(w *World, initial time.Time) (set func(time.Time, bool), snapshot func(int) (bool, [3]int, int, int)) {
	w.Do(func() { w.now = func() time.Time { return initial }; w.updateTimeMen() })
	return func(at time.Time, stationaryPulse bool) {
			w.Do(func() {
				initial = at
				if stationaryPulse {
					// Exercise the stationary paths at the new time without waiting
					// for a wall-clock tick and without injecting a Move.
					w.updateTimeMen()
					w.tickPlayers()
					w.tickHumanStayEncounters()
				}
			})
		}, func(id int) (online bool, pos [3]int, epoch int, sa int) {
			w.Do(func() {
				sa = w.saHour()
				if e := w.players[id]; e != nil {
					online, pos, epoch = true, [3]int{e.floor, e.x, e.y}, e.moveEpoch
				}
			})
			return
		}
}

// The production constructor creates these two workers; Run drains world
// writes but does not own their lifetime. This helper is valid only for the
// privately owned World + Families, AFTER all sessions and Run returned.
func FreightWSCloseWriters2735(w *World) {
	for _, queue := range []chan func(){w.saves, w.fam.saves} {
		drained := make(chan struct{})
		queue <- func() { close(drained) }
		<-drained
		close(queue)
	}
}
