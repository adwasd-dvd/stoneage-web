package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPlayerQuestLevelWalkOnly(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "questwalk", 100, 509, 592)
	c.Level = 29
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		w.players[id].char.Level = 29
	})
	w.AssistCatalog(id)
	offered := false
	for _, msg := range client.take() {
		if list, ok := msg.(*proto.AssistCatalog); ok {
			for _, row := range list.Scripts {
				if row.ID == "quest:adult-rite" {
					offered = row.StartAnyway && row.Reason != ""
					t.Log(row.Reason)
				}
			}
		}
	}
	if !offered {
		t.Fatal("no preview")
	}
	cmd := proto.AssistTaskControl{ID: "quest:adult-rite", Action: "start"}
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("started without consent")
		}
	})
	cmd.StartAnyway = true
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 2400 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != 10202 || abs(e.x-31) > 1 || abs(e.y-13) > 1 || e.char.Level != 29 || e.eventNow(4) || e.eventDone(4) || e.window != nil {
			t.Errorf("expected stop before interaction at %d %d,%d", e.floor, e.x, e.y)
		}
	})

	w.Do(func() {
		e := w.players[id]
		plan, _ := playerAssistPlan(cmd.ID)
		if w.questWalkPreview(e, plan).ready {
			t.Error("cannot offer a walk at the gate")
		}
		if questApproachOnly(&entity{aiActor: &aiActorProfile{}}, plan) {
			t.Error("resident offered human preview")
		}
		e.char.Level = 30
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 2400 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if !e.eventDone(4) || e.assistTask != nil || w.exBagEntries(e, 2418) != 1 {
			t.Error("eligible player did not resume and complete the rite")
		}
	})
}
