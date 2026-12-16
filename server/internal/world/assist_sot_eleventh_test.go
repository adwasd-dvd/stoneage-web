package world

import (
	"math/rand/v2"
	"os"
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestSOTDEleventh(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setupWithGame(t, testWorldGame(t))
	c := newChar(t, db, "soteleven", 10006, 8, 87)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	reload := func() {
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("journey")
		}
		<-w.Leave(id, cl)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	for phase := 0; phase < 2; phase++ {
		w.Do(func() {
			e := w.players[id]
			if phase == 0 {
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e.char.Level = 90
				e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.rnd = rand.New(rand.NewPCG(1497, 1))
				for _, item := range []int{2585, 13061, 13041} {
					w.addItem(e.inv, w.newItem(g.Items[item]))
				}
				w.itemsChanged(e)
			}
			now := w.now()
			w.now = func() time.Time { return now }
			w.Rules.EncounterRate = 0
			reject := func(cmd proto.AssistTaskControl) {
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Errorf("unexpected %s", cmd.ID)
					w.cancelAssistTask(e, task)
				}
			}
			floors := []int{e.floor}
			run := func(cmd proto.AssistTaskControl) bool {
				task, res := w.startAssistTask(e, cmd)
				if task == nil {
					t.Errorf("start %s %+v", cmd.ID, res)
					return false
				}
				for i := 0; i < 3000 && task.state == "running"; i++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
					if e.floor != floors[len(floors)-1] {
						floors = append(floors, e.floor)
					}
				}
				if task.state != "done" {
					t.Errorf("%s %d %d %d %+v", cmd.ID, e.floor, e.x, e.y, task.result())
					return false
				}
				return true
			}

			cmd := proto.AssistTaskControl{ID: sotPrefix + "D-11", ConfirmItems: []int{2585}}
			cave := proto.AssistTaskControl{ID: sotDThieves}
			if phase == 0 {
				reject(cave)
				if !strings.Contains(w.sotEntry(e).Reason, "第十站到查罕关前") || !run(proto.AssistTaskControl{ID: sotDGate}) {
					t.Errorf("approach %+v", w.sotEntry(e))
					return
				}
				reject(cave)
				reject(cmd)
				guard := sotBattle.guard(w, e, sotBattle.point)
				if !sotGuardian(guard) || e.x != 29 || e.y != 40 || e.fight != nil {
					t.Error("guard")
					return
				}
				w.face(e, guard)
				w.npcEnemyTalk(e, guard)
				if e.window == nil || e.window.seq != seqNpcEnemyStart {
					t.Error("dialog")
					return
				}
				w.npcWindowReply(e.id, guard.id, e.window.seq, BtnYes, "")
				if e.fight == nil {
					t.Error("battle")
					return
				}
				resolveSOTFight(w, e, false)
				if !sotVictoryLanding(e) || countItem(e, 2585) != 1 {
					t.Error("landing")
				}
				return
			}
			if !sotVictoryLanding(e) || !strings.Contains(w.sotEntry(e).Reason, "查罕关后到第十一站") || !run(cave) || !nearSOT(e, sotStops[1][11], 1) || !run(cmd) {
				t.Errorf("post gate %v %+v", floors, w.sotEntry(e))
			}
		})
		reload()
	}
	w.Do(func() { checkSOTCaveSave(t, w, w.players[id], 11) })
}
