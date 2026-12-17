package world

import (
	"sa/server/internal/proto"
	"strings"
	"testing"
)

// The first fixture supplies the three jades and flute at the cave. After
// the native hand-in the same character starts the separate northern trip.
func northDragonHandIn(t *testing.T, w *World, e *entity) {
	t.Helper()
	w.placeOnFloor(e, 20807, 13, 35, 0)
	e.setEventNow(17)
	for _, id := range dragonInputs {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
	d := &dragonRewards[1]
	if isResident(e) {
		a, v := w.residentDragon(e)
		d = dragonChoice(a.ID)
		if v <= 0 || d == nil || !w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: a.ID}) {
			t.Error("dragon", a.ID, v)
			return
		}
	} else if !dragonStart(t, w, e, d) {
		return
	}
	runGemTest(t, w, e, 0)
	dragonEnd(t, w, e, d)
}
func playC(t *testing.T, w *World, e *entity) (prize sotPrize) {
	t.Helper()
	run := islandPlayerRunner(t, w, e)
	for i := 0; i <= 13; i++ {
		if b, n := sotProgress(e); b != 0 || n != i {
			t.Error("expected C", i, b, n)
			return
		}
		if i == 1 {
			gold := e.char.Gold
			cmd := proto.AssistTaskControl{ID: sotCReserveBuy}
			if task, _ := w.startAssistTask(e, cmd); task != nil {
				t.Error("unconfirmed")
				return
			}
			cmd.ConfirmGold, cmd.GoldLimit = true, 2000
			if !run(sotCReserveBuy) || w.countItem(e, 13061) != 1 || e.char.Gold != gold-2000 || !w.hasItem(e, 2575) {
				t.Error("C fare")
				return
			}
			if again, _ := w.startAssistTask(e, cmd); again != nil {
				t.Error("duplicate")
				return
			}
		}
		if i >= 2 && i <= 12 {
			if !run(sotCWalks[i]) {
				return
			}
			if i == 6 && !challengeIslandGuard(t, w, e) {
				return
			}
		}
		a := w.sotEntry(e)
		if i == 13 {
			if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
				t.Error("claim", res)
				return
			}
			w.advanceAssistTask(e, e.assistTask)
			if e.floor != 1000 || w.hasItem(e, 13061) || e.assistTask == nil {
				t.Error("C return", e.floor, a)
				return
			}
			return finishSOTPrize(t, w, e)
		}
		if !run(a.ID, a.MaterialIDs...) {
			return
		}
	}
	return
}
func checkNorthCPrize(t *testing.T, w *World, e *entity, p sotPrize) {
	t.Helper()
	if e.floor != 1000 || !e.eventDone(17) || w.hasItem(e, 2587) || w.countItem(e, p.item) != 1 || e.pets.Pets[p.slot] == nil || e.pets.Pets[p.slot].EnemyID != p.enemy || !w.hasItem(e, dragonRewards[1].item) {
		t.Error("C award", p, e.floor, residentScriptItemCounts(e))
	}
}

func TestNorthCReserveGuards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "creserve", 1000, 93, 101)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 2000
		e.setEventDone(17)
		w.addItem(e.inv, w.newItem(g.Items[2575]))
		cmd := proto.AssistTaskControl{ID: sotCReserveBuy, ConfirmGold: true, GoldLimit: 2000}
		wrong := cmd
		wrong.ID = sotStartPurchase
		if task, _ := w.startAssistTask(e, wrong); task != nil {
			t.Error("D payment on C")
			return
		}
		k := w.sotKnowledge(e, sotPrefix+"C-1")
		if k == nil || !strings.Contains(k.Next, "2000") || !strings.Contains(w.sotEntry(e).Purpose, "2000") {
			t.Error("missing quote", k)
		}
		for _, mode := range []string{"wrong village", "gold", "group", "stone"} {
			task, res := w.startAssistTask(e, cmd)
			if task == nil {
				t.Error(mode, res)
				return
			}
			shop := w.sotReturnOffer(e).shop
			old := shop.npc
			slot := -1
			switch mode {
			case "wrong village":
				cp := *old
				cp.Floor = 2000 // Village counters derive prices from their own village.
				shop.npc = &cp
			case "gold":
				e.char.Gold = 1999
			case "group":
				slot = w.addItem(e.inv, w.newItem(g.Items[13041]))
			case "stone":
				slot = w.addItem(e.inv, w.newItem(g.Items[2576]))
			}
			before := e.char.Gold
			w.advanceAssistTask(e, task)
			if task.state != "stopped" || e.char.Gold != before || w.hasItem(e, 13061) || !w.hasItem(e, 2575) {
				t.Error("stale quote", mode, task.state)
				return
			}
			e.char.Gold = 2000
			shop.npc = old
			if slot >= 0 {
				e.inv[slot] = nil
			}
		}
	})
}
