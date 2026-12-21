package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// A11 crosses Kinzo's bridge even with random encounters disabled.
func prepareJOTBridge(w *World, e *entity) {
	if isResident(e) {
		e.char.Charm = 100
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 45, 10000
		prepareNamidaTeam(w, e, pet)
	} else {
		e.char.Vital, e.char.Str, e.char.Tgh = 90, 100, 80
		e.char.HP, e.char.MP = w.maxHPMP(e)
	}
}

func fightJOTBridge(t *testing.T, w *World, e *entity, task *playerAssistTask) bool {
	t.Helper()
	if task.state != "paused" && e.fight == nil {
		return false
	}
	b := kinzoBattle
	n := b.guard(w, e, b.point)
	if n == nil || e.x != 479 || e.y != 506 || task.jot.next != 11 {
		t.Errorf("unexpected stop %d %d,%d %+v", e.floor, e.x, e.y, task.result())
		return false
	}
	if !isResident(e) {
		if task.state != "paused" || task.reason != assistReasonUser || task.detail != b.prompt || e.fight != nil {
			t.Error("expected a manual challenge on the north bank")
			return false
		}
		w.face(e, n)
		w.npcEnemyTalk(e, n)
		win := e.window
		if win == nil || win.npc != n.id || win.seq != seqNpcEnemyStart || win.buttons != BtnYesNo {
			t.Error("missing Kinzo challenge")
			return false
		}
		e.window = nil
		w.npcEnemyReply(e, n, win, BtnYes, "")
	}
	if e.fight == nil || e.fight.room.npc != n {
		t.Error("did not challenge Kinzo")
		return false
	}
	rexBattle(w, e)
	if e.fight != nil || !n.hidden() {
		t.Error("bridge still guarded after challenge")
		return false
	}
	if !isResident(e) {
		w.resumePlayerAssistTask(e, task, "过桥")
	}
	return true
}

