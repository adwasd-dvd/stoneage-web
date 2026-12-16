package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestShinzoJourney(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "shinzowalk", 2000, 64, 58)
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
		e.char.Level = 100
		e.setEventDone(4)
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	walk := func(key string, f, x, y int) {
		runAntelopeWalk(t, w, id, gold, key, f, x, y, 0)
		if t.Failed() {
			t.FailNow()
		}
	}
	lookup := func(file string, f, x, y int) *entity {
		var found *entity
		w.Do(func() {
			for _, n := range w.floors[f] {
				if n.npc != nil && n.x == x && n.y == y && slices.Contains(n.npc.Args, "file:"+file) {
					found = n
				}
			}
		})
		if found == nil {
			t.Fatal(file)
		}
		return found
	}
	talk := func(file string, f, x, y int) {
		n := lookup("king/"+file, f, x, y)
		win, _ := exTalk(w, cl, id, n)
		if win == nil {
			t.Fatal(file)
		}
		exFinish(w, cl, id, n, win)
	}
	panel := func(key, hint string) {
		cl.take()
		w.AssistCatalog(id)
		cat, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("no catalog")
		}
		for _, s := range cat.Scripts {
			if s.ID == key {
				if !s.Native || !strings.Contains(s.Folder, "2.5") || !strings.Contains(s.Purpose, hint) {
					t.Fatalf("%s %s %s native=%v", key, s.Folder, s.Purpose, s.Native)
				}
				return
			}
		}
		t.Fatal("missing", key)
	}
	panel(shinzoGate, "缺护身符")
	panel(shinzoJade, "交黑玉后")
	panel(shinzoHelp, "帮打")
	walk(shinzoStart, 2000, 50, 49)
	talk("event69_3", 2000, 50, 48)
	w.Do(func() {
		if !w.players[id].eventNow(69) {
			t.Error("missing quest")
		}
	})
	// Player confirms the existing flight with a group feather.
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				e.inv[i] = w.newItem(w.game.Items[13045])
				w.addItem(e.inv, w.newItem(w.playerFeatherOffer(e, 2000).good.def))
				return
			}
		}
		t.Error("no space for group feather")
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "assa-58506317abd9", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 2600 && e.assistTask != nil && e.assistTask.state == "running"; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.floor != 5000 || e.assistTask != nil || w.countItem(e, 13045) != 0 || e.char.Gold != gold {
			t.Errorf("flight ended at %d (%d,%d) active=%v", e.floor, e.x, e.y, e.assistTask != nil)
		}
	})
	if t.Failed() {
		return
	}
	walk(shinzoFord, 30600, 15, 11)
	talk("event69_1", 30600, 15, 10)
	if exCount(w, id, 19621) != 1 {
		t.Fatal("amulet missing")
	}
	panel(shinzoFord, "已有护身符")
	walk(shinzoGate, 30606, 28, 9)
	if exCount(w, id, 19621) != 1 {
		t.Fatal("spent before confirmation")
	}
	gate := lookup("king/event69_2", 30606, 29, 9)
	win, _ := exTalk(w, cl, id, gate)
	if win == nil || win.Buttons != BtnYesNo {
		t.Fatal("missing confirmation")
	}
	w.NpcWindowReply(id, gate.id, win.Seq, BtnYes, "")
	w.Do(func() {
		e := w.players[id]
		if e.floor != 30601 || e.x != 86 || e.y != 34 {
			t.Error("unexpected landing")
		}
	})
	if exCount(w, id, 19621) != 0 {
		t.Fatal("amulet not spent")
	}
	walk(shinzoFirst, 30602, 47, 24)
	talk("event69_4", 30602, 47, 23)
	if exCount(w, id, 19622) != 1 {
		t.Fatal("gold bead missing")
	}
	panel(shinzoFirst, "已有金珠")
	walk(shinzoBoss, 30605, 7, 10)
	if exCount(w, id, 19622) != 1 {
		t.Fatal("lost bead")
	}

	// Deliberately strong solo fixture. Exercise actual commands and the
	// post-battle map, not average win rate.
	boss := lookup("add80/king/event69_5.arg", 30605, 7, 9)
	w.Do(func() {
		e := w.players[id]
		w.rnd = rand.New(rand.NewPCG(1471, 1))
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
	})
	cl.take()
	talkYes(t, w, id, cl, boss)
	for range 100 {
		target := -1
		w.Do(func() {
			if ft := w.players[id].fight; ft != nil {
				for _, foe := range ft.b.F {
					if foe != nil && foe.Enemy() && foe.Alive() {
						target = foe.Slot
						break
					}
				}
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight != nil || e.floor != 30607 || e.x != 7 || e.y != 11 {
			t.Errorf("after battle %d %d,%d fight=%v", e.floor, e.x, e.y, e.fight != nil)
		}
		gold = e.char.Gold
	})
	if t.Failed() {
		return
	}
	king := lookup("add80/king/event69_6", 30607, 7, 9)
	win, _ = exTalk(w, cl, id, king)
	if win == nil {
		t.Fatal("no jade exchange")
	}
	exFinish(w, cl, id, king, win)
	if exCount(w, id, 19622) != 0 || exCount(w, id, 19623) != 1 {
		t.Fatal("missing jade")
	}
	walk(shinzoJade, 30602, 47, 24)
	if exCount(w, id, 19623) != 1 {
		t.Fatal("lost jade")
	}
	talk("event69_4", 30602, 47, 23)
	w.Do(func() {
		if !w.players[id].eventNow(70) {
			t.Error("missing next quest")
		}
	})
	if exCount(w, id, 19623) != 0 {
		t.Fatal("jade not turned in")
	}

	panel(shinzoJade, "已交黑玉，再和新藏")
	panel(shinzoExit, "再和新藏")
	talk("event69_4", 30602, 47, 23)
	w.Do(func() {
		if !w.players[id].eventDone(69) || !w.players[id].eventNow(70) {
			t.Error("missing final dialogue")
		}
	})
	panel(shinzoExit, "祖母")
	walk(shinzoExit, 5000, 45, 41)
	gold = 50000
	w.Do(func() { w.players[id].char.Gold = gold })
	panel(shinzoGrandma, "使用渔村羽毛")
	entry := gapEntry(t, w, cl, id, shinzoGrandma)
	if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "return_hub" }) {
		t.Fatalf("no return action: %s %+v", entry.Reason, entry.Gaps)
	}
	plan := func(action, key string) *proto.AssistPlanResult {
		cl.take()
		w.AssistPlan(id, proto.AssistPlanReq{Parts: []string{shinzoGrandma}, Action: action, PlanID: key})
		r, ok := find[*proto.AssistPlanResult](cl.take())
		if !ok || r.Gap != "" {
			t.Fatalf("hub %s: %+v", action, r)
		}
		return r
	}
	quote := plan("hub", "").Preview
	if !strings.Contains(quote.Title, "祖母") || quote.GoldBudget != 0 || quote.Ticket == "" {
		t.Fatalf("quote %+v", quote)
	}
	w.Do(func() {
		if w.players[id].char.Gold != gold {
			t.Error("preview spent money")
		}
	})
	if !plan("confirm-hub", quote.ID).Started {
		t.Fatal("no return")
	}
	gold -= quote.GoldBudget
	w.Do(func() {
		e := w.players[id]
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for i := 0; i < 400 && e.assistTask != nil; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.char.Gold != gold || e.floor != 2000 || e.assistTask != nil || e.eventDone(70) {
			t.Errorf("return %d %d", e.floor, e.char.Gold)
		}
	})
	if t.Failed() {
		return
	}
	walk(shinzoGrandma, 2000, 48, 48)
	talk("event69_7", 2000, 49, 47)
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(70) || !hasShinzoMarefia(e) || w.countItem(e, 19624) != 1 {
			t.Error("missing quest rewards")
		}
	})
	panel(shinzoGrandma, "已完成领取")
}

