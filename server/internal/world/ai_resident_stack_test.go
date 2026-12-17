package world

import (
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/data"
)

func TestResidentStackMaterials(t *testing.T) {
	w, _, game := setup(t)
	path := filepath.Join(t.TempDir(), "scripts.json")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingElderHouse, 18, 18)
		e.char.Trans = 0
		const a, b = data.EquipSlots, data.ItemSlots - 1
		reset := func() {
			e.inv = &inventory{}
			for i := a + 1; i < b; i++ {
				e.inv[i] = &Item{ID: 2418, QuestReward: true}
			}
			e.inv[a] = &Item{ID: 1568, Pile: 2}
			e.inv[b] = &Item{ID: 1568}
		}
		reset()
		for _, it := range []Item{{ID: 1568, Pile: 2}, {ID: 1568, Dur: 1}, {ID: 1568, QuestReward: true}, {ID: 1568, Merged: true}, {ID: 1568, Arg: "special"}, {ID: 1568, Mods: [data.ModCount]int{1}}} {
			e.inv[b] = &it
			before := e.inv.String()
			if w.stackResidentMaterials(e) || e.inv.String() != before {
				t.Errorf("unsafe merge: %+v", it)
			}
		}
		reset()
		r := e.aiActor.resident
		e.trade = &trade{}
		if w.stackResidentMaterials(e) {
			t.Error("changed trading bag")
		}
		e.trade = nil
		r.script = &residentScriptRun{}
		if w.stackResidentMaterials(e) {
			t.Error("changed active script bag")
		}
		r.script = nil
		r.scriptCheckpoint = &scriptCheckpoint{}
		if w.stackResidentMaterials(e) {
			t.Error("changed checkpoint bag")
		}
		r.scriptCheckpoint = nil
		if !w.stackResidentMaterials(e) || w.freeBagSlots(e) != 1 || w.stackResidentMaterials(e) {
			t.Errorf("expected one stable merge, protected=%v", w.residentProtectedItem(game.Items[1568]))
			return
		}
		saved := parseInventory(e.char.Items)
		if saved[a] == nil || saved[a].Pile != 3 || saved[b] != nil || !saved[a+1].QuestReward {
			t.Error("incorrect persisted stack")
		}
		reset()
		e.char.Trans = 1
		e.inv[b].Pile = 2
		if !w.stackResidentMaterials(e) || e.inv[a].Pile != 4 {
			t.Error("ignored rebirth pile bonus")
		}
		reset()
		// Replace the recipe without changing the size of the script library.
		if !loadCleanupProgram(t, w, path, `["end"]`) {
			return
		}
		if w.residentProtectedItem(game.Items[1568]) {
			t.Error("material already reserved before recipe reload")
			return
		}
		size := len(w.aiActors.scripts)
		before := e.inv.String()
		e.char.Items = before
		if !loadCleanupProgram(t, w, path, `["craft_process","100","100|101","1568","1568"]`) {
			return
		}
		if len(w.aiActors.scripts) != size || w.stackResidentMaterials(e) || e.inv.String() != before || e.char.Items != before {
			t.Error("changed recipe materials after reload")
			return
		}
		// A partial write must not release the last successfully loaded recipe.
		if err := os.WriteFile(path, []byte(`{"version":1,"programs":[`), 0600); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err == nil {
			t.Error("accepted truncated script library")
			return
		}
		if w.aiActors.scripts["field-test"] == nil || !w.residentProtectedItem(game.Items[1568]) ||
			w.stackResidentMaterials(e) || e.inv.String() != before || e.char.Items != before {
			t.Error("lost recipe protection after failed reload")
			return
		}
		if !loadCleanupProgram(t, w, path, `["end"]`) {
			return
		}
		if len(w.aiActors.scripts) != size || !w.stackResidentMaterials(e) || w.freeBagSlots(e) != 1 ||
			e.inv[a] == nil || e.inv[a].count() != 3 || e.inv[b] != nil || e.char.Items != e.inv.String() {
			t.Error("expected one persisted merge after removing recipe")
		}
	})
}

func TestResidentStackBeforeDrop(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		for i, tc := range []struct{ floor, want int }{{fishingElderHouse, residentTownJunkFree}, {fishingOutskirts, residentFieldJunkFree}} {
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], tc.floor, 18, 18)
			e.inv = &inventory{}
			for j := data.EquipSlots; j < data.ItemSlots; j++ {
				e.inv[j] = w.newItem(game.Items[1568])
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			if !w.prepareAIResident(e) || w.freeBagSlots(e) != tc.want || w.stackResidentMaterials(e) {
				t.Errorf("case %d got %d free, want %d", i, w.freeBagSlots(e), tc.want)
			}
			total := 0
			for _, it := range e.inv[data.EquipSlots:] {
				if it != nil && it.ID == 1568 {
					total += it.count()
				}
			}
			if total != data.ItemSlots-data.EquipSlots {
				t.Errorf("lost items, have %d", total)
			}
		}
	})
}

func TestMarefiaFlowerSpace(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 31701, 29, 45)
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(g.Items[1238])
		}
		protected := e.inv[data.EquipSlots]
		protected.QuestReward = true
		count := w.countItem(e, 1238)
		if w.stackResidentMaterials(e) || w.freeBagSlots(e) != 0 {
			t.Error("ordinary packing touched meat")
		}
		if !w.stackResidentBag(e, true) || w.freeBagSlots(e) != 3 || w.countItem(e, 1238) != count || e.inv[data.EquipSlots] != protected || protected.count() != 1 {
			t.Error("flower space or quantity")
		}
		for _, it := range e.inv {
			if it != nil && it.count() > w.inventoryPileLimit(e) {
				t.Error("overfilled stack")
			}
		}
	})
}
