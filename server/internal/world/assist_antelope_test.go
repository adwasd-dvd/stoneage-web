package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestAntelopeWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{antelopeDana: 5106, antelopeElder: 30600, antelopeHahn: 31909, antelopeTruth: 31910, antelopeTree: 31911, antelopeManager: 31902, antelopeDoor: 31903, antelopeGate: 31903, antelopeStone: 31909, antelopeFirst: 31909, antelopeEye: 31907, antelopeReturn: 31909}, false, 200*time.Millisecond)
}

func TestAntelopeKey(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "antelope", 5106, 19, 31)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	manager := npcAt(t, w, 31902, 9, 7, "采石所管理人")
	gate := npcAt(t, w, 31903, 39, 4, "看门者J?")
	var gold int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 90
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	run := func(key string, f, x, y, keys int) { runAntelopeWalk(t, w, id, gold, key, f, x, y, keys) }
	hint := func(want string) {
		w.Do(func() {
			entry := proto.AssistScript{ID: antelopeDoor}
			w.describeAntelope(w.players[id], &entry)
			if !strings.Contains(entry.Purpose, want) {
				t.Errorf("wanted %s, got %s", want, entry.Purpose)
			}
		})
	}
	talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
	run(antelopeManager, 31902, 8, 7, 0)
	if t.Failed() {
		return
	}
	hint("成人礼")
	talk(manager)
	w.Do(func() {
		e := w.players[id]
		if countItem(e, 2549) != 0 {
			t.Error("key before adulthood")
		}
		e.setEventDone(4)
	})
	hint("接调查")
	talk(manager)
	hint("已有采石场的钥匙")
	w.Do(func() {
		e := w.players[id]
		if !e.eventNow(30) || countItem(e, 2549) != 1 {
			t.Error("manager did not start investigation with the key")
		}
	})
	run(antelopeDoor, 31903, 39, 5, 1)
	if t.Failed() {
		return
	}
	talk(gate)
	keys := 0
	w.Do(func() {
		e := w.players[id]
		keys = countItem(e, 2549)
		if e.floor != 31904 || e.x != 7 || e.y != 3 || e.char.Gold != gold {
			t.Errorf("gate at %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
	if t.Failed() {
		return
	}
	run(antelopeFirst, 31909, 10, 10, keys)
	if t.Failed() {
		return
	}
	talk(npcAt(t, w, 31909, 10, 8, "精灵之石"))
	w.Do(func() {
		if !w.players[id].eventNow(54) {
			t.Error("event 54 not started")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestAntelopeMirrors(t *testing.T) {
	for _, mirror := range []int{0, 2532, 2547} {
		w, db, g := setup(t)
		c := newChar(t, db, "mirror", 30600, 14, 10)
		id := int(c.ID)
		cl := &fakeClient{}
		w.Enter(c, cl)
		w.Do(func() {
			e := w.players[id]
			e.setEventDone(4)
			e.setEventNow(54)
			if mirror == 2532 {
				e.setEventDone(30)
			} else {
				e.setEventNow(30)
			}
			if !strings.Contains(w.antelopeMirrorHint(e), "缺心性之镜") {
				t.Error("missing mirror hint")
			}
		})
		if mirror != 0 {
			talkThrough(w, cl, id, npcAt(t, w, 30600, 15, 10, "库伊老爷爷"))
		}
		w.Do(func() {
			e := w.players[id]
			if mirror != 0 && (!w.hasItem(e, mirror) || !strings.Contains(w.antelopeMirrorHint(e), "原地遇敌")) {
				t.Errorf("mirror %d not acquired", mirror)
				return
			}
			area := g.Battle.AreaAt(31907, 22, 25)
			if area == nil {
				t.Error("missing area")
				return
			}
			rng := rand.New(rand.NewPCG(42, 91))
			hits := 0
			drops := rand.New(rand.NewPCG(13, 23))
			for range 256 {
				for _, s := range battle.PickEnemies(g.Battle, area, rng, w.encounterCharacter(e)) {
					if s.Enemy.ID == 1060 {
						hits++
						if !slices.Contains(battle.NewEnemy(s, battle.EnemySlot(0), g.Battle.Skills, drops).Drops, 2548) {
							t.Error("messenger missing eye in default loot")
							return
						}
					}
				}
			}
			t.Logf("mirror %d messenger appearances %d", mirror, hits)
			if (hits > 0) != (mirror != 0) {
				t.Errorf("mirror %d hits %d", mirror, hits)
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}

func runAntelopeWalk(t *testing.T, w *World, id, gold int, key string, f, x, y, keys int) {
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: key})
		if task == nil {
			t.Errorf("start %s %+v", key, res)
			return
		}
		for i := 0; i < 4000 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
		}
		if task.state != "done" || e.floor != f || e.x != x || e.y != y || e.char.Gold != gold || countItem(e, 2549) != keys {
			t.Errorf("%s at %d (%d,%d) keys=%d %+v", key, e.floor, e.x, e.y, countItem(e, 2549), task.result())
		}
	})
}

// Rejoin the second visit after borrowing the mirror. Seed the inventory
// separately from the encounter test; walking itself must not award loot.
func TestAntelopeReturn(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "returner", 31904, 7, 3)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	var gold int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.setEventDone(4)
		e.setEventDone(30)
		e.setEventNow(54)
		e.char.Level = 90
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	giveItem(w, id, 2547)
	runAntelopeWalk(t, w, id, gold, antelopeEye, 31907, 22, 25, 0)
	if t.Failed() {
		return
	}
	w.Do(func() {
		e := w.players[id]
		if w.hasItem(e, 2548) || !strings.Contains(w.antelopeMirrorHint(e), "原地遇敌") {
			t.Error("expected manual encounter")
		}
	})
	giveItem(w, id, 2548)
	w.Do(func() {
		if !strings.Contains(w.antelopeMirrorHint(w.players[id]), "选⑤") {
			t.Error("missing return hint")
		}
	})
	runAntelopeWalk(t, w, id, gold, antelopeReturn, 31909, 10, 10, 0)
	if t.Failed() {
		return
	}
	n := npcAt(t, w, 31909, 10, 8, "精灵之石")
	cl.take()
	w.Talk(id, n.id)
	answerWindows(w, cl, id, n, cl.take())
	w.Do(func() {
		e := w.players[id]
		if !e.eventNow(29) || !w.hasItem(e, 2547) {
			t.Error("return handoff")
		}
	})
	if t.Failed() {
		return
	}
	runAntelopeWalk(t, w, id, gold, antelopeHahn, 31909, 11, 4, 0)
	if t.Failed() {
		return
	}
	talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
	talk(npcAt(t, w, 31909, 11, 3, "哈恩的使者"))
	w.Do(func() {
		e := w.players[id]
		if e.floor != 31910 || countItem(e, 2548) != 1 {
			t.Errorf("entrance %d eyes %d", e.floor, countItem(e, 2548))
		}
	})
	if t.Failed() {
		return
	}
	runAntelopeWalk(t, w, id, gold, antelopeTruth, 31910, 8, 10, 0)
	if t.Failed() {
		return
	}
	messenger := npcAt(t, w, 31910, 8, 9, "精灵的使者")
	cl.take()
	w.Talk(id, messenger.id)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.Buttons&BtnNo == 0 || !strings.Contains(win.Text, "消耗一个真实之眼") {
		t.Fatalf("eye confirmation %+v", win)
	}
	w.NpcWindowReply(id, messenger.id, win.Seq, BtnNo, "")
	w.Do(func() {
		e := w.players[id]
		if e.floor != 31910 || countItem(e, 2548) != 1 {
			t.Error("declined eye spent")
		}
	})
	talk(messenger)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 31911 || countItem(e, 2548) != 0 || !w.hasItem(e, 2547) {
			t.Errorf("messenger %d eyes %d", e.floor, countItem(e, 2548))
		}
	})
	if t.Failed() {
		return
	}
	runAntelopeWalk(t, w, id, gold, antelopeTree, 31911, 8, 6, 0)
	if t.Failed() {
		return
	}
	tree := npcAt(t, w, 31911, 10, 6, "精灵之木")
	// Fill only empty slots, then free a single test item to retry.
	var filled []int
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				filled = append(filled, i)
				e.inv[i] = w.newItem(w.game.Items[2549])
			}
		}
		if !strings.Contains(w.antelopeMirrorHint(e), "背包已满") {
			t.Error("no bag hint")
		}
	})
	talk(tree)
	w.Do(func() {
		e := w.players[id]
		if e.eventDone(29) || !e.eventNow(29) || w.hasItem(e, 2551) {
			t.Error("full bag advanced")
		}
		e.inv[filled[0]] = nil
	})
	talk(tree)
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(29) || countItem(e, 2551) != 1 || !w.hasItem(e, 2547) {
			t.Error("clothing reward")
		}
		for _, i := range filled[1:] {
			e.inv[i] = nil
		}
	})
	if t.Failed() {
		return
	}
	giveItem(w, id, 13065)
	slot := -1
	w.Do(func() { slot, _ = w.playerHeldFeather(w.players[id], 5000) })
	if slot < 0 {
		t.Fatal("missing Ford feather")
	}
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 5000 || w.hasItem(e, 13065) {
			t.Errorf("feather at %d", e.floor)
		}
	})
	if t.Failed() {
		return
	}
	runAntelopeWalk(t, w, id, gold, antelopeElder, 30600, 15, 11, 0)
	if t.Failed() {
		return
	}
	talk(npcAt(t, w, 30600, 15, 10, "库伊老爷爷"))
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(54) || w.hasItem(e, 2547) || !w.hasItem(e, 2551) || e.pets.Pets[0] == nil || e.pets.Pets[0].EnemyID != 355 {
			t.Error("original mirror reward after tree")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

// A party member can receive the eye before personally borrowing the mirror.
func TestAntelopeEyeBeforeLoan(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "earlyeye", 31909, 10, 10)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	w.Do(func() { e := w.players[id]; e.setEventDone(4); e.setEventNow(30); e.setEventNow(54) })
	giveItem(w, id, 2548)
	stone := npcAt(t, w, 31909, 10, 8, "精灵之石")
	cl.take()
	w.Talk(id, stone.id)
	answerWindows(w, cl, id, stone, cl.take())
	w.Do(func() {
		e := w.players[id]
		if e.eventNow(29) || !w.hasItem(e, 2548) {
			t.Error("unexpected early handoff")
		}
		for _, key := range []string{antelopeReturn, antelopeStone} {
			entry := proto.AssistScript{ID: key}
			w.describeAntelope(e, &entry)
			if !strings.Contains(entry.Purpose, "先找库伊老爷爷") || strings.Contains(entry.Purpose, "选⑤") {
				t.Errorf("premature return %s", entry.Purpose)
			}
		}
	})
	talkThrough(w, cl, id, npcAt(t, w, 30600, 15, 10, "库伊老爷爷"))
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(30) || !w.hasItem(e, 2547) || !strings.Contains(w.antelopeMirrorHint(e), "选⑤") {
			t.Error("missing return after loan")
		}
	})
	// Restore the actual landing tile rather than an arbitrary adjacent tile.
	w.Do(func() { w.placeOnFloor(w.players[id], 31909, 10, 10, 3) })
	cl.take()
	w.Talk(id, stone.id)
	msgs := answerWindows(w, cl, id, stone, cl.take())
	w.Do(func() {
		if !w.players[id].eventNow(29) {
			e := w.players[id]
			t.Errorf("no handoff after loan: 30=%t/%t 54=%t eye=%t", e.eventNow(30), e.eventDone(30), e.eventNow(54), w.hasItem(e, 2548))
			for _, m := range msgs {
				if v, ok := m.(*proto.NpcWindow); ok {
					t.Log(v.Text)
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestAntelopeReward(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mirror int
		full   bool
		notice string
	}{{"original", 2547, false, "领取摩娜西普"}, {"replacement", 2532, false, "不会获得摩娜西普"}, {"full", 2547, true, "宠物栏已满"}} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "elder", 30600, 15, 11)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			n := npcAt(t, w, 30600, 15, 10, "库伊老爷爷")
			giveItem(w, id, tc.mirror)
			w.Do(func() {
				e := w.players[id]
				e.setEventDone(4)
				e.setEventDone(29)
				e.setEventDone(30)
				e.setEventNow(54)
				if tc.full {
					for i := range e.pets.Pets {
						e.pets.Pets[i] = w.exDrawPet("355")
					}
				}
				if !strings.Contains(w.antelopeLoanHint(e), tc.notice) {
					t.Error("catalog hint")
				}
			})
			cl.take()
			w.Talk(id, n.id)
			msgs := cl.take()
			win, ok := find[*proto.NpcWindow](msgs)
			if !ok || !strings.Contains(win.Text, tc.notice) {
				t.Errorf("notice %+v", win)
			}
			answerWindows(w, cl, id, n, msgs)
			w.Do(func() {
				e := w.players[id]
				t.Logf("finished=%t free=%d mirror=%d", e.eventDone(54), e.pets.freeCount(), countItem(e, tc.mirror))
				if tc.full {
					if e.eventDone(54) || countItem(e, tc.mirror) != 1 || e.pets.freeCount() != 0 {
						t.Error("full bag")
					}
					return
				}
				if !e.eventDone(54) || countItem(e, tc.mirror) != 0 {
					t.Error("mirror exchange")
				}
				if tc.mirror == 2547 {
					if e.pets.freeCount() != PetSlots-1 || e.pets.Pets[0] == nil || e.pets.Pets[0].EnemyID != 355 {
						t.Error("missing reward")
					}
				} else if e.pets.freeCount() != PetSlots {
					t.Error("unexpected reward")
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func TestAntelopeElderWalkAndDecline(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "kui", 5000, 45, 41)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	gold := 0
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.setEventDone(4)
		e.setEventDone(30)
		e.setEventDone(29)
		e.setEventNow(54)
		e.char.Level = 90
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	giveItem(w, id, 2532)
	runAntelopeWalk(t, w, id, gold, antelopeElder, 30600, 15, 11, 0)
	if t.Failed() {
		return
	}
	n := npcAt(t, w, 30600, 15, 10, "库伊老爷爷")
	if _, ok := find[*proto.NpcWindow](cl.take()); ok {
		t.Fatal("walk opened a dialog")
	}
	w.Talk(id, n.id)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.Buttons&BtnNo == 0 || !strings.Contains(win.Text, "不会获得摩娜西普") {
		t.Fatal("no return warning")
	}
	w.NpcWindowReply(id, n.id, win.Seq, BtnNo, "")
	w.Do(func() {
		e := w.players[id]
		if e.eventDone(54) || !e.eventNow(54) || !w.hasItem(e, 2532) || e.pets.freeCount() != PetSlots || e.char.Gold != gold {
			t.Error("declined return changed progress")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
