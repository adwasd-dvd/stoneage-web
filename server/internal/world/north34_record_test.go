package world

import (
	"testing"
	"time"

	"sa/server/internal/store"
)

// Manuscript 34 returns to the record point after mining. At the fishing
// village the shop exit leads straight to the start of the Meng route.
func TestNorth34Record(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	account, err := db.CreateAccount(t.Context(), "northrecord", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(t.Context(), store.Character{AccountID: account.ID, Name: "northrecord", Sprite: 100000, Level: 1, Hometown: 1, Floor: 2009, X: 16, Y: 34})
	if err != nil {
		t.Fatal(err)
	}
	id, cl := int(c.ID), &fakeClient{}
	w.Enter(c, cl)
	reload := func() {
		t.Helper()
		<-w.Leave(id, cl)
		if !w.Flush(8*time.Second) || w.Panics() != 0 {
			t.Fatal("persistence")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	var clerk int
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		e.dir = 5
		var pool []*Item
		for _, n := range []int{13066, 13061, 13062, 13072, 13070} {
			pool = append(pool, w.newItem(g.Items[n]))
		}
		e.char.Pool = poolString(pool)
		for _, n := range w.floors[2009] {
			if n.npc != nil && n.npc.Function == "PoolItemShop" && n.x == 17 && n.y == 34 && !n.hidden() {
				clerk = n.id
				break
			}
		}
	})
	if clerk == 0 {
		t.Fatal("counter")
	}
	drawAfterFirstDeposit(t, w, cl, id, clerk, 13061)
	var slot int
	exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, 1000) })
	if slot < 0 {
		t.Fatal("Samugir ticket")
	}
	w.ItemUse(id, slot, 0)
	exChar(w, id, func(e *entity) {
		if e.floor != 1000 || !mineStart(t, w, e) {
			t.Error("mine start")
			return
		}
		if runGemTest(t, w, e, 0) != 1 {
			t.Error("rock")
		}
		mineEnd(t, w, e)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("mine")
	}
	w.ReturnHome(id)
	reload()
	exChar(w, id, func(e *entity) {
		if e.floor != 2006 {
			t.Errorf("record %d", e.floor)
			return
		}
		south35Walk(w, e, fishingCircuit.leaveHome[0])
		if e.floor == 2000 {
			south35Walk(w, e, aiWaypoint{x: 73, y: 103, exitFloor: 2009})
		}
		if e.floor == 2009 {
			south35Walk(w, e, aiWaypoint{x: 16, y: 34})
		}
		if e.floor != 2009 || e.x != 16 || e.y != 34 {
			t.Errorf("counter %d %d,%d", e.floor, e.x, e.y)
		}
		e.dir = 5
	})
	cl.take()
	drawAfterFirstDeposit(t, w, cl, id, clerk, 13062, 13072, 13070)
	reload()
	exChar(w, id, func(e *entity) {
		south35Walk(w, e, aiWaypoint{x: 10, y: 26, exitFloor: 2000})
		if e.floor != 2000 || w.mengEntry(e).GoldBudget != 0 || !mengStart(t, w, e) {
			t.Errorf("meng start %d %d,%d", e.floor, e.x, e.y)
			return
		}
		if runGemTest(t, w, e, 0) != 2 {
			t.Error("guards")
		}
	})
	reload()
	exChar(w, id, func(e *entity) { checkNorth34End(t, w, e, 49000) })
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func checkNorth34End(t *testing.T, w *World, e *entity, gold int) {
	t.Helper()
	mengEndGold(t, w, e, gold)
	pool := parsePool(e.char.Pool)
	if len(pool) != 1 || pool[0].ID != 13066 || w.hasItem(e, 13061) || w.hasItem(e, 13072) || w.countItem(e, 2474) != 1 || w.countItem(e, 2477) != 1 {
		t.Errorf("post-Meng tickets or mining rewards %v pool=%d", residentScriptItemCounts(e), len(pool))
	}
}
