package world

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTDCaves(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, alt := range []bool{false, true} {
		t.Run(fmt.Sprintf("alternate=%t", alt), func(t *testing.T) {
			game := *testWorldGame(t)
			game.Warps = maps.Clone(game.Warps)
			game.Warps[100] = maps.Clone(game.Warps[100])
			cave, pit := [2]int{328, 633}, [2]int{237, 445}
			a, b := game.Warps[100][cave], game.Warps[100][pit]
			if alt {
				a.ToY = 87 - a.ToY
				b.ToX = 51 - b.ToX
			}
			game.Warps[100][cave], game.Warps[100][pit] = a, b
			w, db, g := setupWithGame(t, &game)
			c := newChar(t, db, "sotcaves", 100, 427, 543)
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
				for _, item := range []int{2582, 13041, 13061} {
					w.addItem(e.inv, w.newItem(g.Items[item]))
				}
				w.itemsChanged(e)
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				reject := func(leg string) {
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: leg, StartAnyway: true}); task != nil {
						t.Errorf("unexpected start %s", leg)
						w.cancelAssistTask(e, task)
					}
				}
				reject(sotDNinth)
				e.setEventDone(17)
				reject(sotDEighth)
				e.clearEvent(17)
				extra := w.addItem(e.inv, w.newItem(g.Items[2583]))
				reject(sotDEighth)
				e.inv[extra] = nil
				changed := a
				changed.Free = "LV>1"
				game.Warps[100][cave] = changed
				reject(sotDEighth)
				game.Warps[100][cave] = a
				if !strings.Contains(w.sotEntry(e).Reason, "第七站到第八站") {
					t.Errorf("offer %+v exits %v %v", w.sotEntry(e), a, b)
					return
				}
				floors := []int{100}
				run := func(leg string, items ...int) bool {
					task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: leg, ConfirmItems: items})
					if task == nil {
						t.Errorf("start %s %+v", leg, res)
						return false
					}
					for i := 0; i < 2400 && task.state == "running"; i++ {
						now = now.Add(300 * time.Millisecond)
						e.stepTokens = StepBurst
						w.advanceAssistTask(e, task)
						if e.floor != floors[len(floors)-1] {
							floors = append(floors, e.floor)
						}
					}
					if task.state != "done" {
						t.Errorf("%s %d %d %d %+v", leg, e.floor, e.x, e.y, task.result())
						return false
					}
					return true
				}
				if !run(sotDEighth) || !nearSOT(e, sotStops[1][8], 1) || countItem(e, 2582) != 1 || !run(sotPrefix+"D-8", 2582) || countItem(e, 2583) != 1 || !strings.Contains(w.sotEntry(e).Reason, "第八站到第九站") {
					t.Errorf("eighth %+v", w.sotEntry(e))
					return
				}
				bad := b
				bad.ToX = 27
				game.Warps[100][pit] = bad
				reject(sotDNinth)
				game.Warps[100][pit] = b
				if !run(sotDNinth) || !nearSOT(e, sotStops[1][9], 1) || countItem(e, 2583) != 1 || !run(sotPrefix+"D-9", 2583) || countItem(e, 2584) != 1 || !slices.Equal(floors, []int{100, 11001, 11002, 11001, 100, 10901, 10912}) {
					t.Errorf("ninth %v %+v", floors, w.sotEntry(e))
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("journey")
			}
			<-w.Leave(id, cl)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			w.Do(func() { checkSOTCaveSave(t, w, w.players[id], 9) })
		})
	}
}

func checkSOTCaveSave(t *testing.T, w *World, e *entity, step int) {
	t.Helper()
	if !nearSOT(e, sotStops[1][step], 1) || countItem(e, 2575+step) != 1 || countItem(e, 13061) != 1 || countItem(e, 13041) != 1 || w.sotEntry(e).ID != fmt.Sprintf("%sD-%d", sotPrefix, step+1) {
		t.Errorf("D%d reload at %d (%d,%d) %+v", step, e.floor, e.x, e.y, w.sotEntry(e))
	}
}

func continueSOTCaves(t *testing.T, w *World, e *entity, path string) {
	t.Helper()
	fly := countItem(e, 13062) > 0
	gold := e.char.Gold
	for _, step := range []int{8, 9, 10, 11} {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		walk := map[int]string{8: sotDEighth, 9: sotDNinth, 10: sotDTenth, 11: sotDThieves}[step]
		if step == 10 && fly {
			walk = sotDMarina
		}
		seen, approached, won := false, false, false
		for tick := 0; tick < 3000; tick++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
			}
			if step == 11 && e.fight != nil {
				if !approached || won || !sotGuardian(e.fight.room.npc) {
					t.Fatal("challenge order")
				}
				resolveSOTFight(w, e, true)
				if !sotVictoryLanding(e) || countItem(e, 2585) != 1 {
					t.Fatal("no victory")
				}
				won = true
			}
			w.stepAIResident(e)
			if script := e.aiActor.resident.script; script != nil && script.entryID == sotDGate {
				approached = true
			}
			if script := e.aiActor.resident.script; script != nil && script.entryID == walk {
				seen = true
			}
			if countItem(e, 2575+step) == 1 && e.aiActor.resident.sharedAssist == nil {
				break
			}
		}
		if step == 11 && !won || !seen || !nearSOT(e, sotStops[1][step], 1) || countItem(e, 2575+step) != 1 {
			r := e.aiActor.resident
			t.Fatalf("D%d seen=%t at %d %d %d bid=%s last=%s entry=%+v", step, seen, e.floor, e.x, e.y, residentSelectedBid(r.intent).Quest, r.lastScript, w.sotEntry(e))
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("save timeout")
		}
		w = New(w.game, w.db, w.log, 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		checkSOTCaveSave(t, w, e, step)
		if step == 10 && (e.char.Gold != gold-boolInt(fly)*2000 || countItem(e, 13042) != 1 || countItem(e, 13062) != boolInt(fly)) {
			t.Fatalf("D10 cost fly=%t gold=%d/%d single=%d group=%d", fly, gold, e.char.Gold, countItem(e, 13062), countItem(e, 13042))
		}
	}
	continueSOTFinal(t, w, e, path, fly)
}
