package world

import (
	"slices"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestAssistProductCatalog(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "output-index", fishingVillage, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	for key, item := range map[string]int{
		"quest:forestry-permit": 2478, "quest:hero-kamei-pole": 2432, cedarID: 2481, gemsID: 2765,
		"quest:dragon-spear": 2460, "quest:dragon-mail": 2461, "quest:dragon-robe": 2462,
		mineID: 2474, radishTradeID: 19704, haroID: 2427, goayaMailID: 1206, janID: 2489,
		sadonID: 2450, rexID: 2527, garunaBon: 2506, garunaParu: 2506,
		"quest:shinku-cave": 2707, "quest:hero-wind-stone": 18559,
	} {
		a := gapEntry(t, w, cl, id, key)
		if g.Items[item] == nil || len(a.Products) != 1 || a.Products[0].ID != item || a.Products[0].Name != g.Items[item].Name || slices.Contains(a.MaterialIDs, item) {
			t.Errorf("%s products=%v spend=%v", key, a.Products, a.MaterialIDs)
		}
		if key == cedarID && !slices.Equal(a.MaterialIDs, []int{2478, 2468}) {
			t.Error("changed authorization")
		}
	}
	w.Do(func() {
		p := &activities.Script{Contract: &activities.ScriptContract{}}
		p.Contract.Produces.Items = []activities.ContractItem{{ID: 2478}, {ID: 2478}, {Name: "feather:3000"}, {ID: 99999999}}
		p.Contract.Produces.Events = []int{2432}
		a := proto.AssistScript{}
		w.describeScriptContract(w.players[id], p, &a)
		if len(a.Products) != 0 {
			t.Error("search metadata in plan preview")
		}
		w.addCatalogContractProducts(&a, p)
		if len(a.Products) != 1 || a.Products[0].ID != 2478 {
			t.Errorf("contract products %v", a.Products)
		}
		a = proto.AssistScript{}
		p.Contract.Produces.Items = nil
		w.describeScriptContract(w.players[id], p, &a)
		w.addCatalogContractProducts(&a, p)
		if len(a.Products) != 0 {
			t.Error("event as product")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("catalog panic")
	}
}

func TestMengCatalogRemainingRewards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "meng-gifts", fishingVillage, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	check := func(want ...int) {
		t.Helper()
		a := gapEntry(t, w, cl, id, mengID)
		if len(a.Products) != len(want) {
			t.Fatalf("want %v, got %v", want, a.Products)
		}
		for i, item := range want {
			if a.Products[i].ID != item || a.Products[i].Name != g.Items[item].Name || slices.Contains(a.MaterialIDs, item) {
				t.Fatalf("gift %d: products %v materials %v", item, a.Products, a.MaterialIDs)
			}
		}
		w.Do(func() {
			plan := w.mengEntry(w.players[id])
			if len(plan.Products) != 0 || !slices.Equal(plan.MaterialIDs, a.MaterialIDs) || plan.GoldBudget != a.GoldBudget {
				t.Error("catalog affected consent")
			}
		})
	}
	// Visible even before the character is eligible.
	check(1052, 2421, 1357)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold = 90, 50000
		e.inv = &inventory{}
		e.setEventDone(4)
		e.setEventNow(9)
		e.setEventNow(10)
		e.setEventNow(11)
		w.addItem(e.inv, w.newItem(g.Items[2419]))
		w.addItem(e.inv, w.newItem(g.Items[2420]))
	})
	check(1052, 2421, 1357)
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[2419]))
		e.clearEventNow(11)
		e.setEventDone(11)
	})
	check(2421, 1357)
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		e.clearEventNow(10)
		e.setEventDone(10)
		e.setEventDone(12)
	})
	check(1357)
	w.Do(func() { e := w.players[id]; e.clearEventNow(9); e.setEventDone(9) })
	check()
}

func TestMengCatalogManualHotterFirst(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "meng-manual", 1400, 71, 75)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold = 90, 50000
		e.setEventDone(4)
		e.setEventNow(9)
		e.setEventNow(11)
	})
	early := gapEntry(t, w, cl, id, mengID)
	if early.Reason != "请核对卡坦委托" || len(early.Products) != 3 || early.Products[0].ID != 1052 || early.Products[1].ID != 2421 || early.Products[2].ID != 1357 {
		t.Fatalf("manual acceptance: %+v", early)
	}
	w.Do(func() {
		e := w.players[id]
		e.setEventDone(10)
		e.setEventDone(12)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[2420]))
		if _, trip := w.mengPlan(e); trip != nil {
			t.Error("manual order enabled automatic trip")
		}
	})
	a := gapEntry(t, w, cl, id, mengID)
	if a.Reason != "请按分段指引核对交件顺序" || len(a.Products) != 2 || a.Products[0].ID != 1052 || a.Products[1].ID != 1357 {
		t.Fatalf("manual order: %+v", a)
	}
	w.Do(func() { e := w.players[id]; e.inv = &inventory{}; e.clearEventNow(11); e.setEventDone(11) })
	a = gapEntry(t, w, cl, id, mengID)
	if len(a.Products) != 1 || a.Products[0].ID != 1357 {
		t.Fatalf("after Katan: %v", a.Products)
	}
}
