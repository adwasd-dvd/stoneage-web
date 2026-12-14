package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
)

// Stage travel, quest flags, combat stats and random streams. The necklace,
// enemies, loot and socketed items all come from the normal game handlers.
func TestMarefiaStoneDrops(t *testing.T) {
	for color, tc := range []struct {
		name              string
		floor, x, y, area int
		miss, hit         uint64
	}{
		{"earth", 21001, 23, 10, 435, 44, 127},
		{"water", 21201, 23, 22, 573, 6, 505},
		{"fire", 30001, 10, 10, 480, 41, 172},
		{"wind", 11201, 10, 10, 504, 6, 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			grandma := findNPC(t, w, "ExChangeMan", "king/event69_7")
			c, cl := besideNPC(t, w, db, "stone"+tc.name, grandma)
			id := int(c.ID)
			stone, enemy := 19625+color, 1661+color
			area := g.Battle.AreaAt(tc.floor, tc.x, tc.y)
			if area == nil || area.Index != tc.area || !g.Tiles.Walkable(g.Floors[tc.floor], tc.x, tc.y) {
				t.Fatal("missing encounter tile")
			}
			group := g.Battle.Groups[830+color]
			if group == nil || group.AppearItem != 19624 || group.Enemies[0] != enemy {
				t.Fatal("missing necklace gate")
			}
			if d := g.Battle.Enemies[enemy]; d == nil || d.Items[0] != stone || d.ItemProbs[0] != 150 {
				t.Fatal("unexpected live drop table")
			}
			w.Do(func() {
				p := w.players[id]
				p.char.Level, p.char.Str, p.char.Dex, p.char.HP = 140, 500, 160, -1
				p.char.Vital, p.char.Tgh = 300, 300
				for _, flag := range []int{4, 69, 70} {
					p.setEventDone(flag)
				}
				for _, s := range battle.PickEnemies(g.Battle, area, rand.New(rand.NewPCG(816, tc.hit)), w.encounterCharacter(p)) {
					if s.Enemy.ID == enemy {
						t.Error("encounter allowed before necklace")
					}
				}
			})
			talkThrough(w, cl, id, grandma)
			wantItems(t, w, id, "replacement necklace", map[int]int{19624: 1, stone: 0})
			for want, seed := range []uint64{tc.miss, tc.hit} {
				w.Do(func() {
					p := w.players[id]
					w.placeOnFloor(p, tc.floor, tc.x, tc.y, 0)
					w.rnd = rand.New(rand.NewPCG(816, seed))
					w.startWildBattle(p, area, wildEncounterWalking)
					if p.fight == nil {
						t.Error("no encounter")
						return
					}
					room := p.fight.room
					f := room.b.F[battle.EnemySlot(0)]
					if f == nil || f.Seed == nil || f.Seed.EnemyID != enemy || len(f.Drops) != want || (want == 1 && f.Drops[0] != stone) {
						t.Errorf("seed %d did not generate expected enemy and loot", seed)
						return
					}
					for range 20 {
						if p.fight == nil {
							break
						}
						p.fight.cmd = &battle.Command{Kind: battle.Attack, Target: f.Slot}
						w.resolveTurn(room)
					}
					if p.fight != nil || f.HP != 0 {
						t.Errorf("seed %d did not defeat the stone carrier, hp=%d escaped=%v playerHP=%d turn=%d", seed, f.HP, f.Escaped, p.char.HP, room.b.Turn)
					}
				})
				if t.Failed() {
					return
				}
				wantItems(t, w, id, "victory", map[int]int{stone: want, 19624: 1})
			}
			w.Leave(id, cl)
			flushSaves(w)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			wantItems(t, w, id, "relogin", map[int]int{stone: 1, 19624: 1})
			talkThrough(w, cl, id, grandma)
			wantItems(t, w, id, "socket", map[int]int{stone: 0, 19624: 1})
			w.Do(func() {
				p := w.players[id]
				count := w.countItem(p, 19629+color)
				for i := range 4 {
					count += w.countItem(p, 19672+4*color+i)
				}
				if count != 1 {
					t.Errorf("socketed necklaces = %d, want 1", count)
				}
			})
		})
	}
}
