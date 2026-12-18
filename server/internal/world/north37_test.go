package world

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestNorth37Player(t *testing.T)       { north37Player(t, false) }
func TestNorth37FlowerPlayer(t *testing.T) { north37Player(t, true) }
func north37Player(t *testing.T, flower bool) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "north37", 2009, 16, 34)
	id, cl := int(c.ID), &fakeClient{}
	w.Enter(c, cl)
	reload := func() {
		t.Helper()
		<-w.Leave(id, cl)
		if !w.Flush(8*time.Second) || w.Panics() != 0 {
			t.Fatal("save")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	var clerk int
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		e.dir = 5
		e.char.SavePoints = 2
		for _, item := range []int{13041, 13042} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		for _, i := range []int{13066, 13070, 13062, 13061} {
			e.char.Pool = poolString(append(parsePool(e.char.Pool), w.newItem(g.Items[i])))
		}
		for _, n := range w.floors[2009] {
			if n.npc != nil && n.npc.Function == "PoolItemShop" && !n.hidden() && n.x == 17 && n.y == 34 {
				clerk = n.id
			}
		}
	})
	if clerk == 0 {
		t.Fatal("no clerk")
	}
	drawAfterFirstDeposit(t, w, cl, id, clerk, 13070, 13062, 13061)
	var slot int
	exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, 1400) })
	if slot < 0 {
		t.Fatal("ticket")
	}
	w.ItemUse(id, slot, 0)
	reload()
	exChar(w, id, func(e *entity) {
		checkMarjuApproach(t, w, e)
		for _, cmd := range []proto.AssistTaskControl{{ID: marjuApproachID}, {ID: marjuApproachID, ConfirmGold: true, GoldLimit: 1999}} {
			if task, _ := w.startAssistTask(e, cmd); task != nil {
				t.Error("unexpected consent")
				return
			}
		}
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: marjuApproachID, ConfirmGold: true, GoldLimit: 2000}); task == nil {
			t.Errorf("start %+v", out)
			return
		}
	})
	reload()
	waitActorCondition(t, w, func() bool { return w.players[id] != nil && w.players[id].assistOffer != nil })
	exChar(w, id, func(e *entity) {
		cp := e.assistOffer
		if cp == nil || cp.Assist == nil || cp.Program != marjuApproachID || cp.Assist.Command.ConfirmGold || cp.Assist.Command.GoldLimit != 0 {
			t.Error("missing stop or retained consent")
			return
		}
		before := e.char.Gold
		cp.Assist.Command.ConfirmGold, cp.Assist.Command.GoldLimit = true, 2000
		w.resumeAssistCheckpoint(e)
		if e.assistTask != nil || e.char.Gold != before || e.assistOffer == nil || cp.Assist.Command.ConfirmGold || cp.Assist.Command.GoldLimit != 0 {
			t.Error("reused old consent or lost stop")
			return
		}
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: marjuApproachID, ConfirmGold: true, GoldLimit: 2000}); task == nil || e.assistOffer != nil {
			t.Errorf("fresh confirmation %+v", out)
			return
		}
		runGemTest(t, w, e, 0)
	})
	if w.Panics() != 0 || t.Failed() {
		t.Fatal("approach")
	}
	reload()
	run := func(key string, pay bool) {
		plan, _ := playerAssistPlan(playerQuestPrefix + key)
		exChar(w, id, func(e *entity) { checkNorthNext(t, w, e, northSix, playerQuestPrefix+key) })
		cmd := proto.AssistTaskControl{Action: "start", ID: playerQuestPrefix + key, ConfirmItems: plan.Reward.SpendItems}
		if pay {
			cmd.ConfirmGold = true
			cmd.GoldLimit = 2000
		}
		if key == marjuPlan {
			initial := cmd
			initial.ConfirmGold, initial.GoldLimit = true, 2000
			w.AssistTaskControl(id, initial)
			reload()
			waitActorCondition(t, w, func() bool { return w.players[id] != nil && w.players[id].assistOffer != nil })
			exChar(w, id, func(e *entity) {
				cp := e.assistOffer
				if cp == nil || cp.Assist == nil || cp.Program != cmd.ID || cp.Assist.Command.ConfirmGold || cp.Assist.Command.GoldLimit != 0 {
					t.Error("saved optional payment")
					return
				}
				if !pay {
					cp.Assist.Command.ConfirmGold, cp.Assist.Command.GoldLimit = true, 2000
					w.resumeAssistCheckpoint(e)
					if e.assistTask == nil || e.assistTask.goldRemaining != 0 {
						t.Error("stale payment")
					}
				}
			})
			if pay {
				w.AssistTaskControl(id, cmd)
			}
		} else {
			w.AssistTaskControl(id, cmd)
		}
		confirmNorthFlights(t, w, id)
		reload()

	}
	run(marjuPlan, flower)
	exChar(w, id, func(e *entity) { checkNorth37End(t, w, e, flower, false) })
	if flower && !t.Failed() {
		run(shellFlowerPlan, false)
		exChar(w, id, func(e *entity) {
			checkNorth37End(t, w, e, true, true)
			if !mengStart(t, w, e) {
				return
			}
			runGemTest(t, w, e, 1302)
			if w.countItem(e, 13061) != 1 || e.char.Gold != 44000 {
				t.Error("before shop")
			}
		})
		if t.Failed() {
			return
		}
		reload()
		waitActorCondition(t, w, func() bool { return w.players[id] != nil && w.players[id].assistOffer != nil })
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			if e.assistTask == nil || e.assistTask.meng == nil || e.assistTask.goldRemaining != 4000 {
				t.Error("resume Meng")
				return
			}
			runGemTest(t, w, e, 0)
		})
		reload()
		exChar(w, id, func(e *entity) { checkNorth37MengEnd(t, w, e) })
		if !t.Failed() {
			north37FinishPlayer(t, w, id, cl, reload)
		}
	}
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func checkNorth37End(t *testing.T, w *World, e *entity, flower, delivered bool) {
	t.Helper()
	gold, floor := 48000, 1300
	if flower {
		gold -= 2000
	}
	if delivered {
		floor = 1000
	}
	if e.eventDone(2) != delivered || w.countItem(e, 2415) != boolInt(delivered) || w.hasItem(e, 2414) {
		t.Errorf("shell exchange %v %v %d", e.eventDone(2), delivered, e.floor)
	}
	if !isResident(e) && (w.countItem(e, 13041) != 1 || w.countItem(e, 13042) != 1) {
		t.Error("used group ticket")
	}
	pool := parsePool(e.char.Pool)
	if !e.eventDone(37) || !e.eventDone(38) || w.hasItem(e, 2687) || w.countItem(e, 2697) != 1 || w.countItem(e, 2688)+w.countItem(e, 2689)+w.countItem(e, 2690) != 1 || e.floor != floor || e.char.Gold != gold || w.hasItem(e, 13070) || w.countItem(e, 13061) != boolInt(flower && !delivered) || w.hasItem(e, 13072) || w.countItem(e, 13062) != boolInt(!delivered) || len(pool) != 1 || pool[0].ID != 13066 {
		t.Errorf("result %d %d,%d gold=%d items=%v", e.floor, e.x, e.y, e.char.Gold, residentScriptItemCounts(e))
	}
}
func checkMarjuApproach(t *testing.T, w *World, e *entity) {
	t.Helper()
	task := &playerAssistTask{reason: assistReasonPath}
	task.start.ID = marjuApproachID
	task.plan.ID = "marju-approach"
	before := w.assistHelpPlan(e, task)
	if k := before.QuestKnowledge; k == nil || k.NeedFree != 2 || k.Phase != "walk" || !strings.Contains(k.Next, "2000") {
		t.Errorf("missing fare guide %+v", k)
	}
	if a := w.marjuApproachEntry(e); e.floor != 1400 || a.Reason != "" || a.GoldBudget != 2000 {
		t.Errorf("start at %d %s budget %d", e.floor, a.Reason, a.GoldBudget)
	}
	e.char.Gold = 1999
	if w.marjuApproachEntry(e).Reason == "" {
		t.Error("low funds")
	}
	e.char.Gold = 50000
	bag := *e.inv
	e.inv[residentFreightFeatherItemSlot(e, 13061)] = nil
	if i := residentFreightFeatherItemSlot(e, 13041); i >= 0 {
		e.inv[i] = nil
	}
	if w.marjuApproachEntry(e).Reason == "" {
		t.Error("no Samugir ticket")
	}
	if k := w.assistQuestKnowledge(e, task); k == nil || !strings.Contains(k.Next, "萨村羽毛") {
		t.Errorf("missing departure ticket %+v", k)
	}
	w.addItem(e.inv, w.newItem(w.game.Items[13041]))
	w.addItem(e.inv, w.newItem(w.game.Items[13052]))
	after := w.assistHelpPlan(e, task)
	if k := after.QuestKnowledge; k == nil || k.NeedFree != 1 || !strings.Contains(k.Next, "无需购买") || before.matches(after) {
		t.Errorf("stale fare guide %+v", k)
	}
	if a := w.marjuApproachEntry(e); a.Reason != "" || a.GoldBudget != 0 {
		t.Errorf("group ticket rejected %+v", a)
	}
	probe := *e
	probe.floor = 1300
	if k := w.assistQuestKnowledge(&probe, task); k == nil || !strings.Contains(k.Next, "再选水田家送信") {
		t.Errorf("missing handoff %+v", k)
	}
	*e.inv = bag
	w.addItem(e.inv, w.newItem(w.game.Items[13072]))
	if a := w.marjuApproachEntry(e); a.Reason != "" || a.GoldBudget != 0 {
		t.Error("duplicate purchase")
	}
	*e.inv = bag
}

