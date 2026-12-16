package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// Only place the player once. Every subsequent position, event and stone
// must come from native movement and the preceding NPC interaction.
func TestSOTFirstCrossing(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "sotfirst", 1000, 35, 56)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		road := w.importedAssistRoutes["s2-3bb8e4bc7e27"].program
		if road == nil {
			t.Error("missing original walk")
			return
		}
		changed := *road
		changed.Code = append([][]string{{"pause", "test"}}, road.Code...)
		if len(w.withSOTFirstWalk([]*activities.Script{&changed})) != 1 || len(w.withSOTFirstWalk(nil)) != 0 {
			t.Error("unverified source")
		}
		outdoor := w.importedAssistRoutes["s2-3bb8e4bc7e27-p570"].program
		if outdoor == nil {
			t.Error("missing C5 outdoor route")
			return
		}
		altered := *outdoor
		altered.Code = append([][]string{{"pause", "test"}}, outdoor.Code...)
		if len(w.withSOTMiddleWalks([]*activities.Script{&altered})) != 1 || len(w.withSOTMiddleWalks(nil)) != 0 {
			t.Error("unverified C5 source")
		}
		e := w.players[int(c.ID)]
		e.setEventDone(17)
		w.rnd = rand.New(rand.NewPCG(1423, 1))
		e.char.Level = 90
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		stone := 2576
		run := func(id string, items ...int) bool {
			walk := !strings.HasPrefix(id, sotPrefix)
			if walk && !strings.Contains(w.sotEntry(e).Reason, "无需羽毛") {
				t.Errorf("missing route hint %s", id)
				return false
			}
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmItems: items})
			if task == nil {
				t.Errorf("start %s %+v", id, res)
				return false
			}
			for i := 0; i < 4000 && task.state == "running"; i++ {
				floor := e.floor
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
				if walk {
					if !e.eventDone(17) || countItem(e, stone) != 1 || e.char.Gold != gold {
						t.Error("lost stone, branch or cash in transit")
						return false
					}
					if floor != e.floor {
						t.Logf("%d -> %d (%d,%d) branch C, stone %d", floor, e.floor, e.x, e.y, stone)
						if floor == 1000 && (e.floor != 100 || e.x != 709 || e.y != 488) {
							t.Error("unexpected village exit")
							return false
						}
					}
				}
			}
			if task.state != "done" {
				t.Errorf("%s at %d (%d,%d) %+v", id, e.floor, e.x, e.y, task.result())
				return false
			}
			t.Logf("%s at %d (%d,%d)", id, e.floor, e.x, e.y)
			return true
		}
		if !run(sotPrefix+"C-0") || countItem(e, 2575) != 1 || !run(sotPrefix+"C-1", 2575) || countItem(e, 2576) != 1 {
			t.Error("C1 handoff")
			return
		}
		if !run(sotFirstWalk) {
			return
		}
		a := w.sotEntry(e)
		if e.floor != 1100 || e.x != 97 || e.y != 76 || a.ID != sotPrefix+"C-2" || a.Reason != "" {
			t.Errorf("C2 not ready %+v", a)
			return
		}
		if !run(a.ID, 2576) || !e.eventDone(17) || countItem(e, 2577) != 1 || countItem(e, 2576) != 0 || w.sotEntry(e).ID != sotPrefix+"C-3" || e.char.Gold != gold {
			t.Error("C2 exchange")
			return
		}
		for i, id := range []string{sotThirdWalk, sotFourthWalk, sotFifthWalk, sotSixthWalk} {
			stone = 2577 + i
			if !run(id) {
				return
			}
			if id == sotSixthWalk {
				guard := sotBattle.guard(w, e, sotBattle.point)
				if !sotGuardian(guard) || e.x != 29 || e.y != 40 || !strings.Contains(w.sotEntry(e).Reason, "查罕") {
					t.Errorf("manual challenge missing at %d %d: %v", e.x, e.y, guard != nil)
					return
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "C-6", ConfirmItems: []int{2580}}); task != nil || e.fight != nil {
					t.Error("automatic player challenge")
					return
				}
				w.face(e, guard)
				w.npcEnemyTalk(e, guard)
				win := e.window
				if win == nil || win.seq != seqNpcEnemyStart {
					t.Error("no challenge offered")
					return
				}
				w.npcWindowReply(e.id, guard.id, win.seq, BtnYes, "")
				if !sotVictory(t, w, e, false) {
					return
				}
			}
			a = w.sotEntry(e)
			if a.ID != fmt.Sprintf("%sC-%d", sotPrefix, i+3) || a.Reason != "" {
				t.Errorf("not ready %+v", a)
				return
			}
			if !run(a.ID, stone) || !e.eventDone(17) || countItem(e, stone) != 0 || countItem(e, stone+1) != 1 || w.sotEntry(e).ID != fmt.Sprintf("%sC-%d", sotPrefix, i+4) || e.char.Gold != gold {
				t.Errorf("exchange %s", a.ID)
				return
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

// Start with the stone from C5 and assign only the walk. The resident
// must decide to answer C6 after reaching the checker.
func TestSOTResidentSixthWalk(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 10703, x: 42, y: 45})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(1423, 1))
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(17)
		w.addItem(e.inv, w.newItem(g.Items[2580]))
		w.itemsChanged(e)
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		if !w.startResidentSharedAssist(e, sotSixthWalk, "阿布的洞窟") {
			t.Error("cannot start C6 walk")
			return
		}
		walk := e.assistTask
		for i := 0; i < 4000 && walk.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, walk)
			w.stepResidentSharedAssist(e)
		}
		if walk.state != "done" || e.floor != 10007 || e.x != 29 || e.y != 40 || countItem(e, 2580) != 1 || e.char.Gold != gold {
			t.Errorf("walk at %d (%d,%d) %+v", e.floor, e.x, e.y, walk.result())
			return
		}
		guard := sotBattle.guard(w, e, sotBattle.point)
		if guard == nil {
			t.Error("missing C6 guard")
			return
		}
		changed := *guard.npc
		changed.Arg = strings.Replace(changed.Arg, "warpy:37", "warpy:38", 1)
		other := *guard
		other.npc = &changed
		if sotBattle.validVictory(&other) {
			t.Error("changed gate accepted")
		}
		slot := e.pets.Battle
		e.pets.Battle = -1
		if _, v := w.residentSOT(e); v != 0 {
			t.Error("unprepared resident")
		}
		e.pets.Battle = slot
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != sotPrefix+"C-6" || !w.runResidentScoredAction(e, bid) {
			t.Errorf("choice %+v", bid)
			return
		}
		task := e.assistTask
		w.advanceAssistTask(e, task)
		if !sotVictory(t, w, e, true) {
			return
		}
		for i := 0; i < 300 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
		}
		if task.state != "done" || countItem(e, 2580) != 0 || countItem(e, 2581) != 1 || e.char.Gold != gold || w.sotEntry(e).ID != sotPrefix+"C-7" {
			t.Errorf("C6 handoff %+v", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func sotVictory(t *testing.T, w *World, e *entity, resident bool) bool {
	t.Helper()
	if e.fight == nil || !sotGuardian(e.fight.room.npc) {
		t.Error("expected native guard battle")
		return false
	}
	for i := 0; i < 100 && e.fight != nil; i++ {
		f := e.fight
		if resident {
			w.aiBattleCommands(e)
		} else {
			for _, foe := range f.b.F[battle.SideOffset:] {
				if foe.Alive() {
					f.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					break
				}
			}
		}
		w.tryResolve(f.room)
	}
	if e.fight != nil || e.floor != 10007 || e.x != 29 || e.y != 37 || countItem(e, 2580) != 1 {
		t.Errorf("no victory warp at %d (%d,%d)", e.floor, e.x, e.y)
		return false
	}
	return true
}
