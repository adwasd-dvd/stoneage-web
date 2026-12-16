package world

import (
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestHekiseiDepartureBagSlots(t *testing.T) {
	for _, floor := range []int{fishingVillage, 1000} {
		w, db, g := setup(t)
		c := newChar(t, db, "hekisei-slots", floor, 91, 90)
		w.Enter(c, &fakeClient{})
		w.Do(func() {
			e := w.players[int(c.ID)]
			e.char.Level, e.char.HP = 90, -1
			e.setEventDone(4)
			for _, p := range caveCampaignPlans[:3] {
				e.setEventDone(p.Event)
			}
			plan := caveCampaignPlans[3]
			for _, stack := range []bool{true, false} {
				e.inv = &inventory{}
				for _, id := range []int{13046, 13046, 13045} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				if stack && (!g.Items[13046].CanPile || !e.inv.mergePile(data.EquipSlots+1, data.EquipSlots, w.inventoryPileLimit(e))) {
					t.Error("cannot stack native group feathers")
					return
				}
				for w.freeBagSlots(e) > 1 {
					w.addItem(e.inv, w.newItem(g.Items[1568]))
				}
				step, ok := w.playerActivityStep(e, plan)
				entry := w.playerCaveCampaignEntry(e)
				if !ok || step.Target.To != 3400 || step.Phase != "accept" {
					t.Errorf("floor=%d unexpected step %+v", floor, step)
					return
				}
				if k := w.questKnowledgeFor(e, caveCampaignID); k.Caves.DepartureFreesSlot == stack || k.Caves.StackedDeparture != stack || (!stack && !strings.Contains(k.summary(), "腾出一格")) {
					t.Errorf("departure advice stack=%t %+v", stack, k.Caves)
				}
				if stack {
					single := proto.AssistScript{ID: "quest:hekisei-cave"}
					w.describeAssistQuestStep(e, plan, &single)
					w.describeEntryGaps(e, &single)
					w.describeEntryGaps(e, &entry)
					if !entry.StartAnyway || !single.StartAnyway || single.Reason != entry.Reason || !strings.Contains(entry.Reason, "叠") || step.Lack != nil {
						t.Errorf("floor=%d stacked feathers cannot free a slot: blocked=%q need=%d entry=%q", floor, step.Blocked, step.BagNeed, entry.Reason)
					}
					if floor == fishingVillage {
						ticket := e.inv[data.EquipSlots+2]
						e.inv[data.EquipSlots+2] = nil
						missing := w.playerCaveCampaignEntry(e)
						w.describeEntryGaps(e, &missing)
						if len(missing.FillItems) != 0 || !slices.ContainsFunc(missing.Gaps, func(g proto.AssistGap) bool { return g.Kind == "bag" && g.Need == 3 && g.Have == 2 }) {
							t.Errorf("missing ticket needs a slot in addition to the two quest slots: %+v", missing.Gaps)
						}
						e.inv[data.EquipSlots+2] = ticket
					}
					e.inv[data.ItemSlots-2] = nil
					step, ok = w.playerActivityStep(e, plan)
					entry = w.playerCaveCampaignEntry(e)
				}
				if !ok || step.Blocked != "" || entry.Reason != "" || step.Target.To != 3400 {
					t.Errorf("floor=%d stack=%v valid departure blocked: %q %q", floor, stack, step.Blocked, entry.Reason)
					return
				}
				task := &playerAssistTask{confirmCaveFeather: true, caveCampaign: true, plan: plan}
				w.usePlayerCaveDeparture(e, task, 3400)
				if e.floor != 3400 || w.freeBagSlots(e) != 2 || w.countItem(e, 13046) != 1 || w.countItem(e, 13045) != 1 {
					t.Errorf("stack=%v arrived at %d with %d slots", stack, e.floor, w.freeBagSlots(e))
					return
				}
				w.placeOnFloor(e, floor, 91, 90, 0)
			}
		})
	}
}

func TestHekiseiStackConfirmation(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "cave-consent", fishingVillage, 91, 90)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		plan := caveCampaignPlans[3]
		prepare := func(e *entity) {
			e.char.Level, e.char.HP = 90, -1
			e.setEventDone(4)
			for _, p := range caveCampaignPlans[:3] {
				e.setEventDone(p.Event)
			}
			e.inv = &inventory{}
			feather := w.newItem(g.Items[13046])
			feather.Pile = 2
			w.addItem(e.inv, feather)
			w.addItem(e.inv, w.newItem(g.Items[13045]))
			for w.freeBagSlots(e) > 1 {
				w.addItem(e.inv, w.newItem(g.Items[1568]))
			}
		}
		r := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 91, 90)
		prepare(r)
		if s, ok := w.nativeActivityStep(r, plan); !ok || s.BagNeed != 2 || s.Blocked == "" || s.Lack != nil {
			t.Errorf("resident did not wait for bag space: %+v", s)
		}
		r.inv[data.ItemSlots-2] = nil
		if s, ok := w.nativeActivityStep(r, plan); !ok || s.Blocked != "" || s.Target.To != 3400 {
			t.Errorf("resident did not recover: %+v", s)
		}
		w.placeOnFloor(r, 300, 100, 100, 0)
		prepare(r)
		r.inv[data.ItemSlots-2] = nil
		ready, ok := w.nativeActivityStep(r, plan)
		if !ok || ready.Blocked != "" || ready.Target.To != 3400 {
			t.Errorf("map 300 departure missing: %+v", ready)
			return
		}
		r.inv[data.EquipSlots].Pile = 1
		r.inv[data.ItemSlots-2] = w.newItem(g.Items[1568])
		if s, ok := w.nativeActivityStep(r, plan); !ok || s.Lack == nil || s.Lack.Need() != 2 || s.Blocked == "" {
			t.Errorf("did not reserve the last ticket: %+v", s)
		}
		if w.executeResidentActivity(r, plan, ready) || r.floor != 300 || w.countItem(r, 13046) != 1 {
			t.Error("stale departure consumed the last ticket")
		}
		e := w.players[int(c.ID)]
		// The free slot count stays the same, but flying no longer frees a slot.
		for _, id := range []string{caveCampaignID, "quest:hekisei-cave"} {
			prepare(e)
			const second = data.ItemSlots - 2
			e.inv[data.EquipSlots].Pile = 1
			e.inv[second] = w.newItem(g.Items[13046])
			task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: id, Action: "start", ConfirmTicket: true})
			if task == nil || task.state != "running" {
				t.Errorf("%s split tickets should allow departure: %+v", id, result)
				return
			}
			if !e.inv.mergePile(second, data.EquipSlots, w.inventoryPileLimit(e)) {
				t.Error("cannot restack tickets")
				return
			}
			e.inv[second] = w.newItem(g.Items[1568])
			w.stepPlayerAssistTask(e, task)
			if task.state != "paused" || e.floor != fishingVillage || w.countItem(e, 13046) != 2 || w.freeBagSlots(e) != 1 {
				t.Errorf("%s restacked tickets: %s floor=%d tickets=%d", id, task.state, e.floor, w.countItem(e, 13046))
				return
			}
			e.inv[second] = nil
			w.resumePlayerAssistTask(e, task, "整理背包后继续")
			w.stepPlayerAssistTask(e, task)
			if e.floor != 3400 || w.freeBagSlots(e) != 2 || w.countItem(e, 13046) != 1 || w.countItem(e, 13045) != 1 {
				t.Errorf("%s resumed departure: floor=%d slots=%d tickets=%d", id, e.floor, w.freeBagSlots(e), w.countItem(e, 13046))
			}
			w.cancelAssistTask(e, task)
			w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		}
		for _, id := range []string{caveCampaignID, "quest:hekisei-cave"} {
			prepare(e)
			e.inv[data.ItemSlots-2] = nil
			task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: id, Action: "start", StartAnyway: true, ConfirmTicket: true})
			if task == nil {
				t.Errorf("%s should start with two slots", id)
				return
			}
			e.inv[data.ItemSlots-2] = w.newItem(g.Items[1568])
			w.stepPlayerAssistTask(e, task)
			if task.state != "paused" || e.floor != fishingVillage || w.countItem(e, 13046) != 2 {
				t.Errorf("%s reused unrelated consent", id)
			}
			w.cancelAssistTask(e, task)
		}
		for _, id := range []string{caveCampaignID, "quest:hekisei-cave"} {
			for _, confirm := range []bool{false, true} {
				prepare(e)
				task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: id, Action: "start", StartAnyway: confirm, ConfirmTicket: true})
				if task != nil {
					w.stepPlayerAssistTask(e, task)
				}
				if !confirm {
					if e.floor != fishingVillage || w.countItem(e, 13046) != 2 || task != nil && task.state != "paused" {
						t.Errorf("%s flew without space confirmation: %+v", id, result)
					}
				} else if e.floor != 3400 || w.countItem(e, 13046) != 1 || w.freeBagSlots(e) != 1 {
					t.Errorf("%s confirmed flight stopped at %d: %+v", id, e.floor, result)
				}
				if confirm && task != nil && e.floor == 3400 {
					w.stepPlayerAssistTask(e, task)
					if task.state != "paused" || e.eventNow(46) || !strings.Contains(task.detail, "2 格") {
						t.Errorf("%s failed to pause before accepting: %s %s", id, task.state, task.detail)
					}
					e.inv[data.ItemSlots-2] = nil
					w.resumePlayerAssistTask(e, task, "整理背包后继续")
					w.stepPlayerAssistTask(e, task)
					if task.state != "running" || w.countItem(e, 13046) != 1 || w.countItem(e, 13045) != 1 {
						t.Errorf("%s failed to resume after making room: %s %s", id, task.state, task.detail)
					}
				}
				if e.assistTask != nil {
					w.cancelAssistTask(e, e.assistTask)
				}
				w.placeOnFloor(e, fishingVillage, 91, 90, 0)
			}
		}
	})
}
