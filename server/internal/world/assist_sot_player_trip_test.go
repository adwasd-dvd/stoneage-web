package world

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Use one character and the same separate commands a player confirms in
// the client. No intermediate warps, injected stones or battle results.
func TestSOTDPlayerTrip(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setupWithGame(t, testWorldGame(t))
	c := newChar(t, db, "sottrip", 1000, 33, 57)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var prize sotPrize
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[int(c.ID)]
		e.char.Level = 90
		e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1505, 1))
		for _, id := range []int{13072, 13070, 13070, 13061, 13061, 13062, 13062, 13062} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		w.itemsChanged(e)
		prize = playD(t, w, e, false)
	})
	if t.Failed() || w.Panics() != 0 || prize.enemy == 0 {
		t.Fatal("player trip")
	}
	<-w.Leave(int(c.ID), cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() { checkDPrize(t, w, w.players[int(c.ID)], prize) })
	if w.Panics() != 0 {
		t.Fatal("reload")
	}
}

func TestSOTSignupWindow(t *testing.T) {
	for _, mode := range []string{"C", "D", "event", "full", "first", "middle", "late", "final"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sotwin", 1000, 33, 57)
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				if mode == "C" {
					e.setEventDone(17)
				}
				n := w.residentActivityNPC(sotStops[1][0].route())
				if n == nil {
					t.Error("missing registrar")
					return
				}
				w.face(e, n)
				w.exchangeTalk(e, n, "")
				if e.window == nil || e.window.seq != seqExReqMain {
					t.Error("no signup offer")
					return
				}
				id := map[string]int{"first": 2575, "middle": 2578, "late": 2580, "final": 2587}[mode]
				if id != 0 {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				if mode == "full" {
					for w.freeBagSlots(e) > 0 {
						if w.addItem(e.inv, w.newItem(g.Items[13061])) < 0 {
							t.Error("fill")
							return
						}
					}
				}
				if mode == "event" {
					e.setEventDone(17)
				}
				w.itemsChanged(e)
				for range 2 {
					w.npcWindowReply(e.id, n.id, seqExReqMain, BtnYes, "")
				}
				b, step := sotProgress(e)
				want := 0
				if id != 0 {
					want = id - 2574
				} else if mode == "C" || mode == "D" {
					want = 1
				}
				if step != want || b != boolInt(mode != "C" && mode != "event") {
					t.Errorf("branch=%d step=%d want=%d", b, step, want)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("window")
			}
		})
	}
}

func playD(t *testing.T, w *World, e *entity, viaBridge bool) (prize sotPrize) {
	t.Helper()
	run := islandPlayerRunner(t, w, e)
	legs := [][]string{nil, {sotDFirst}, nil, {sotDThird}, nil, {sotDFifth}, {sotDMine, sotDInside}, {sotDSeventh}, {sotDEighth}, {sotDNinth}, {sotDMarina}, {sotDGate, sotDThieves}, {sotDMarinaFinal}, {sotDPrizeVillage}}
	if viaBridge {
		legs[2] = []string{sotDSecond}
		legs[4] = []string{sotDFourth}
		legs[5] = []string{sotDOut, sotDFifth}
	}
	for i, walks := range legs {
		if b, n := sotProgress(e); b != 1 || n != i {
			t.Errorf("expected D%d got %d/%d", i, b, n)
			return
		}
		if w.sotFlightSlot(e, 1, i) >= 0 {
			a := w.sotEntry(e)
			if !run(a.ID, a.MaterialIDs...) {
				return
			}
			if _, n := sotProgress(e); n == i+1 {
				continue
			}
		}
		for _, leg := range walks {
			if !run(leg) {
				return
			}
			if leg == sotDGate {
				if !challengeIslandGuard(t, w, e) {
					return
				}
			}
		}
		a := w.sotEntry(e)
		if i == 13 {
			if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: []int{2587}}); task == nil {
				t.Errorf("prize %+v", res)
				return
			}
			prize = finishSOTPrize(t, w, e)
		} else if !run(a.ID, a.MaterialIDs...) {
			return
		}
	}
	return
}

func islandPlayerRunner(t *testing.T, w *World, e *entity) func(string, ...int) bool {
	now := w.now()
	w.now = func() time.Time { return now }
	return func(id string, items ...int) bool {
		cmd := proto.AssistTaskControl{ID: id, ConfirmItems: items}
		if id == sotCReserveBuy {
			cmd.ConfirmGold, cmd.GoldLimit = true, 2000
		}
		task, res := w.startAssistTask(e, cmd)
		if task == nil {
			t.Errorf("start %s at %d %d,%d %+v", id, e.floor, e.x, e.y, res)
			return false
		}
		for i := 0; i < 3500 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
			if e.fight != nil && e.fight.room.npc == nil {
				rexBattle(w, e)
			}
			if (id == sotDSecond || id == sotDFourth || id == sotNinthWalk) && task.state == "paused" && task.detail == katanBattle.prompt {
				guard := w.blockingBridgeGuard(100, 472, 297)
				if guard == nil {
					t.Error("bridge guard")
					return false
				}
				w.face(e, guard)
				w.npcEnemyTalk(e, guard)
				w.npcWindowReply(e.id, guard.id, seqNpcEnemyStart, BtnYes, "")
				if !sotBridgeWin(t, w, e, false) {
					return false
				}
				w.resumePlayerAssistTask(e, task, "继续")
			}

		}
		if task.state != "done" {
			t.Errorf("%s at %d %d,%d %+v", id, e.floor, e.x, e.y, task.result())
			return false
		}
		return true
	}
}
func challengeIslandGuard(t *testing.T, w *World, e *entity) bool {
	guard := sotBattle.guard(w, e, sotBattle.point)
	if !sotGuardian(guard) {
		t.Error("guard")
		return false
	}
	w.face(e, guard)
	w.npcEnemyTalk(e, guard)
	w.npcWindowReply(e.id, guard.id, seqNpcEnemyStart, BtnYes, "")
	resolveSOTFight(w, e, false)
	if !sotVictoryLanding(e) {
		t.Error("guard victory")
		return false
	}
	return true
}
