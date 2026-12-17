package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
)

func TestResidentExchangeSurplus(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		r := e.aiActor.resident
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 11899, QuestReward: true}
		}
		for _, id := range []int{2006, 2007, 2008, 2010, 2011, 2012} {
			d := game.Items[id]
			for i := 0; i < 5; i++ {
				e.inv[data.EquipSlots+i] = w.newItem(d)
			}
			protected := e.inv[data.EquipSlots+4]
			protected.QuestReward = true
			p := &activities.Script{ID: "future", RequiredItems: []int{id}}
			w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
			w.aiActors.bagKeep = nil
			if !w.residentProtectedItem(d) {
				t.Fatal("fixture needs catalog protection")
			}
			r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{NeedItem: activities.ContractItem{Name: d.Name}, NeedCount: 4}}}
			if w.dropResidentTownJunk(e) {
				t.Fatal("ignored blocked requirement")
			}
			r.workLedger = &residentWorkLedger{Resume: &residentWorkResume{Bid: residentBid{Goal: "script", Script: p.ID}}}
			if w.dropResidentTownJunk(e) {
				t.Fatal("ignored pending resume")
			}
			r.workLedger = nil
			w.aiActors.workLedger = residentLedgerShadow
			if w.dropResidentTownJunk(e) {
				t.Fatal("shadow discard")
			}
			w.aiActors.workLedger = residentLedgerOn
			if !w.dropResidentTownJunk(e) || w.freeBagSlots(e) != 3 || w.countItem(e, id) != 2 || e.inv[data.EquipSlots+4] != protected {
				t.Errorf("id=%d slots=%d price=%d vanish=%v type=%d use=%s", id, w.freeBagSlots(e), w.residentHomeJunkPrice(e, d), d.VanishDrop, d.Type, d.UseFunc)
			}
			if w.dropResidentTownJunk(e) {
				t.Fatal("repeated discard")
			}
		}
	})
}
