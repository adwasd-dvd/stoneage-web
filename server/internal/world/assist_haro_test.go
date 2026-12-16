package world

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestHaroRoute(t *testing.T) {
	for _, ai := range []bool{false, true} {
		for _, ticket := range []int{0, 13069, 13049} {
			stock := ticket != 0
			t.Run(fmt.Sprintf("resident=%t/ticket=%d", ai, ticket), func(t *testing.T) {
				w, db, g := setup(t)
				c := newChar(t, db, "route", 3100, 81, 70)
				cl := &fakeClient{}
				cost := 2000
				if stock {
					cost = 0
				}
				if !ai {
					w.Enter(c, cl)
				}
				w.Do(func() {
					e := w.players[int(c.ID)]
					if ai {
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return
						}
						w.EnableAIResidentExpeditions()
						e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3100, 81, 70)
					}
					w.Rules.EncounterRate = 0
					e.char.Level, e.char.Gold = 95, 50000
					e.char.HP, e.char.MP = w.maxHPMP(e)
					if stock {
						w.addItem(e.inv, w.newItem(g.Items[ticket]))
					}
					now := w.now()
					w.now = func() time.Time { return now }
					a, _ := w.haroEntry(e)
					if stock && !sameIntSet(a.MaterialIDs, []int{2401, ticket}) || a.GoldBudget != cost || (a.Ticket != "") == stock || a.Reason != "" {
						t.Errorf("entry %+v", a)
						return
					}
					cmd := proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: cost}
					if ai {
						w.chooseResidentIntent(e)
						bid := residentSelectedBid(e.aiActor.resident.intent)
						if bid.Quest != a.ID || !w.runResidentScoredAction(e, bid) {
							t.Errorf("resident selected %+v", bid)
							return
						}
					} else {
						noItems := cmd
						noItems.ConfirmItems = nil
						bad := []proto.AssistTaskControl{noItems}
						if !stock {
							noGold := cmd
							noGold.ConfirmGold = false
							low := cmd
							low.GoldLimit--
							noTicket := cmd
							noTicket.ConfirmTicket = false
							bad = append(bad, noGold, low, noTicket)
						}
						for _, b := range bad {
							if task, _ := w.startAssistTask(e, b); task != nil || e.char.Gold != 50000 || e.eventNow(1) {
								t.Error("unconfirmed start")
								return
							}
						}
						if task, res := w.startAssistTask(e, cmd); task == nil {
							t.Errorf("start %+v", res)
							return
						}
					}
					task := e.assistTask
					for i := 0; i < 2000 && task.state == "running"; i++ {
						now = now.Add(time.Second)
						e.stepTokens = 2
						w.advanceAssistTask(e, task)
						if ai {
							w.stepResidentSharedAssist(e)
						}
					}
					if task.state != "done" || e.char.Gold != 50000-cost || !e.eventDone(1) || w.countItem(e, 2427) != 1 || w.hasItem(e, 2401) || w.hasItem(e, 13069) || w.hasItem(e, 13049) {
						t.Errorf("state %+v at %d %d,%d phase %d gold %d", task.result(), e.floor, e.x, e.y, task.haro, e.char.Gold)
					}
				})
				if !w.Flush(8*time.Second) || w.Panics() != 0 {
					t.Fatal("world failed")
				}
				if ai && !t.Failed() {
					next := New(g, db, slog.Default(), 1)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					next.EnableAIResidentExpeditions()
					p := next.aiActors.profiles[aiCompanionProfiles]
					e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
					if e == nil || !e.eventDone(1) || e.char.Gold != 50000-cost || next.countItem(e, 2427) != 1 || next.hasItem(e, 2401) || next.hasItem(e, 13069) || next.hasItem(e, 13049) {
						t.Fatal("lost resident settlement on reload")
					}
					if _, v := next.residentHaro(e); v != 0 {
						t.Error("duplicate resident bid")
					}
				}
			})
		}
	}
}

func TestHaroRouteReconnect(t *testing.T) {
	for _, group := range []bool{false, true} {
		t.Run(fmt.Sprintf("group=%t", group), func(t *testing.T) { haroReconnect(t, group) })
	}
}