// A helper may be left in the original room, or travel with the winner.
// Neither route should require the leader's quest or consume an item.
func TestShinzoHelperExit(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, tc := range []struct {
		key      string
		floor, y int
	}{{shinzoReturn, 30605, 10}, {shinzoJade, 30607, 11}} {
		t.Run(tc.key, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "froghelper", tc.floor, 7, tc.y)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			var gold int
			var bag string
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e := w.players[id]
				e.char.Level = 100
				entry := proto.AssistScript{ID: tc.key}
				w.describeShinzo(e, &entry)
				if !strings.Contains(entry.Purpose, "帮打") || strings.Contains(entry.Purpose, "接委托") {
					t.Errorf("helper hint: %s", entry.Purpose)
				}
				e.setEventNow(69)
				w.describeShinzo(e, &entry)
				if !strings.Contains(entry.Purpose, "帮打") || !strings.Contains(entry.Purpose, "⑦") {
					t.Errorf("helper with quest: %s", entry.Purpose)
				}
				setFlag(&e.char.NowEvents, 69, false)
				gold, bag = e.char.Gold, e.inv.String()
				w.Rules.EncounterRate = 0
			})
			if t.Failed() {
				return
			}
			runAntelopeWalk(t, w, id, gold, tc.key, 30602, 47, 24, 0)
			if t.Failed() {
				return
			}
			runAntelopeWalk(t, w, id, gold, shinzoExit, 5000, 45, 41, 0)
			w.Do(func() {
				e := w.players[id]
				if e.inv.String() != bag || e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) {
					t.Error("helper inventory or quest changed")
				}
			})
		})
	}
}
