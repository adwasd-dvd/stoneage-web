package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestPetFeedingFameUsesFinalLevelForEachGrowth(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		family bool
	}{
		{"battle pet", false},
		{"mount", true},
		{"stone", true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			w, db, g := setup(t)
			c, _ := petOwner(t, w, db, "feeder", 60, 100)
			id := int(c.ID)
			if tc.family {
				givePet(t, w, id, petEnemy(t, g, 1), 5)
				w.Do(func() {
					e := w.players[id]
					e.char.Gold = 25000
					e.setEventDone(4)
				})
				w.Family(id, "A|饲育测试|0|0|测试|0")
			}
			var slot int
			switch tc.mode {
			case "mount":
				slot = givePet(t, w, id, petByTemp(t, g, 193), 46)
				w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 10000 })
				w.PetRide(id, slot)
			case "stone":
				slot = giveStoneExperiencePet(t, w, g, id, 38)
				giveItem(w, id, 19298)
			default:
				slot = givePet(t, w, id, petEnemy(t, g, 1), 46)
			}

			var before int
			w.Do(func() {
				e := w.players[id]
				before = e.char.Fame
				if tc.mode == "stone" {
					e.pets.Pets[slot].Exp = g.Battle.NextLevelExp(38) - 500
					return
				}
				if tc.mode == "battle pet" {
					e.pets.Battle = slot
				}
				en := enemyFighter(w, petEnemy(t, g, 1), 46, battle.EnemySlot(0))
				w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
				ft := e.fight
				award := g.Battle.NextLevelExp(46) + g.Battle.NextLevelExp(47)
				if tc.mode == "mount" {
					ft.b.F[0].Ride.SharedExp = award
				} else {
					ft.b.F[5].SharedExp = award
				}
				w.endBattle(ft.room, 0)
			})
			finalLevel, levels := 48, 2
			if tc.mode == "stone" {
				w.ItemUse(id, data.EquipSlots, slot+1)
				finalLevel, levels = 39, 1
			}
			want := levels * (g.Battle.NextLevelExp(finalLevel-2) / 20000)
			if want <= 0 {
				t.Fatal("fixture needs nonzero original feeding fame")
			}
			w.Do(func() {
				e := w.players[id]
				if got := e.pets.Pets[slot].Level; got != finalLevel {
					t.Errorf("pet level = %d, want %d", got, finalLevel)
				}
				if got := e.char.Fame - before; got != want {
					t.Errorf("personal feeding fame = %d, want %d", got, want)
				}
				if tc.family {
					defer w.famLock()()
					fm, _, member := w.fmOf(e)
					if fm == nil || !member.formal() || fm.Feed != want {
						t.Errorf("formal family member should contribute %d feeding fame", want)
					}
				}
			})
			if !w.Flush(3 * time.Second) {
				t.Fatal("failed to save feeding fame")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil || saved.Fame-before != want {
				t.Fatalf("saved feeding fame = %d, want %d, err=%v", saved.Fame-before, want, err)
			}
			if w.Panics() != 0 {
				t.Fatal("feeding fame fixture panicked")
			}
		})
	}
}
