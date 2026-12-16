package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestPlayerCaveCampaignCompletesNativeSubflows(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "elemental-campaign", 2000, 91, 90)
	c.Hometown, c.Elder = 1, -1
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		// Leave ordinary travel free of incidental wild loot.
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(61, 13))
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP = -1, 100
		e.setEventDone(4)
		for _, floor := range []int{1400, 1400, 3400, 3400, 3400, 5106, 3300, 30502, 5000} {
			for _, item := range game.Items {
				if playerFeatherFits(e, item, floor) {
					w.addItem(e.inv, w.newItem(item))
					break
				}
			}
			if _, item := w.playerHeldFeather(e, floor); item == nil {
				t.Errorf("missing native feather for map %d", floor)
			}
		}
		phoenix := w.residentActivityNPC(activities.Route{Floor: 20309, Action: "exchange",
			Mobile: true, NPC: "giiru/event/sink/sink01"})
		if phoenix == nil {
			t.Error("missing native phoenix")
			return
		}
		w.exMoveNpc(phoenix, 20309, 46, 45)
	})
	if t.Failed() {
		return
	}
	campaignEntry := func() proto.AssistScript {
		w.AssistCatalog(id)
		catalog, ok := find[*proto.AssistCatalog](client.take())
		if ok {
			for _, entry := range catalog.Scripts {
				if entry.ID == caveCampaignID {
					return entry
				}
			}
		}
		t.Error("campaign missing from player catalogue")
		return proto.AssistScript{}
	}
	if entry := campaignEntry(); entry.Reason != "" || !entry.Native || entry.Ticket == "" || len(entry.Steps) != 4 {
		t.Fatalf("campaign catalogue entry: %+v", entry)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: caveCampaignID})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != 2000 ||
			w.residentQuestFeatherCount(e, "feather:1400") != 2 {
			t.Error("an unconfirmed campaign spent a feather")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: caveCampaignID, ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		e.char.HP = 1
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != 2000 ||
			w.residentQuestFeatherCount(e, "feather:1400") != 2 {
			t.Error("the campaign should pause for recovery before consuming a feather")
		}
		e.char.HP = -1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	play := func(stopEvent int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: caveCampaignID, ConfirmTicket: true})
		w.Do(func() {
			e := w.players[id]
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			var task *playerAssistTask
			for range 30000 {
				now = now.Add(time.Second)
				if e.assistTask == nil || e.assistTask.state != "running" || stopEvent != 0 && e.eventDone(stopEvent) {
					break
				}
				task = e.assistTask
				if fight := e.fight; fight != nil {
					for _, foe := range fight.b.F[battle.SideOffset:] {
						if foe.Alive() {
							fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
							w.tryResolve(fight.room)
							break
						}
					}
					continue
				}
				e.stepTokens = 2
				w.Rules.EncounterRate = 0
				if plan, ok := w.nextCaveCampaignPlan(e); ok && w.playerCaveCampaignStep(e, plan).Target.Action == "encounter" {
					w.Rules.EncounterRate = 0.000001
				}
				w.tickPlayerAssistTasks()
			}
			if stopEvent != 0 && e.eventDone(stopEvent) || stopEvent == 0 && task != nil && task.state == "done" {
				return
			}
			state, detail := "", ""
			if task != nil {
				state, detail = task.state, task.detail
			}
			t.Errorf("campaign stopped at %d (%d,%d), HP %d: %s %s; events %s/%s",
				e.floor, e.x, e.y, e.char.HP, state, detail, e.char.NowEvents, e.char.EndEvents)
		})
	}
	play(42)
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	if entry := campaignEntry(); entry.Reason != "" || !slices.Contains(entry.Steps, "玄黄洞窟（已完成）") {
		t.Fatalf("completed native step is not resumable: %+v", entry)
	}
	play(caveCampaignPlans[2].Event)
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	want := []string{"玄黄洞窟（已完成）", "琉璃洞窟（已完成）", "深红洞窟（已完成）", "碧青洞窟"}
	if entry := campaignEntry(); entry.Reason != "" || !slices.Equal(entry.Steps, want) {
		t.Fatalf("only the water cave should remain: %+v", entry)
	}
	play(0)
	w.Do(func() {
		e := w.players[id]
		for _, plan := range caveCampaignPlans {
			if !e.eventDone(plan.Event) || w.exBagEntries(e, plan.Reward.Item) != 1 {
				t.Errorf("missing native event or reward for %s", plan.ID)
			}
		}
	})
}