func TestJOTRoute(t *testing.T) {
	for _, b := range []int{0, 1} {
		for _, ai := range []bool{false, true} {
			for _, stock := range []string{"single", "mixed", "empty", "full"} {
				t.Run(fmt.Sprintf("%d/resident=%t/%s", b, ai, stock), func(t *testing.T) {
					w, db, g := setup(t)
					c := newChar(t, db, "route", 3000, 85, 94)
					if !ai {
						w.Enter(c, &fakeClient{})
					}
					w.Do(func() {
						e := w.players[int(c.ID)]
						if ai {
							if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
								t.Error(err)
								return
							}
							w.EnableAIResidentExpeditions()
							e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3000, 85, 94)
						}
						w.Rules.EncounterRate = 0
						e.char.Level, e.char.Gold = 95, 50000
						e.char.HP, e.char.MP = w.maxHPMP(e)
						if b == 1 {
							e.setEventDone(2)
						} else {
							prepareJOTBridge(w, e)
						}
						flights := 4 - 2*b
						count := 0
						if stock != "empty" {
							w.addItem(e.inv, w.newItem(g.Items[13063]))
							count++
						}
						if stock == "mixed" || stock == "full" {
							n := 1
							if stock == "full" {
								n = flights
							}
							for range n {
								w.addItem(e.inv, w.newItem(g.Items[13043]))
								count++
							}
						}
						w.itemsChanged(e)
						before := e.pets.freeCount()
						now := w.now()
						w.now = func() time.Time { return now }
						a, _ := w.jotEntry(e)
						if a.Reason != "" || a.GoldBudget != (flights+1-count)*2000 {
							t.Errorf("offer %+v", a)
							return
						}
						cmd := proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: a.GoldBudget}
						var task *playerAssistTask
						if ai {
							w.chooseResidentIntent(e)
							bid := residentSelectedBid(e.aiActor.resident.intent)
							if bid.Quest != a.ID || !w.runResidentScoredAction(e, bid) {
								t.Errorf("resident selected %+v", bid)
								return
							}
							task = e.assistTask
						} else {
							noMoney := cmd
							noMoney.ConfirmGold = false
							noItems := cmd
							noItems.ConfirmItems = nil
							badCommands := []proto.AssistTaskControl{noItems}
							if a.GoldBudget > 0 {
								badCommands = append(badCommands, noMoney)
							}
							if stock == "mixed" {
								swap := cmd
								swap.ConfirmItems = append([]int(nil), a.MaterialIDs...)
								swap.ConfirmItems[1], swap.ConfirmItems[2] = swap.ConfirmItems[2], swap.ConfirmItems[1]
								badCommands = append(badCommands, swap)
							}
							for _, bad := range badCommands {
								if _, result := w.startAssistTask(e, bad); e.assistTask != nil || e.char.Gold != 50000 || w.hasItem(e, 2552) {
									t.Errorf("unconfirmed start %+v", result)
									return
								}
							}
							var res assistTaskResult
							task, res = w.startAssistTask(e, cmd)
							if task == nil {
								t.Errorf("%+v", res)
								return
							}
						}
						k := w.currentQuestKnowledge(e)
						want := 2
						if stock == "empty" {
							want = 3
						}
						if k == nil || k.NeedFree != want || !strings.Contains(k.Next, "报名") || (k.Phase == "restock") != (stock == "empty") || !strings.Contains(a.Purpose, fmt.Sprintf("%d 格背包", want)) {
							t.Errorf("start guide %+v %+v", a, k)
							return
						}
						seen := [14]bool{}
						returns, fights := 0, 0
						resumed := false
						for i := 0; i < 14000 && task.state == "running"; i++ {
							r := task.jot
							if !seen[r.next] || r.fly {
								seen[r.next] = true
								guide := w.currentQuestKnowledge(e)
								help := w.assistHelpPlan(e, task).QuestKnowledge
								if help == nil || help.JOT == nil || *help.JOT != jotFact(b, r.next) || guide == nil || guide.JOT == nil || *guide.JOT != *help.JOT {
									t.Errorf("station %d help=%+v guide=%+v", r.next, help, guide)
									return
								}
								if guide == nil || guide.Phase == "unconfirmed" || !strings.Contains(guide.Next, w.jotProgressText(*r)) || (guide.Phase == "flight") != r.fly {
									t.Errorf("stage %d %+v", r.next, guide)
									return
								}
								if r.fly {
									returns++
								}
							}
							now = now.Add(time.Second)
							e.stepTokens = 2
							w.advanceAssistTask(e, task)
							if fightJOTBridge(t, w, e, task) {
								fights++
							}
							if ai {
								w.stepResidentSharedAssist(e)
							} else if !resumed && task.jot.buy {
								w.finishPlayerAssistTask(e, "stopped", "中途停止")
								entry, _ := w.jotEntry(e)
								cmd.ConfirmItems, cmd.GoldLimit = entry.MaterialIDs, entry.GoldBudget
								var res assistTaskResult
								task, res = w.startAssistTask(e, cmd)
								if task == nil {
									t.Errorf("resume %+v", res)
									return
								}
								resumed = true
							}
						}
						if fights != 1-b {
							t.Errorf("branch %d Kinzo fights %d", b, fights)
						}
						if slices.Contains(seen[:], false) || returns != flights {
							t.Errorf("coverage %v flights %d", seen, returns)
						}
						if task.state != "done" || e.pets.freeCount() != before-1 || e.char.Gold != 50000-a.GoldBudget || w.countItem(e, 13063)+w.countItem(e, 13043) != 1 || w.hasItem(e, 2564) {
							t.Errorf("%+v at %d %d,%d gold=%d %+v", task.result(), e.floor, e.x, e.y, e.char.Gold, task.jot)
						}
					})
					if !w.Flush(8*time.Second) || w.Panics() != 0 {
						t.Error("world failed")
					}
				})
			}
		}
	}

}

