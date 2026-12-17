package world

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestNorth37Player(t *testing.T) {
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
	plan, _ := playerAssistPlan(playerQuestPrefix + marjuPlan)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: playerQuestPrefix + marjuPlan, ConfirmItems: plan.Reward.SpendItems})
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
	if tickets != 2 {
		t.Errorf("confirmations %d", tickets)
	}
	reload()
	exChar(w, id, func(e *entity) { checkNorth37End(t, w, e) })
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func checkNorth37End(t *testing.T, w *World, e *entity) {
	t.Helper()
	pool := parsePool(e.char.Pool)
	if !e.eventDone(37) || !e.eventDone(38) || w.hasItem(e, 2687) || w.countItem(e, 2697) != 1 || w.countItem(e, 2688)+w.countItem(e, 2689)+w.countItem(e, 2690) != 1 || e.floor != 1300 || e.char.Gold != 48000 || w.hasItem(e, 13070) || w.hasItem(e, 13061) || w.hasItem(e, 13072) || w.countItem(e, 13062) != 1 || len(pool) != 1 || pool[0].ID != 13066 {
		t.Errorf("result %d %d,%d gold=%d items=%v", e.floor, e.x, e.y, e.char.Gold, residentScriptItemCounts(e))
	}
}
func checkMarjuApproach(t *testing.T, w *World, e *entity) {
	t.Helper()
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
	if w.marjuApproachEntry(e).Reason == "" {
		t.Error("no Samugir ticket")
	}
	*e.inv = bag
	w.addItem(e.inv, w.newItem(w.game.Items[13072]))
	if a := w.marjuApproachEntry(e); a.Reason != "" || a.GoldBudget != 0 {
		t.Error("duplicate purchase")
	}
	*e.inv = bag
}

func TestNorth37Resident(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "marju.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for stage := 0; stage <= 7; stage++ {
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
		if stage == 0 {
			e := w.placeAIActor(p, 2009, 16, 34)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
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
		if !w.hasItem(e, 2474) {
			t.Fatal("lost earlier certificate")
		}
		if stage == 7 {
			if w.countItem(e, 13041) != 1 || w.countItem(e, 13052) != 1 {
				t.Fatal("spent group fare")
			}
			checkNorth37End(t, w, e)
			return
		}
		if stage < 6 {
			if stage == 4 {
				checkMarjuApproach(t, w, e)
			}
			if trip := w.planMarjuDeparture(e, w.residentDecisionState(e)); trip.value <= 0 {
				t.Fatalf("no trip stage %d floor %d ready=%v program=%v", stage, e.floor, w.residentIslandQuestReady(e), w.aiActors.activityScripts[marjuPlan] != nil)
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != marjuApproachID || !w.runResidentScoredAction(e, bid) {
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
			// Earlier party tickets must not displace either prepared personal ticket.
			for _, pair := range [][2]int{{13061, 13041}, {13072, 13052}} {
				slot := residentFreightFeatherItemSlot(e, pair[0])
				if slot < 0 || w.addItem(e.inv, e.inv[slot]) <= slot {
					t.Fatal("fare setup")
				}
				e.inv[slot] = w.newItem(g.Items[pair[1]])
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != marjuPlan || !w.runResidentScoredAction(e, bid) {
				t.Fatalf("mail bid %s %s", bid.Quest, bid.Reason)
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
			checkNorth37End(t, w, e)
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
	}
}
