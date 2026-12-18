package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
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

func TestResidentPersonalMaterial(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		w.Rules.DropRate = 1
		r := e.aiActor.resident
		// Use a real group and positive drop weight, then inject only the
		// outcome of the loot roll to keep this deterministic.
		e.floor, e.x, e.y = 300, 425, 78
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Fatal("no area")
		}
		walkable := false
	search:
		for x := area.X1; x <= area.X2; x++ {
			for y := area.Y1; y <= area.Y2; y++ {
				if g.Battle.AreaAt(e.floor, x, y) != area || !w.residentWalkable(e, x, y) {
					continue
				}
				e.x, e.y = x, y
				if _, _, ok := w.dropTile(e, false, "item", "gold"); ok {
					walkable = true
					break search
				}
			}
		}
		if !walkable {
			t.Fatal("no accessible drop tile")
		}
		e.inv = &inventory{}
		const id = 2006
		found := false
		for i, gid := range area.Groups {
			group := g.Battle.Groups[gid]
			if group == nil || area.GroupProbs[i] <= 0 {
				continue
			}
			for j, eid := range group.Enemies {
				enemy := g.Battle.Enemies[eid]
				if enemy == nil || group.Probs[j] <= 0 {
					continue
				}
				for k, item := range enemy.Items {
					if item == id && enemy.ItemProbs[k] > 0 {
						found = true
					}
				}
			}
		}
		if !found {
			t.Fatal("no natural drop at fixture")
		}
		p := &activities.Script{ID: "future", RequiredItems: []int{id}}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
		w.giveDrops(e, []int{id, id}, area)
		if w.canReplaceMaterial(e, id) {
			t.Fatal("one encounter counted twice")
		}
		*now = now.Add(time.Minute)
		w.giveDrops(e, []int{id}, area)

		if !w.canReplaceMaterial(e, id) {
			t.Fatalf("no source after two encounters: %+v", r.materialFinds)
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 11899, QuestReward: true}
		}
		e.inv[data.EquipSlots] = w.newItem(g.Items[id])
		bid := residentBid{Goal: "script", Script: p.ID}
		r.workLedger = &residentWorkLedger{Entries: []residentWorkEntry{{Tier: residentTierShort, Status: residentWorkActive, Bid: &bid}}}
		if w.dropResidentFieldJunk(e) {
			t.Fatal("lost active ingredient")
		}
		const key = "script:future"
		task := &r.workLedger.Entries[0]
		task.Key = key
		task.Status = residentWorkDone
		r.workLedger.Blocked = []residentWorkBlock{{Key: key, Reason: residentBlockItem, Bid: bid, NeedItem: activities.ContractItem{ID: id}, NeedCount: 2}}
		b := &r.workLedger.Blocked[0]
		if w.dropResidentFieldJunk(e) {
			t.Fatal("lost ingredient during active block")
		}
		b.Released = *now
		task.Status = residentWorkPaused
		if w.dropResidentFieldJunk(e) {
			t.Fatal("released wait is not an abandoned task")
		}
		task.Status = residentWorkDropped
		b.earnStartUntil = now.Add(time.Minute)
		if w.dropResidentFieldJunk(e) {
			t.Fatal("lost ingredient during savings window")
		}
		b.earnStartUntil = time.Time{}
		r.workLedger.Resume = &residentWorkResume{Key: key, Bid: bid}
		if w.dropResidentFieldJunk(e) {
			t.Fatal("lost ingredient pending resume")
		}
		r.workLedger.Resume = nil
		if w.residentMaterialNeeded(e, g.Items[id]) {
			t.Fatal("historical block reserved ingredient for dropped task")
		}
		task.Status = residentWorkDone
		for _, mat := range []int{11899, 1568} {
			e.inv[data.EquipSlots+1] = w.newItem(g.Items[mat])
			e.inv[data.EquipSlots+2] = w.newItem(g.Items[mat])
			if w.spareGatheringMaterial(e, data.EquipSlots+1) || !w.spareGatheringMaterial(e, data.EquipSlots+2) {
				t.Fatalf("remote reserve %d", mat)
			}
			e.inv[data.EquipSlots+2] = &Item{ID: 11899, QuestReward: true}
		}
		e.inv[data.EquipSlots+1] = w.newItem(g.Items[11899])
		if !w.dropResidentFieldJunk(e) || w.countItem(e, id) != 0 || w.freeBagSlots(e) != 1 || e.inv[data.EquipSlots+1] == nil {
			t.Fatalf("failed to free exactly one slot: free=%d candidates=%v source=%v", w.freeBagSlots(e), w.residentFieldJunk(e, false), w.canReplaceMaterial(e, id))
		}
		if w.addItem(e.inv, w.newItem(g.Items[id])) < 0 {
			t.Fatal("cannot resume pickup")
		}
		*now = now.Add(31 * time.Minute)
		if w.dropResidentFieldJunk(e) {
			t.Fatal("stale source")
		}
	})
}