func TestJOTRestock(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "restock", 3000, 93, 94)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Gold = 20000
		w.addItem(e.inv, w.newItem(g.Items[2555]))
		w.itemsChanged(e)
	})
	w.AssistCatalog(int(c.ID))
	w.Do(func() {
		e := w.players[int(c.ID)]
		catalog, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Error("missing catalog")
			return
		}
		var entry proto.AssistScript
		for _, a := range catalog.Scripts {
			if a.ID == jotA {
				entry = a
			}
		}
		if entry.Reason != "" || entry.GoldBudget != 8000 {
			t.Errorf("wrong quote %+v", entry)
			return
		}
		cmd := proto.AssistTaskControl{ID: entry.ID, ConfirmItems: entry.MaterialIDs, ConfirmGold: true, GoldLimit: entry.GoldBudget}
		start := func() *playerAssistTask {
			task, result := w.startAssistTask(e, cmd)
			if task == nil {
				t.Errorf("start %+v", result)
			}
			return task
		}
		for _, bad := range []string{"wares", "funds", "full", "stone", "budget", "spare"} {
			task := start()
			if task == nil {
				return
			}
			old := parseInventory(e.inv.String())
			switch bad {
			case "wares":
				w.addItem(e.inv, w.newItem(g.Items[1528]))
			case "funds":
				e.char.Gold = 1999
			case "full":
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					if e.inv[i] == nil {
						e.inv[i] = w.newItem(g.Items[13043])
					}
				}
			case "stone":
				w.addItem(e.inv, w.newItem(g.Items[2556]))
			case "budget":
				task.goldRemaining = 0
			case "spare":
				w.addItem(e.inv, w.newItem(g.Items[13063]))
			}
			gold, items := e.char.Gold, e.inv.String()
			w.advanceAssistTask(e, task)
			if e.char.Gold != gold || e.inv.String() != items || (bad == "spare") != (task.state == "running") {
				t.Errorf("%s %+v", bad, task.result())
			}
			if e.assistTask != nil {
				w.finishPlayerAssistTask(e, "stopped", "stop")
			}
			e.inv, e.char.Gold = old, 20000
		}
		task := start()
		if task == nil {
			return
		}
		w.advanceAssistTask(e, task)
		w.finishPlayerAssistTask(e, "stopped", "断线")
		if !w.Flush(8 * time.Second) {
			t.Error("flush")
			return
		}
		got, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil || got.Gold != 18000 || got.Items != e.inv.String() {
			t.Error("restock save")
			return
		}
		e.inv, e.char.Gold = parseInventory(got.Items), got.Gold
		entry, run := w.jotEntry(e)
		if run.buy || run.fly || entry.GoldBudget != 6000 || w.countItem(e, 13063) != 1 {
			t.Errorf("replay %+v", run)
		}
	})
	if w.Panics() != 0 {
		t.Error("world failed")
	}
}

// Use the real logout writer and the same resume_checkpoint command as H5.
// Logout twice around A3 and once after the last refill, when no flight remains.
func TestJOTReconnect(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed=%t", mixed), func(t *testing.T) { jotReconnect(t, mixed) })
	}
}

