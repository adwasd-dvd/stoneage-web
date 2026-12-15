package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPrepareHekisei(t *testing.T) {
	for _, goal := range []string{caveCampaignID, "quest:hekisei-cave"} {
		t.Run(goal, func(t *testing.T) { testPrepareHekisei(t, goal) })
	}
}

func testPrepareHekisei(t *testing.T, goal string) {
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
			for count := 0; count <= 2; count++ {
				if count > 0 {
					w.addItem(e.inv, w.newItem(g.Items[13046]))
				}
				var want []int
				gaps := 0
				if item == 0 {
					want = append(want, 13045)
					gaps++
				}
				if count < 2 {
					gaps++
					for range 2 - count {
						want = append(want, 13046)
					}
				}
				entry := proto.AssistScript{ID: goal}
				if goal == caveCampaignID {
					entry = w.playerCaveCampaignEntry(e)
				} else {
					plan, _ := playerAssistPlan(goal)
					w.describeAssistQuestStep(e, plan, &entry)
				}
				w.describeEntryGaps(e, &entry)
				if !slices.Equal(entry.FillItems, want) || len(entry.Gaps) != gaps || entry.FillGold != 7500*len(want) ||
					(entry.Reason == "") != (len(want) == 0) ||
					!strings.Contains(entry.Ticket, "3400） 2 张") || !strings.Contains(entry.Ticket, "5000） 1 张") {
					t.Errorf("%s feather %d count %d: %v gold=%d ticket=%s reason=%s", entry.ID, item, count, entry.FillItems, entry.FillGold, entry.Ticket, entry.Reason)
				}
			}
		}
		for _, missing := range []int{1, 3} {
			e.inv = &inventory{}
			if missing == 1 {
				w.addItem(e.inv, w.newItem(g.Items[13045]))
				w.addItem(e.inv, w.newItem(g.Items[13046]))
			}
			for w.freeBagSlots(e) > missing {
				w.addItem(e.inv, w.newItem(g.Items[2469]))
			}
			entry := proto.AssistScript{ID: goal}
			w.describeEntryGaps(e, &entry)
			if len(entry.FillItems) > 0 || !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool {
				return g.Kind == "bag" && g.Have == missing && g.Need == missing+1
			}) {
				t.Errorf("must reserve quest space before paying: %+v", entry)
			}
		}
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[13045]))
		w.addItem(e.inv, w.newItem(g.Items[13046]))
	})
	// One of each would strand the player on arrival. Even a direct start
	// with flight consent must not spend the only return feather.
	partial := gapEntry(t, w, cl, id, goal)
	if len(partial.Gaps) != 1 || partial.Gaps[0].Need != 2 || partial.Gaps[0].Have != 1 || !slices.Equal(partial.FillItems, []int{13046}) || partial.FillGold != 7500 {
		t.Fatalf("wrong partial order: %+v", partial)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: goal, Action: "start", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.floor != 2000 || w.countItem(e, 13046) != 1 || e.char.Gold != 100000 || e.assistTask != nil && e.assistTask.state != "paused" {
			t.Error("partial inventory allowed departure")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.Do(func() { w.players[id].inv = &inventory{} })
	entry := gapEntry(t, w, cl, id, goal)
	if len(entry.FillOrder) != 2 || !strings.Contains(entry.FillOrder[0], "巫女") {
		t.Fatalf("missing order: %+v", entry)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: goal, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold, ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		arrived := false
		for range 800 {
			if !arrived && e.floor == 3400 {
				arrived = true
				row := proto.AssistScript{ID: goal}
				if goal == caveCampaignID {
					row = w.playerCaveCampaignEntry(e)
				} else {
					plan, _ := playerAssistPlan(goal)
					w.describeAssistQuestStep(e, plan, &row)
				}
				w.describeEntryGaps(e, &row)
				if row.Reason != "" || !strings.Contains(row.Ticket, "3400） 1 张") || !w.hasItem(e, 13045) || w.countItem(e, 13046) != 1 {
					t.Errorf("arrival: %s %s", row.Ticket, row.Reason)
				}
			}
			if e.assistTask == nil || e.floor == 5000 {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.assistTask == nil || e.assistTask.caveCampaign != (goal == caveCampaignID) || !arrived || !e.eventNow(46) || e.floor != 5000 || w.hasItem(e, 13045) || w.countItem(e, 13046) != 1 || e.char.Gold != 77500 {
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
