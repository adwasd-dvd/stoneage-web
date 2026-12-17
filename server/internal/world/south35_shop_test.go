package world

import (
	"strconv"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// The ten buy instructions in manuscript 35 use the same display name.
// Check the four actual shops, including the two village catalog overrides.
func TestSouth35Shop(t *testing.T) {
	for _, at := range []struct{ floor, x, y, npcY, item int }{
		{3300, 69, 45, 44, 13071}, // 362, 970, 1774
		{3000, 94, 95, 94, 13063}, // 1009, 2558
		{4000, 68, 58, 57, 13064}, // 3010, 3199, 3530
		{3400, 63, 48, 46, 13066}, // 4368, 4512
	} {
		t.Run(strconv.Itoa(at.floor), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "feathers", at.floor, at.x, at.y)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			var npc int
			exChar(w, id, func(e *entity) {
				if e.floor != at.floor || e.x != at.x || e.y != at.y {
					t.Error("shop position")
				}
				for _, n := range w.floors[at.floor] {
					if n.npc != nil && n.npc.Source == "genout/shop_nuke1.create" && n.x == at.x && n.y == at.npcY && !n.hidden() {
						npc = n.id
						break
					}
				}
				e.dir = 3
				e.char.Gold = 1999
			})
			if npc == 0 {
				t.Fatal("no shop")
			}
			buy := func() {
				w.Talk(id, npc)
				menu, ok := find[*proto.ShopWindow](cl.take())
				if !ok || menu.Mode != "menu" {
					t.Fatal("no menu")
				}
				w.NpcWindowReply(id, npc, menu.Seq, 0, "1")
				list, ok := find[*proto.ShopWindow](cl.take())
				if !ok || list.Mode != "buy" || len(list.Items) == 0 {
					t.Fatal("no list")
				}
				first := list.Items[0]
				if first.Info != g.Items[at.item].Memo || first.Price != 2000 || first.Name != g.Items[at.item].Name {
					t.Fatalf("unexpected offer %+v", first)
				}
				w.NpcWindowReply(id, npc, list.Seq, 0, "1|1")
				cl.take()
			}
			buy()
			exChar(w, id, func(e *entity) {
				if e.char.Gold != 1999 || w.hasItem(e, at.item) {
					t.Error("unaffordable purchase")
				}
				e.char.Gold = 50000
			})
			buy()
			check := func(w *World, e *entity) {
				if e.char.Gold != 48000 || w.countItem(e, at.item) != 1 {
					t.Errorf("gold %d inventory %v", e.char.Gold, residentScriptItemCounts(e))
				}
			}
			exChar(w, id, func(e *entity) { check(w, e) })
			<-w.Leave(id, cl)
			flushSaves(w)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, &fakeClient{})
			exChar(w, id, func(e *entity) { check(w, e) })
			args := []string{"feather:" + strconv.Itoa(at.floor), "1", strconv.Itoa(at.x), strconv.Itoa(at.npcY)}
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], at.floor, at.x, at.y)
				e.char.Gold = 1999
				if w.residentScriptShop(e, "buyitem", args) || e.char.Gold != 1999 {
					t.Error("resident overspend")
				}
				e.char.Gold = 50000
				if !w.residentScriptShop(e, "buyitem", args) {
					t.Error("resident purchase")
				}
				check(w, e)
			})
			if w.Panics() != 0 || t.Failed() {
				t.Fatal("shop replay")
			}
			flushSaves(w)
			next := New(g, db, w.log, 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			p := next.aiActors.profiles[aiCompanionProfiles]
			next.startAIResident(p)
			e := p.entity
			if e == nil || e.floor != at.floor || e.x != at.x || e.y != at.y {
				t.Fatal("resident reload")
			}
			check(next, e)
			if !next.residentScriptShop(e, "buyitem", args) {
				t.Error("retry")
			}
			check(next, e)
		})
	}
}
