package world

import (
	"os"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"strings"
	"testing"
)

func TestEggIngredientGuide(t *testing.T) {
	_, _, g := setup(t)
	var b AIActorBrain
	b.LoadMaterialGuide(g)
	for id := 1566; id <= 1585; id++ {
		d := g.Items[id]
		if d == nil || eggIngredientUse(d) == "" {
			t.Errorf("unsupported herb %d", id)
			continue
		}
		hits := b.QueryGuide(d.Name + "有什么用？")
		if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, strings.TrimSpace(d.Memo)) {
			t.Errorf("missing use %d", id)
		}
	}
	if len(b.eggUses) != 20 || eggIngredientUse(g.Items[1586]) != "" || eggIngredientUse(g.Items[1565]) != "" || len(b.materialAnswer("新月果和水青芽有什么用")) > 0 {
		t.Error("wrong boundary or ambiguous query")
	}
	if !strings.Contains(b.materialGuide[1578].Purpose, "四级加血") {
		t.Errorf("gap source %+v", b.materialGuide[1578])
	}
	if root := os.Getenv("STONEAGE_TEST_DATA"); root != "" {
		b.LoadMaterialQuestion(root, "", "新月果要留吗")
		if hits := b.QueryGuide("新月果要留吗"); len(hits) != 1 || !strings.Contains(hits[0].Excerpt, "四级加血") || len(b.materialGuide) != 0 {
			t.Errorf("offline use %+v", hits)
		}
	}
}

func TestResidentEggIngredient(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.aiActors.workLedger = residentLedgerOn
		for id := 1566; id <= 1585; id++ {
			d := g.Items[id]
			fillPersonalStackBag(w, e, id)
			r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{NeedItem: activities.ContractItem{ID: id}, NeedCount: 4}}}
			if w.bagJunk(e, data.EquipSlots+1, nil) != nil || w.stackResidentMaterials(e) || w.spareGatheringMaterial(e, data.EquipSlots+1) || w.residentOverflowSlot(e, false) >= 0 || w.residentJunk(e, data.EquipSlots) != nil {
				t.Errorf("unprotected personal stock %d", id)
			}
			r.workLedger = nil
			if w.spareGatheringMaterial(e, data.EquipSlots) || !w.spareGatheringMaterial(e, data.EquipSlots+1) {
				t.Errorf("wrong remote reserve %d", id)
			}
			altered := *d
			altered.Name = "未知材料"
			if !w.residentMaterialNeeded(e, &altered) {
				t.Errorf("reused id %d", id)
			}
		}
		fillPersonalStackBag(w, e, 1578)
		if w.bagJunk(e, data.EquipSlots, nil) != nil || w.bagJunk(e, data.EquipSlots+1, nil) == nil {
			t.Error("resupply must leave one plain slot")
		}
		e.inv[data.EquipSlots+1].Pile = 2
		if w.bagJunk(e, data.EquipSlots+1, nil) != nil {
			t.Error("resupply quoted whole stack")
		}
		e.inv[data.EquipSlots+1] = w.newItem(g.Items[1578])
		r.intent = residentIntent{Goal: "script", Ranking: &[13]residentBid{{Goal: "script", Script: "s2-7ce4c8342dda"}}}
		if w.bagJunk(e, data.EquipSlots+1, nil) != nil || w.stackResidentMaterials(e) || w.spareGatheringMaterial(e, data.EquipSlots+1) {
			t.Error("lost gathering target")
		}
		r.intent = residentIntent{}
		if !w.stackResidentMaterials(e) || w.freeBagSlots(e) != 2 || w.countItem(e, 1578) != 3 {
			t.Error("could not pack spare crescent fruit")
		}
	})
	if w.Panics() != 0 {
		t.Error("simulation panic")
	}
}

func TestResidentEggIngredientSupplySale(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		_, e, _, _ := bagFullResident(t, w)
		w.aiActors.workLedger = residentLedgerOn
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(g.Items[1583])
		}
		gold := e.char.Gold
		if !w.startResidentBagRemedy(e, 3, "卖多余双星藻") {
			t.Error("no sale")
			return
		}
		runResidentSupply(t, w, e)
		if w.freeBagSlots(e) != 3 || e.char.Gold <= gold || e.inv[data.EquipSlots] == nil {
			t.Errorf("sale free=%d delta=%d", w.freeBagSlots(e), e.char.Gold-gold)
		}
	})
	if w.Panics() != 0 {
		t.Error("simulation panic")
	}
}
