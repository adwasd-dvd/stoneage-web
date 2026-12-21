package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestMarefiaKelMedicine(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 4000, 94, 60, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 30, 35
		w.healPets(e)
		w.publishPets(e)
		e.char.Gold = 14099
		if a, _ := w.kelMedicine(e); a.GoldBudget != 550 {
			t.Error("travel funds")
		}
		e.char.Gold = 13499
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "还差 1 石币") {
			t.Error(h)
		}
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13063])})
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "先取出") {
			t.Error(h)
		}
		e.char.Pool = ""
		i := w.addItem(e.inv, w.newItem(g.Items[13061]))
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "缺 2 根加加") {
			t.Error(h)
		}
		e.char.Gold = 4150
		if a, _ := w.kelMedicine(e); a.GoldBudget != 150 {
			t.Error("Jaja fare", a.GoldBudget)
		}
		e.inv[i] = nil
		e.char.Gold = 14100
		bag := *e.inv
		for _, id := range []int{1500, 1500, 1506} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if a, _ := w.kelMedicine(e); a.GoldBudget != 500 {
			t.Error("dose equivalents", a.GoldBudget)
		}
		for w.freeBagSlots(e) > 2 {
			if w.addItem(e.inv, w.newItem(g.Items[13064])) < 0 {
				t.Fatal("fill")
			}
		}
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "3 个背包空格") {
			t.Error(h)
		}
		*e.inv = bag
		w.placeOnFloor(e, 1000, 92, 99, 0)
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "缺 2 根加加") {
			t.Error(h)
		}
		w.placeOnFloor(e, 10103, 43, 43, 0)
		m.Level = 35
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13063])})
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "先取出") {
			t.Error(h)
		}
		e.char.Pool = ""
		m.Level = 30
		w.placeOnFloor(e, 4000, 94, 60, 0)
		if step, h := w.marefiaJourney(e); step != mmKelMedicine || !strings.Contains(h, "12 份") {
			t.Error(step, h)
		}
	})
	if t.Failed() {
		return
	}
	start := func(n int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: mmKelMedicine, GoldLimit: n, ConfirmGold: n > 0})
	}
	for _, v := range []int{0, 599, 601} {
		start(v)
		w.Do(func() {
			if w.players[id].assistTask != nil {
				t.Error("consent", v)
			}
		})
	}
	for _, s := range []struct{ cost, floor, item, n, cash int }{{600, 4005, 0, 0, 14100}, {600, 0, 1501, 12, 13500}, {0, 0, 0, 0, 13500}} {
		start(s.cost)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask == nil {
				t.Error("start", s, e.floor)
				return
			}
			runHuntTest(t, w, e, s.floor, s.item, s.n)
			if e.char.Gold != s.cash {
				t.Error("charge", s, e.char.Gold)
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
		if step, h := w.marefiaJourney(e); step != mmKelStock || e.floor != 4000 || w.countItem(e, 1501) != 12 || e.char.Gold != 13500 {
			t.Error(step, h, e.floor, e.char.Gold)
		}
	})
}

func TestMarefiaKelMedicineOptionalWalk(t *testing.T) {
	w, db, g := setup(t)
	c, _ := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 1000, 92, 99, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 30, 35
		w.healPets(e)
		w.publishPets(e)
		e.char.Gold = 14100
		for _, item := range []int{13061, 13063, 13063} {
			if w.addItem(e.inv, w.newItem(g.Items[item])) < 0 {
				t.Error("missing return ticket")
			}
		}
		w.itemsChanged(e)
		if step, h := w.marefiaJourney(e); step != mmKelMedicine || w.kelDoses(e) != 0 {
			t.Error("expected optional medicine", step, h)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: mmKelReturn})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("explicit walk blocked", w.playerTrainingBlock(e, w.importedAssistRoutes[mmKelReturn]))
			return
		}
		runHuntTest(t, w, e, 0, 0, 0)
		if e.floor != 10103 || e.char.Gold != 14100 || w.kelDoses(e) != 0 || w.countItem(e, 13061) != 1 || w.countItem(e, 13063) != 2 {
			t.Error("unexpected shopping", e.floor, e.char.Gold)
		}
	})
}