func haroReconnect(t *testing.T, group bool) {
	ticket, cost := 13069, 2000
	if group {
		ticket, cost = 13049, 0
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "herb-login", 3100, 81, 70)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	exChar(w, id, func(e *entity) {
		e.char.Level, e.char.Gold = 95, 5000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.EncounterRate = 0
		if group {
			w.addItem(e.inv, w.newItem(w.game.Items[ticket]))
			w.itemsChanged(e)
		}
	})
	w.AssistCatalog(id)
	list, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("catalog")
	}
	var entry proto.AssistScript
	for _, a := range list.Scripts {
		if a.ID == haroID {
			entry = a
		}
	}
	if entry.Reason != "" || (entry.Ticket == "") != group || entry.GoldBudget != cost || !sameIntSet(entry.MaterialIDs, []int{2401, ticket}) {
		t.Fatalf("catalog %+v", entry)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: haroID, ConfirmTicket: !group, ConfirmGold: !group, GoldLimit: cost, ConfirmItems: entry.MaterialIDs})
	for _, phase := range []haroPhase{haroRequest, haroReturn, haroDeliver, 0} {
		exChar(w, id, func(e *entity) {
			old := w.now
			defer func() { w.now = old }()
			now := old()
			w.now = func() time.Time { return now }
			for range 2000 {
				task := e.assistTask
				if task == nil || task.state != "running" {
					break
				}
				if task.haro == phase {
					return
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.tickPlayerAssistTasks()
			}
			if phase != 0 || !e.eventDone(1) || w.countItem(e, 2427) != 1 {
				t.Errorf("missed phase %d at %d %d,%d", phase, e.floor, e.x, e.y)
			}
		})
		if t.Failed() {
			return
		}
		<-w.Leave(id, client)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil || saved.Gold != 5000-cost {
			t.Fatalf("saved gold %d %v", saved.Gold, err)
		}
		client = &fakeClient{}
		w.Enter(saved, client)
		if phase == 0 {
			if exCount(w, id, 2427) != 1 || exCount(w, id, 2401) != 0 || exCount(w, id, ticket) != 0 {
				t.Fatal("bad final inventory")
			}
			return
		}
		offer := waitAssistCheckpointOffer(t, w, client)
		if offer == nil || offer.ID != haroID || offer.Step != int(phase) {
			t.Fatalf("phase %d wrong offer %+v", phase, offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			task := e.assistTask
			if task == nil || task.resumed == nil || task.haro != phase || task.goldRemaining != 0 || e.char.Gold != 5000-cost {
				t.Errorf("resume phase %d refused or changed payment", phase)
			}
		})
		if t.Failed() {
			return
		}
	}
}

func TestHaroRouteGuards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "guards", 3100, 82, 72)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 5000
		a, _ := w.haroEntry(e)
		command := proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: a.GoldBudget}
		for _, change := range []string{"wares", "balance", "salt", "replacement", "powder", "ingredients", "script", "budget", "full", "stock"} {
			e.char.Gold = 5000
			e.clearEvent(87)
			e.inv = &inventory{}
			_, doc := w.haroNPC(true)
			task, res := w.startAssistTask(e, command)
			if task == nil || doc == nil {
				t.Errorf("start %+v", res)
				return
			}
			original := doc.npc
			switch change {
			case "wares":
				w.addItem(e.inv, w.newItem(g.Items[1528]))
			case "balance":
				e.char.Gold = 1999
			case "salt":
				e.setEventNow(87)
			case "replacement":
				e.setEventDone(87)
			case "powder":
				w.addItem(e.inv, w.newItem(g.Items[1984]))
			case "ingredients":
				w.addItem(e.inv, w.newItem(g.Items[1982]))
				w.addItem(e.inv, w.newItem(g.Items[1983]))
			case "script":
				edit := *original
				edit.Arg += "\nGetStone:1"
				doc.npc = &edit
			case "budget":
				task.goldRemaining = 1999
			case "full":
				for w.freeBagSlots(e) > 1 {
					w.addItem(e.inv, w.newItem(g.Items[1501]))
				}
			case "stock":
				w.addItem(e.inv, w.newItem(g.Items[13069]))
			}
			gold, items := e.char.Gold, e.inv.String()
			w.advanceAssistTask(e, task)
			doc.npc = original
			if e.assistTask != nil || e.char.Gold != gold || e.inv.String() != items || e.eventNow(1) {
				t.Errorf("%s: %+v", change, task.result())
				return
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world failed")
	}
}

func TestHaroRouteReplacement(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "replacement", 3100, 81, 70)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		w.addItem(e.inv, w.newItem(g.Items[13069]))
		a, _ := w.haroEntry(e)
		cmd := proto.AssistTaskControl{ID: haroID, ConfirmItems: a.MaterialIDs}
		cp := w.newScriptCheckpoint(e, haroID, a.Title, int(haroRequest))
		cp.Assist = &assistTaskResume{Command: cmd}
		e.assistOffer, e.assistCheckpointStored = cp, true
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: haroID}); task != nil || e.assistOffer != cp {
			t.Error("rejected start discarded offer")
		}
		if task, _ := w.startAssistTask(e, cmd); task == nil || e.assistOffer != nil || e.assistCheckpointStored || e.supersededLoginProgram != haroID {
			t.Error("replacement kept stale offer")
		}
	})
}

func TestHaroTicketChange(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "herb-switch", 3100, 81, 70)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		w.addItem(e.inv, w.newItem(g.Items[13049]))
		a, p := w.haroEntry(e)
		if p != haroRequest || a.GoldBudget != 0 || a.Ticket != "" || !sameIntSet(a.MaterialIDs, []int{2401, 13049}) {
			t.Errorf("group %+v", a)
			return
		}
		cmd := proto.AssistTaskControl{ID: haroID, ConfirmItems: a.MaterialIDs}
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
		w.addItem(e.inv, w.newItem(g.Items[13069]))
		if a, _ := w.haroEntry(e); !sameIntSet(a.MaterialIDs, []int{2401, 13069}) {
			t.Errorf("single not preferred %+v", a)
		}
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("ticket change saved without consent")
		}
		w.stepHaro(e, task)
		if e.assistTask != nil || e.eventNow(1) {
			t.Error("continued after switch")
			return
		}
		e.assistOffer, e.assistCheckpointStored = cp, true
		w.resumeAssistCheckpoint(e)
		if e.assistTask != nil || !w.hasItem(e, 13069) || !w.hasItem(e, 13049) {
			t.Error("stale checkpoint authorized new ticket")
		}
	})
}
