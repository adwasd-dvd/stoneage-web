package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestNorth37YamRoad(t *testing.T) {
	for _, name := range []string{"walk", "fly", "back", "return", "resident", "reload", "resident-flight", "low-gold", "resident-reserve"} {
		t.Run(name, func(t *testing.T) {
			w, db, _ := setup(t)
			gemLibrary(t, w)
			f, x, y := 10605, 40, 36
			if name == "back" || name == "return" {
				f, x, y = 1400, 69, 90
			}
			c := newChar(t, db, "oreyam", f, x, y)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				w := w
				if name == "resident" || name == "reload" || name == "resident-flight" || name == "resident-reserve" {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					gemLibrary(t, w)
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], f, x, y)
				}
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				for _, i := range []int{4, 9, 10, 11, 12, 38} {
					e.setEventDone(i)
				}
				ids := []int{2474, 2477, 13041, 13052, 13050, 2415, 2697}
				if name == "fly" || name == "resident-flight" || name == "low-gold" || name == "resident-reserve" {
					ids = append(ids, 13070, 13072)
				}
				if f == 1400 {
					ids = append(ids, 2448)
					e.setEventDone(3)
					e.setEventDone(5)
				}
				if name == "return" || name == "resident-flight" {
					ids = append(ids, 13061)
				}
				for _, i := range ids {
					w.addItem(e.inv, w.newItem(w.game.Items[i]))
				}
				preserve := name == "low-gold" || name == "resident-reserve"
				if preserve {
					e.char.Gold = 1999
					if isResident(e) {
						e.char.Gold = 2000
					}
				}
				if name == "resident-flight" || name == "resident" {
					pet := w.petAt(e, e.pets.Battle)
					prevHP := pet.HP
					pet.HP = w.petMaxHP(pet) * 8 / 10
					before := w.countItem(e, 1507)
					gold := e.char.Gold
					if name == "resident" {
						e.char.Gold = 0
						if w.prepareYamBridge(e) || before != w.countItem(e, 1507) {
							t.Error("spent medicine without fare")
						}
						e.char.Gold = gold
						if w.sotBridgeCanPass(e) || !w.prepareYamBridge(e) || !w.sotBridgeCanPass(e) || w.countItem(e, 1507) != before-1 || w.prepareYamBridge(e) {
							t.Error("bridge treatment", pet.HP, w.petMaxHP(pet))
						}
					} else if w.prepareYamBridge(e) || w.countItem(e, 1507) != before {
						t.Error("spent medicine before direct flight")
					}
					pet.HP = prevHP
				}
				startGold := e.char.Gold
				a := w.yamTripEntry(e)
				if preserve && (a.GoldBudget != 0 || len(a.MaterialIDs) != 0) {
					t.Error("spending reserved fare")
					return
				}
				if a.Reason != "" {
					t.Error(a.Reason)
					return
				}
				trip := func() bool {
					a = w.yamTripEntry(e)
					if isResident(e) {
						w.chooseResidentIntent(e)
						bid := residentSelectedBid(e.aiActor.resident.intent)
						if bid.Quest != yamTripID || !w.runResidentScoredAction(e, bid) {
							t.Errorf("bid %s %s in %d: %s", bid.Goal, bid.Quest, e.floor, a.Reason)
							return false
						}
					} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, GoldLimit: a.GoldBudget, ConfirmGold: true}); task == nil {
						t.Error(out)
						return false
					}
					runGemTest(t, w, e, 0)
					return !t.Failed()
				}
				if isResident(e) && !preserve {
					gold := e.char.Gold
					e.char.Gold = a.GoldBudget - 1
					if low, v := w.residentYamTrip(e); v > 0 && (low.GoldBudget != 0 || len(low.MaterialIDs) != 0) {
						t.Error("resident overspend")
					}
					e.char.Gold = gold
				}
				if !trip() {
					return
				}
				if f == 10605 {
					if name == "reload" {
						w.saveAIActor(e)
						if !w.Flush(8 * time.Second) {
							t.Error("save")
							return
						}
						w = New(w.game, db, w.log, 1)
						defer close(w.saves)
						defer w.Flush(8 * time.Second)
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return
						}
						gemLibrary(t, w)
						w.EnableAIResidentExpeditions()
						a := w.aiActors.profiles[aiCompanionProfiles]
						w.startAIResident(a)
						e = a.entity
						if e == nil || e.floor != 1400 || e.char.Gold != 46000 || w.countItem(e, 13070) != 1 || w.countItem(e, 13072) != 1 {
							t.Error("reload")
							return
						}
					}
					clock := w.now
					defer func() { w.now = clock }()
					if !playYam(t, w, e) {
						return
					}
					if !trip() {
						return
					}
				}
				want := 50000
				if f == 10605 {
					want -= 4000
				}
				if name == "fly" || name == "resident-flight" {
					want += 2000
				}
				if preserve {
					want = startGold
				}
				if e.char.Gold != want || w.hasItem(e, 13061) {
					t.Error("cost", e.char.Gold)
				}
				for _, i := range []int{13041, 13050, 13052, 2415, 2697, 2474, 2477, 2448} {
					if w.countItem(e, i) != 1 {
						t.Error("lost", i)
					}
				}
				if e.floor != 1000 || !w.hasItem(e, 2448) {
					t.Error("landing")
				}
				if name == "resident-flight" || name == "resident" {
					x, y := 50, 117
					if name == "resident-flight" {
						x, y = 92, 99
					}
					if e.x != x || e.y != y {
						t.Error("arrival", e.x, e.y)
						return
					}
					north37Continue(t, w, e, 14)
					if !e.eventDone(13) || !w.hasItem(e, 2450) {
						t.Error("missing Sadon reward")
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func playYam(t *testing.T, w *World, e *entity) bool {
	now := w.now()
	if e.lastStep.After(now) {
		now = e.lastStep
	}

	w.now = func() time.Time { return now }
	ai := isResident(e)
	var task *playerAssistTask
	if ai {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != yamPlan || !w.runResidentScoredAction(e, bid) {
			t.Errorf("axe bid %+v", bid)
			return false
		}
	} else {
		var result assistTaskResult
		task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + yamPlan, ConfirmItems: []int{2416, 2423}})
		if task == nil {
			t.Error(result)
			return false
		}
	}
	prompts := 0
	for range 2000 {
		now = now.Add(250 * time.Millisecond)
		e.stepTokens = 2
		if ai {
			if e.aiActor.resident.script == nil {
				break
			}
			e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepResidentScript(e)
		} else {
			if task.state == "paused" && task.ticketPrompt != "" {
				prompts++
				task.confirmTravelTicket = true
				w.resumePlayerAssistTask(e, task, "确认本次飞行")
			}
			if task.state != "running" {
				break
			}
			w.advanceAssistTask(e, task)
		}
	}
	now = now.Add(3 * time.Second) // Allow the native dialogue cooldown to expire.
	if !e.eventDone(5) || !w.hasItem(e, 2448) || !ai && prompts != 2 || w.hasItem(e, 13072) || w.hasItem(e, 13070) {
		if !ai {
			t.Log(task.result())
		} else {
			t.Log(e.aiActor.resident.review)
		}
		t.Error("axe", e.floor, prompts, residentScriptItemCounts(e))
		return false
	}
	return true
}

