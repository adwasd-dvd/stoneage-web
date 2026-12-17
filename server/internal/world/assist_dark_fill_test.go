package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestDarkFeatherFill(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "dark-fill", 2000, 91, 90)
	c.Level, c.Points, c.Gold = 80, 0, 100000
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 0
		e.setEventDone(4)
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
	})
	var original *playerAssistTask
	tick := func(limit int) {
		w.Do(func() {
			clock, now := w.now, w.now()
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			e := w.players[id]
			for range limit {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
				if e.floor == 5000 {
					break
				}
			}
		})
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: darkChainID, Action: "start"})
	tick(5)
	exChar(w, id, func(e *entity) {
		original = e.assistTask
		if original == nil {
			t.Error("chain did not start")
			return
		}
		if original.gap == nil || original.gap.Item.Name != fordeFeather || original.gapView.fillGold != 7500 || !slices.Equal(original.gapView.fillItems, []int{13045}) || e.char.Gold != 100000 {
			t.Errorf("offer %s %+v", original.detail, original.gapView)
		}
		p := w.assistHelpPlan(e, original)
		if q := p.TravelQuote; q == nil || q.Source != "current-quote" || !q.Group || q.ItemID != 13045 || q.Destination != 5000 || q.UnitGold != p.FillGold {
			t.Errorf("missing current Ford offer %+v", q)
		}
		if p.QuestKnowledge == nil || p.FillGold != 7500 || !slices.Contains(p.Options, "fill") {
			t.Errorf("missing help context: %v %v", p.Options, p.Item)
		}
		for _, item := range []int{0, fishingFreight.cargo, 1528, 2609, 2704} {
			slot := -1
			if item == 0 {
				e.party = &party{slots: [partyMax]*entity{e}}
			} else {
				slot = w.addItem(e.inv, w.newItem(g.Items[item]))
			}
			if w.rebirthFillAllowed(e, original) || slices.Contains(w.assistHelpPlan(e, original).Options, "fill") {
				t.Errorf("stale offer %d", item)
			}
			if slot >= 0 {
				e.inv[slot] = nil
			}
			e.party = nil
		}
		for _, item := range []int{13045, 13065} {
			slot := w.addItem(e.inv, w.newItem(g.Items[item]))
			if step, ok := w.playerRebirthTravel(e); !ok || step.Lack != nil || step.Blocked != "" {
				t.Errorf("held %d: %+v", item, step)
			}
			e.inv[slot] = nil
		}
	})
	if t.Failed() {
		return
	}
	cmd := proto.AssistTaskControl{ID: darkChainID, Action: "fill", FillGold: 7499, FillItems: []int{13045}}
	w.AssistTaskControl(id, cmd)
	exChar(w, id, func(e *entity) {
		if e.assistTask != original || original.state != "paused" || e.char.Gold != 100000 {
			t.Error("accepted wrong price")
		}
	})
	cmd.FillGold = 7500
	w.AssistTaskControl(id, cmd)
	tick(600)
	exChar(w, id, func(e *entity) {
		if e.assistTask != original || original.state != "paused" || original.ticket == "" || e.floor != 2000 || e.char.Gold != 92500 || !w.hasItem(e, 13045) {
			t.Errorf("handback floor=%d gold=%d detail=%s", e.floor, e.char.Gold, original.detail)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: darkChainID, Action: "resume", ConfirmTicket: true})
	tick(3)
	exChar(w, id, func(e *entity) {
		if e.assistTask != original || e.floor != 5000 || e.char.Gold != 92500 || w.hasItem(e, 13045) {
			t.Errorf("flight %d %s", e.floor, original.detail)
		}
	})
}
