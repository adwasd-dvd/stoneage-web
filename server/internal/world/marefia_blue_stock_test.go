package world

import (
	"strings"
	"testing"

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
func TestResidentMarefiaBlueRecovery(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		e.aiActor.resident.intent.Goal = "pet"
		w.placeOnFloor(e, 30104, fordAnchor.x, fordAnchor.y, 0)
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
		e.char.Gold, e.char.Charm = 20000, 100
		for _, id := range []int{13065, 13066, 1501} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		e.setEventDone(4)
		e.setEventDone(69)
		m.Level, m.LimitLevel = 45, 45
		m.HP = w.petMaxHP(m)
		hp, mp := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp, mp
		if pet, leg := w.residentMarefiaLeg(e); pet != m || leg != mmBlueTicket {
			t.Error("invalid blue recovery setup", leg, w.blueTicket(e), w.sceneryPetAvailable(e, 0, 45), w.marefiaRouteReady(e, blueSceneryID, 3400, 21201))
			return
		}
		e.char.HP, e.char.MP = hp*60/100, mp*45/100
		before := e.inv.String()
		if w.prepareBlueDeparture(e, hp, mp) || e.inv.String() != before {
			t.Error("spent recovery supplies with no MP source")
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[1512]))
		for range 2 {
			if !w.prepareBlueDeparture(e, hp, mp) {
				t.Error("missed blue recovery", e.char.HP, e.char.MP)
				return
			}
		}
		pet, leg := w.residentMarefiaLeg(e)
		if pet != m || leg != mmBlueTicket || w.hasItem(e, 1501) || w.hasItem(e, 1512) ||
			w.countItem(e, 13065) != 1 || w.countItem(e, 13066) != 1 || decisionHP(e.char.HP, hp) < 75 || e.char.MP*2 < mp {
			t.Error("failed recovery or premature ticket use", leg, e.char.HP, e.char.MP)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("blue recovery panic")
	}
}

func TestMMBlueReturn(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableMMTrainingCampaign()
		e.aiActor.mmCareOnly = true
		w.placeOnFloor(e, fishingVillage, 65, 58, 0)
		e.char.Level, e.char.Gold, e.char.Charm = MaxLevel, 50000, 100
		e.setEventDone(4)
		e.setEventDone(69)
		m.Level, m.LimitLevel = 40, 45
		m.HP = w.petMaxHP(m)
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, id := range []int{13065, 13063, 1501, 1511} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		e.aiActor.mmCareOnly = false
		if w.mmBlueReturn(e, m) {
			t.Error("unbound")
		}
		e.aiActor.mmCareOnly = true
		e.char.Gold = 16000
		if w.mmBlueReturn(e, m) {
			t.Error("no travel reserve")
		}
		e.char.Gold = 50000
		for j := 0; j < 160 && e.floor == fishingVillage; j++ {
			e.stepTokens = StepBurst
			if !w.mmBlueReturn(e, m) {
				t.Error("transfer blocked", j, e.floor, e.x, e.y, e.char.Gold)
				return
			}
		}
		if e.floor != 3400 || e.char.Gold != 42500 || w.hasItem(e, 13046) || !w.hasItem(e, 13065) || !w.hasItem(e, 13063) {
			t.Error("wrong landing or payment", e.floor, e.char.Gold)
			return
		}
		if pet, leg := w.residentMarefiaLeg(e); pet != m || leg != mmBlueStock {
			t.Error("lost destination", leg)
		}
		w.placeOnFloor(e, fishingVillage, 65, 58, 0)
		if w.mmBlueReturn(e, m) || e.char.Gold != 42500 {
			t.Error("repeat purchase")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete transfer")
	}
}
