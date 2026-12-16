package world

import (
	"fmt"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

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
						resumed := false
						for i := 0; i < 14000 && task.state == "running"; i++ {
							now = now.Add(time.Second)
							e.stepTokens = 2
							w.advanceAssistTask(e, task)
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
	w, db, g := setup(t)
	c := newChar(t, db, "jot-return", 3000, 85, 94)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold = 95, 50000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.EncounterRate = 0
		w.addItem(e.inv, w.newItem(g.Items[13063]))
		w.itemsChanged(e)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: jotA, ConfirmItems: []int{2552, 13063}, ConfirmGold: true, GoldLimit: 8000})
	for _, test := range []struct {
		next, gold int
		buy        bool
	}{{4, 50000, true}, {4, 48000, false}, {13, 42000, false}} {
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
			if task == nil || task.resumed == nil || task.jot.next != test.next || task.jot.buy != test.buy || task.jot.fly || task.goldRemaining != test.gold-42000 || e.char.Gold != test.gold || (w.countItem(e, 13063) == 0) != test.buy {
				t.Errorf("resume %+v refused or changed payment", test)
			}
		})
		if t.Failed() {
			return
		}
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
		w.addItem(e.inv, w.newItem(g.Items[13063]))
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("changed flight saved")
		}
		w.stepJOT(e, task)
		if e.assistTask != nil || w.countItem(e, 13043) != 5 || w.countItem(e, 13063) != 1 || w.hasItem(e, 2552) {
			t.Error("changed flight continued")
		}
	})
}
