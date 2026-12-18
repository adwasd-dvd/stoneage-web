package world

import (
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Travel between maps is supplied by this fixture. Residents still choose
// their own actions and use native windows on each map, including after reload.
func TestKugaResidentVisits(t *testing.T) {
	first, db := setupQuestChains(t)
	first.Do(func() {
		now := first.now()
		w := first
		var e *entity
		load := func() bool {
			w.now = func() time.Time { return now }
			w.Rules.EncounterRate = 0
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return false
			}
			if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
				t.Error(err)
				return false
			}
			w.EnableAIResidentExpeditions()
			p := w.aiActors.profiles[aiCompanionProfiles]
			if w == first {
				e = w.placeAIActor(p, 7129, 33, 16)
			} else {
				e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			}
			w.aiActors.nextTick = now.Add(10 * time.Hour)
			return e != nil
		}
		if !load() {
			return
		}
		e.char.Level = 101
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, id := range []int{4, 81, 72, 84, 86, 98} {
			e.setEventDone(id)
		}
		// Native Hans award, followed by the regular trip to Eigior.
		run := func(id string) bool {
			now = now.Add(10 * time.Minute)
			bid := w.rankResidentActions(e, w.residentDecisionState(e))[0]
			if bid.Quest != id || !w.runResidentScoredAction(e, bid) {
				step, ok := w.residentActivityStep(e, kugaVisitPlan)
				t.Errorf("floor %d choice %s %s %s step=%v %s", e.floor, bid.Goal, bid.Quest, bid.Reason, ok, step.Blocked)
				return false
			}
			for i := 0; i < 3000 && e.aiActor.resident.script != nil; i++ {
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepResidentScript(e)
			}
			return true
		}
		if !run(kugaPlan) || !kugaAccepted(e) {
			t.Error("first journey")
			return
		}
		for _, stop := range []struct{ floor, x, y, done, active int }{
			{3008, 20, 20, 99, 0}, {810, 28, 27, 99, 100}, {2009, 10, 25, 100, 0}, {7000, 153, 147, 100, 101},
			{7133, 10, 11, 101, 0}, {7129, 32, 16, 102, 0}, {7133, 10, 11, 104, 0}, {7129, 31, 16, 105, 0},
		} {
			w.placeOnFloor(e, stop.floor, stop.x, stop.y, 0)
			if stop.floor == 3008 || stop.floor == 2009 {
				w.saveAIActor(e)
				if !w.Flush(8 * time.Second) {
					t.Error("flush")
					return
				}
				w = New(first.game, db, slog.Default(), 1)
				defer close(w.fam.saves)
				defer close(w.saves)
				defer w.Flush(8 * time.Second)
				if !load() {
					return
				}
				p := residentKugaPet(e, stop.floor == 2009)
				if p == nil {
					t.Errorf("lost provenance on %d id %d", stop.floor, e.char.ID)
					return
				}
				var traded petBag
				giveTradePets(&traded, e.char.ID, []*Pet{p})
				if traded.Pets[0].KugaRecipient != 0 {
					t.Error("trade kept authorization")
				}
				original := p.KugaRecipient
				p.KugaRecipient = 0
				if residentKugaPet(e, stop.floor == 2009) != nil {
					t.Error("legacy pet accepted")
				}
				p.KugaRecipient = original
				p.MailItem = &Item{ID: 20167}
				if residentKugaPet(e, stop.floor == 2009) != nil {
					t.Error("mail ignored")
				}
				p.MailItem = nil
				p.FreeName = "留着"
				if residentKugaPet(e, stop.floor == 2009) != nil {
					t.Error("nickname ignored")
				}
				p.FreeName = ""
				for i, q := range e.pets.Pets {
					if q == nil {
						e.pets.Pets[i] = &Pet{TempNo: p.TempNo}
						if residentKugaPet(e, stop.floor == 2009) != nil {
							t.Error("duplicate ignored")
						}
						e.pets.Pets[i] = nil
						break
					}
				}
			}
			if stop.floor == 2009 {
				e.char.Gold = kugaPrice
				step, _ := w.residentActivityStep(e, kugaVisitPlan)
				gaps, _ := w.activityStartGaps(e, kugaVisitPlan, step, w.residentDiscretionaryGold(e))
				if len(gaps) == 0 {
					t.Error("spent reserve")
				}
				e.char.Gold = kugaPrice + 1000
			}
			if !run(kugaVisitID) {
				return
			}
			if !e.eventDone(stop.done) || stop.active != 0 && !e.eventNow(stop.active) {
				t.Errorf("floor %d missing %d/%d goal %s", stop.floor, stop.done, stop.active, e.aiActor.goal)
				return
			}
			if stop.floor == 2009 && e.char.Gold != 1000 {
				t.Errorf("charged %d", kugaPrice+1000-e.char.Gold)
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Error("final flush")
			return
		}
		w = New(first.game, db, slog.Default(), 1)
		defer close(w.fam.saves)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if !load() {
			return
		}
		if !e.eventDone(105) || !w.nativeActivityComplete(e, kugaVisitPlan) {
			t.Error("reopened after reload")
		}
		if w.countItem(e, 20149)+w.countItem(e, 20150) != 1 || w.countItem(e, 20169) != 1 || exPetCheck(e, "EVPET>0-914", "", false) {
			t.Error("incorrect final assets")
		}
	})
}

func TestKugaQuizHalls(t *testing.T) {
	w, db := setupQuestChains(t)
	for _, from := range []int{809, 829, 849} {
		dest := 810
		if from == 849 {
			dest = 850
		}
		n := npcAt(t, w, dest, 23, 14, "姆罗伊")
		c := newChar(t, db, fmt.Sprintf("quiz%d", from), from, 17, 13)
		cl := &fakeClient{}
		w.Enter(c, cl)
		id := int(c.ID)
		w.Do(func() { e := w.players[id]; e.char.Level = 101; e.setEventDone(99) })
		entry, ok := find[*proto.EnterFloor](questStepOnto(t, w, w.game, cl, id, from, 18, 13))
		if !ok || entry.Floor != dest {
			t.Fatalf("%d missing quiz exit", from)
		}
		w.Do(func() {
			e := w.players[id]
			goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
			path := w.searchAIResidentPath(e, e.x, e.y, goal, 64)
			for _, dir := range path {
				e.stepTokens = 2
				w.movePlayer(e, e.x, e.y, dir)
			}
			if e.floor != dest || !goal.reached(e.x, e.y) {
				t.Errorf("%d cannot reach Muruei", from)
				return
			}
			w.face(e, n)
		})
		cl.take()
		for range 2 {
			w.Talk(id, n.id)
			answerWindows(w, cl, id, n, cl.take())
		}
		w.Do(func() {
			e := w.players[id]
			if !e.eventNow(100) || !exPetCheck(e, "EVPET>0-914", "", false) || exPetCheck(e, "EVPET>0-914*2", "", false) {
				t.Errorf("%d wrong award", from)
			}
		})
	}
}
