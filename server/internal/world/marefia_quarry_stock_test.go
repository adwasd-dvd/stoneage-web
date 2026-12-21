package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestMarefiaQuarryStock(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 6000, 32, 76, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 55, 60
		w.healPets(e)
		w.publishPets(e)
		for range 14 {
			w.addItem(e.inv, w.newItem(g.Items[1501]))
		}
		w.itemsChanged(e)
		e.char.Gold = 299
		if a, _ := w.marefiaJourney(e); a == mmQuarryReturn {
			t.Error("short fare")
		}
		e.char.Gold = 3875
		if a, h := w.marefiaJourney(e); a != mmQuarryReturn || !strings.Contains(h, "300") {
			t.Error("walk", a, h)
		}
	})
	if t.Failed() {
		return
	}
	start := func(key string, n int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, ConfirmItems: fordTestItems(w, id, key), Action: "start", ConfirmGold: n > 0, GoldLimit: n})
	}
	for _, n := range []int{0, 299} {
		start(mmQuarryReturn, n)
		w.Do(func() {
			if w.players[id].assistTask != nil {
				t.Error("consent", n)
			}
		})
	}
	for _, s := range []struct {
		key             string
		cost, remaining int
	}{{mmQuarryReturn, 300, 3575}, {mmFordSupply, 3575, 1575}, {mmFordSupply, 1575, 0}} {
		start(s.key, s.cost)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask == nil {
				t.Error("start", s.key, e.floor, e.x, e.y)
				return
			}
			if s.remaining == 1575 {
				runHuntTest(t, w, e, 0, 13065, 1)
				cp := w.assistTaskCheckpoint(e, e.assistTask)
				if e.floor != 5001 || e.char.Gold != 1575 || cp == nil || cp.Assist == nil || cp.Assist.Command.ConfirmGold || cp.Assist.Command.GoldLimit != 0 {
					t.Error("stale purchase consent", e.floor, e.char.Gold)
				}
				return
			}
			runHuntTest(t, w, e, 0, 0, 0)
			if e.char.Gold != s.remaining || e.floor != 5000 {
				t.Error("charge", s.key, e.floor, e.char.Gold)
			}
		})
		if t.Failed() {
			return
		}
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			a, h := w.marefiaJourney(e)
			if s.key == mmQuarryReturn {
				if a != mmFordSupply || !strings.Contains(h, "3575") {
					t.Error("quote", a, h)
				}
			} else if s.remaining == 1575 {
				if e.char.Gold != 1575 || w.countItem(e, 13065) != 1 || a != mmFordSupply || !strings.Contains(h, "1575") {
					t.Error("reprice", a, h)
				}
			} else if a != mmFordWalk || w.countItem(e, 13065) != 1 || w.countItem(e, 1501) != 20 || w.countItem(e, 1512) != 3 {
				t.Error("stock", a, h)
			}
		})
	}
}
