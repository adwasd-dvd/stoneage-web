package world

import (
	"strconv"
	"strings"
	"testing"

	"sa/server/internal/activities"
)

func TestGameTravelReferences(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "guide", 2000, 67, 63)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 50000
		var brain AIActorBrain
		refs := TravelReferences()
		if len(refs) != 4 {
			t.Error("counters", len(refs))
		}
		for _, f := range refs {
			key := "#" + strconv.Itoa(f.ItemID)
			hits := brain.QueryGuide(key)
			notes := brain.residentGuideFor(actorObservation{Message: f.Village + "羽毛在哪买？"})
			if len(hits) != 1 || len(notes) != 1 || notes[0].Text != hits[0].Excerpt || !strings.Contains(notes[0].Text, key) || !strings.Contains(notes[0].Text, "参考单价 2000") {
				t.Error("guide", key)
			}
			next := 9
			if f.ShopFloor == 2000 {
				next = 12
			}
			o := w.sotReplacement(e, sotShop(next, f.ShopFloor))
			if o.shop == nil || o.good.def.ID != f.ItemID || o.good.price != f.UnitGold {
				t.Error("counter", key)
				continue
			}
			line := supplyLine{shop: o.shop, good: o.good, count: 1, item: activities.ContractItem{Name: "feather:" + strconv.Itoa(f.Destination)}}
			q := line.travelQuote()
			if q == nil {
				t.Error("missing quote", key)
				continue
			}
			f.Source, f.Seller, f.Village = "current-quote", "", ""
			if *q != f {
				t.Error("offer", key, *q, f)
			}
			line.good.price++
			if got := line.travelQuote(); got == nil || got.UnitGold != 2001 {
				t.Error("stale reference")
			}
			line.item.Name = "feather:999"
			if line.travelQuote() != nil {
				t.Error("wrong destination")
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestGameTravelPlayerGap(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "travelquote")
	exChar(w, id, func(e *entity) {
		s := scriptShortfall{Kind: shortfallItem, Item: activities.ContractItem{Name: "feather:3000", Count: 1}, Need: 1}
		gaps, order := w.playerGaps(e, []scriptShortfall{s}, nil)
		if len(order) != 1 || len(gaps) != 1 {
			t.Error("quote", len(gaps), len(order))
			return
		}
		f := order[0].travelQuote()
		if f == nil || !strings.Contains(gaps[0].remedy, "#"+strconv.Itoa(f.ItemID)) || !strings.Contains(gaps[0].remedy, "落点地图 3000") {
			t.Error("player", gaps[0].remedy)
		}
	})
}
