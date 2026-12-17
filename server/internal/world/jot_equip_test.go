package world

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Drive the shared battle command for both entity types. This is execution
// coverage, not a claim that the training policy picked a mid-fight swap.
func TestJOTBattleEquipment(t *testing.T) {
	for _, resident := range []bool{false, true} {
		for _, level := range []int{95, 120} {
			t.Run(fmt.Sprintf("resident=%t/level=%d", resident, level), func(t *testing.T) {
				w, db, g := setup(t)
				c, cl := petOwner(t, w, db, "JOTequipment", level, 80)
				enemy := petEnemy(t, g, 1)
				id := int(c.ID)
				var key string
				ids := []int{1063, 2109, 2110, 2111, 20128}
				const first = data.EquipSlots
				w.Do(func() {
					e := w.players[id]
					if resident {
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return
						}
						w.EnableAIResidentExpeditions()
						w.aiActors.nextTick = w.now().Add(time.Hour)
						e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 47, 82)
						e.client = cl
						id, key = e.id, e.aiActor.key
						e.char.Level = level
						e.char.Trans = 0
						e.pets = parsePets("")
						e.inv = &inventory{}
					}
					for i, item := range ids {
						d := g.Items[item]
						if d == nil || d.Field != 0 || data.EquipSlot(d.Type) < 0 {
							t.Errorf("bad definition %d", item)
							return
						}
						e.inv[first+i] = w.newItem(d)
						info := invItem(first+i, e.inv[first+i], d)
						if info.Equip < 0 || info.Field != 0 {
							t.Error(info)
						}
					}
					en := enemyFighter(w, enemy, 10, battle.EnemySlot(0))
					en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
					w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
				})
				if t.Failed() {
					return
				}
				for i, item := range ids {
					cl.take()
					w.BattleCommand(id, "item", 0, first+i)
					turn, ok := find[*proto.BattleTurn](cl.take())
					if !ok {
						t.Fatalf("no turn for %d", item)
					}
					equipped := false
					for _, ev := range turn.Events {
						if ev.Actor == 0 && ev.Kind == "equip" && ev.Equipment != nil {
							equipped = true
						}
					}
					if equipped != (item != 20128 || level >= 120) {
						t.Errorf("item %d equipped=%v", item, equipped)
					}
				}
				check := func(inv *inventory) {
					for i, item := range ids {
						slot := data.EquipSlot(g.Items[item].Type)
						if item == 20128 && level < 120 {
							slot = first + i
						} else if inv[first+i] != nil {
							t.Errorf("item %d remains in bag", item)
						}
						if inv[slot] == nil || inv[slot].ID != item {
							t.Errorf("expected %d in %d", item, slot)
						}
					}
				}
				w.Do(func() {
					e := w.players[id]
					w.endBattle(e.fight.room, 0)
					check(e.inv)
					if (e.eqRand >= 100) != (level >= 120) {
						t.Error("moon attachment", e.eqRand)
					}
				})
				if !resident {
					<-w.Leave(id, cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					w.Enter(saved, cl)
					w.Do(func() {
						e := w.players[id]
						check(e.inv)
						if (e.eqRand >= 100) != (level >= 120) {
							t.Error("login attachment")
						}
					})
				} else {
					if !w.Flush(5 * time.Second) {
						t.Fatal("save")
					}
					raw, err := db.GetKV(t.Context(), key)
					var state aiActorSave
					if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
						t.Fatal("resident save", err)
					}
					check(parseInventory(state.Character.Items))
				}
				if w.Panics() != 0 {
					t.Fatal("world panic")
				}
			})
		}
	}
}
