package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func walkPlayerToKatan(t *testing.T, w *World, e, n *entity, now *time.Time) {
	t.Helper()
	entry := w.katanVisitEntry(e)
	if entry.Reason != "" {
		t.Error(entry.Reason)
		return
	}
	task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: entry.ID})
	if task == nil {
		t.Error("start", r)
		return
	}
	start := e.floor
	guards, steps := 0, 0
	moved := false
	for ; steps < 1800; steps++ {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		if e.fight != nil {
			doctorTransitBattle(t, w, e)
			w.battleDone(e, e.battleScreenSeq)
			continue
		}
		if task.state == "paused" && strings.Contains(task.detail, "愿藏") && guards == 0 {
			if !challengeKatanGuard(t, w, e) {
				return
			}
			guards++
			w.resumePlayerAssistTask(e, task, "手动过桥")
		}
		if task.state != "running" {
			break
		}
		w.tickPlayerAssistTasks()
		if start == 100 && !moved && chebyshev(e, n) < 11 {
			for _, d := range MOVE {
				x, y := n.x+d[0]*4, n.y+d[1]*4
				if w.aiWalkable(100, x, y) && max(abs(x-e.x), abs(y-e.y)) > 3 {
					w.exMoveNpc(n, 100, x, y)
					moved = true
					break
				}
			}
		}
	}
	t.Log("walk", start, steps, guards, e.floor, e.x, e.y, n.x, n.y, task.state, task.detail)
	if start == 100 && !moved {
		t.Error("collector did not move")
	}
	if e.floor != 100 || chebyshev(e, n) != 1 || task.state != "done" || e.window != nil || e.assistTask != nil {
		t.Error("arrival")
	}
}

func TestPlayerKatanRequestWalk(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "ExChangeMan", "seimu/event/event02_1")
	c := newChar(t, db, "walkfish", 100, 191, 366)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.char.Level, e.char.Str, e.char.Dex, e.char.Vital, e.char.Tgh = 80, 350, 100, 200, 200
		e.char.HP, e.char.MP = w.maxHPMP(e)
		requestKatan(t, w, e, n, &now)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestPlayerKatanReturnIdentity(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "visitfish", 10001, 40, 7)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	slot := givePet(t, w, id, enemyOfTemp(t, g, 223), 25)
	givePet(t, w, id, enemyOfTemp(t, g, 224), 25)
	w.Do(func() {
		e := w.players[id]
		e.setEventNow(35)
		p := e.pets.Pets[slot]
		p.FreeName = "同名"
		p.Items = []*Item{w.newItem(g.Items[1501])}
		if _, why := w.playerKatanVisit(e); !strings.Contains(why, "道具") {
			t.Error("equipped", why)
		}
		p.Items = nil
		task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: katanWalkID})
		if task == nil {
			t.Error("start", r)
			return
		}
		clone := *p
		e.pets.Pets[slot] = &clone
		w.tickPlayerAssistTasks()
		if task.state != "stopped" || e.window != nil || e.pets.Pets[slot] != &clone || e.eventDone(35) || w.hasItem(e, 2607) {
			t.Error("stale selection", task.state)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func challengeKatanGuard(t *testing.T, w *World, e *entity) bool {
	g := w.blockingBridgeGuard(100, 472, 297)
	if g == nil || chebyshev(e, g) > 1 {
		t.Error("guard distance", e.x, e.y)
		return false
	}
	w.face(e, g)
	w.talkNPC(e, g)
	if e.window != nil && e.window.seq == seqNpcEnemyStart {
		w.npcWindowReply(e.id, g.id, e.window.seq, BtnYes, "")
	}
	if e.fight == nil {
		t.Error("guard")
		return false
	}
	doctorTransitBattle(t, w, e)
	w.battleDone(e, e.battleScreenSeq)
	return true
}

func requestKatan(t *testing.T, w *World, e, n *entity, now *time.Time) {
	walkPlayerToKatan(t, w, e, n, now)
	if t.Failed() || e.eventNow(35) {
		t.Error("unexpected request")
		return
	}
	w.talkNPC(e, n)
	step := activities.Step{DialogueType: "request", DialogueEvent: 35, Target: activities.Route{Action: "exchange"}}
	for range 6 {
		win := e.window
		if win == nil {
			break
		}
		btn := activityReply(step, 35, win)
		if e.eventNow(35) && win.seq == seqExStart && win.buttons == BtnOK {
			btn = BtnOK
		}
		if btn == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, btn, "")
	}
	if e.window != nil || !e.eventNow(35) || w.katanVisitEntry(e).Reason == "" {
		t.Error("missing fish")
	}
}
