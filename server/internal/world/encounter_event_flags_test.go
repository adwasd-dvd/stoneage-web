package world

import (
	"math/rand/v2"
	"testing"
)

func TestNativeWaterwayEventChangesWalkingAndStandingEncounters(t *testing.T) {
	w, db, game := setup(t)
	floor := game.Floors[60201]
	if floor == nil {
		t.Fatal("the native waterway floor is unavailable")
	}
	x, y := -1, -1
	for row := 20; row < floor.H && x < 0; row++ {
		for col := 20; col < floor.W; col++ {
			a := game.Battle.AreaAt(60201, col, row)
			if a != nil && a.Index == 811 && game.Tiles.Walkable(floor, col, row) {
				x, y = col, row
				break
			}
		}
	}
	if x < 0 {
		t.Fatal("no walkable tile found in the original encounter area")
	}
	char := newChar(t, db, "waterway-encounter", 60201, x, y)
	char.Level, char.Vital = 100, 250
	w.Enter(char, &fakeClient{})
	w.Do(func() {
		e := w.players[int(char.ID)]
		w.Rules.EncounterRate = 1000
		check := func(standing, alternate bool) {
			t.Helper()
			sawOrdinary := false
			for seed := uint64(1); seed <= 16; seed++ {
				e.char.HP = -1
				w.rnd = rand.New(rand.NewPCG(seed, 77))
				if standing {
					e.stay = true
					w.tickPlayers()
					e.stay = false
				} else {
					w.rollEncounter(e)
				}
				if e.fight == nil {
					t.Errorf("no fight: standing=%t seed=%d pos=%d/%d/%d cep=%d noenemy=%d eqRand=%d", standing, seed, e.floor, e.x, e.y, e.cep, e.noenemy, e.eqRand)
					return
				}
				room := e.fight.room
				for _, enemy := range room.b.F {
					if enemy == nil || !enemy.Enemy() || enemy.Seed == nil {
						continue
					}
					id := enemy.Seed.EnemyID
					if id != 1810 && id != 1813 {
						sawOrdinary = true
					}
				}
				w.abandonBattle(e)
			}
			if sawOrdinary == alternate {
				t.Errorf("incorrect encounter group: standing=%t current=%s completed=%s ordinary=%t",
					standing, e.char.NowEvents, e.char.EndEvents, sawOrdinary)
			}
		}
		check(false, false)
		e.setEventNow(88)
		check(false, true)
		check(true, true)
		e.setEventDone(88)
		check(true, true)
		e.clearEventNow(88)
		check(true, false)
	})
	if w.Panics() != 0 {
		t.Fatal("waterway encounter caused a world panic")
	}
}
