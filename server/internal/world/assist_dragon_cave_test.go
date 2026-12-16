package world

import (
	"math/rand/v2"
	"os"
	"slices"

	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestDragonCaveWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"dragon-flute": 20801, "dragon-speed": 20804, "dragon-power": 20805, "dragon-armor": 20806, "dragon-gate": 20807, "dragon-elder": 20807, "dragon-robe": 20807, "dragon-mail": 20807, dragonSpear: 20807}, false, 200*time.Millisecond)
}

// Use the live NPC definitions. Draw encounter groups at each stop and
// provide the loot separately, without pretending the fights took place.
func TestDragonCaveRewards(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, tc := range []struct {
		route, name        string
		x, y, nx, ny, item int
	}{
		{"dragon-robe", "疾速龙", 8, 9, 7, 8, 2462},
		{dragonSpear, "刚气龙", 23, 7, 23, 6, 2460},
		{"dragon-mail", "钢格龙", 40, 15, 41, 14, 2461},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "dragon", 3300, 69, 51)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			var gold int
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
				}
				w.Rules.EncounterRate = 0
				gold = w.players[id].char.Gold
			})
			walk := classicWalkReplay(t, w, id, gold)
			talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
			walk("dragon-flute", 20801, 12, 63)
			talk(npcAt(t, w, 20801, 13, 63, "守护者"))
			w.Do(func() {
				e := w.players[id]
				if !w.hasItem(e, 2505) || !e.eventNow(17) {
					t.Error("missing flute or quest")
				}
			})
			for i, stop := range []struct {
				route       string
				x, y, enemy int
			}{
				{"dragon-speed", 15, 39, 562}, {"dragon-power", 40, 41, 560}, {"dragon-armor", 42, 12, 559},
			} {
				walk(stop.route, 20804+i, stop.x, stop.y)
				w.Do(func() {
					e := w.players[id]
					area := g.Battle.AreaAt(e.floor, e.x, e.y)
					if area == nil {
						t.Error("no encounter area")
						return
					}
					rng := rand.New(rand.NewPCG(42, 91))
					for range 256 {
						for _, s := range battle.PickEnemies(g.Battle, area, rng, w.encounterCharacter(e)) {
							if s.Enemy.ID == stop.enemy && slices.Contains(battle.NewEnemy(s, battle.EnemySlot(0), g.Battle.Skills, rng).Drops, 2457+i) {
								return
							}
						}
					}
					t.Errorf("missing dragon or jade at %s", stop.route)
				})
				giveItem(w, id, 2457+i)
			}
			walk("dragon-gate", 20807, 10, 38)
			talk(npcAt(t, w, 20807, 11, 37, "守卫"))
			w.Do(func() {
				e := w.players[id]
				if e.x != 13 || e.y != 35 {
					t.Errorf("gate at %d,%d", e.x, e.y)
				}
			})
			walk(tc.route, 20807, tc.x, tc.y)
			w.Do(func() {
				e := w.players[id]
				for _, item := range []int{2457, 2458, 2459, 2505} {
					if !w.hasItem(e, item) {
						t.Errorf("spent %d before dialogue", item)
					}
				}
			})
			talk(npcAt(t, w, 20807, tc.nx, tc.ny, tc.name))
			w.Do(func() {
				e := w.players[id]
				if !e.eventDone(17) || countItem(e, tc.item) != 1 {
					t.Error("missing reward")
				}
				for _, item := range []int{2457, 2458, 2459, 2505} {
					if w.hasItem(e, item) {
						t.Errorf("retained %d after exchange", item)
					}
				}
			})
		})
	}
}
