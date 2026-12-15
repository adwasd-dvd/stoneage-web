package world

import (
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestScript2RejectsUnsafeGateArguments(t *testing.T) {
	base := "WARP:30301,23,37|FREE:LV>64&ENDEV=4|FreeMsg:进入"
	gates := []string{"守门人：LV>64&ENDEV=4"}
	if !script2FreeGate(base+"|MONEY:-1|PayMsg:无法进入", gates) || script2FreeGate(base, nil) {
		t.Fatal("free conditional gate must preserve its contract")
	}
	for _, suffix := range []string{"PayMsg:300", "MONEY:300", "MONEY:0|PayMsg:0", "MONEY:-1|PayMsg:%8d", "NEWWARPMAN:1", "warp_msg:暗语", "NPCPOINT:0,0,0", "DelItem:123", "EvEnd:4", "PROFESSION:1", "DelPet:1", "AddGold:1", "TOXICATION:TRUE", "PartyMsg:DelGold"} {
		if script2FreeGate(base+"|"+suffix, gates) {
			t.Errorf("unsafe gate accepted: %s", suffix)
		}
	}
}

func TestScript2FreeGateUsesNativeWindow(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "free-gate", 300, 247, 223)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		loadStitchedPilot(t, w)
		d, ok := w.importedAssistRoutes["s2-03a8e47fb405-2"]
		if !ok || len(d.script.Steps) != 2 {
			t.Fatal("pilot gate segment not compiled")
		}
		step := d.script.Steps[1]
		gates := d.program.Requirements().Gates
		npc, arrival, ok := w.script2GateNPC(step, gates)
		if !ok || step.Action != activities.RouteGate || step.To != 30301 || arrival != (activities.Point{23, 37}) {
			t.Fatalf("unexpected gate: %+v", step)
		}
		from := activities.Point{247, 223}
		for _, test := range []struct {
			button, where []string
			ok            bool
		}{
			{[]string{"button", "左键"}, []string{"waitmap", "30301", "3"}, true},
			{[]string{"button", "右键"}, []string{"waitmap", "30301", "3"}, false},
			{[]string{"button", "左键"}, []string{"waitmap", "30302", "3"}, false},
			{[]string{"button", "左键"}, []string{"waitmap", "30301", "3", "失败"}, false},
			{[]string{"waitdlg", "?", "0", "3"}, []string{"waitmap", "30301", "3"}, false},
		} {
			code := [][]string{{"w", "0", "0", "北"}, {"delay", "1000"}, test.button, test.where}
			if _, _, _, ok := w.script2Gate(code, 300, from, gates); ok != test.ok {
				t.Fatalf("unexpected result for %v", code)
			}
		}
		e := w.players[int(c.ID)]
		e.char.Level = 65
		if w.script2GateReady(e, npc, step, gates) {
			t.Fatal("passed gate without event")
		}
		e.setEventDone(4)
		e.char.Level = 64
		if w.script2GateReady(e, npc, step, gates) {
			t.Fatal("passed gate below minimum level")
		}
		e.char.Level = 65
		if !w.script2GateReady(e, npc, step, gates) {
			t.Fatal("eligible player refused")
		}
		copyNPC := *npc
		w.floors[300][-12345] = &copyNPC
		if w.script2GateReady(e, npc, step, gates) {
			t.Fatal("ambiguous gate accepted")
		}
		delete(w.floors[300], -12345)
		gold := e.char.Gold
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: d.program.ID})
		if task == nil {
			t.Fatalf("start: %+v", result)
		}
		task.training.step = 1
		w.tickPlayerAssistTasks()
		if e.floor != 30301 || (activities.Point{e.x, e.y}) != arrival || e.char.Gold != gold || !e.eventDone(4) {
			t.Fatalf("gate failed: (%d,%d,%d), %+v", e.floor, e.x, e.y, task.result())
		}
	})
}
