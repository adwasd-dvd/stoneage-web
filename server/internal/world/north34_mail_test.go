package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func checkMailGuards(t *testing.T, w *World, e *entity) {
	gold, pool, bag := e.char.Gold, e.char.Pool, *e.inv
	reject := func(why string) {
		before := e.char.Pool
		if w.stepMarjuDeparture(e) || e.floor != 1112 || e.char.Pool != before {
			t.Fatal(why)
		}
	}
	e.char.Pool = poolString(parsePool(pool)[:2])
	reject("missing Samugir")
	e.char.Pool = pool
	e.char.Gold = w.residentProtectedGold(e) + 2049
	reject("no fare after deposit")
	e.char.Gold = gold
	for w.freeBagSlots(e) > 0 {
		if w.addItem(e.inv, w.newItem(w.game.Items[1507])) < 0 {
			t.Fatal("fill")
		}
	}
	reject("full")
	*e.inv = bag
}

func startNorthMail(t *testing.T, w *World, e *entity) {
	a := w.marjuApproachEntry(e)
	if e.floor != 1300 || a.Reason != "" || a.GoldBudget != 2000 || a.Progress != "已到霍特尔" {
		t.Error("landing", e.floor, a.Reason, a.GoldBudget)
		return
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != marjuApproachID || !w.runResidentScoredAction(e, bid) {
			t.Error("approach", bid.Quest)
			return
		}
	} else {
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: marjuApproachID}); task != nil {
			t.Error("unpaid")
			return
		}
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: marjuApproachID, ConfirmGold: true, GoldLimit: 2000}); task == nil {
			t.Error(out)
			return
		}
	}
	runGemTest(t, w, e, 0)
}

func finishNorthMail(t *testing.T, w *World, e *entity) {
	w.chooseResidentIntent(e)
	bid := residentSelectedBid(e.aiActor.resident.intent)
	if bid.Quest != marjuPlan || !w.runResidentScoredAction(e, bid) {
		t.Fatal("mail", bid.Quest)
	}
	now, clock := w.now(), w.now
	defer func() { w.now = clock }()
	w.now = func() time.Time { return now }
	for range 10000 {
		now = now.Add(residentStepGap)
		e.stepTokens = StepBurst
		if e.fight != nil {
			ft := e.fight
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
				t.Fatal("fight")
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
}

func checkNorthMail(t *testing.T, w *World, e *entity, gold int, keepFare bool) {
	pool := parsePool(e.char.Pool)
	if !e.eventDone(37) || !e.eventDone(38) || w.hasItem(e, 2687) || w.countItem(e, 2697) != 1 || w.countItem(e, 2688)+w.countItem(e, 2689)+w.countItem(e, 2690) != 1 || e.floor != 1300 || e.char.Gold != gold || w.countItem(e, 13061) != boolInt(keepFare) || w.hasItem(e, 13072) || w.hasItem(e, 13062) || len(pool) != 2 || pool[0].ID != 13066 || pool[1].ID != 13062 || w.north34Mail(e) {
		t.Error("mail end", e.floor, e.char.Gold, residentScriptItemCounts(e), len(pool))
	}
	for _, id := range []int{2474, 2477, 1052, 1357, 2421, 2450} {
		if w.countItem(e, id) != 1 {
			t.Error("lost reward", id)
		}
	}
}

// North 37 can use a carried Hottar fare for the return. Flying there
// directly would require a purchase or depositing a stack of Marina fares.
func TestNorth34MailKatanAlternative(t *testing.T) {
	for _, reason := range []string{"reserve", "stack"} {
		t.Run(reason, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				gemLibrary(t, w)
				w.EnableAIResidentExpeditions()
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2009, 16, 34)
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				for _, n := range []int{4, 9, 10, 11, 12, 13} {
					e.setEventDone(n)
				}
				for _, n := range []int{2474, 2450, 13070, 13061, 13062, 13072} {
					w.addItem(e.inv, w.newItem(g.Items[n]))
				}
				if reason == "reserve" {
					e.char.Gold = w.residentProtectedGold(e) + 2049
				} else {
					w.addItem(e.inv, w.newItem(g.Items[13062]))
				}
				before, fares := e.char.Gold, w.countItem(e, 13062)
				trip := w.planMarjuDeparture(e, w.residentDecisionState(e))
				if !w.north34Counter(e) || trip.direct || trip.value <= 0 || !w.stepMarjuDeparture(e) || e.floor != 1400 || w.hasItem(e, 13070) || e.char.Gold != before || w.countItem(e, 13062) != fares || !w.hasItem(e, 13072) || !w.hasItem(e, 13061) {
					t.Error("Katan alternative", trip.direct, trip.value, e.floor, fares)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
