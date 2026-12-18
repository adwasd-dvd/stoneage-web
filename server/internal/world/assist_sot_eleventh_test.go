package world

import (
	"math/rand/v2"
	"os"
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestSOTDEleventh(t *testing.T)    { testD11Walk(t, false) }
func TestSOTReturnPlayer(t *testing.T) { testD11Walk(t, true) }
func testD11Walk(t *testing.T, back bool) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setupWithGame(t, testWorldGame(t))
	c := newChar(t, db, "soteleven", 10006, 8, 87)
	if back {
		c.Floor, c.X, c.Y = 2000, 65, 58
	}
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
				route, title := sotDGate, "第十站到查罕关前"
				if back {
					route, title = sotDReturnGate, "渔村重返查罕关前"
					if k := w.questKnowledgeFor(e, route); k == nil || k.Phase != "route" || !strings.Contains(k.Next, "保留第十一站检查石") {
						t.Error("missing return guide", k)
					}
					if id, _, _ := w.northNext(e, northTen, nil); id != route {
						t.Error("handoff", id)
					}
					slot := w.addItem(e.inv, w.newItem(g.Items[2585]))
					if slot < 0 {
						t.Error("no space")
						return
					}
					reject(proto.AssistTaskControl{ID: route})
					if w.questKnowledgeFor(e, route) != nil {
						t.Error("duplicate stone guide")
					}
					e.inv[slot] = nil
				}
				reject(cave)
				e.setEventDone(17)
				reject(proto.AssistTaskControl{ID: route})
				e.clearEvent(17)
				if !strings.Contains(w.sotEntry(e).Reason, title) || !run(proto.AssistTaskControl{ID: route}) {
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

func TestSOTDEleventhGuard(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, mode := range []string{"loss", "reload"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			w.Do(func() {
				e := arrivalHunter(t, w, arrivalTarget{floor: 10007, x: 29, y: 40})
				w.aiActors.nextTick = w.now().Add(time.Hour)
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e.char.Level = 90
				e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(g.Items[2585]))
				w.itemsChanged(e)
				if w.sotDWalkStart(e, sotDThieves) {
					t.Error("bypass")
				}
				slot := e.pets.Battle
				e.pets.Battle = -1
				if _, v := w.residentSOT(e); v > 0 {
					t.Error("unprepared resident")
				}
				e.pets.Battle = slot
				w.stepAIResident(e)
				task := e.assistTask
				if task == nil || task.start.ID != sotPrefix+"D-11" {
					t.Errorf("challenge not selected %s", residentSelectedBid(e.aiActor.resident.intent).Quest)
					return
				}
				w.advanceAssistTask(e, task)
				if e.fight == nil || !sotGuardian(e.fight.room.npc) {
					t.Error("no guard battle")
					return
				}
				if mode == "loss" {
					e.fight.b.F[e.fight.slot].HP = 0
					w.endBattle(e.fight.room, 1)
				} else {
					resolveSOTFight(w, e, true)
				}
				if e.assistTask != nil {
					w.advanceAssistTask(e, task)
				}
				w.stepResidentSharedAssist(e)
				if countItem(e, 2585) != 1 || countItem(e, 2586) != 0 || e.fight != nil {
					t.Error("stone or battle")
				}
				if mode == "loss" {
					if task.state == "done" || w.sotDWalkStart(e, sotDThieves) || sotVictoryLanding(e) {
						t.Error("advanced after loss")
					}
				} else if task.state != "done" || !sotVictoryLanding(e) {
					t.Errorf("victory %+v", task.result())
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("guard")
			}
			if mode == "loss" {
				return
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("save timeout")
			}
			next := New(g, db, w.log, 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			next.EnableAIResidentExpeditions()
			p := next.aiActors.profiles[aiCompanionProfiles]
			e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			if _, err := next.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			if !sotVictoryLanding(e) || countItem(e, 2585) != 1 {
				t.Fatal("victory not saved")
			}
			next.stepAIResident(e)
			if script := e.aiActor.resident.script; script == nil || script.entryID != sotDThieves {
				t.Error("no post-victory walk")
			}
		})
	}
}

func TestSOTDEleventhResume(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, route := range []string{sotDGate, sotDReturnGate, sotDThieves} {
		t.Run(route, func(t *testing.T) {
			w, db, g := setup(t)
			f, x, y, dest := 10006, 8, 87, 10007
			if route == sotDReturnGate {
				f, x, y, dest = 2000, 65, 58, 100
			}
			if route == sotDThieves {
				f, x, y, dest = 10007, 29, 37, 100
			}
			c := newChar(t, db, "sotresume", f, x, y)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			w.Do(func() {
				e := w.players[id]
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(g.Items[2585]))
				w.itemsChanged(e)
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: route})
				if task == nil {
					t.Errorf("start %+v", res)
					return
				}
				for tick := 0; tick < 200 && e.floor != dest; tick++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
				}
				if e.floor != dest || task.state != "running" || w.sotDWalkStart(e, route) {
					t.Error("not mid-route")
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("start")
			}
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("save")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			again := &fakeClient{}
			w.Enter(saved, again)
			status := waitAssistCheckpointOffer(t, w, again)
			if status == nil || status.State != "checkpoint" || status.ID != route {
				t.Fatalf("checkpoint %+v", status)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			w.Do(func() {
				e := w.players[id]
				task := e.assistTask
				if task == nil || task.resumed == nil || task.start.ID != route {
					t.Errorf("not resumed %d %d %d", e.floor, e.x, e.y)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for tick := 0; tick < 2000 && task.state == "running"; tick++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
				}
				if task.state != "done" || e.fight != nil || countItem(e, 2585) != 1 || route != sotDThieves && (e.floor != 10007 || e.x != 29 || e.y != 40) || route == sotDThieves && !nearSOT(e, sotStops[1][11], 1) {
					t.Errorf("finish %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
				}
			})
			if w.Panics() != 0 {
				t.Fatal("resume")
			}
		})
	}
}
