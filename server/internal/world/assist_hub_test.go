package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestHekiseiHub(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "hub", 1000, 60, 60)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 90, 100000, -1, 1<<30
		e.inv = &inventory{}
		e.setEventDone(4)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
	})
	send := func(action, target, plan string) *proto.AssistPlanResult {
		cl.take()
		w.AssistPlan(id, proto.AssistPlanReq{Parts: []string{target}, Action: action, PlanID: plan})
		r, ok := find[*proto.AssistPlanResult](cl.take())
		if !ok || !slices.Equal(r.Parts, []string{target}) {
			t.Fatal("missing target")
		}
		return r
	}
	for _, floor := range []int{1000, 3000, 4000} {
		w.Do(func() {
			e := w.players[id]
			shop := w.playerFeatherOfferAt(e, floor, fishingVillage).shop
			if shop == nil {
				t.Errorf("missing local shop on %d", floor)
				return
			}
			w.placeOnFloor(e, floor, shop.x-1, shop.y, e.dir)
			e.char.Gold = 100000
			plan, _ := playerAssistPlan(hekiseiQuestID)
			step, ok := w.playerActivityStep(e, plan)
			if !ok || step.Lack == nil || step.Lack.Count != 2 {
				t.Errorf("missing return fare: %+v", step)
			}
			for _, target := range []string{caveCampaignID, hekiseiQuestID} {
				entry := proto.AssistScript{ID: target}
				w.describeEntryGaps(e, &entry)
				if w.needsCaveHub(e, target) || len(entry.FillItems) != 3 {
					t.Errorf("local fill should be preferred: %d %s %+v", floor, target, entry.FillItems)
				}
			}
			// The return ticket alone is affordable. The choice must explicitly
			// quote only this purchase; no quest supplies may be charged.
			e.char.Gold = 7500
		})
		preview := send("hub", hekiseiQuestID, "")
		if preview.Gap != "" || preview.Preview.GoldBudget != 7500 {
			t.Fatalf("village %d: %+v", floor, preview)
		}
		if r := send("confirm-hub", hekiseiQuestID, preview.Preview.ID); !r.Started {
			t.Fatalf("start: %+v", r)
		}
		w.Do(func() {
			e := w.players[id]
			for range 6 {
				w.tickPlayerAssistTasks()
			}
			if e.floor != fishingVillage || e.assistTask != nil || e.char.Gold != 0 {
				t.Errorf("purchase %d: floor %d active=%t gold %d", floor, e.floor, e.assistTask != nil, e.char.Gold)
			}
		})
	}
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 100, 200, 200, e.dir)
		e.char.Gold = 100000
		offer := w.playerFeatherOfferAt(e, 2000, 2000)
		w.addItem(e.inv, w.newItem(offer.good.def))
	})
	preRisk := send("hub", hekiseiQuestID, "")
	w.Do(func() { e := w.players[id]; w.addItem(e.inv, w.newItem(game.Items[2704])) })
	if r := send("confirm-hub", hekiseiQuestID, preRisk.Preview.ID); r.Started || r.Gap == "" || r.Preview.ID != preRisk.Preview.ID {
		t.Fatalf("unsafe flight: %+v", r)
	}
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.playerFeatherOfferAt(e, 2000, 2000).good.def))
	})
	for _, target := range []string{caveCampaignID, hekiseiQuestID} {
		entry := gapEntry(t, w, cl, id, target)
		if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "return_hub" }) {
			t.Errorf("missing hub: %+v", entry)
		}
	}
	pre := send("hub", caveCampaignID, "")
	if pre.Gap != "" || pre.Preview.ID == "" || pre.Preview.GoldBudget != 0 {
		t.Fatalf("held: %+v", pre)
	}
	if r := send("confirm-hub", hekiseiQuestID, pre.Preview.ID); r.Started || r.Gap == "" {
		t.Fatal("changed target accepted")
	}
	pre = send("hub", caveCampaignID, "")
	if r := send("confirm-hub", caveCampaignID, pre.Preview.ID); !r.Started {
		t.Fatalf("start: %+v", r)
	}
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 5 {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		_, item := w.playerHeldFeather(e, fishingVillage)
		if e.floor != fishingVillage || item != nil || e.assistTask != nil || e.char.Gold != 100000 {
			t.Errorf("arrival floor=%d item=%v task=%v gold=%d", e.floor, item, e.assistTask != nil, e.char.Gold)
		}
	})
}

