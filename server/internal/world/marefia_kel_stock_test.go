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
			// Disconnect on this exact purchase boundary. Queuing a
			// second world command allows a real-time tick to buy the
			// next ticket before the logout checkpoint is written.
			if e.client != cl {
				t.Error("unexpected client at checkpoint")
				return
			}
			w.leave(e)
		})
		if t.Failed() {
			return
		}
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

func TestMMKelExistingTicket(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 4000, 66, 55, func(t *testing.T, w *World, e *entity, m *Pet) {
		loadSealLibrary(t, w, false)
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			e.aiActor.mmCareOnly = true
			m.Level, m.LimitLevel = 30, 35
			v := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
			v.Level, v.HP = MaxLevel, w.petMaxHP(v)
			e.pets.Pets[2], e.pets.Battle = v, 2
			e.char.Charm, e.char.Gold = 100, 70000
			w.healPets(e)
			ticket := w.newItem(g.Items[13061])
			e.inv[10] = ticket
			e.inv[11], e.inv[12] = w.newItem(g.Items[1501]), w.newItem(g.Items[1501])
			if q, ok := w.kelOrder(e); !ok || q.flight != ticket || q.slots() != 2 || q.cost() != 6000 || !q.needsJaja() {
				t.Errorf("solo outbound: ok=%v slots=%d cost=%d", ok, q.slots(), q.cost())
			}
			ticket.QuestReward = true
			if _, ok := w.kelOrder(e); ok {
				t.Error("selected reward")
			}
			e.inv[10] = nil
			for w.freeBagSlots(e) > 2 {
				if w.addItem(e.inv, w.newItem(g.Items[13064])) < 0 {
					t.Error("fill")
					return
				}
			}
			if w.mmTravelRation(e) {
				t.Error("healed without need")
			}
			hp, _ := w.maxHPMP(e)
			e.char.HP = hp * 80 / 100
			if !w.mmTravelRation(e) || w.kelDoses(e) != 1 || w.freeBagSlots(e) != 3 {
				t.Errorf("dose reserve %d, room %d", w.kelDoses(e), w.freeBagSlots(e))
			}
			if q, ok := w.kelOrder(e); !ok || q.slots() != 3 || q.cost() != 13500 {
				t.Errorf("full order %v slots=%d cost=%d", ok, q.slots(), q.cost())
			}
		})
	})
}