func TestNorth37Resident(t *testing.T)       { north37Resident(t, false, false) }
func TestNorth37FlowerResident(t *testing.T) { north37Resident(t, true, false) }
func TestNorth37SixResident(t *testing.T)    { north37Resident(t, true, true) }
func north37Resident(t *testing.T, flower, six bool) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "marju.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	first := 0
	if flower {
		first = 6
	}
	for stage := first; stage <= 7+2*boolInt(flower)+6*boolInt(six); stage++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		gemLibrary(t, w)
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		if stage == first && flower {
			// At Katan this resident prefers exploring. Verify the handoff
			// from the actual issuer with a prepared battle pet and both records.
			e := w.placeAIActor(p, 1300, 69, 51)
			e.char.Level, e.char.SavePoints = 70, 3
			e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
			levelTripPet(t, w, e, 70)
			w.addItem(e.inv, w.newItem(g.Items[1507]))
			w.petAt(e, e.pets.Battle).VariableAI = 10000
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.setEventDone(4)
			e.char.Gold = 48000
			e.char.Pool = poolString([]*Item{w.newItem(g.Items[13066])})
			if six {
				// Choose a quest-oriented resident once. Other residents can
				// prefer exploring over delivery, and keep that option.
				p.resident.disposition.Style = "做任务"
				p.resident.disposition.Risk = 0
				rexSupplies(w, e)
			} else {
				w.addItem(e.inv, w.newItem(g.Items[2474]))
			}
			for _, i := range []int{13061, 13062, 13072} {
				w.addItem(e.inv, w.newItem(g.Items[i]))
			}
			w.itemsChanged(e)
		} else if stage == 0 {
			e := w.placeAIActor(p, 2009, 16, 34)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			e.char.SavePoints = 3
			for _, i := range []int{13066, 13070, 13062, 13061} {
				e.char.Pool = poolString(append(parsePool(e.char.Pool), w.newItem(g.Items[i])))
			}
			before := e.char.Pool
			e.char.Gold = 1999
			if w.stepMarjuDeparture(e) || e.char.Pool != before {
				t.Fatal("low funds")
			}
			e.char.Gold = 50000
			e.char.Pool = poolString(parsePool(before)[:3])
			if w.stepMarjuDeparture(e) || len(parsePool(e.char.Pool)) != 3 {
				t.Fatal("missing ticket")
			}
			e.char.Pool = before
			// This resident prefers the mine while both tasks are available.
			if top := w.rankResidentActions(e, w.residentDecisionState(e)); len(top) == 0 || top[0].Quest != mineDeparture || e.char.Pool != before {
				t.Fatal("mining alternative")
			}
			if w.addItem(e.inv, w.newItem(g.Items[2474])) < 0 {
				t.Fatal("certificate")
			}
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing actor")
		}
		if !six && !w.hasItem(e, 2474) {
			t.Fatal("lost earlier certificate")
		}
		if six && stage >= 9 {
			if stage == 9 {
				checkNorth37MengEnd(t, w, e)
			}
			if stage == 11 && !w.sotBridgeCanPass(e) {
				before := w.countItem(e, 1507)
				w.stepAIResident(e)
				if !w.sotBridgeCanPass(e) || w.countItem(e, 1507) != before-1 {
					t.Fatal("missing bridge preparation")
				}
			}
			if stage == 15 {
				checkNorth37Awards(t, w, e, 35000)
				return
			}
			checkNorthNext(t, w, e, northSix, map[int]string{9: samugirStoreID, 10: mineID, 11: yamTripID, 12: northAxe, 13: yamTripID, 14: sadonID}[stage])
			if !north37Continue(t, w, e, stage) {
				return
			}
		} else if stage == 9 {
			checkNorth37MengEnd(t, w, e)
			return
		} else if stage == 7+boolInt(flower) {
			if w.countItem(e, 13041) != 1 || w.countItem(e, 13052) != 1 {
				t.Fatal("spent group fare")
			}
			checkNorth37End(t, w, e, flower, flower)
			if flower {
				pet := w.petAt(e, e.pets.Battle)
				t.Log("after exchange", w.encounterHPReason(e, 65), pet.HP, w.petMaxHP(pet))
			}
			if !flower || !mengStart(t, w, e) {
				return
			}
			runGemTest(t, w, e, 0)
			checkNorth37MengEnd(t, w, e)
		} else if stage < 6 {
			if stage == 4 {
				checkMarjuApproach(t, w, e)
			}
			if trip := w.planMarjuDeparture(e, w.residentDecisionState(e)); trip.value <= 0 {
				t.Fatalf("no trip stage %d floor %d ready=%v program=%v", stage, e.floor, w.residentIslandQuestReady(e), w.aiActors.activityScripts[marjuPlan] != nil)
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != marjuApproachID || !w.runResidentScoredAction(e, bid) {
				for _, v := range w.rankResidentActions(e, w.residentDecisionState(e)) {
					if v.Goal != "" {
						t.Log(v.Goal, v.Quest, v.Rate)
					}
				}
				t.Fatalf("stage %d bid %s %s %f", stage, bid.Quest, bid.Reason, bid.Rate)
			}
			if stage < 3 && len(parsePool(e.char.Pool)) != 3-stage {
				t.Fatal("withdraw", stage)
			}
			if stage == 3 && e.floor != 1400 {
				t.Fatal("flight")
			}
			if stage == 4 {
				runGemTest(t, w, e, 100)
				if e.floor != 100 {
					t.Fatal("outdoor leg")
				}
				now := p.resident.intent.Until.Add(time.Minute)
				w.now = func() time.Time { return now }
				snap := w.aiActorSnapshot(e, e.char)
				if snap.Intent != nil || snap.MarjuRoad == nil {
					t.Fatal("expired bid road snapshot")
				}
				p.suspended = true
				w.releaseResidentSharedAssist(p)
				p.suspended = false
				if w.planMarjuDeparture(e, w.residentDecisionState(e)).value <= 0 {
					t.Fatal("admission cooldown")
				}
				e.x++
				if residentMarjuRoad(e) != nil {
					t.Fatal("unrelated island walk")
				}
				w.markTileArrival(e)
				e.x--
				w.markTileArrival(e)
				if residentMarjuRoad(e) != nil {
					t.Fatal("old road revived on return")
				}
				// Restore the independent unchanged-position reload fixture.
				p.resident.marjuRoad = snap.MarjuRoad
			}
			if stage == 5 {
				runGemTest(t, w, e, 0)
				if e.floor != 1300 || !w.hasItem(e, 13072) || e.char.Gold != 48000 {
					t.Fatalf("approach floor %d gold %d", e.floor, e.char.Gold)
				}
			}
		} else {
			want := marjuPlan
			if stage == 6 {
				// Earlier party tickets must not displace either prepared personal ticket.
				for _, pair := range [][2]int{{13061, 13041}, {13072, 13052}} {
					slot := residentFreightFeatherItemSlot(e, pair[0])
					if slot < 0 || w.addItem(e.inv, e.inv[slot]) <= slot {
						t.Fatal("fare setup")
					}
					e.inv[slot] = w.newItem(g.Items[pair[1]])
				}
			} else {
				want = shellFlowerPlan
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if six {
				checkNorthNext(t, w, e, northSix, playerQuestPrefix+want)
				if k := w.residentNorthKnowledge(e); k == nil || k.Next == "" {
					t.Errorf("stage %d missing north guidance for %s", stage, bid.Quest)
				}
				r := e.aiActor.resident
				saved := r.intent
				r.intent.Until = w.now()
				if w.residentNorthKnowledge(e) != nil {
					t.Error("stale advice")
				}
				r.intent = saved
			}
			if bid.Quest != want || !w.runResidentScoredAction(e, bid) {
				for _, v := range w.rankResidentActions(e, w.residentDecisionState(e)) {
					if v.Goal != "" {
						t.Log(v.Goal, v.Quest, v.Rate)
					}
				}
				t.Fatalf("stage %d mail bid %s %s reason=%s", stage, bid.Quest, bid.Reason, w.shellFlowerBlock(e))
			}
			now := w.now()
			start := now
			w.now = func() time.Time { return now }
			for range 9000 {
				now = now.Add(residentStepGap)
				e.stepTokens = StepBurst
				if e.fight != nil {
					ft := e.fight
					w.aiBattleCommands(e)
					if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
						t.Fatal("wild combat")
					}
					w.resolveTurn(ft.room)
					continue
				}
				if e.aiActor.resident.script == nil {
					break
				}
				e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				w.stepResidentScript(e)
			}
			t.Log("elapsed", now.Sub(start), "review", e.aiActor.resident.review)
			if !e.eventDone(38) {
				for _, h := range p.history[max(0, len(p.history)-4):] {
					t.Log(h.Kind, h.Text)
				}
			}
			checkNorth37End(t, w, e, flower, stage == 7)
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
	}
}

