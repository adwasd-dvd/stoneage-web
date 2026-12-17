package world

import (
	"strings"
	"testing"
)

func northDPlayer(t *testing.T, w *World, cl *fakeClient, id int, reload func()) {
	t.Helper()
	var gold int
	var pool string
	exChar(w, id, func(e *entity) {
		gold, pool = e.char.Gold, e.char.Pool
		if !strings.Contains(w.sotEntry(e).Reason, sotApproachTitle) {
			t.Error("no signup hint", w.sotEntry(e).Reason)
		}
	})
	buyNorthFare(t, w, cl, id, sotShop(12, 2000), 3)
	exChar(w, id, func(e *entity) {
		south35Walk(w, e, aiWaypoint{x: 65, y: 58})
		if !walkAbu(t, w, e, sotApproach) || e.floor != 1000 || e.x != 33 || e.y != 57 || w.hasItem(e, 2575) || e.char.Gold != gold-6000 {
			t.Error("free walk", e.floor, e.x, e.y)
		}
	})
	if t.Failed() {
		return
	}
	reload()
	buyNorthFare(t, w, cl, id, sotShop(1, 1000), 3)
	reload()
	var prize sotPrize
	exChar(w, id, func(e *entity) {
		if e.char.Gold != gold-12000 || e.floor != 1000 || e.char.Pool != pool {
			t.Error("prep", e.floor, e.char.Gold)
			return
		}
		south35Walk(w, e, aiWaypoint{x: 33, y: 57})
		prize = playD(t, w, e, true)
	})
	if t.Failed() || w.Panics() != 0 || prize.enemy == 0 {
		t.Fatal("D trip")
	}
	reload()
	exChar(w, id, func(e *entity) {
		checkDPrize(t, w, e, prize)
		if e.char.Gold != gold-12000 || e.char.Pool != pool || !w.hasItem(e, 2448) || !w.hasItem(e, 2415) || !w.hasItem(e, abuWater) || w.hasItem(e, 13061) || w.hasItem(e, 13062) {
			t.Error("D rewards", e.char.Gold, residentScriptItemCounts(e))
		}
	})
}

func checkNorthSignupGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	r := e.aiActor.resident
	gold, last := e.char.Gold, r.lastScript
	reject := func() {
		t.Helper()
		if a, v := w.residentSOT(e); a.ID == sotApproachQuest || v > 0 && a.ID == sotDSignup || w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: sotApproachQuest}) {
			t.Fatal("stale bid", a.ID)
		}
	}
	r.lastScript = ""
	reject()
	r.lastScript = last
	e.char.Gold = 99
	reject()
	e.char.Gold = gold
	slot := w.addItem(e.inv, w.newItem(w.game.Items[2575]))
	if slot < 0 {
		t.Fatal("stone")
	}
	reject()
	if w.sotApproachBlock(e) == "" || !w.hasItem(e, 2575) || e.char.Gold != gold {
		t.Fatal("held stone")
	}
	e.inv[slot] = nil
}