func jotReconnect(t *testing.T, mixed bool) {
	w, db, g := setup(t)
	c := newChar(t, db, "jot-return", 3000, 85, 94)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold = 95, 50000
		prepareJOTBridge(w, e)
		w.Rules.EncounterRate = 0
		w.addItem(e.inv, w.newItem(g.Items[13063]))
		if mixed {
			w.addItem(e.inv, w.newItem(g.Items[13043]))
		}
		w.itemsChanged(e)
	})
	tickets, budget := []int{2552, 13063, 13063, 13063, 13063}, 8000
	if mixed {
		tickets, budget = []int{2552, 13063, 13043, 13063, 13063}, 6000
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: jotA, ConfirmItems: tickets, ConfirmGold: true, GoldLimit: budget})
	type checkpoint struct {
		next, gold int
		buy        bool
	}
	checks := []checkpoint{{4, 50000, true}, {4, 48000, false}, {13, 42000, false}}
	if mixed {
		checks = []checkpoint{{4, 50000, false}, {5, 50000, true}, {5, 48000, false}, {13, 44000, false}}
	}
	fights := 0
	for _, test := range checks {
		w.Do(func() {
			e := w.players[id]
			old := w.now
			defer func() { w.now = old }()
			now := old()
			w.now = func() time.Time { return now }
			for range 14000 {
				task := e.assistTask
				if task == nil || task.state != "running" {
					break
				}
				r := task.jot
				if r.next == test.next && !r.fly && r.buy == test.buy && e.char.Gold == test.gold {
					return
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.tickPlayerAssistTasks()
				if fightJOTBridge(t, w, e, task) {
					fights++
				}
			}
			t.Errorf("missed checkpoint %+v at %d %d,%d", test, e.floor, e.x, e.y)
		})
		if t.Failed() {
			return
		}
		<-w.Leave(id, client)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil || saved.Gold != test.gold {
			t.Fatalf("saved gold %d %v", saved.Gold, err)
		}
		client = &fakeClient{}
		w.Enter(saved, client)
		offer := waitAssistCheckpointOffer(t, w, client)
		if offer == nil || offer.ID != jotA || offer.Step != test.next+1 {
			t.Fatalf("wrong offer %+v", offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		w.Do(func() {
			e := w.players[id]
			task := e.assistTask
			if task == nil || task.resumed == nil || task.jot.next != test.next || task.jot.buy != test.buy || task.jot.fly || task.goldRemaining != test.gold-(50000-budget) || e.char.Gold != test.gold || (preferredQuestFeather(e, 13063, 13043) < 0) != test.buy {
				t.Errorf("resume %+v refused or changed payment", test)
			} else if mixed && test.next == 4 && !slices.Equal(task.jot.flights, []int{13043, 13063, 13063}) {
				t.Errorf("wrong remaining tickets %v", task.jot.flights)
			}
		})
		if t.Failed() {
			return
		}
	}
	if fights != 1 {
		t.Errorf("Kinzo fights %d", fights)
	}
}

func TestJOTMixedConsent(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "jot-mixed", 3000, 85, 94)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 0
		for range 5 {
			w.addItem(e.inv, w.newItem(g.Items[13043]))
		}
		a, r := w.jotEntry(e)
		if a.Reason != "" || a.GoldBudget != 0 || len(r.flights) != 4 || len(a.MaterialIDs) != 5 {
			t.Errorf("offer %+v", a)
			return
		}
		slot := w.addItem(e.inv, w.newItem(g.Items[1528]))
		if a, _ := w.jotEntry(e); a.Reason == "" {
			t.Error("cargo allowed on prepaid route")
		}
		e.inv[slot] = nil
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs})
		if task == nil {
			t.Error(out)
			return
		}
		floor := e.floor
		e.floor = 5000
		if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "已离开") {
			t.Errorf("off route %+v", k)
		}
		e.floor = floor
		w.addItem(e.inv, w.newItem(g.Items[13063]))
		if k := w.assistQuestKnowledge(e, task); k == nil || k.JOT != nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "预算已变化") {
			t.Errorf("changed tickets %+v", k)
		}
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("changed flight saved")
		}
		w.stepJOT(e, task)
		if e.assistTask != nil || w.countItem(e, 13043) != 5 || w.countItem(e, 13063) != 1 || w.hasItem(e, 2552) {
			t.Error("changed flight continued")
		}
	})
}

