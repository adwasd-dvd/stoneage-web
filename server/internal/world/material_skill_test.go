package world

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestMaterialBounds(t *testing.T) {
	if len(materialNames) != 25 {
		t.Fatal("material count")
	}
	m := parseMagic(`{"Lv":[3,2,1,0]}`)
	if m.Lv[0] != 3 || strings.Contains(magicString(m), "material") {
		t.Fatal("legacy save")
	}
	for i, name := range materialNames {
		d := &data.ItemDef{Ings: []data.Ingredient{{Name: name, Value: 150}, {Name: name, Value: 150}, {Name: "unknown", Value: 10000}}}
		learnMaterial(&m.Material, d, func(n int) int {
			if n != 100 {
				t.Fatal(n)
			}
			return 0
		})
		if m.Material[i] != 2 {
			t.Fatal(name)
		}
		m.Material[i] = 99997
		learnMaterial(&m.Material, d, func(int) int { return 99 })
		if m.Material[i] != 100000 {
			t.Fatal("cap", name)
		}
	}
	if *parseMagic(magicString(m)) != *m {
		t.Fatal("round trip")
	}
}

func TestMaterialSkill(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "assess", 10, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 1)
	ids := []int{11826, 11836, 11846}
	fill := func(e *entity) {
		e.inv = &inventory{}
		for i, id := range ids {
			e.inv[data.EquipSlots+i] = w.newItem(g.Items[id])
		}
	}
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[ps].Skills[0] = 200
		e.magic.Lv[0] = 3
		fill(e)
		fixed := w.now()
		w.now = func() time.Time { return fixed }
		e.lastMerge = w.now().Unix()
	})
	cl.take()
	w.PetSkillUse(id, ps, 0, "9|10|11")
	w.Do(func() {
		e := w.players[id]
		if materialSnapshot(e) != nil {
			t.Error("cooldown credit")
		}
		e.lastMerge = 0
		fill(e)
	})
	w.PetSkillUse(id, ps, 0, "9|9")
	w.Do(func() {
		e := w.players[id]
		if materialSnapshot(e) != nil || e.inv[9] == nil {
			t.Error("duplicate slot")
		}
	})
	cl.take()
	w.PetSkillUse(id, ps, 0, "9|10|11")
	w.Do(func() {})
	status, ok := find[*proto.Status](cl.take())
	if !ok || len(status.MaterialExp) != 25 {
		t.Fatal("missing status")
	}
	for i, v := range status.MaterialExp {
		if i >= 2 && i <= 4 {
			if v < 2 || v > 8 {
				t.Fatal(i, v)
			}
		} else if v != 0 {
			t.Fatal(i, v)
		}
	}
	w.Do(func() {
		e := w.players[id]
		e.magic.Material[2]++
		if status.MaterialExp[2] == e.magic.Material[2] {
			t.Error("status aliases live skills")
		}
		e.magic.Material[2]--
	})
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m := parseMagic(saved.Magic); m.Lv[0] != 3 || !slices.Equal(m.Material[:], status.MaterialExp) {
		t.Fatal("skills not saved")
	}
	<-w.Leave(id, cl)
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if !slices.Equal(w.statusOf(e).MaterialExp, status.MaterialExp) {
			t.Error("player relog")
		}
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		a := w.aiActors.profiles[aiCompanionProfiles]
		r := w.placeAIActor(a, 2000, 64, 58)
		fill(r)
		pet := r.pets.Pets[0]
		pet.TempNo, pet.Skills[0] = 112, residentCraftSkill
		w.tryResidentCraft(r, pet, []int{9, 10, 11}, 2111)
		if r.magic.Material[2] < 2 || w.materialNote(r, ids) == "" {
			t.Error("no resident learning")
		}
		w.removeAIActor(a)
	})
	if !w.Flush(8 * time.Second) {
		t.Fatal("resident flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	a := next.aiActors.profiles[aiCompanionProfiles]
	r := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	_, note := next.residentCraftOpportunity(r, r.pets.Pets[0], residentDecisionState{}, 2111, ids)
	if r.magic.Material[2] < 2 || !strings.Contains(note, "鉴定熟度") {
		t.Fatal("resident relog", note)
	}
}

func TestMaterialMixed(t *testing.T) {
	w, _, g := setup(t)
	dishes := sortedItems(g, func(d *data.ItemDef) bool { return d.CanMergeFrom && d.Type == data.ItemDish })
	if len(dishes) == 0 {
		t.Fatal("no dish")
	}
	w.Do(func() {
		e := &entity{inv: &inventory{}, magic: parseMagic("")}
		defs := []*data.ItemDef{g.Items[11826], dishes[0], g.Items[11836]}
		if id, accepted := w.mergeAttempt(e, defs, nil); id != -10 || !accepted {
			t.Error("expected invalid mix")
		}
		if !w.learnMergeMaterials(e, defs) || e.magic.Material[2] < 2 || e.magic.Material[3] != 0 {
			t.Error("credit past first mismatch")
		}
	})
}
