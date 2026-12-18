package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func fordTestItems(w *World, id int, key string) []int {
	if key != mmFordSupply {
		return nil
	}
	var items []int
	w.Do(func() { a, _ := w.mmFordSupplyEntry(w.players[id]); items = a.MaterialIDs })
	return items
}

func TestMarefiaFordSupply(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	const cost = 2000 + campDoses*75
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 5000, 45, 53, 0)
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 25, 25
		w.publishPets(e)
		w.healPets(e)
		e.char.Gold = cost + 999
		if a, _ := w.mmFordSupplyEntry(e); a.ID != "" {
			t.Error("spent fare", a)
		}
		e.char.Gold++
		m.TempNo = transPetRebl2
		if a, _ := w.mmFordSupplyEntry(e); a.ID != "" {
			t.Error("wrong generation")
		}
		m.TempNo = transPetRebel
		owner := m.Owner
		m.Owner++
		if a, _ := w.mmFordSupplyEntry(e); a.ID != "" {
			t.Error("foreign pet")
		}
		m.Owner = owner
		if step, hint := w.marefiaJourney(e); step != mmFordSupply || !strings.Contains(hint, "2900") {
			t.Error("order", step, hint, w.gemDoses(e), w.hasItem(e, 19624), e.eventDone(70), m.EnemyID, w.mmFordGoods(1501).shop != nil, w.mmFordGoods(13065).shop != nil)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistCatalog(id)
	cat, ok := findLast[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("catalog")
	}
	found := false
	for _, h := range cat.Handoffs {
		if h.Group == "marefia" && h.Script == mmFordSupply {
			found = true
		}
	}
	if !found {
		t.Fatal("handoff")
	}
	// Replacing five doses with one energy medicine keeps the total at 2900.
	for _, stale := range [][]int{nil, {13065, 1512, 1501, 1501, 1501, 1501, 1501, 1501, 1501}} {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmFordSupply, Action: "start", ConfirmGold: true, GoldLimit: cost, ConfirmItems: stale})
		w.Do(func() {
			if e := w.players[id]; e.assistTask != nil || e.char.Gold != cost+1000 {
				t.Fatal("accepted missing or stale shopping list")
			}
		})
	}
	start := func(confirm bool, cash int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmFordSupply, ConfirmItems: fordTestItems(w, id, mmFordSupply), Action: "start", ConfirmGold: confirm, GoldLimit: cash})
	}
	for _, n := range []int{0, cost - 1, cost + 1} {
		start(n > 0, n)
		w.Do(func() {
			if e := w.players[id]; e.assistTask != nil || e.char.Gold != cost+1000 {
				t.Error("unconfirmed purchase")
			}
		})
	}
	start(true, cost)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("first start")
			return
		}
		runHuntTest(t, w, e, 5001, 0, 0)
		e.window = &npcWindow{}
		w.stepPlayerAssistTask(e, e.assistTask)
		if e.assistTask == nil || e.assistTask.state != "paused" || e.char.Gold != 3900 || w.hasItem(e, 13065) {
			t.Error("did not pause during interaction")
			return
		}
		e.window = nil
		w.tickPlayerAssistTasks()
		runHuntTest(t, w, e, 0, 13065, 1)
		if e.floor != 5001 || e.char.Gold != 1900 || w.countItem(e, 13065) != 1 {
			t.Error("feather receipt", e.floor, e.char.Gold)
		}
	})
	if t.Failed() {
		return
	}
	reload := func() {
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	reload()
	w.Do(func() {
		e := w.players[id]
		if a, _ := w.mmFordSupplyEntry(e); a.GoldBudget != 900 || e.char.Gold != 1900 || w.countItem(e, 13065) != 1 || e.assistTask != nil {
			t.Error("resume", a, e.floor, e.char.Gold)
		}
	})
	start(true, 900)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("second start")
			return
		}
		runGemTest(t, w, e, 0)
	})
	if t.Failed() {
		return
	}
	reload()
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); step != flightStop || e.floor != 5000 || e.char.Gold != 1000 || w.countItem(e, 13065) != 1 || w.countItem(e, 1501) != campDoses {
			t.Error("receipt", step, hint, e.floor, e.char.Gold, w.countItem(e, 1501))
		}
	})
}
