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
