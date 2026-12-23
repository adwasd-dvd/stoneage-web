package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Enter through the normal fill controls, then change eligibility only
// after the temporary supply walk has started. No shop or warp is stubbed.
func TestGenouSupplyTakeover(t *testing.T) {
	for _, path := range []string{"single", "campaign", "paused", "help"} {
		for _, loss := range []string{"level", "rite", "progress", "eligible"} {
			t.Run(path+"/"+loss, func(t *testing.T) {
				w, db, g := setup(t)
				c := newChar(t, db, "genou-fill", fishingVillage, 91, 90)
				c.Level, c.Hometown, c.Elder, c.Gold = 70, 1, -1, 30000
				client := &fakeClient{}
				w.Enter(c, client)
				id := int(c.ID)
				key := playerQuestPrefix + "genou-cave"
				if path == "campaign" {
					key = caveCampaignID
				}
				var now time.Time
				var held *Item
				exChar(w, id, func(e *entity) {
					now = w.now()
					w.now = func() time.Time { return now }
					e.setEventDone(4)
					e.char.HP, e.char.MP = w.maxHPMP(e)
					e.inv = &inventory{}
					held = w.newItem(g.Items[13070])
					w.addItem(e.inv, held)
					w.itemsChanged(e)
				})
				entry := gapEntry(t, w, client, id, key)
				if entry.FillGold != 7500 || len(entry.FillItems) != 1 {
					t.Fatal("missing one-ticket order")
				}
				var parent *playerAssistTask
				if path == "paused" || path == "help" {
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: key})
					exChar(w, id, func(e *entity) {
						w.tickPlayerAssistTasks()
						parent = e.assistTask
						if parent == nil || parent.state != "paused" || parent.gap == nil {
							t.Error("expected paused parent")
							return
						}
						if path != "help" {
							return
						}
						p := w.assistHelpPlan(e, parent)
						if p.FillGold != entry.FillGold || !slices.Contains(p.Options, "fill") {
							t.Error("expected help to offer the missing ticket")
							return
						}
						e.clearEvent(4)
						stale := &assistHelpRequest{plan: p, choice: "fill"}
						if w.applyAssistHelp(e, parent, stale) || e.assistTask != parent {
							t.Error("stale help offer accepted")
							return
						}
						if blocked := w.assistHelpPlan(e, parent); blocked.FillGold != 0 || slices.Contains(blocked.Options, "fill") {
							t.Error("new help offer while ineligible")
							return
						}
						e.setEventDone(4)
						q := &assistHelpRequest{plan: w.assistHelpPlan(e, parent), choice: "fill"}
						if !w.applyAssistHelp(e, parent, q) {
							t.Error("eligible help order refused")
						}
					})
					if t.Failed() {
						return
					}
				}
				if path != "help" {
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", ID: key, FillGold: entry.FillGold, FillItems: entry.FillItems})
				}
				exChar(w, id, func(e *entity) {
					child := e.assistTask
					if child == nil || child.after == nil || child.after.resume != parent || child.care == nil || child.care.supply == nil || len(child.care.supply.lines) != 1 {
						t.Error("missing temporary order")
						return
					}
					shop := child.care.supply.lines[0].shop
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					if e.assistTask != child || e.char.Gold != 30000 {
						t.Error("missing pre-payment walk")
						return
					}
					switch loss {
					case "level":
						e.char.Level = 69
					case "rite":
						e.clearEvent(4)
					case "progress":
						e.setEventNow(41)
					}
					for i := 0; i < 400 && e.assistTask == child; i++ {
						now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.tickPlayerAssistTasks()
					}
					_, ticket := w.residentScriptNamedItem(e, genouPreflightTicket)
					if loss == "eligible" {
						active := e.assistTask
						if child.state != "done" || active == nil || active.start.ID != key || parent != nil && active != parent ||
							e.char.Gold != 22500 || ticket != held || w.residentQuestFeatherCount(e, genouPreflightTicket) != 2 {
							t.Errorf("eligible checkout state=%s gold=%d original=%t", child.state, e.char.Gold, ticket == held)
						}
						return
					}
					if loss == "progress" && !strings.Contains(child.detail, "进度已变化") || loss != "progress" && !genouGuardExplained(child.detail) {
						t.Error("missing checkout rejection reason")
					}
					if e.floor != shop.floor || !residentCounter(shop).reached(e.x, e.y) || child.state != "stopped" ||
						e.char.Gold != 30000 || ticket != held || w.residentQuestFeatherCount(e, genouPreflightTicket) != 1 {
						t.Errorf("checkout state=%s gold=%d original=%t", child.state, e.char.Gold, ticket == held)
					}
					if e.assistTask != parent || parent != nil && (parent.state != "paused" || parent.gap != nil || parent.gapView.fillGold != 0) {
						t.Error("stale quote or wrong parent after handback")
					}
				})
			})
		}
	}
}
