package world

import (
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func northIslandPlayer(t *testing.T, w *World, cl *fakeClient, id int, reload func()) {
	t.Helper()
	var gold int
	c := false
	var pool string
	exChar(w, id, func(e *entity) {
		gold, pool = e.char.Gold, e.char.Pool
		c = e.eventDone(17)
		if !strings.Contains(w.sotEntry(e).Reason, sotApproachTitle) {
			t.Error("no signup hint", w.sotEntry(e).Reason)
		}
	})
	cost := 0
	if !c {
		buyNorthFare(t, w, cl, id, sotShop(12, 2000), 3)
		cost = 6000
	}
	exChar(w, id, func(e *entity) {
		south35Walk(w, e, aiWaypoint{x: 65, y: 58})
		checkNorthNext(t, w, e, northTen, sotApproach)
		if !walkAbu(t, w, e, sotApproach) || e.floor != 1000 || e.x != 33 || e.y != 57 || w.hasItem(e, 2575) || e.char.Gold != gold-cost {
			t.Error("free walk", e.floor, e.x, e.y)
		}
	})
	if t.Failed() {
		return
	}
	reload()
	if !c {
		buyNorthFare(t, w, cl, id, sotShop(1, 1000), 3)
		cost += 6000
		reload()
	}
	var prize sotPrize
	exChar(w, id, func(e *entity) {
		if e.char.Gold != gold-cost || e.floor != 1000 || e.char.Pool != pool {
			t.Error("prep", e.floor, e.char.Gold)
			return
		}
		south35Walk(w, e, aiWaypoint{x: 33, y: 57})
		checkNorthCounter(t, w, e, map[bool]string{true: "C", false: "D"}[c])
		if c {
			prize = playC(t, w, e)
			cost += 2000
		} else {
			prize = playD(t, w, e, true)
		}
	})
	if t.Failed() || w.Panics() != 0 || prize.enemy == 0 {
		t.Fatal("island trip")
	}
	reload()
	exChar(w, id, func(e *entity) {
		if c {
			checkNorthCPrize(t, w, e, prize)
		} else {
			checkDPrize(t, w, e, prize)
		}
		if e.char.Gold != gold-cost || e.char.Pool != pool || !w.hasItem(e, 2448) || !w.hasItem(e, 2415) || !w.hasItem(e, abuWater) || w.hasItem(e, 13061) || w.hasItem(e, 13062) {
			t.Error("island rewards", e.char.Gold, residentScriptItemCounts(e))
		}
		w.placeOnFloor(e, 1000, 33, 57, 0)
		checkNorthCounter(t, w, e, map[bool]string{true: "C", false: "D"}[c])
		if !c {
			e.setEventDone(17)
			checkNorthCounter(t, w, e, "C")
		}
	})
}

func checkNorthSignupGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	r := e.aiActor.resident
	gold, last := e.char.Gold, r.lastScript
	reject := func() {
		t.Helper()
		if a, v := w.residentSOT(e); a.ID == sotApproachQuest || v > 0 && a.ID == sotDSignup || w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: sotApproachQuest}) {
			t.Fatal("stale bid", a.ID)
		}
	}
	r.lastScript = ""
	reject()
	r.lastScript = last
	e.char.Gold = 99
	reject()
	e.char.Gold = gold
	slot := w.addItem(e.inv, w.newItem(w.game.Items[2575]))
	if slot < 0 {
		t.Fatal("stone")
	}
	reject()
	if w.sotApproachBlock(e, false) == "" || !w.hasItem(e, 2575) || e.char.Gold != gold {
		t.Fatal("held stone")
	}
	e.inv[slot] = nil
}

func TestNorthDApproach(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires catalog")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "sotentry", 2000, 65, 58)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		d := w.importedAssistRoutes[sotApproach]
		if d.program == nil {
			t.Error("missing transfer")
			return
		}
		control := proto.AssistTaskControl{ID: sotApproach}
		reject := func() {
			t.Helper()
			if a := w.playerTrainingEntry(e, d); a.StartAnyway || a.Reason == "" {
				t.Error("unblocked panel", a)
			}
			if task, _ := w.startAssistTask(e, control); task != nil {
				t.Error("unblocked request")
			}
		}
		slot := w.addItem(e.inv, w.newItem(g.Items[2575]))
		if slot < 0 {
			t.Error("no stone")
			return
		}
		reject()
		if !w.hasItem(e, 2575) {
			t.Error("withdrew")
		}
		e.inv[slot] = nil
		w.placeOnFloor(e, 2000, 66, 58, 0)
		reject()
		w.placeOnFloor(e, 2000, 65, 58, 0)
		changed := d
		cp := *d.program
		cp.Code = cp.Code[:len(cp.Code)-1]
		changed.program = &cp
		w.importedAssistRoutes[sotApproach] = changed
		reject()
		w.importedAssistRoutes[sotApproach] = d
		if a := w.sotEntry(e); a.ID != sotDSignup || !strings.Contains(a.Purpose, sotBranchHint) {
			t.Error("branch", a)
		}
		if k := w.sotKnowledge(e, sotDSignup); k == nil || !strings.Contains(k.Next, sotApproachTitle) {
			t.Error("signup facts", k)
		}
		task, res := w.startAssistTask(e, control)
		if task == nil {
			t.Error("approach", res)
			return
		}
		if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || k.Next != sotApproachHint {
			t.Error("walk facts", k)
		}
	})
}

func TestNorthDOutdoorReload(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires catalog")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "sotroad", 2000, 65, 58)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	advance := func(e *entity, task *playerAssistTask, stop bool) {
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 2500 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
			if stop && e.floor == 100 && e.x > 260 {
				return
			}
		}
		if stop || task.state != "done" || e.floor != 1000 || e.x != 33 || e.y != 57 || w.hasItem(e, 2575) {
			t.Error("walk", stop, e.floor, e.x, e.y, task.result())
		}
	}
	exChar(w, id, func(e *entity) {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotApproach})
		if task == nil {
			t.Error(res)
			return
		}
		advance(e, task, true)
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
	exChar(w, id, func(e *entity) {
		cp := e.assistOffer
		if cp == nil || cp.Assist == nil || cp.Assist.RouteHash == "" || cp.Program != sotApproach || e.floor != 100 {
			t.Error("no checkpoint")
			return
		}
		for _, mode := range []string{"position", "hash", "stone", "step"} {
			bad := *cp
			a := *cp.Assist
			bad.Assist = &a
			slot := -1
			switch mode {
			case "position":
				bad.X++
			case "hash":
				a.RouteHash = "old"
			case "stone":
				slot = w.addItem(e.inv, w.newItem(g.Items[2575]))
			case "step":
				bad.Step++
			}
			e.assistOffer = &bad
			w.resumeAssistCheckpoint(e)
			if e.assistTask != nil || e.assistOffer != nil {
				t.Error("unsafe resume", mode)
				return
			}
			if slot >= 0 {
				e.inv[slot] = nil
			}
		}
		e.assistOffer = cp
		w.resumeAssistCheckpoint(e)
		if e.assistTask == nil {
			t.Error("no resume")
			return
		}
		advance(e, e.assistTask, false)
	})
}