func TestHekiseiHubFreeRoute(t *testing.T) {
	w, _, id, p, _ := gapPlayer(t, "hub-connector")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		e.setEventDone(4)
		e.setEventDone(42)
		w.placeOnFloor(e, 100, 114, 662, e.dir)
		if _, _, _, gap := w.assistHubPreview(e, hekiseiQuestID); gap == "" {
			t.Error("offered an absent route")
		}
		p.Contract.Requires.At = &activities.ContractPlace{Floor: 100, Anchor: activities.Point{114, 662}}
		p.Code = [][]string{{"walkpos", "113", "662"}, {"waitmap", "2000"}, {"end"}}
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
		pre, d, q, gap := w.assistHubPreview(e, hekiseiQuestID)
		if gap != "" || q.item != 0 || pre.GoldBudget != 0 || d.program != p {
			t.Errorf("free connector rejected: %s %+v", gap, pre)
		}
		w.addItem(e.inv, w.newItem(w.game.Items[1528]))
		if w.checkAssistHub(e, &playerAssistTraining{hub: &q}) {
			t.Error("luggage stopped walking")
		}
		if _, _, fresh, why := w.assistHubPreview(e, hekiseiQuestID); why != "" || fresh.item != 0 {
			t.Error("luggage hid free walk", why)
		}
		p.Contract.Consumes.Gold = 1
		if _, _, _, gap := w.assistHubPreview(e, hekiseiQuestID); gap == "" {
			t.Error("paid connector offered as free")
		}
	})
}

func TestShinkuHub(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "redhub", 1000, 60, 60)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 100, 100000, -1, 1<<30
		e.inv = &inventory{}
		for _, event := range []int{4, 42, 39} {
			e.setEventDone(event)
		}
		shop := w.playerFeatherOfferAt(e, 1000, fishingVillage).shop
		w.placeOnFloor(e, 1000, shop.x-1, shop.y, e.dir)
		if w.needsCaveHub(e, shinkuQuestID) || w.needsCaveHub(e, caveCampaignID) {
			t.Error("prefer local supplies")
		}
		w.placeOnFloor(e, 100, 200, 200, e.dir)
		e.setEventNow(40)
		for _, target := range []string{shinkuQuestID, caveCampaignID} {
			tr := &playerAssistTraining{hub: &assistHubQuote{target: target, leg: shinkuQuestID}}
			if !w.checkAssistHub(e, tr) {
				t.Error("free trip must stop after acceptance")
			}
		}
		e.clearEventNow(40)
		w.addItem(e.inv, w.newItem(w.playerFeatherOfferAt(e, 2000, 2000).good.def))
	})
	send := func(action, plan string) *proto.AssistPlanResult {
		cl.take()
		w.AssistPlan(id, proto.AssistPlanReq{Parts: []string{caveCampaignID}, Action: action, PlanID: plan})
		r, ok := find[*proto.AssistPlanResult](cl.take())
		if !ok {
			t.Fatal("missing response")
		}
		return r
	}
	targets := []string{shinkuQuestID, caveCampaignID}
	for _, target := range targets {
		entry := gapEntry(t, w, cl, id, target)
		if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "return_hub" && strings.Contains(g.Name, "深红") }) {
			t.Errorf("%s: %s %+v", target, entry.Reason, entry.Gaps)
		}
	}
	pre := send("hub", "")
	if pre.Gap != "" || pre.Preview.ID == "" || pre.Preview.GoldBudget != 0 {
		t.Fatalf("held: %+v", pre)
	}
	w.Do(func() { w.players[id].setEventDone(40) })
	if r := send("confirm-hub", pre.Preview.ID); r.Started || r.Gap == "" {
		t.Fatal("accepted stale target")
	}
	w.Do(func() { setFlag(&w.players[id].char.EndEvents, 40, false) })
	pre = send("hub", "")
	if r := send("confirm-hub", pre.Preview.ID); !r.Started {
		t.Fatalf("start: %+v", r)
	}
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 5 {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.floor != fishingVillage || e.assistTask != nil || e.char.Gold != 100000 {
			t.Errorf("arrival floor=%d gold=%d", e.floor, e.char.Gold)
		}
	})
	for _, target := range targets {
		entry := gapEntry(t, w, cl, id, target)
		if entry.FillGold != 23000 || len(entry.FillItems) != 3 {
			t.Errorf("%s: %s %d %+v", target, entry.Reason, entry.FillGold, entry.FillItems)
		}
	}
}

