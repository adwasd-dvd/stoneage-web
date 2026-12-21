package world

import (
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func fillPersonalStackBag(w *World, e *entity, id int) {
	e.inv = &inventory{}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		e.inv[i] = &Item{ID: 2418, QuestReward: true}
	}
	for i := data.EquipSlots; i < data.EquipSlots+3; i++ {
		e.inv[i] = w.newItem(w.game.Items[id])
	}
}

func TestResidentPersonalStackCatalog(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("needs resident script catalog")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		n, err := w.LoadAIResidentScripts(path)
		if err != nil || n == 0 {
			t.Errorf("catalog %d: %v", n, err)
			return
		}
		t.Logf("loaded %d resident scripts", n)
		w.aiActors.workLedger = residentLedgerOn
		fillPersonalStackBag(w, e, 1572)
		floor := e.aiActor.resident.circuit.marketFloor
		quote := w.residentJunkOffer(e, floor, false)
		if quote.shop == nil || quote.count != 1 || w.stackResidentMaterials(e) ||
			w.residentJunkOffer(e, floor, false) != quote {
			t.Error("lost herb sale")
			return
		}
		w.placeOnFloor(e, floor, quote.shop.x, quote.shop.y+1, 0)
		gold := e.char.Gold
		if !w.sellResidentJunk(e) || !w.sellResidentJunk(e) || w.sellResidentJunk(e) ||
			w.countItem(e, 1572) != 1 || e.char.Gold != gold+2*quote.total || w.freeBagSlots(e) != 2 {
			t.Error("expected two individual sales and a reserve")
		}
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		for _, id := range []int{11899, 1568} {
			fillPersonalStackBag(w, e, id)
			protected := w.residentProtectedItem(g.Items[id])
			if !w.stackResidentMaterials(e) || w.freeBagSlots(e) != 2 || w.countItem(e, id) != 3 {
				t.Errorf("item %d: protected=%t free=%d needed=%t", id, protected, w.freeBagSlots(e), w.residentMaterialNeeded(e, g.Items[id]))
				continue
			}
			saved := parseInventory(e.char.Items)
			if saved[data.EquipSlots].count() != 3 || saved[data.EquipSlots+1] != nil || saved[data.EquipSlots+2] != nil || w.stackResidentMaterials(e) || w.residentProtectedItem(g.Items[id]) != protected {
				t.Errorf("unstable persisted stack %d", id)
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("catalog cleanup panicked")
	}
}

func TestResidentPersonalStackProtection(t *testing.T) {
	w, _, _ := setup(t)
	path := filepath.Join(t.TempDir(), "scripts.json")
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		fillPersonalStackBag(w, e, 1568)
		before := e.inv.String()
		check := func(label string) {
			if w.stackResidentMaterials(e) || e.inv.String() != before {
				t.Errorf("changed protected material: %s", label)
			}
		}
		w.aiActors.workLedger = residentLedgerOn
		if !loadCleanupProgram(t, w, path, `["craft_process","100","100|101","1568","1568"]`) {
			return
		}
		check("distinct recipe inputs")
		if !loadCleanupProgram(t, w, path, `["policy.set","丢弃中为","1-15","水青芽|麻黄芽"]`) {
			return
		}
		w.aiActors.workLedger = residentLedgerShadow
		check("shadow")
		w.aiActors.workLedger = residentLedgerOn
		r.stockTrip = &residentStockTrip{}
		check("in transit")
		r.stockTrip = nil
		r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{NeedItem: activities.ContractItem{ID: 1568}, NeedCount: 2}}}
		check("active need")
		r.workLedger = nil
		if !w.stackResidentMaterials(e) || w.freeBagSlots(e) != 2 || w.countItem(e, 1568) != 3 {
			t.Error("unused policy reference prevented stacking")
		}
	})
	if w.Panics() != 0 {
		t.Error("cleanup panicked")
	}
}