func TestResidentPersonalMaterialSidePaths(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		r := e.aiActor.resident
		const first = data.EquipSlots
		e.inv = &inventory{}
		for i := first; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 11899, QuestReward: true}
		}
		e.inv[first] = w.newItem(g.Items[2006])
		if w.residentSpareRiteSupply(e) >= 0 {
			t.Fatal("rite consumed last copy")
		}
		e.inv[first+1] = w.newItem(g.Items[2006])
		if w.residentSpareRiteSupply(e) != first+1 {
			t.Fatal("rite should use the duplicate")
		}
		for i := 0; i < 6; i++ {
			e.inv[first+i] = w.newItem(g.Items[1572])
		}
		recipe := &activities.Script{ID: "herb", RequiredItems: []int{1572}}
		w.aiActors.scripts = map[string]*activities.Script{recipe.ID: recipe}
		resume := &residentWorkResume{Bid: residentBid{Goal: "script", Script: recipe.ID}}
		r.workLedger = &residentWorkLedger{Resume: resume}
		floor := r.circuit.marketFloor
		if w.residentMeatOffer(e, floor, false).shop != nil || w.residentOverflowSlot(e, false) >= 0 || !w.riteMaterialReserved(e, first+1) {
			t.Fatal("pending ingredient offered")
		}
		r.workLedger.Resume = nil
		offer := w.residentJunkOffer(e, floor, false)
		if offer.shop == nil {
			t.Fatal("no herb buyer")
		}
		w.placeOnFloor(e, floor, offer.shop.x, offer.shop.y+1, 0)
		if !residentCounter(offer.shop).reached(e.x, e.y) {
			w.placeOnFloor(e, floor, offer.shop.x-1, offer.shop.y, 0)
		}
		r.workLedger.Resume = resume
		if w.sellResidentMeat(e) || w.sellResidentJunk(e) {
			t.Fatal("resume changed at counter")
		}
		r.workLedger.Resume = nil
		before := e.char.Gold
		for i := 0; i < 6 && w.sellResidentJunk(e); i++ {
		}
		if w.freeBagSlots(e) != 3 || w.countItem(e, 1572) != 3 || e.char.Gold <= before {
			t.Fatalf("sale did not stop: free=%d count=%d gold=%d", w.freeBagSlots(e), w.countItem(e, 1572), e.char.Gold)
		}
	})
}

func TestResidentPersonalMaterialRiteRunning(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		w.placeOnFloor(e, adultRiteHall, 13, 7, 0)
		r := e.aiActor.resident
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots-14; i++ {
			e.inv[i] = &Item{ID: 2418, QuestReward: true}
		}
		for i := range 2 {
			e.inv[data.EquipSlots+i] = w.newItem(g.Items[1572])
		}
		p := &activities.Script{ID: "rite", Code: [][]string{{"activity", "adult-rite"}}}
		r.script = w.newResidentScriptRun(e, p, time.Minute)
		r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{NeedItem: activities.ContractItem{ID: 1572}, NeedCount: 2}}}
		w.makeAdultRiteBagSpace(e, activities.Step{})
		if w.freeBagSlots(e) != 14 {
			t.Fatal("blocked demand lost")
		}
		r.workLedger.Blocked = nil
		if !w.makeAdultRiteBagSpace(e, activities.Step{}) || w.freeBagSlots(e) != adultRiteBagSlots || w.countItem(e, 1572) != 1 {
			t.Fatal("active rite did not free the fifteenth slot")
		}
	})
}
