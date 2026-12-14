package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPrepareHekisei(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "prep-cave", 2000, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		e.char.Gold = 100000
		e.char.HP = -1
		e.noenemy = 1 << 30
		e.setEventDone(4)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		for _, item := range []int{0, 13045, 13065} {
			e.inv = &inventory{}
			if item != 0 {
				w.addItem(e.inv, w.newItem(g.Items[item]))
			}
			for _, with := range []bool{false, true} {
				if with {
					w.addItem(e.inv, w.newItem(g.Items[13046]))
				}
				var want []int
				if item == 0 {
					want = append(want, 13045)
				}
				if !with {
					want = append(want, 13046)
				}
				entry := w.playerCaveCampaignEntry(e)
				w.describeEntryGaps(e, &entry)
				if !slices.Equal(entry.FillItems, want) || len(entry.Gaps) != len(want) || entry.FillGold != 7500*len(want) || (entry.Reason == "") != (len(want) == 0) {
					t.Errorf("feather %d second %v: %+v", item, with, entry)
				}
			}
		}
		e.inv = &inventory{}
	})
	entry := gapEntry(t, w, cl, id, caveCampaignID)
	if len(entry.FillOrder) != 2 || !strings.Contains(entry.FillOrder[0], "巫女") {
		t.Fatalf("missing order: %+v", entry)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: caveCampaignID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold, ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 800 {
			if e.assistTask == nil || e.floor == 3400 {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.assistTask == nil || !e.assistTask.caveCampaign || e.floor != 3400 || !w.hasItem(e, 13045) || w.hasItem(e, 13046) || e.char.Gold != 85000 {
			t.Errorf("after supply: floor %d gold %d group=%v/%v", e.floor, e.char.Gold, w.hasItem(e, 13045), w.hasItem(e, 13046))
			if e.assistTask != nil {
				t.Log(e.assistTask.state, e.assistTask.detail)
			}
			for _, msg := range cl.take() {
				if s, ok := msg.(*proto.AssistTaskStatus); ok {
					t.Log(s.State, s.Detail)
				}
			}
		}
	})
}

func TestPrepareTargetReverseRoute(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "prep-target", 5106, 16, 16)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() { loadStitchedPilot(t, w); w.players[id].char.Level = 90 })
	const goal = "s2-4345f718b24f"
	target := gapEntry(t, w, cl, id, goal)
	if !slices.ContainsFunc(target.Gaps, func(g proto.AssistGap) bool { return g.Kind == "start" }) {
		t.Fatalf("no preparation offered: %+v", target)
	}
	w.AssistPlan(id, proto.AssistPlanReq{Action: "prepare", Parts: []string{goal}})
	r, ok := find[*proto.AssistPlanResult](cl.take())
	if !ok || r.Started || r.Gap != "" || !slices.Equal(r.Parts, []string{"s2-4eb6388c38ef", goal}) {
		t.Fatalf("preview %+v", r)
	}
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("preview must not start")
		}
	})
	w.AssistPlan(id, proto.AssistPlanReq{Action: "confirm", Parts: r.Parts, PlanID: r.Preview.ID})
	if reply, ok := find[*proto.AssistPlanResult](cl.take()); !ok || !reply.Started {
		t.Fatalf("confirm %+v", reply)
	}
}