func TestHekiseiHubLastSlot(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "lastslot", 1000, 60, 60)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	for _, tc := range []struct {
		target              string
		acceptAfterPurchase bool
	}{
		{hekiseiQuestID, false}, {caveCampaignID, false}, {caveCampaignID, true},
	} {
		target := tc.target
		w.Do(func() {
			e := w.players[id]
			e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 90, 7500, -1, 1<<30
			e.inv = &inventory{}
			e.setEventDone(4)
			for _, p := range caveCampaignPlans[:3] {
				e.setEventDone(p.Event)
			}
			for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
				e.inv[i] = w.newItem(game.Items[1568])
			}
			shop := w.playerFeatherOfferAt(e, 1000, fishingVillage).shop
			w.placeOnFloor(e, 1000, shop.x-1, shop.y, e.dir)
			// Keep confirmation, purchase and the progress change in one
			// world call so the background tick cannot fly between them.
			req := proto.AssistPlanReq{Parts: []string{target}, Action: "hub"}
			var pre, confirmed proto.AssistPlanResult
			w.assistHubRequest(e, req, nil, &pre)
			if pre.Gap != "" || pre.Preview.GoldBudget != 7500 {
				t.Errorf("%s preview: %+v", target, pre)
				return
			}
			previous := e.pendingPlan
			e.pendingPlan = nil
			req.Action, req.PlanID = "confirm-hub", pre.Preview.ID
			w.assistHubRequest(e, req, previous, &confirmed)
			if !confirmed.Started {
				t.Errorf("%s: %s", target, confirmed.Gap)
				return
			}
			if tc.acceptAfterPurchase {
				w.tickPlayerAssistTasks()
				if _, item := w.playerHeldFeather(e, fishingVillage); item == nil || e.char.Gold != 0 {
					t.Error("expected paid ticket before flight")
					return
				}
				plan, _ := playerAssistPlan(hekiseiQuestID)
				e.setEventNow(plan.Event)
				w.tickPlayerAssistTasks()
				_, item := w.playerHeldFeather(e, fishingVillage)
				if e.floor != 1000 || item == nil || e.assistTask != nil || e.char.Gold != 0 {
					t.Error("progress changed: must stop and keep ticket")
				}
				return
			}
			for range 6 {
				w.tickPlayerAssistTasks()
			}
			_, ticket := w.playerHeldFeather(e, fishingVillage)
			if e.floor != fishingVillage || e.char.Gold != 0 || ticket != nil || w.freeBagSlots(e) != 1 || e.assistTask != nil {
				t.Errorf("%s floor=%d gold=%d ticket=%t free=%d", target, e.floor, e.char.Gold, ticket != nil, w.freeBagSlots(e))
			}
		})
	}
}

func TestGenouRuriHub(t *testing.T) {
	for _, p := range caveCampaignPlans[:2] {
		t.Run(p.ID, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "cave-hub", 5000, 44, 44)
			cl := &fakeClient{}
			w.Enter(c, cl)
			id := int(c.ID)
			single := playerQuestPrefix + p.ID
			targets := []string{single, caveCampaignID}
			w.Do(func() {
				e := w.players[id]
				e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 100, -1, 100000, 1<<30
				e.inv = &inventory{}
				if w.needsCaveHub(e, single) || w.needsCaveHub(e, caveCampaignID) {
					t.Error("return before adult rite")
				}
				e.setEventDone(4)
				for _, other := range caveCampaignPlans {
					if other.ID != p.ID {
						e.setEventDone(other.Event)
					}
				}
				w.placeOnFloor(e, 100, 200, 200, e.dir)
				if _, _, _, why := w.assistHubPreview(e, single); !strings.Contains(why, "2000") {
					t.Errorf("no manual fallback %q", why)
				}
				w.placeOnFloor(e, 5000, 44, 44, e.dir)
				w.addItem(e.inv, w.newItem(w.playerFeatherOfferAt(e, fishingVillage, fishingVillage).good.def))
			})
			for _, target := range targets {
				entry := gapEntry(t, w, cl, id, target)
				if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "return_hub" && strings.Contains(g.Name, p.Title) }) {
					t.Errorf("%s missing return: %s %+v", target, entry.Reason, entry.Gaps)
				}
			}
			w.Do(func() {
				e := w.players[id]
				shop := w.playerFeatherOfferAt(e, 1000, fishingVillage).shop
				w.placeOnFloor(e, 1000, shop.x-1, shop.y, e.dir)
				for _, target := range targets {
					entry := proto.AssistScript{ID: target}
					w.describeEntryGaps(e, &entry)
					if w.needsCaveHub(e, target) || len(entry.FillItems) == 0 {
						t.Errorf("%s expected local supplies: %+v", target, entry.Gaps)
					}
				}
				w.placeOnFloor(e, 5000, 44, 44, e.dir)
				req := proto.AssistPlanReq{Parts: []string{caveCampaignID}, Action: "hub"}
				var pre, stale, confirmed proto.AssistPlanResult
				w.assistHubRequest(e, req, nil, &pre)
				if pre.Gap != "" || pre.Preview.ID == "" || pre.Preview.GoldBudget != 0 {
					t.Errorf("return preview %s", pre.Gap)
					return
				}
				event := p.Event
				if p.RepeatTripAfter > 0 {
					event = p.RepeatTripAfter
				}
				e.setEventNow(event)
				req.Action, req.PlanID = "confirm-hub", pre.Preview.ID
				w.assistHubRequest(e, req, &pre.Preview, &stale)
				if stale.Started || stale.Gap == "" {
					t.Error("accepted stale return")
					return
				}
				e.clearEventNow(event)
				if p.RepeatTripAfter > 0 {
					e.setEventDone(event)
					if w.needsCaveHub(e, single) || w.needsCaveHub(e, caveCampaignID) {
						t.Error("restarted completed first trip")
					}
					setFlag(&e.char.EndEvents, event, false)
				}
				req.Action, req.PlanID = "hub", ""
				w.assistHubRequest(e, req, nil, &pre)
				req.Action, req.PlanID = "confirm-hub", pre.Preview.ID
				w.assistHubRequest(e, req, &pre.Preview, &confirmed)
				if !confirmed.Started {
					t.Errorf("return rejected %s", confirmed.Gap)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for range 5 {
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
				}
				if e.floor != fishingVillage || e.assistTask != nil || e.char.Gold != 100000 {
					t.Errorf("return floor %d gold %d", e.floor, e.char.Gold)
				}
			})
			for _, target := range targets {
				entry := gapEntry(t, w, cl, id, target)
				count := 1
				if p.RepeatTripAfter > 0 {
					count = 2
				}
				w.Do(func() {
					for _, item := range entry.FillItems {
						if !playerFeatherFits(w.players[id], w.game.Items[item], p.StartFeather) {
							t.Errorf("wrong ticket %d", item)
						}
					}
				})
				if entry.FillGold <= 0 || len(entry.FillItems) != count {
					t.Errorf("%s missing village quote: %s %+v", target, entry.Reason, entry.Gaps)
				}
			}
		})
	}
}