func TestJOTLegacyReturnCheckpoint(t *testing.T) {
	for _, when := range []string{"none", "before-logout", "after-login"} {
		moved := when != "none"
		t.Run(when, func(t *testing.T) {
			w, db, g := setup(t)
			stop := jotRoutes[0][3]
			floor, x, y := 3000, 94, 97
			if moved {
				floor, x, y = stop.floor, stop.x, stop.y
			}
			c := newChar(t, db, "jot-legacy", floor, x, y)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				budget := 6000
				if when == "before-logout" {
					budget = 8000
				}
				e.char.Gold = budget
				for _, id := range []int{2555, 13063} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				if when == "after-login" {
					w.addItem(e.inv, w.newItem(g.Items[13063]))
				}
				a, r := w.jotEntry(e)
				if a.GoldBudget != budget || a.Reason != "" || r.fly != moved {
					t.Errorf("fixture %+v", a)
					return
				}
				cp := w.newScriptCheckpoint(e, jotA, a.Title, 5)
				if when != "before-logout" {
					cp.Floor, cp.X, cp.Y = 3000, 94, 97
				}
				cp.Assist = &assistTaskResume{Command: proto.AssistTaskControl{Action: "start", ID: jotA, ConfirmGold: true, GoldLimit: budget, ConfirmItems: []int{2555, 13063}}}
				e.assistOffer, e.assistCheckpointStored = cp, true
				before := e.inv.String()
				w.resumeAssistCheckpoint(e)
				if moved {
					if e.assistTask != nil || e.assistOffer != nil || e.inv.String() != before || e.char.Gold != budget {
						t.Error("legacy offer allowed a repeat flight")
					}
				} else if e.assistTask == nil || e.assistTask.resumed == nil || len(e.assistTask.jot.flights) != 3 {
					t.Error("legitimate legacy return rejected")
				}
			})
		})
	}
}

func TestJOTCurrentPendingFlight(t *testing.T) {
	w, db, g := setup(t)
	stop := jotRoutes[0][12]
	c := newChar(t, db, "jot-last", stop.floor, stop.x, stop.y)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 2000
		for _, id := range []int{2564, 13063} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		a, r := w.jotEntry(e)
		if !r.fly || len(r.flights) != 1 || a.Reason != "" {
			t.Errorf("last flight %+v", a)
			return
		}
		task, out := w.startAssistTask(e, proto.AssistTaskControl{Action: "start", ID: jotA, ConfirmGold: true, GoldLimit: 2000, ConfirmItems: a.MaterialIDs})
		if task == nil {
			t.Error(out)
			return
		}
		cp := w.assistTaskCheckpoint(e, task)
		if cp == nil || cp.Assist.RouteHash != "jot:1" {
			t.Error("missing flight count")
			return
		}
		w.finishPlayerAssistTask(e, "stopped", "pause")
		e.assistOffer, e.assistCheckpointStored = cp, true
		w.resumeAssistCheckpoint(e)
		if e.assistTask == nil || e.assistTask.resumed == nil || !e.assistTask.jot.fly {
			t.Error("new pending flight was refused")
		}
	})
}

func TestJOTPreparation(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "jot-prep", 3000, 85, 94)
	w.Enter(c, &fakeClient{})
	checked := false
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 500
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{}
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(g.Items[1507])
		}
		for _, diff := range []string{"9500", "5500"} {
			entry, _ := w.jotEntry(e)
			for _, part := range []string{"宠栏还差 1 格", "背包需 3 格，还差 3 格", "还差 " + diff + " 石币"} {
				if !strings.Contains(entry.Reason, part) {
					t.Errorf("missing %q in %s", part, entry.Reason)
				}
			}
			k := w.questKnowledgeFor(e, entry.ID)
			if k == nil || k.Phase != "unconfirmed" || k.Next != entry.Reason {
				t.Errorf("prep guide %+v", k)
			}
			e.setEventDone(2)
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("incomplete preparation")
	}
}