func TestNorth37YamConsent(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "yamfare", 10605, 40, 36)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		e.setEventDone(4)
		for _, id := range []int{2474, 2477, 13041, 13050, 13052} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		e.char.Gold = 3999
		if a := w.yamTripEntry(e); a.Reason == "" {
			t.Error("insufficient fare")
		}
		e.char.Gold = 4000
		if a := w.yamTripEntry(e); a.Reason != "" || a.GoldBudget != 4000 || len(a.MaterialIDs) != 0 {
			t.Error("quote", a.Reason, a.GoldBudget)
		}
		for _, cmd := range []proto.AssistTaskControl{{ID: yamTripID, GoldLimit: 4000}, {ID: yamTripID, ConfirmGold: true, GoldLimit: 2000}, {ID: yamTripID, ConfirmGold: true, GoldLimit: 6000}} {
			if task, _ := w.startAssistTask(e, cmd); task != nil || e.char.Gold != 4000 || e.floor != 10605 {
				t.Error("invalid confirmation")
				return
			}
		}
		for _, id := range []int{13070, 13072} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: yamTripID, ConfirmGold: true, GoldLimit: 2000}); task != nil || !w.hasItem(e, 13070) {
			t.Error("unconfirmed travel")
			return
		}
		i := residentFreightFeatherItemSlot(e, 13070)
		e.inv[i] = w.newItem(g.Items[2448])
		if a := w.yamTripEntry(e); a.Reason == "" {
			t.Error("already rewarded")
		}
		e.inv[i] = nil
		for w.freeBagSlots(e) > 1 {
			if w.addItem(e.inv, w.newItem(g.Items[2414])) < 0 {
				t.Error("fill")
				return
			}
		}
		if a := w.yamTripEntry(e); a.Reason == "" {
			t.Error("ticket used last bag slot")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestNorth37YamPlayerResume(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "yamlogin", 10605, 40, 36)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		for _, i := range []int{2474, 13070, 13072} {
			w.addItem(e.inv, w.newItem(g.Items[i]))
		}
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: yamTripID, ConfirmItems: []int{13070}, GoldLimit: 2000, ConfirmGold: true}); task == nil {
			t.Error(out)
			return
		}
		runGemTest(t, w, e, 1400)
		if w.hasItem(e, 13070) {
			t.Error("flight not spent")
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("start")
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != yamTripID {
		t.Fatal("missing checkpoint")
	}
	exChar(w, id, func(e *entity) {
		cp := e.assistOffer
		if cp == nil || cp.Assist == nil || cp.Assist.Command.ConfirmGold || cp.Assist.Command.GoldLimit != 0 || len(cp.Assist.Command.ConfirmItems) != 0 {
			t.Error("retained old authorization")
			return
		}
		cp.Assist.Command.ConfirmGold, cp.Assist.Command.GoldLimit = true, 2000
		w.resumeAssistCheckpoint(e)
		if e.assistTask != nil || e.assistOffer == nil || e.char.Gold != 50000 {
			t.Error("old payment revived")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: yamTripID, ConfirmGold: true, GoldLimit: 2000})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistOffer != nil || len(e.assistTask.start.ConfirmItems) != 0 {
			t.Error("spent ticket confirmed twice")
			return
		}
		runGemTest(t, w, e, 0)
		if e.char.Gold != 48000 || w.countItem(e, 13070) != 1 || w.countItem(e, 13072) != 1 {
			t.Error("replacement")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestNorth37YamIslandReload(t *testing.T) {
	for _, back := range []bool{false, true} {
		host, db, g := setup(t)
		var now time.Time
		for i := 0; i < 2; i++ {
			w := New(g, db, host.log, 1)
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			if i == 1 {
				w.now = func() time.Time { return now }
			}
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			gemLibrary(t, w)
			w.EnableAIResidentExpeditions()
			p := w.aiActors.profiles[aiCompanionProfiles]
			if i == 0 {
				f, x, y := 10605, 40, 36
				if back {
					f, x, y = 1400, 69, 90
				}
				e := w.placeAIActor(p, f, x, y)
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				for _, event := range []int{4, 9, 10, 11, 12, 38} {
					e.setEventDone(event)
				}
				w.addItem(e.inv, w.newItem(g.Items[2474]))
				if back {
					e.setEventDone(3)
					e.setEventDone(5)
					w.addItem(e.inv, w.newItem(g.Items[2448]))
				}
			} else {
				w.startAIResident(p)
			}
			e := p.entity
			if e == nil {
				t.Fatal("no resident")
			}
			if i == 1 && (residentYamRoad(e) == nil || residentMarjuRoad(e) != nil) {
				t.Fatal("missing or crossed route")
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Quest != yamTripID || !w.runResidentScoredAction(e, bid) {
				t.Fatalf("bid %v at %d %d,%d %s %s", back, e.floor, e.x, e.y, bid.Quest, w.yamTripEntry(e).Reason)
			}
			if i == 0 {
				runGemTest(t, w, e, 100)
				if back {
					n := w.mineNPC(e, 472, 297, mengNPCs[[3]int{100, 472, 297}])
					if n == nil {
						t.Fatal("guard")
					}
					w.waitForAssistGuard(e, n)
					if !yamRoadWait(e.assistTask) {
						t.Fatal("expected wait")
					}
				}
				now = p.resident.intent.Until.Add(time.Hour)
				w.now = func() time.Time { return now }
				if snap := w.aiActorSnapshot(e, e.char); snap.Intent != nil || snap.YamRoad == nil {
					t.Fatal("expired road")
				}
				p.suspended = true
				w.releaseResidentSharedAssist(p)
				p.suspended = false
				w.saveAIActor(e)
				if !w.Flush(8 * time.Second) {
					t.Fatal("save")
				}
			} else {
				runGemTest(t, w, e, 0)
				if residentYamRoad(e) != nil || back && (e.floor != 1000 || e.char.Gold != 50000) || !back && (e.floor != 1400 || e.char.Gold != 46000) {
					t.Fatal("wrong finish")
				}
			}
		}
	}
}
