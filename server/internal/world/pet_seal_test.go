package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestNativePetSealItems(t *testing.T) {
	w, db, g := setup(t)
	const earth, water, fire, wind, crystal = 19545, 19546, 19547, 19548, 19565
	for id, arg := range map[int]string{
		earth: "LVUPUP 1140 地", water: "LVUPUP 1140 水", fire: "LVUPUP 1140 火",
		wind: "LVUPUP 1140 风", crystal: "UPUPLV 1140",
	} {
		if d := g.Items[id]; d == nil || d.UseFunc != "ITEM_useRecovery" || d.Field != 2 || d.Argument != arg {
			t.Fatalf("missing native item %d (%s): %+v", id, arg, d)
		}
	}
	meila := g.Battle.Enemies[2474]
	if meila == nil || meila.TempNo != 1140 {
		t.Fatalf("missing native Meila: %+v", meila)
	}
	c, _ := petOwner(t, w, db, "seal owner", 80, 100)
	id := int(c.ID)
	meilaSlot := givePet(t, w, id, meila, 28)
	ordinarySlot := givePet(t, w, id, petEnemy(t, g, 1), 28)

	w.Do(func() {
		e := w.players[id]
		if cap := e.pets.Pets[meilaSlot].LimitLevel; cap != g.Battle.Temps[meila.TempNo].LimitLevel {
			t.Errorf("new Meila cap = %d, want data-pack cap %d", cap, g.Battle.Temps[meila.TempNo].LimitLevel)
		}
	})
	for _, tc := range []struct {
		name                    string
		item, target, lv, limit int
		wantLimit               int
		used                    bool
	}{
		{"player", fire, 0, 28, 28, 28, false},
		{"wrong pet", fire, ordinarySlot + 1, 28, 28, 28, false},
		{"already unsealed", fire, meilaSlot + 1, 28, 0, 0, false},
		{"below minimum", wind, meilaSlot + 1, 9, 9, 9, false},
		{"wrong element", water, meilaSlot + 1, 28, 28, 28, true},
		{"already has room to level", fire, meilaSlot + 1, 28, 29, 29, true},
		{"fire at 28", fire, meilaSlot + 1, 28, 28, 29, true},
		{"wind at 29", wind, meilaSlot + 1, 29, 29, 30, true},
		{"earth at 30", earth, meilaSlot + 1, 30, 30, 31, true},
		{"water at 31", water, meilaSlot + 1, 31, 31, 32, true},
		{"water clears last seal", water, meilaSlot + 1, 139, 139, 0, true},
		{"pill at max", fire, meilaSlot + 1, 140, 140, 140, false},
		{"crystal before 125", crystal, meilaSlot + 1, 124, 124, 124, false},
		{"crystal at 140", crystal, meilaSlot + 1, 140, 140, 0, true},
		{"crystal at 125", crystal, meilaSlot + 1, 125, 125, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w.Do(func() {
				e := w.players[id]
				p := e.pets.Pets[meilaSlot]
				p.Level, p.LimitLevel, p.Exp = tc.lv, tc.limit, 500
				e.inv[data.EquipSlots] = w.newItem(g.Items[tc.item])
			})
			w.ItemUse(id, data.EquipSlots, tc.target)
			w.Do(func() {
				e := w.players[id]
				p := e.pets.Pets[meilaSlot]
				if p.Level != tc.lv || p.Exp != 500 || p.LimitLevel != tc.wantLimit {
					t.Errorf("seal result: lv=%d exp=%d cap=%d, want %d, 500, %d", p.Level, p.Exp, p.LimitLevel, tc.lv, tc.wantLimit)
				}
				if (e.inv[data.EquipSlots] == nil) != tc.used {
					t.Errorf("consumed = %v, want %v", e.inv[data.EquipSlots] == nil, tc.used)
				}
			})
		})
	}
	if !w.Flush(3 * time.Second) {
		t.Fatal("failed to save removed seal")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := parsePets(saved.Pets).Pets[meilaSlot]
	if p == nil || p.Level != 125 || p.LimitLevel != 0 || p.Exp != 500 {
		t.Fatalf("seal removal was not saved: %+v", p)
	}

	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[meilaSlot]
		p.Level, p.LimitLevel, p.Exp = 28, 28, 0
		e.pets.Battle = meilaSlot
		e.inv[data.EquipSlots] = w.newItem(g.Items[fire])
		en := enemyFighter(w, petEnemy(t, g, 1), 28, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	w.BattleCommand(id, "item", 5, data.EquipSlots)
	w.BattlePetCommand(id, -1, -1)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[meilaSlot].LimitLevel != 28 || e.inv[data.EquipSlots] == nil {
			t.Error("field-only seal item changed a pet or was consumed during battle")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("seal test panicked")
	}
}
