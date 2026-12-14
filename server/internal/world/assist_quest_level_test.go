package world

import (
	"sa/server/internal/proto"
	"testing"
	"time"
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
			t.Fatal("started without consent")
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
		if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != 10204 || e.y > 7 || e.char.Level != 29 || e.eventNow(4) || e.eventDone(4) || e.window != nil {
			t.Fatalf("expected stop before interaction at %d %d,%d", e.floor, e.x, e.y)
		}
	})
}