// A confirmed return can be overtaken by another arrival before the next
// assist tick. It must end without charging or starting the next quest.
func TestFishingHubArrivalBeforeTravel(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "hubarrival", 5000, 45, 41)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.Gold, e.char.HP = 100, 7500, -1
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		for _, arrival := range []struct{ floor, x, y int }{
			{fishingVillage, 64, 58}, {fishingVillage, 50, 49}, {fishingElderHouse, 20, 16},
		} {
			for _, target := range []string{caveCampaignID, shinzoGrandma} {
				e.inv = &inventory{}
				if target == shinzoGrandma {
					w.placeOnFloor(e, 5000, 45, 41, e.dir)
					w.addItem(e.inv, w.newItem(w.playerFeatherOfferAt(e, fishingVillage, fishingVillage).good.def))
				} else {
					shop := w.playerFeatherOfferAt(e, 1000, fishingVillage).shop
					w.placeOnFloor(e, 1000, shop.x-1, shop.y, e.dir)
				}
				req := proto.AssistPlanReq{Action: "hub", Parts: []string{target}}
				var quote, start proto.AssistPlanResult
				w.assistHubRequest(e, req, nil, &quote)
				if quote.Gap != "" || quote.Preview.ID == "" || target == caveCampaignID && quote.Preview.GoldBudget != 7500 || target == shinzoGrandma && quote.Preview.Ticket == "" {
					t.Errorf("%s missing return quote: %s", target, quote.Gap)
					return
				}
				req.Action, req.PlanID = "confirm-hub", quote.Preview.ID
				w.assistHubRequest(e, req, e.pendingPlan, &start)
				if !start.Started || e.assistTask == nil {
					t.Errorf("%s start: %s", target, start.Gap)
					return
				}
				task := e.assistTask
				w.placeOnFloor(e, arrival.floor, arrival.x, arrival.y, e.dir)
				w.stepPlayerAssistTraining(e, task)
				_, ticket := w.playerHeldFeather(e, fishingVillage)
				if task.state != "done" || e.assistTask != nil || e.floor != arrival.floor || e.x != arrival.x || e.y != arrival.y ||
					e.char.Gold != 7500 || (ticket != nil) != (target == shinzoGrandma) || !e.eventNow(70) || e.eventDone(70) {
					t.Errorf("%s arrival %+v state=%s gold=%d ticket=%t", target, arrival, task.state, e.char.Gold, ticket != nil)
				}
				if !w.playerAtCaveDeparture(e) || w.needsAssistHub(e, target) || w.caveHubEligible(e, caveCampaignID, hekiseiQuestID) {
					t.Errorf("%s did not recognize hub at %+v", target, arrival)
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
