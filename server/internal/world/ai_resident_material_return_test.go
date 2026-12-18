package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentMaterialReturn(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		w.Rules.DropRate = 1
		e.char.HP, _ = w.maxHPMP(e)
		r := e.aiActor.resident
		c := r.circuit
		e.inv = &inventory{}
		id := 0
	search:
		for x := 114; x < 132; x++ {
			for y := 659; y < 668; y++ {
				for _, v := range []int{1234, 1612, 2044} {
					if _, ok := materialAt(g, v, arrivalTarget{floor: 100, x: x, y: y}); ok {
						w.placeOnFloor(e, 100, x, y, 0)
						id = v
						break search
					}
				}
			}
		}
		if id == 0 {
			t.Fatal("no native food source")
		}
		a := g.Battle.AreaAt(e.floor, e.x, e.y)
		t.Logf("source %d at %d,%d", id, e.x, e.y)
		w.giveDrops(e, []int{id, id}, a)
		if w.canReplaceMaterial(e, id) {
			t.Fatal("one settlement")
		}
		*now = now.Add(time.Minute)
		w.giveDrops(e, []int{id}, a)
		w.placeOnFloor(e, 2000, 107, 81, 0)
		if w.localMaterialReceipt(e, id) || !w.nearbyMaterialReturn(e, id) {
			t.Fatalf("gate route %+v", r.materialFinds)
		}
		if e.floor != 2000 || e.x != 107 || e.y != 81 {
			t.Fatal("lookup moved resident")
		}
		r.downGuard.blocked = map[int]time.Time{a.Index: now.Add(time.Hour)}
		if w.canReplaceMaterial(e, id) {
			t.Fatal("unsafe")
		}
		r.downGuard.blocked = nil
		bad := *c
		bad.returnVillage = [2]aiWaypoint{}
		r.circuit = &bad
		if w.canReplaceMaterial(e, id) {
			t.Fatal("missing return")
		}
		r.circuit = c
		w.placeOnFloor(e, 2000, 20, 20, 0)
		if w.canReplaceMaterial(e, id) {
			t.Fatal("too far")
		}
		w.placeOnFloor(e, 2000, 107, 81, 0)
		if w.marketSpaceRation(e, 3) >= 0 {
			t.Fatal("ample space")
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 11899, QuestReward: true}
		}
		for i := data.EquipSlots; i < data.EquipSlots+3; i++ {
			e.inv[i] = w.newItem(g.Items[id])
		}
		p := &activities.Script{ID: "planned", RequiredItems: []int{id}}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
		r.workLedger = &residentWorkLedger{Entries: []residentWorkEntry{{Tier: residentTierShort, Status: residentWorkActive, Bid: &residentBid{Goal: "script", Script: p.ID}}}}
		if w.marketSpaceRation(e, 3) >= 0 {
			t.Fatal("needed")
		}
		r.workLedger = nil
		offer := w.residentMeatOffer(e, c.marketFloor, false)
		if offer.shop == nil || offer.count != 1 {
			t.Fatalf("no quote %d ration=%d meat=%v", id, w.marketSpaceRation(e, 3), residentMeat(g.Items[id]))
		}
		w.placeOnFloor(e, c.marketFloor, 15, 21, 0)
		path := w.searchAIResidentPath(e, e.x, e.y, residentCounter(offer.shop), 40)
		if len(path) == 0 {
			t.Fatal("no counter path")
		}
		x, y := e.x, e.y
		for _, dir := range path {
			x, y = x+MOVE[dir][0], y+MOVE[dir][1]
		}
		w.placeOnFloor(e, c.marketFloor, x, y, 0)
		t.Logf("counter %d,%d", x, y)
		e.eqRand = 100
		if w.canReplaceMaterial(e, id) || w.sellResidentMeat(e) {
			t.Fatal("impossible random encounter")
		}
		e.eqRand = 99
		if !w.canReplaceMaterial(e, id) {
			t.Fatal("reduced encounter rate counted as impossible")
		}
		e.eqRand = 0
		e.noenemy = 1
		if w.sellResidentMeat(e) {
			t.Fatal("sold under repel")
		}
		e.noenemy = 0
		for _, d := range g.Items {
			if d.AttachFunc == "ITEM_equipNoenemy" && itemArg(d, "noen") == 40 {
				e.inv[data.SlotDeco1] = w.newItem(d)
				break
			}
		}
		if e.inv[data.SlotDeco1] == nil || w.encounterBlocked(e) || w.canReplaceMaterial(e, id) || w.sellResidentMeat(e) {
			t.Fatal("expected equipment to suppress field only")
		}
		e.inv[data.SlotDeco1] = nil
		gold := e.char.Gold
		if !w.sellResidentMeat(e) || w.freeBagSlots(e) != 1 || e.char.Gold != gold+offer.total || w.countItem(e, id) != 2 {
			t.Fatalf("counter refused route=%v ration=%d", w.nearbyMaterialReturn(e, id), w.marketSpaceRation(e, 3))
		}
		if w.sellResidentMeat(e) {
			t.Fatal("sold reserve")
		}
		*now = now.Add(31 * time.Minute)
		if w.canReplaceMaterial(e, id) {
			t.Fatal("stale")
		}
	})
}
