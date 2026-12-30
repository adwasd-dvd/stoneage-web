package world

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

const wishAction615W = "wish/quests"

// Also used unchanged on c8ad105d via TestResidentWishLegacyOffer615W.
// setup seeds each World with 1; all arms hold the same native start, pet,
// clock, and ordinary legal bids. No live model or catalog download.
func wishActionResident615W(t *testing.T, w *World) (*entity, *time.Time) {
	t.Helper()
	e, now, _ := ledgerResident(t, w, "on")
	*now = time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	w.aiActors.nextTick = now.Add(96 * time.Hour)
	w.Rules.EncounterRate = 0
	w.RecordAIHistory = false
	e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 50, 0, -1, 12000
	e.char.EndEvents, e.char.NowEvents = "", ""
	r := e.aiActor.resident
	r.disposition = residentDisposition{Style: "做任务"}
	r.intent, r.nextIntent = residentIntent{}, time.Time{}
	if pet := w.petAt(e, e.pets.Battle); pet != nil {
		pet.Level, pet.VariableAI = 45, 10000
		pet.HP = w.petMaxHP(pet)
	} else {
		t.Fatal("missing paired battle pet")
	}
	w.placeOnFloor(e, fishingOutskirts, 114, 663, e.dir)
	return e, now
}

func checkedWishWorld615W(t *testing.T, w *World, body func()) {
	t.Helper()
	finished := false
	w.Do(func() {
		body()
		finished = true
	})
	if !finished || w.Panics() != 0 {
		t.Fatalf("world did not finish assertions: finished=%t panics=%d", finished, w.Panics())
	}
}

// Let the production request path build options, call the stub, and post
// its response. Wait only for the in-memory worker slot, not a game tick.
func askWish615W(t *testing.T, w *World, e *entity, reply string, wantOffer bool, wantAction ...string) *residentLedgerPlanRequest {
	t.Helper()
	q := askWishOptions615W(t, w, e, reply, wantAction...)
	if slices.Contains(q.options, wishAction615W) != wantOffer {
		t.Fatalf("actual choices=%v wantQuests=%t reply=%q received=%t", q.options, wantOffer, q.reply, q.replied)
	}
	return q
}

func askWishOptions615W(t *testing.T, w *World, e *entity, reply string, wantAction ...string) *residentLedgerPlanRequest {
	t.Helper()
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + reply + `"}`}
	brain := NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
	w.UseAIActorBrain(brain)
	if w.stepResidentLedgerPlanner(e) {
		t.Fatal("request phase unexpectedly acted")
	}
	l := e.aiActor.resident.workLedger
	q := l.planner.pending
	if q == nil {
		t.Fatal("no planner request for the real review")
	}
	select {
	case brain.decisions <- struct{}{}:
		<-brain.decisions
	case <-time.After(10 * time.Second):
		t.Fatal("stub did not release its slot")
	}
	w.drain()
	select {
	case input := <-model.input:
		for _, prefix := range wantAction {
			if !slices.ContainsFunc(input.Options, func(option string) bool { return strings.HasPrefix(option, prefix) }) {
				t.Fatalf("missing actual action %q in %v", prefix, input.Options)
			}
		}
		if !slices.Equal(input.Options, q.options) || !slices.Contains(input.Options, "keep") || !q.replied || q.reply != reply {
			t.Fatalf("actual choices=%v reply=%q received=%t", input.Options, q.reply, q.replied)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stub did not receive its observation")
	}
	return q
}

// Exact same comparable test file/fixture on the old base and this branch.
// It deliberately expects the desired result on both. The baseline should
// fail at the actual offer, not at a synthesized legacy branch/assertion.
func TestResidentWishLegacyOffer615W(t *testing.T) {
	w, _, _ := setup(t)
	checkedWishWorld615W(t, w, func() {
		e, now := wishActionResident615W(t, w)
		w.EnableResidentLedgerModel()
		// Same legacy bytes on both heads, with no new deferral/history keys.
		const saved = `{"nextId":4,"wishes":[{"id":"quests","weight":71,"source":"personality","last":0},{"id":"wealth","weight":29,"source":"personality","last":0.024}],"entries":[{"id":1,"tier":"long","key":"wish:quests","title":"历史主线","status":"dropped"},{"id":2,"tier":"long","key":"wish:quests","title":"当前主线","status":"active"},{"id":3,"tier":"mid","key":"step:quests:完成成人礼","title":"完成成人礼","status":"active","parent":2}]}`
		l := &residentWorkLedger{}
		if err := json.Unmarshal([]byte(saved), l); err != nil {
			t.Fatal(err)
		}
		l.Life = e.char.ID
		e.aiActor.resident.workLedger = l
		if first := l.find(residentTierLong, "wish:quests"); first == nil || !residentWorkClosed(first.Status) {
			t.Fatal("comparison lost the earlier closed row")
		}
		w.observeResidentLedgerPlanner(e, l, *now)
		askWish615W(t, w, e, wishAction615W, true, "action/quest/adult-rite/")
	})
}
