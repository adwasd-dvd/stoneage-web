package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

// Player checkpoints exercise explicit orders. The resident replay covers the
// intervening bridge, training and cap change without setting pet levels.
func TestMarefiaForestStock(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	reload := func() {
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
		w.placeOnFloor(e, 3000, 94, 97, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 40, 40
		w.healPets(e)
		w.publishPets(e)
		w.addItem(e.inv, w.newItem(g.Items[13065]))
		w.itemsChanged(e)
		e.char.Gold = 1999
		if step, h := w.marefiaJourney(e); step == mmKelStock || !strings.Contains(h, "余额不足") {
			t.Error(step, h)
		}
		e.char.Gold = 5875
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13063])})
		if a, _ := w.kelEntry(e); a.ID != "" {
			t.Error("stored")
		}
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "已寄放") {
			t.Error(h)
		}
		e.char.Pool = ""
		if step, h := w.marefiaJourney(e); step != mmKelStock || !strings.Contains(h, "森林洞窟") {
			t.Error(step, h)
		}
	})
	start := func(key string, n int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, ConfirmItems: fordTestItems(w, id, key), Action: "start", ConfirmGold: n > 0, GoldLimit: n})
	}
	// A legacy checkpoint for another 2000-coin order cannot authorize
	// today's forest ticket, even if an old client asks to resume directly.
	w.Do(func() {
		e := w.players[id]
		cp := w.newScriptCheckpoint(e, mmKelStock, "旧备票", 1)
		cp.Assist = &assistTaskResume{Command: proto.AssistTaskControl{Action: "start", ID: mmKelStock, ConfirmTicket: true, ConfirmGold: true, GoldLimit: 2000}}
		w.presentAssistCheckpoint(e, cp)
		if e.assistOffer != cp || cp.Assist.Command.ConfirmGold || cp.Assist.Command.ConfirmTicket || cp.Assist.Command.GoldLimit != 0 {
			t.Fatal("login retained purchase approval")
		}
		cp.Assist.Command.ConfirmGold, cp.Assist.Command.GoldLimit = true, 2000
		w.resumeAssistCheckpoint(e)
		if e.assistTask != nil || e.char.Gold != 5875 || e.assistOffer != cp {
			t.Fatal("old order reused or checkpoint lost")
		}
	})
	for _, n := range []int{0, 1999, 2001} {
		start(mmKelStock, n)
		w.Do(func() {
			if w.players[id].assistTask != nil {
				t.Error("consent", n)
			}
		})
	}
	if t.Failed() {
		return
	}
	buy := func(key string, n, cash int) {
		t.Helper()
		start(key, n)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask == nil {
				t.Error("start", key)
				return
			}
			runHuntTest(t, w, e, 0, 0, 0)
			if e.char.Gold != cash || w.countItem(e, 13063) != 1 || w.countItem(e, 13065) != 1 {
				t.Error("order", e.floor, e.char.Gold)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
		reload()
	}
	buy(mmKelStock, 2000, 3875)
	var i int
	var guard string
	w.Do(func() {
		e := w.players[id]
		if a, _ := w.kelEntry(e); a.ID != "" || e.floor != 3000 || w.countItem(e, 13063) != 1 {
			t.Error("repeat")
		}
		w.placeOnFloor(e, 21201, 60, 56, 0)
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 45, 50
		w.publishPets(e)
		i = w.airportFeatherSlot(e)
		if i < 0 {
			t.Error("missing Ford ticket")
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
		if step, h := w.marefiaJourney(e); step != mmFordSupply || !strings.Contains(h, "3875") {
			t.Error(step, h)
		}
	})
	buy(mmFordSupply, 3875, 0)
	w.Do(func() {
		e := w.players[id]
		if step, h := w.marefiaJourney(e); step != mmFordWalk || e.floor != 5000 || w.countItem(e, 1501) != 20 || w.countItem(e, 1512) != 1 || w.countItem(e, 13063) != 1 {
			t.Error("restock", step, h)
		}
	})
}

func TestMarefiaQinuiStock(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 5000, 45, 53, 0)
		w.Rules.EncounterRate = 0
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 45, 50
		w.healPets(e)
		w.publishPets(e)
		w.addItem(e.inv, w.newItem(g.Items[13063]))
		w.itemsChanged(e)
		e.char.Gold = 2000
		if a, q := w.mmFordSupplyEntry(e); a.GoldBudget != 1875 || q.feather != 0 || q.doses != 20 || q.energy != 1 {
			t.Error("medicine first", q)
		}
		e.char.Gold = 5874
		if a, q := w.mmFordSupplyEntry(e); a.GoldBudget != 3875 || q.feather != 1 || q.doses != 20 {
			t.Error("reserve pharmacy", q)
		}
		e.char.Gold = 5875
		if a, q := w.mmFordSupplyEntry(e); a.GoldBudget != 5875 || q.feather != 2 || q.doses != 20 || !strings.Contains(a.Purpose, qinuiStockAdvice) {
			t.Error("pair", q)
		}
		probe, bag := *e, *e.inv
		probe.inv = &bag
		for w.freeBagSlots(&probe) > 25 {
			w.addItem(&bag, w.newItem(g.Items[1247]))
		}
		if a, q := w.mmFordSupplyEntry(&probe); a.GoldBudget != 3875 || q.feather != 1 || q.doses != 20 {
			t.Error("slots", q)
		}
		probe, bag = *e, *e.inv
		probe.inv = &bag
		ticket := w.addItem(&bag, w.newItem(g.Items[13065]))
		if ticket < 0 {
			t.Error("ticket")
			return
		}
		bag[ticket].Merged = true
		if _, q := w.mmFordSupplyEntry(&probe); q.feather != 2 {
			t.Error("merged counted", q)
		}
		bag[ticket].Merged = false
		if a, q := w.mmFordSupplyEntry(&probe); a.GoldBudget != 3875 || q.feather != 1 {
			t.Error("one carried", q)
		}
		// The arriving player occupies 5000 (45,53). The ticket in hand
		// is for the return after training, not for immediate use.
		petCopy, pets := *m, *probe.pets
		petCopy.Level, petCopy.LimitLevel = 50, 55
		pets.Pets[0] = &petCopy
		probe.pets = &pets
		if a, q := w.mmFordSupplyEntry(&probe); a.GoldBudget != 1875 || q.feather != 0 || q.cap != 55 {
			t.Error("landing blocked its own pharmacy", q)
		}
		probe.floor = 20105
		probe.char.Pool = poolString([]*Item{w.newItem(g.Items[13065])})
		if _, h := w.fordHint(&probe, &petCopy); !strings.Contains(h, fordStoredAdvice) {
			t.Error("one carried, occupied destination", h)
		}
		bag[ticket].QuestReward = true
		if w.fordTicketGap(&probe) != 2 {
			t.Error("reward counted")
		}
		bag[ticket] = nil
		if _, h := w.fordHint(&probe, &petCopy); !strings.Contains(h, fordStoredAdvice) {
			t.Error("stored only", h)
		}
		probe.floor = e.floor
		bag[ticket] = w.newItem(g.Items[13065])
		probe.pets = e.pets
		probe.char.Pool = poolString([]*Item{w.newItem(g.Items[13065])})
		if a, q := w.mmFordSupplyEntry(&probe); a.GoldBudget != 1875 || q.feather != 0 || !q.stored {
			t.Error("one stored", q)
		}
	})
	if t.Failed() {
		return
	}
	for _, n := range []int{3875, 5875} {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmFordSupply, ConfirmItems: fordTestItems(w, id, mmFordSupply), Action: "start", ConfirmGold: true, GoldLimit: n})
		w.Do(func() {
			e := w.players[id]
			if n == 3875 {
				if e.assistTask != nil || e.char.Gold != 5875 {
					t.Error("stale price")
				}
				return
			}
			if e.assistTask == nil {
				t.Error("pair start")
				return
			}
			runHuntTest(t, w, e, 0, 13065, 2)
			if e.char.Gold != 1875 || w.countItem(e, 13065) != 2 {
				t.Error("pair charge", e.char.Gold)
			}
		})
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
		if a, q := w.mmFordSupplyEntry(e); a.GoldBudget != 1875 || q.feather != 0 || w.countItem(e, 13065) != 2 || w.countItem(e, 13063) != 1 {
			t.Error("repeat", q)
		}
	})
}
