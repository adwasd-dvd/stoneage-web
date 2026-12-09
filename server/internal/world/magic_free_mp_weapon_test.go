package world

import (
	"strings"
	"testing"
)

// #543: the "lv2 免气" weapons carry an equip spell whose magicusemp is
// empty, so casting it costs no MP, even with nothing left in the pool.
func TestFreeMPLv2WeaponSpellsCostNoMP(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "freemp", 10, 60)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, g, 1), 5)
	for _, tc := range []struct{ item, magic int }{{24137, 23}, {24138, 13}, {24139, 23}, {24140, 13}} {
		def := g.Items[tc.item]
		if def == nil {
			t.Fatalf("item %d missing", tc.item)
		}
		slot := equipMagicItem(w, id, def)
		cl.take()
		w.Do(func() {
			e := w.players[id]
			m, mp := w.equipMagic(e, slot)
			if m == nil || m.ID != tc.magic || mp != 0 {
				t.Errorf("item %d: equip spell %+v costs %d MP, want spell %d for 0", tc.item, m, mp, tc.magic)
			}
			e.fm.Index, e.fm.Sprite = 1, 0 // the family spirit discount must keep it at 0
			if _, mp := w.equipMagic(e, slot); mp != 0 {
				t.Errorf("item %d with family discount costs %d MP", tc.item, mp)
			}
			e.fm.Index = 0
		})
	}
	// 滋润的精灵 Lv4 also works on the map: it heals a pet with an empty MP pool.
	slot := equipMagicItem(w, id, g.Items[24138])
	cl.take()
	w.Do(func() {
		e := w.players[id]
		e.char.MP = 0
		e.pets.Pets[pet].HP = 1
	})
	w.MagicUse(id, slot, pet+1)
	if !strings.Contains(fmtMsgs(cl.take()), "的耐久力回复") {
		t.Fatal("滋润lv2之枪 should heal on the map without MP")
	}
	w.Do(func() {
		e := w.players[id]
		if e.char.MP != 0 || e.pets.Pets[pet].HP <= 1 {
			t.Errorf("MP %d, pet HP %d after a free cast", e.char.MP, e.pets.Pets[pet].HP)
		}
	})
}
