package world

import (
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestMarefiaBlueStock(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 3300, 44, 68, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 40, 45
		w.healPets(e)
		w.publishPets(e)
		e.char.Gold = 5875
		w.addItem(e.inv, w.newItem(g.Items[13065]))
		for range 5 {
			w.addItem(e.inv, w.newItem(g.Items[1247]))
		}
		w.itemsChanged(e)
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13066])})
		if a, _ := w.blueEntry(e); a.ID != "" {
			t.Error("stored")
		}
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "已寄放") {
			t.Error("stored return hint", h)
		}
		e.char.Pool = ""
		if step, h := w.marefiaJourney(e); step != mmBlueStock || !strings.Contains(h, "13066") {
			t.Error(step, h)
		}
	})
	if t.Failed() {
		return
	}
	start := func(key string, n int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, ConfirmItems: fordTestItems(w, id, key), Action: "start", ConfirmGold: n > 0, GoldLimit: n})
	}
	for _, n := range []int{0, 1999, 2001} {
		start(mmBlueStock, n)
		w.Do(func() {
			if w.players[id].assistTask != nil {
				t.Error("consent", n)
			}
		})
	}
	for _, s := range []struct {
		key                            string
		amount, floor, item, qty, cash int
	}{
		{mmBlueStock, 2000, 200, 0, 0, 5875},
		{mmBlueStock, 2000, 0, 0, 0, 3875},
		{mmFordSupply, 3875, 0, 13065, 1, 1875},
		{mmFordSupply, 1875, 0, 1512, 1, 1500},
		{mmFordSupply, 1500, 0, 1501, 20, 0},
		{mmFordSupply, 0, 0, 0, 0, 0},
	} {
		if s.amount == 3875 {
			var i int
			var guard string
			w.Do(func() {
				e := w.players[id]
				i = w.exactMarefiaFeather(e, 13065, "0 5000 45 53")
				if i < 0 || e.floor != 3400 || w.blueTicket(e) < 0 {
					t.Error("arrival")
					return
				}
				guard = e.inv[i].dropGuard()
			})
			if t.Failed() {
				return
			}
			w.CheckedItemUse(id, i, 0, guard)
			w.Do(func() {
				e := w.players[id]
				e.char.Pool = poolString([]*Item{w.newItem(g.Items[13065])})
				if a, q := w.mmFordSupplyEntry(e); q.feather != 0 || a.GoldBudget != 1875 || !strings.Contains(a.Purpose, fordStoredAdvice) {
					t.Error("stored spare", a.GoldBudget, q)
				}
				probe, bag := *e, *e.inv
				probe.inv = &bag
				for range campDoses {
					w.addItem(probe.inv, w.newItem(g.Items[1501]))
				}
				w.addItem(probe.inv, w.newItem(g.Items[1512]))
				if step, h := w.marefiaJourney(&probe); step != mmFordWalk || !strings.Contains(h, fordStoredAdvice) {
					t.Error("stored while skipping shopping", step, h)
				}
				e.char.Pool = ""
			})
		}
		start(s.key, s.amount)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask == nil {
				a, q := w.mmFordSupplyEntry(e)
				t.Error("start", s, e.floor, a.ID, q)
				return
			}
			runHuntTest(t, w, e, s.floor, s.item, s.qty)
			if e.char.Gold != s.cash || w.countItem(e, 1247) != 5 {
				t.Error("charge or sale", s, e.char.Gold)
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
		if step, h := w.marefiaJourney(e); step != mmFordWalk || e.floor != 5000 || w.countItem(e, 13066) != 1 || w.countItem(e, 13065) != 1 || w.countItem(e, 1501) != 20 || w.countItem(e, 1512) != 1 || e.char.Gold != 0 {
			t.Error(step, h, e.floor, e.char.Gold)
		}
	})
}

// Probe the old supplied departure without changing the live replay bag.
func checkBlueDeparture(t *testing.T, w *World, actor *entity, m *Pet) {
	t.Helper()
	copyActor, bag := *actor, *actor.inv
	e := &copyActor
	e.inv = &bag
	slot := w.airportFeatherSlot(e)
	if slot < 0 {
		t.Fatal("no Ford ticket")
	}
	original := e.inv[slot]
	e.inv[slot] = w.newItem(w.game.Items[13065])
	if w.takeResidentMarefiaLeg(e, residentBid{trainee: m, marefiaLeg: mmBlueStock, marefiaCost: 2000, practiceFeather: original}) {
		t.Fatal("stale order")
	}
	if w.addItem(e.inv, w.newItem(w.game.Items[13066])) < 0 {
		t.Fatal("return probe")
	}
	// The replay may carry field remedies from earlier drops. Make the
	// no-remedy case explicit on the copy without freeing bag slots.
	for attempts := 0; attempts < len(bag); attempts++ {
		i := w.residentRecoverySlotFor(e, true, false, 1)
		if i < 0 {
			break
		}
		t.Log("departure probe replaced field remedy", e.inv[i].ID)
		e.inv[i] = w.newItem(w.game.Items[1247])
	}
	if _, leg := w.residentMarefiaLeg(e); leg != "" {
		t.Fatal("no room for medicine", leg)
	}
	hp := w.addItem(e.inv, w.newItem(w.game.Items[1500]))
	if hp < 0 {
		t.Fatal("HP probe")
	}
	if _, leg := w.residentMarefiaLeg(e); leg != mmFordTicket {
		t.Fatal("existing half-dose departure", leg)
	}
	e.inv[hp] = w.newItem(w.game.Items[1501])
	if _, leg := w.residentMarefiaLeg(e); leg != mmFordTicket {
		t.Fatal("existing HP-only departure", leg)
	}
	// The half-dose case can fill the very last slot. Only on this
	// detached probe, replace a plain drop so the MP case still runs.
	if w.freeBagSlots(e) == 0 {
		for i, it := range e.inv[data.EquipSlots:] {
			if it != nil && it.ID == 1247 && !it.QuestReward {
				e.inv[i+data.EquipSlots] = nil
				break
			}
		}
	}
	if w.addItem(e.inv, w.newItem(w.game.Items[1512])) < 0 {
		t.Fatal("medicine probe")
	}
	if _, leg := w.residentMarefiaLeg(e); leg != mmFordTicket {
		t.Fatal("existing route", leg)
	}
	if w.takeResidentMarefiaLeg(e, residentBid{trainee: m, marefiaLeg: mmFordTicket, practiceFeather: original}) || e.floor != 3300 || !w.hasItem(e, 13065) {
		t.Fatal("spent replacement ticket")
	}
}
