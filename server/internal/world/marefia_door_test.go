package world

import (
	"strings"
	"testing"

	"sa/server/internal/activities"
)

func TestMarefiaDoorNativeGate(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "mm-door", 300, 117, 171)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		n := w.mmDoorKeeper()
		if n == nil {
			t.Error("native keeper missing")
			return
		}
		e.char.Level, e.char.Gold = 80, 500000
		if w.passMMDoor(e) {
			t.Error("without rite")
		}
		e.setEventDone(4)
		e.char.Level = 79
		w.face(e, n)
		w.talkNPC(e, n)
		if e.window == nil || e.window.buttons != BtnOK {
			t.Error("money -1 must only offer refusal")
			return
		}
		w.npcWindowReply(e.id, n.id, e.window.seq, BtnOK, "")
		for _, id := range []string{mmDoor, mmDoorFull} {
			p := &activities.Script{ID: id}
			if _, hint := w.script2StartBlock(e, residentTrainingDestination{program: p}, true); !strings.Contains(hint, "80") || w.residentScriptTripReady(e, p) {
				t.Errorf("%s failed to block before departure: %s", id, hint)
			}
		}
		if w.mmDoorBlock(e, mmQuarryFull) != "" || w.passMMDoor(e) {
			t.Error("wrong gate level")
		}
		e.char.Level = 80
		e.party = &party{}
		if w.passMMDoor(e) {
			t.Error("party")
		}
		e.party = nil
		orig := n.npc
		for _, change := range [][2]string{{"MONEY:-1", "MONEY:1"}, {mmDoorFree, "ALLFREE"}, {"300,120,171", "300,119,171"}} {
			def := *orig
			def.Arg = strings.Replace(def.Arg, change[0], change[1], 1)
			n.npc = &def
			if w.mmDoorBlock(e, mmDoor) == "" || w.passMMDoor(e) {
				t.Error("changed gate", change)
			}
			n.npc = orig
		}
		if e.window != nil || e.x != 117 || !w.passMMDoor(e) || e.floor != 300 || e.x != 120 || e.y != 171 || e.char.Gold != 500000 {
			t.Errorf("native warp %d (%d,%d) money %d", e.floor, e.x, e.y, e.char.Gold)
		}
		e.char.Level = 65
		if w.mmDoorBlock(e, mmDoor) != "" || !w.passMMDoor(e) || e.window != nil {
			t.Error("landing must resume without second challenge")
		}
	})
}

func TestRebirthTravelWesternGate(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "west-gate", 300, 117, 171)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 80
		step, ok := w.rebirthTravel(e, true)
		if !ok || step.Blocked == "" {
			t.Error("gate accepted without adulthood")
		}
		e.setEventDone(4)
		step, ok = w.rebirthTravel(e, true)
		if !ok || step.Target.Action != "gate" || step.Target.At != (activities.Point{118, 171}) || step.Blocked != "" || !w.passMMDoor(e) {
			t.Errorf("missing western checkpoint: %+v", step)
			return
		}
		step, ok = w.rebirthTravel(e, true)
		if !ok || step.Target.To != 30701 || step.Blocked != "" {
			t.Errorf("route did not resume at the landing: %+v", step)
		}
	})
}

func TestMilestoneGuide(t *testing.T) {
	hints := rebirthTopic("140级以后怎么走")
	if len(hints) != 4 || !strings.Contains(hints[0].Text, "15 格") || !strings.Contains(hints[3].Text, "1 级") || !strings.Contains(hints[2].Text, "祖母") {
		t.Errorf("missing milestones: %+v", hints)
	}
}