func TestJOTRemovedSpare(t *testing.T) {
	w, db, g := setup(t)
	stop := jotRoutes[0][12]
	c := newChar(t, db, "jot-spare", stop.floor, stop.x, stop.y)
	w.Enter(c, &fakeClient{})
	checked := false
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 5000
		for _, id := range []int{2564, 13063} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		a, r := w.jotEntry(e)
		if a.Reason != "" || !r.fly || a.GoldBudget != 2000 {
			t.Errorf("offer %+v", a)
			return
		}
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 2000})
		if task == nil {
			t.Error(out)
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[13043]))
		w.stepJOT(e, task)
		w.stepJOT(e, task)
		k := w.assistQuestKnowledge(e, task)
		slot := preferredQuestFeather(e, 13063, 13043)
		if e.floor != 3000 || task.jot.buy || k == nil || k.Phase != "route" || slot < 0 || e.inv[slot].ID != 13043 {
			t.Errorf("return %+v", k)
			return
		}
		cp := w.assistTaskCheckpoint(e, task)
		if task.goldRemaining != 2000 || cp == nil || cp.Assist.Command.GoldLimit != 0 || cp.Assist.Command.ConfirmGold {
			t.Error("spare retained budget")
			return
		}
		e.inv[slot] = nil
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("saved stale spare")
		}
		k = w.assistQuestKnowledge(e, task)
		if k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "备用羽毛") {
			t.Errorf("missing spare %+v", k)
		}
		w.stepJOT(e, task)
		if task.state != "stopped" || !w.hasItem(e, 2564) || e.char.Gold != 5000 || w.hasItem(e, 13063) {
			t.Errorf("changed consent %+v", task.result())
		}
		e.assistOffer, e.assistCheckpointStored = cp, true
		w.resumeAssistCheckpoint(e)
		if e.assistTask != nil || !w.hasItem(e, 2564) || e.char.Gold != 5000 {
			t.Error("resumed spent authorization")
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("incomplete spare check")
	}
}

func TestJOTFinalLegSpare(t *testing.T) {
	for _, stop := range []jotPoint{{200, 563, 378, 0}, {4000, 54, 47, 0}} {
		t.Run(fmt.Sprint(stop.floor), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "jot-finish", stop.floor, stop.x, stop.y)
			w.Enter(c, &fakeClient{})
			checked := false
			exChar(w, int(c.ID), func(e *entity) {
				e.char.Gold = 5000
				w.addItem(e.inv, w.newItem(g.Items[2564]))
				slot := w.addItem(e.inv, w.newItem(g.Items[13063]))
				a, _ := w.jotEntry(e)
				cmd := proto.AssistTaskControl{Action: "start", ID: jotA, ConfirmItems: a.MaterialIDs}
				task, out := w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(out)
					return
				}
				cp := w.assistTaskCheckpoint(e, task)
				if cp == nil {
					t.Error("missing checkpoint")
					return
				}
				e.inv[slot] = nil
				if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "unconfirmed" || w.assistTaskCheckpoint(e, task) != nil {
					t.Errorf("lost spare %+v", k)
				}
				w.stepJOT(e, task)
				e.assistOffer, e.assistCheckpointStored = cp, true
				w.resumeAssistCheckpoint(e)
				if e.assistTask != nil || e.assistOffer != nil || !w.hasItem(e, 2564) || e.char.Gold != 5000 {
					t.Error("stale consent")
				}
				a, r := w.jotEntry(e)
				if a.Reason != "" || !r.withoutSpare || a.GoldBudget != 0 || !strings.Contains(a.Purpose, "没有备用") {
					t.Errorf("fresh last leg %+v", a)
				}
				task, out = w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(out)
					return
				}
				cp = w.assistTaskCheckpoint(e, task)
				if cp == nil || cp.Assist.RouteHash != "jot:0:walk" {
					t.Error("missing walk checkpoint")
					return
				}
				w.finishPlayerAssistTask(e, "stopped", "pause")
				e.assistOffer, e.assistCheckpointStored = cp, true
				w.resumeAssistCheckpoint(e)
				if e.assistTask == nil || !e.assistTask.jot.withoutSpare || e.char.Gold != 5000 {
					t.Error("fresh walk did not resume")
				}
				checked = true
			})
			if !checked || w.Panics() != 0 {
				t.Fatal("incomplete last leg")
			}
		})
	}
}
