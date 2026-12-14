package world

import (
	"testing"

	"sa/server/internal/data"
)

func TestMarefiaNecklace(t *testing.T) {
	w, db, g := setup(t)
	c, _ := besideNPC(t, w, db, "necklace", transNPC(t, w))
	id := int(c.ID)
	for _, tc := range []struct {
		enemy, level int
		want         [4]int
	}{
		{1479, 73, [4]int{50, 0, 13, 9}},
		{2547, 1, [4]int{50, 0, 13, 9}},
		{1479, 74, [4]int{49, 1, 10, 10}},
		{2547, 79, [4]int{49, 1, 10, 10}},
		{petEnemy(t, g, 2).ID, 1, [4]int{49, 1, 10, 10}},
	} {
		m := enemyPet(t, w, tc.enemy, tc.level, c.ID)
		m.Alloc = [4]int{49, 1, 10, 10}
		rank := m.Rank
		w.Do(func() {
			p := w.players[id]
			p.pets.Pets[0] = m
			p.char.Pets = p.pets.String()
			it := w.newItem(g.Items[19629])
			it.Mods[data.ModHP], it.Mods[data.ModAtk], it.Mods[data.ModDef], it.Mods[data.ModQuick] = 8, -2, 3, -1
			p.inv[data.EquipSlots] = it
		})
		w.ItemUse(id, data.EquipSlots, 1)
		w.ItemUse(id, data.EquipSlots, 1)
		w.Do(func() {
			p := w.players[id]
			saved := parsePets(p.char.Pets).Pets[0]
			if saved.Alloc != tc.want || saved.Rank != rank || p.inv[data.EquipSlots] != nil || parseInventory(p.char.Items)[data.EquipSlots] != nil {
				t.Errorf("enemy %d lv %d: alloc %v want %v, rank %d want %d", tc.enemy, tc.level, saved.Alloc, tc.want, saved.Rank, rank)
			}
		})
	}
}