func TestNorth37FlowerFare(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "shellfare", 1300, 69, 51)
	c.Level, c.Hometown, c.Gold = 60, 1, 2000
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		w.addItem(e.inv, w.newItem(g.Items[13061]))
		if w.marjuShellFare(e) {
			t.Error("no Marina ticket")
		}
		w.addItem(e.inv, w.newItem(g.Items[13062]))
		w.addItem(e.inv, w.newItem(g.Items[13072]))
		if !w.marjuShellFare(e) {
			t.Errorf("no quote %s", w.shellFlowerEligibility(e))
		}
		e.char.Gold--
		if w.marjuShellFare(e) {
			t.Error("insufficient funds")
		}
		e.char.Gold++
		e.char.Hometown = 0
		if w.marjuShellFare(e) {
			t.Error("missing record point")
		}
		e.char.Hometown = 1
		bag := *e.inv
		w.addItem(e.inv, w.newItem(g.Items[2552]))
		if w.marjuShellFare(e) {
			t.Error("island stone")
		}
		*e.inv = bag
		w.addItem(e.inv, w.newItem(g.Items[13061]))
		if w.marjuShellFare(e) {
			t.Error("already prepared")
		}
	})
}

func confirmNorthFlights(t *testing.T, w *World, id int) {
	t.Helper()
	confirmFlightCount(t, w, id, 2)
}
func confirmFlightCount(t *testing.T, w *World, id, want int) {
	tickets := 0
	for range 3 {
		var prompt string
		exChar(w, id, func(e *entity) {
			task := e.assistTask
			if task == nil {
				t.Error("no mail task")
				return
			}
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for range 9000 {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				if e.fight != nil {
					ft := e.fight
					ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
					w.resolveTurn(ft.room)
					continue
				}
				if task.state != "running" {
					prompt = task.ticketPrompt
					break
				}
				w.advanceAssistTask(e, task)
			}
		})
		if prompt == "" {
			break
		}
		tickets++
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: prompt})
	}
	if tickets != want {
		t.Errorf("confirmations %d", tickets)
	}
}
