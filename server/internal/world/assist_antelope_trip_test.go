package world

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestAntelopeTrip(t *testing.T) {
	for _, ai := range []bool{false, true} {
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "traveller", 5000, 45, 53)
		id := int(c.ID)
		w.Enter(c, &fakeClient{})
		w.Do(func() {
			e := w.players[id]
			if ai {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5000, 45, 53)
			}
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			if !antelopeStart(t, w, e) {
				return
			}

			runGemTest(t, w, e, 0)
			antelopeEnd(t, w, e)
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}
func removeAntelopeFeather(e *entity) {
	for i, it := range e.inv {
		if it != nil && it.ID >= 13062 && it.ID <= 13067 {
			e.inv[i] = nil
		}
	}
}
func antelopeEnd(t *testing.T, w *World, e *entity) {
	t.Helper()
	antelopeEndGold(t, w, e, 44000)
}
func antelopeEndGold(t *testing.T, w *World, e *entity, gold int) {
	pets := 0
	for _, p := range e.pets.Pets {
		if p != nil && p.EnemyID == 355 {
			pets++
		}
	}
	if pets != 1 || w.antelopeCatalog(e).Reason == "" || w.hasItem(e, 13065) || w.hasItem(e, 13067) || w.hasItem(e, 13045) || w.hasItem(e, 13047) || !e.eventDone(54) || !e.eventDone(29) || !e.eventDone(30) || w.hasItem(e, 2548) || w.hasItem(e, 2547) || !w.hasItem(e, 2551) || e.char.Gold != gold {
		t.Errorf("end %d %d %d gold %d", e.floor, e.x, e.y, e.char.Gold)
	}
}
func antelopeStart(t *testing.T, w *World, e *entity) bool {
	a := w.antelopeCatalog(e)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != antelopeID || !w.runResidentScoredAction(e, bid) {
			t.Errorf("bid %+v", bid)
			return false
		}
	} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: antelopeID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}); task == nil {
		t.Error(out)
		return false
	}
	return true
}
func antelopeFourSlots(t *testing.T, w *World, e *entity) {
	t.Helper()
	for w.freeBagSlots(e) > 4 {
		if w.addItem(e.inv, w.newItem(w.game.Items[1052])) < 0 {
			t.Error("fill")
			return
		}
	}
	if w.freeBagSlots(e) != 4 {
		t.Error("four slots")
	}
}
func TestAntelopeLogin(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed=%t", mixed), func(t *testing.T) { antelopeLoginFlights(t, mixed) })
	}
}
func antelopeLoginFlights(t *testing.T, mixed bool) {
	gold := 44000
	if mixed {
		gold = 50000
	}
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "antelope", 5001, 14, 15)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		antelopeFourSlots(t, w, e)
		if mixed {
			antelopeMixedStock(t, w, e)
		}
		if antelopeStart(t, w, e) {
			runHuntTest(t, w, e, 0, 2548, 1)
			if w.freeBagSlots(e) != 0 {
				t.Error("eye slots", w.freeBagSlots(e))
			}
		}
	})
	if w.Panics() != 0 || t.Failed() {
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
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != antelopeID || cp.State != "checkpoint" {
		t.Fatalf("checkpoint %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 2548) != 1 || e.assistTask.goldRemaining != 0 || e.char.Gold != gold {
			t.Error("resume")
			return
		}
		runGemTest(t, w, e, 0)
		antelopeEndGold(t, w, e, gold)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestAntelopeResident(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed=%t", mixed), func(t *testing.T) { antelopeResidentFlights(t, mixed, "", 0) })
	}
}
func TestAntelopeAdmission(t *testing.T) {
	for _, action := range []string{"suspend", "cancel", "other"} {
		t.Run(action, func(t *testing.T) { antelopeResidentFlights(t, false, action, 300) })
	}
	for _, floor := range []int{5001, 5000, 300, 5106} {
		t.Run(fmt.Sprintf("readmit-%d", floor), func(t *testing.T) { antelopeResidentFlights(t, false, "readmit", floor) })
	}
}

func antelopeResidentFlights(t *testing.T, mixed bool, action string, pauseFloor int) {
	var paidGold int
	gold := 44000
	if mixed {
		gold = 50000
	}
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "antelope.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, until := range []int{-300, -30104, -30201, 2547, 2548, 0, 0} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			equipGemTraveller(t, w, w.placeAIActor(p, 5001, 14, 15))
			removeAntelopeFeather(p.entity)
			antelopeFourSlots(t, w, p.entity)
			if mixed {
				antelopeMixedStock(t, w, p.entity)
			}
		} else {
			w.startAIResident(p)
			p.resident.intent = residentIntent{} // Require a fresh bid even after the old intent expires.
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing resident")
		}
		if i == 1 && action != "" {
			if e.floor != 300 || e.char.Gold != paidGold || w.countItem(e, 13065) != 1 {
				t.Fatalf("reload floor=%d gold=%d tickets=%d", e.floor, e.char.Gold, w.countItem(e, 13065))
			}
			if action == "cancel" || action == "other" {
				w.chooseResidentIntent(e)
				if antelopeReserved(e, 13065) || residentSelectedBid(p.resident.intent).Quest == antelopeID {
					t.Fatal("unrelated or cancelled approach reclaimed")
				}
				return
			}
		}
		if i >= 1 && i <= 3 && !antelopeReserved(e, 13065) {
			t.Fatal("lost first approach ticket protection")
		}
		if i == 6 {
			antelopeEndGold(t, w, e, gold)
			return
		}
		if i == 0 && action == "readmit" && pauseFloor == 5000 {
			// Force the real fallback branch after an unavailable first choice.
			r := p.resident
			r.nextIntent = w.now().Add(30 * time.Second)
			r.intent = residentIntent{Goal: "script", Until: r.nextIntent, Ranking: &[13]residentBid{
				{Goal: "script", Script: "unavailable"}, {Goal: "quest", Quest: antelopeID},
			}}
			if !w.stepResidentSelectedSkill(e) || r.sharedAssist == nil || r.sharedAssist.id != antelopeID || residentSelectedBid(r.intent).Quest == antelopeID {
				t.Fatal("missing fallback")
			}
		} else if !antelopeStart(t, w, e) {
			return
		}
		if i == 0 && action == "readmit" {
			switch pauseFloor {
			case 5001:
				runHuntTest(t, w, e, 0, 13065, 1)
			case 5106:
				runHuntTest(t, w, e, 0, 13067, 1)
			default:
				runGemTest(t, w, e, pauseFloor)
			}
		} else if until < 0 {
			runGemTest(t, w, e, -until)
		} else if until > 0 {
			runHuntTest(t, w, e, 0, until, 1)
			if w.freeBagSlots(e) != 0 {
				t.Error("resident slots", w.freeBagSlots(e))
			}
		} else {
			runGemTest(t, w, e, 0)
		}
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && antelopeReserved(e, it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatal("unprotected material")
			}
		}
		if i == 0 && action != "" {
			if e.floor != pauseFloor || !w.residentCanPause(p) || e.eventNow(30) || e.eventNow(54) || w.countItem(e, 13065) != 1 || p.goal != "辅助 · "+antelopeTitle {
				t.Fatalf("ineligible pause at %d, goal=%q, tickets=%d", e.floor, p.goal, w.countItem(e, 13065))
			}
			paidGold = e.char.Gold
			if action == "cancel" && !w.cancelResidentSharedAssist(e, p.resident.sharedAssist, "cancel") {
				t.Fatal("cancel failed")
			}
			if action == "other" {
				p.goal = "另一项任务"
			}
			if action == "readmit" {
				// A previous, unrelated script left a future cooldown timestamp.
				p.resident.lastScriptUntil = w.now().Add(time.Minute)
			}
			p.suspended = true
			w.removeAIActor(p)
			if action == "other" && p.goal != "另一项任务" {
				t.Fatal("other goal overwritten")
			}
			if action == "readmit" {
				p.suspended = false
				w.startAIResident(p)
				if w.now().Before(p.resident.nextIntent) || w.now().Before(p.resident.intent.Until) {
					t.Fatal("old selection still live")
				}
				if p.entity == nil || !antelopeReserved(p.entity, 13065) || !antelopeStart(t, w, p.entity) || p.entity.char.Gold != paidGold || w.countItem(p.entity, 13065) != 1 {
					t.Fatal("same profile failed to resume with original ticket")
				}
				return
			}
			t.Logf("after %s: goal=%q gold=%d", action, p.goal, paidGold)
		} else {
			w.saveAIActor(e)
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}
func TestAntelopeConsent(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "reject", 5000, 45, 53)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		e.char.Gold = 50000
		e.char.Level = 30
		if w.antelopeCatalog(e).Reason == "" {
			t.Error("adult")
		}
		e.setEventDone(4)
		a := w.antelopeCatalog(e)
		if a.Reason != "" || a.GoldBudget != 6000 {
			t.Error(a.Reason, a.GoldBudget)
			return
		}
		for _, cmd := range []proto.AssistTaskControl{{ID: antelopeID, ConfirmItems: a.MaterialIDs, GoldLimit: 6000}, {ID: antelopeID, ConfirmGold: true, GoldLimit: 6000}, {ID: antelopeID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 6001}} {
			if task, _ := w.startAssistTask(e, cmd); task != nil || e.char.Gold != 50000 {
				t.Error("consent")
			}
		}
		e.char.Gold = 5999
		if w.antelopeCatalog(e).Reason == "" {
			t.Error("money")
		}
		e.char.Gold = 50000
		w.addItem(e.inv, w.newItem(w.game.Items[13065]))
		if a := w.antelopeCatalog(e); a.GoldBudget != 4000 || a.Reason != "" {
			t.Error("single", a)
		}
		if !antelopeStart(t, w, e) {
			return
		}
		task := e.assistTask
		w.addItem(e.inv, w.newItem(w.game.Items[13067]))
		w.stepAntelope(e, task)
		if task.state != "stopped" || e.char.Gold != 50000 {
			t.Error("changed inventory")
		}
		for w.freeBagSlots(e) > 0 {
			if w.addItem(e.inv, w.newItem(w.game.Items[1507])) < 0 {
				t.Error("full setup")
				return
			}
		}
		if w.antelopeCatalog(e).Reason == "" {
			t.Error("space")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// The legacy Dana departure needs a Ford feather for the first flight.
func TestAntelopeDanaDeparture(t *testing.T) {
	for _, id := range []int{13065, 13045} {
		t.Run(fmt.Sprint(id), func(t *testing.T) { antelopeDanaDeparture(t, id) })
	}
}
func antelopeDanaDeparture(t *testing.T, ticket int) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "dana", 5106, 19, 36)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		if w.antelopeCatalog(e).Reason == "" {
			t.Error("missing first flight")
		}
		w.addItem(e.inv, w.newItem(w.game.Items[ticket]))
		e.char.Gold = 48000
		if a := w.antelopeCatalog(e); a.GoldBudget != 4000 || len(a.MaterialIDs) != 5 || a.MaterialIDs[0] != ticket {
			t.Error(a)
			return
		}
		if !antelopeStart(t, w, e) {
			return
		}
		runGemTest(t, w, e, 0)
		antelopeEnd(t, w, e)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestAntelopeGuards(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "guard", 5001, 14, 15)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		for _, item := range []int{2532, 2547, 2609, 2704} {
			slot := w.addItem(e.inv, w.newItem(w.game.Items[item]))
			if slot < 0 || w.antelopeCatalog(e).Reason == "" {
				t.Error("unblocked", item)
				return
			}
			e.inv[slot] = nil
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = w.exDrawPet("355")
		}
		if w.antelopeCatalog(e).Reason == "" {
			t.Error("pet slots")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestAntelopeKuiOtherCommission(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "kui", 30600, 15, 11)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		e.setEventNow(30)
		e.setEventNow(54)
		w.addItem(e.inv, w.newItem(w.game.Items[13067]))
		if !antelopeStart(t, w, e) {
			return
		}
		task := e.assistTask
		e.setEventNow(69)
		if w.antelopeCatalog(e).Reason == "" {
			t.Error("unexpected authorization")
		}
		for i := 0; i < 3 && task.state == "running"; i++ {
			w.stepAntelope(e, task)
		}
		if task.state != "stopped" || w.hasItem(e, 19621) || w.hasItem(e, 2547) || e.eventDone(30) || e.char.Gold != 50000 {
			t.Error("unrelated commission", task.state, task.detail)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestAntelopeSeparateTickets(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "tickets", 5106, 19, 36)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		antelopeFourSlots(t, w, e)
		for _, id := range []int{13065, 13065, 13067} {
			w.addItem(e.inv, w.newItem(w.game.Items[id]))
		}
		e.char.Gold = 44000
		if w.freeBagSlots(e) != 1 || w.antelopeCatalog(e).GoldBudget != 0 {
			t.Error("tickets")
			return
		}
		if !antelopeStart(t, w, e) {
			return
		}
		runGemTest(t, w, e, 0)
		antelopeEnd(t, w, e)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func antelopeMixedStock(t *testing.T, w *World, e *entity) {
	t.Helper()
	first := 13065
	if isResident(e) {
		first = 13045
	}
	for _, id := range []int{13045, 13047, first} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
	a := w.antelopeCatalog(e)
	if a.Reason != "" || a.GoldBudget != 0 || !slices.Equal(a.MaterialIDs, []int{first, 13047, 2548, 13045, 2547}) {
		t.Errorf("mixed offer %+v", a)
	}
}
