package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTThiefEntry(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "sotgate", 100, 442, 127)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	cmd := proto.AssistTaskControl{ID: sotPrefix + "C-10", ConfirmItems: []int{2584}}
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(17)
		if task, _ := w.startAssistTask(e, cmd); task != nil {
			t.Error("accepted without stone")
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[2584]))
		w.itemsChanged(e)
		if w.sotThief() == nil {
			t.Error("missing gate")
			return
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: cmd.ID}); task != nil || e.floor != 100 {
			t.Error("unconfirmed entry")
			return
		}
		task, res := w.startAssistTask(e, cmd)
		if task == nil {
			t.Errorf("start %+v", res)
			return
		}
		w.advanceAssistTask(e, task)
		if e.floor != 11101 || e.x != 33 || e.y != 29 || countItem(e, 2584) != 1 || task.state != "running" {
			t.Errorf("wrong entry %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
		}
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	flushSaves(w)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 11101 || e.assistOffer == nil || e.assistOffer.Program != cmd.ID {
			t.Error("lost gate checkpoint")
			return
		}
		w.resumeAssistCheckpoint(e)
		task := e.assistTask
		if task == nil {
			t.Error("no resume")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		for i := 0; i < 1500 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
		}
		if task.state != "done" || countItem(e, 2585) != 1 || countItem(e, 2584) != 0 || e.floor != 11104 {
			t.Errorf("resume at %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
			return
		}
		if again, _ := w.startAssistTask(e, cmd); again != nil || countItem(e, 2585) != 1 {
			t.Error("replayed old station")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestSOTThiefWrongPosition(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "sotaway", 100, 441, 127)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.setEventDone(17)
		w.addItem(e.inv, w.newItem(g.Items[2584]))
		w.itemsChanged(e)
		task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "C-10", ConfirmItems: []int{2584}})
		if task != nil || e.floor != 100 || countItem(e, 2584) != 1 {
			t.Error("out-of-position gate accepted")
		}
	})
}
