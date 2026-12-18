package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestMarefiaKelStock(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 4000, 66, 55, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 30, 35
		w.healPets(e)
		w.publishPets(e)
		e.char.Gold = 13499
		blocked := func(why string) {
			if a, _ := w.kelEntry(e); a.ID != "" {
				t.Error(why, a)
			}
		}
		blocked("cannot fund both rounds")
		e.char.Gold++
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13063])})
		blocked("stored")
		e.char.Pool = ""
		m.TempNo = transPetRebl2
		blocked("second generation")
		m.TempNo = transPetRebel
		hazard := w.addItem(e.inv, w.newItem(g.Items[2704]))
		blocked("hazard")
		e.inv[hazard] = nil
		bag := *e.inv
		flight := w.addItem(e.inv, w.newItem(g.Items[13041]))
		for _, cost := range []int{6000, 4000, 2000} {
			a, q := w.kelEntry(e)
			if flight < 0 || q.flight != e.inv[flight] || a.GoldBudget != cost || q.needsJaja() != (cost != 2000) {
				t.Fatal("reuse", a, cost)
			}
			if cost > 2000 {
				w.addItem(e.inv, w.newItem(g.Items[13063]))
			}
		}
		*e.inv = bag
		for w.freeBagSlots(e) > 2 {
			if w.addItem(e.inv, w.newItem(g.Items[13064])) < 0 {
				t.Fatal("fill")
			}
		}
		blocked("no room for third ticket")
		*e.inv = bag
		if step, hint := w.marefiaJourney(e); step != mmKelStock || !strings.Contains(hint, "13500") {
			t.Error("handoff", step, hint)
		}
	})
	if t.Failed() {
		return
	}
	start := func(n int, flight bool) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKelStock, Action: "start", ConfirmGold: n > 0, GoldLimit: n, ConfirmTicket: flight})
	}
	for _, n := range []int{0, 13499, 13500, 13501} {
		start(n, n != 13500)
		w.Do(func() {
			if e := w.players[id]; e.assistTask != nil || e.char.Gold != 13500 {
				t.Error("no consent", n)
			}
		})
	}
	for _, s := range []struct{ quote, floor, item, qty, cash int }{
		{13500, 200, 0, 0, 13500}, {13500, 0, 13063, 2, 9500}, {9500, 0, 13041, 1, 2000}, {2000, 1000, 0, 0, 2000}, {2000, 0, 0, 0, 0},
	} {
		w.Do(func() {
			e := w.players[id]
			a, _ := w.kelEntry(e)
			if a.ID != mmKelStock || a.GoldBudget != s.quote || (a.Ticket != "") != (e.floor != 1000) {
				t.Error("re-quote", e.floor, a, s)
			}
		})
		if t.Failed() {
			return
		}
		start(s.quote, s.cash != 0)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask == nil {
				t.Error("start", s)
				return
			}
			runHuntTest(t, w, e, s.floor, s.item, s.qty)
			if e.char.Gold != s.cash {
				t.Error("cash", s, e.char.Gold)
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
	}
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); step != mmKelReturn || e.floor != 1000 || e.char.Gold != 0 || w.hasItem(e, 13041) || w.countItem(e, 13061) != 1 || w.countItem(e, 13063) != 2 || !w.hasItem(e, 19624) {
			t.Error("route", step, hint, e.floor, e.char.Gold)
		}
	})
}
