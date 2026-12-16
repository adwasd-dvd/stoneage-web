package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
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
				if w.needsHekiseiHub(e, target) || len(entry.FillItems) != 3 {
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
		p.Contract.Consumes.Gold = 1
		if _, _, _, gap := w.assistHubPreview(e, hekiseiQuestID); gap == "" {
			t.Error("paid connector offered as free")
		}
	})
}
