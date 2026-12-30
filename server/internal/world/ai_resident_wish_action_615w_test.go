package world

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

const wishAction615W = "wish/quests"
const riteStep615W = "step:quests:完成成人礼"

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

// Model a valid prior history: two still-fresh waits at review time. Do not
// set Wish weights, Low counters, planner preferences or pick a replacement.
func recordWishWaits615W(w *World, l *residentWorkLedger, wish string, now time.Time) {
	for _, key := range []string{"prior blocked route", "prior blocked follow-up"} {
		l.add(residentWorkEntry{Tier: residentTierShort, Key: key, Title: key,
			Status: residentWorkWaiting, Wishes: []string{wish}, Created: now, Touched: now}, &w.aiActors.workLedgerStats)
	}
}

func reviewWishCycle615W(t *testing.T, w *World, e *entity, now *time.Time, recoverWish bool) *residentWorkLedger {
	t.Helper()
	for _, event := range []int{4, 31, 40, 39, 46} {
		e.setEventDone(event)
	}
	l := w.ensureResidentWorkLedger(e)
	if len(l.Wishes) == 0 || l.Wishes[0].ID != "quests" {
		t.Fatalf("native personality did not initially pick main quests: %+v", l.Wishes)
	}
	w.rebuildResidentWorkPlan(e, l, *now)
	recordWishWaits615W(w, l, "quests", *now)
	w.reviewResidentWorkLedger(e, l, *now, "")
	if l.wishWeight("quests") != 0 || l.Wishes[0].ID == "quests" || residentLedgerQuestsDone(e) != 5 {
		t.Fatalf("normal review did not set aside 5/6 without granting the final quest: %+v", l.Wishes)
	}
	// Both comparison arms now have the same legal actor state after the
	// native transmigration flag reset and ordinary recovery to Lv50.
	e.char.Trans++
	w.transFlags(e)
	*now = now.Add(residentLedgerWishCooldown)
	if residentLedgerQuestsDone(e) != 0 {
		t.Fatal("native flag reset did not clear the main quest steps")
	}
	if recoverWish {
		recordWishWaits615W(w, l, l.Wishes[0].ID, *now)
		w.reviewResidentWorkLedger(e, l, *now, "")
		if l.Wishes[0].ID != "quests" || l.Wishes[0].Source != "review" {
			t.Fatalf("normal review did not restore the wish: %+v", l.Wishes)
		}
	} else {
		w.reviewResidentWorkLedger(e, l, *now, "")
		if l.wishWeight("quests") != 0 {
			t.Fatal("control unexpectedly chose another wish")
		}
	}
	return l
}

type wishView615W struct{ floor, x, y, gold int }

func viewWish615W(e *entity) wishView615W { return wishView615W{e.floor, e.x, e.y, e.char.Gold} }

// Let the production request path build options, call the stub, and post
// its response. Wait only for the in-memory worker slot, not a game tick.
func askWish615W(t *testing.T, w *World, e *entity, reply string, wantOffer bool) *residentLedgerPlanRequest {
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
		if !slices.Equal(input.Options, q.options) || !slices.Contains(input.Options, "keep") ||
			slices.Contains(input.Options, wishAction615W) != wantOffer || !q.replied || q.reply != reply {
			t.Fatalf("actual choices=%v wantQuests=%t reply=%q received=%t", input.Options, wantOffer, q.reply, q.replied)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stub did not receive its observation")
	}
	return q
}

func dispatchRite615W(t *testing.T, w *World, e *entity) {
	t.Helper()
	r, before := e.aiActor.resident, viewWish615W(e)
	step := r.workLedger.find(residentTierMid, riteStep615W)
	if step == nil || residentWorkClosed(step.Status) {
		t.Fatal("no live native adult-rite step before dispatch")
	}
	m := &w.aiActors.workLedgerStats.Model
	count, fromWish, charged := m.Dispatched, m.DispatchedFromWish, m.GoldSpentAtDispatch
	acted := w.stepResidentLedgerPlanner(e)
	after := viewWish615W(e)
	bid := residentSelectedBid(r.intent)
	t.Logf("step=%q task=%q action=walk moved=%t before=%+v after=%+v paid=%d", step.Title, bid.Quest,
		before.x != after.x || before.y != after.y, before, after, m.GoldSpentAtDispatch-charged)
	if !acted || bid.Quest != "adult-rite" || m.Dispatched != count+1 || m.DispatchedFromWish != fromWish+1 ||
		after.floor != before.floor || after.x == before.x && after.y == before.y ||
		r.destination.x != 146 || r.destination.y != 632 || after.gold != before.gold || m.GoldSpentAtDispatch != charged {
		t.Fatal("wish must dispatch its actual free native first step once, not just propose a quest")
	}
	if w.stepResidentLedgerPlanner(e) || m.Dispatched != count+1 || viewWish615W(e) != after {
		t.Fatal("reply could execute a second dispatch")
	}
}

func TestResidentWishAction615W(t *testing.T) {
	t.Run("planner_off_same_rule_ranking_and_action", func(t *testing.T) {
		type answer struct {
			ranks  [13]residentLedgerBidID
			acted  bool
			before wishView615W
			after  wishView615W
		}
		var result [2]answer
		for i := range result {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := wishActionResident615W(t, w)
				l := reviewWishCycle615W(t, w, e, now, i == 1)
				// A stored in-memory preference is inert with the switch off.
				l.planner.wish = "quests"
				w.chooseResidentIntent(e)
				ranking := e.aiActor.resident.intent.Ranking
				if ranking == nil || w.residentLedgerPlannerEnabled() || w.stepResidentLedgerPlanner(e) {
					t.Fatal("off arm did not keep the native decision path")
				}
				for j, bid := range ranking {
					result[i].ranks[j] = residentLedgerBid(bid)
				}
				result[i].before = viewWish615W(e)
				result[i].acted = w.stepResidentSelectedSkill(e)
				result[i].after = viewWish615W(e)
				if w.aiActors.workLedgerStats.Model.Dispatched != 0 || l.planner.pending != nil {
					t.Fatal("off arm dispatched through the planner")
				}
			})
			if t.Failed() {
				return
			}
		}
		if result[0] != result[1] || !result[0].acted || result[0].before == result[0].after || result[0].before.gold != result[0].after.gold {
			t.Fatalf("rule ranking/actual action changed or unset: %+v", result)
		}
	})

	t.Run("natural_repick_dispatches_matching_native_step", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			reviewWishCycle615W(t, w, e, now, true)
			askWish615W(t, w, e, wishAction615W, true)
			dispatchRite615W(t, w, e)
		})
	})

	t.Run("reply_for_completed_step_cannot_dispatch_another_quest", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			askWish615W(t, w, e, wishAction615W, true)
			e.setEventDone(4) // The previously offered task ceased to be the live step.
			w.rebuildResidentWorkPlan(e, l, *now)
			before := viewWish615W(e)
			m := &w.aiActors.workLedgerStats.Model
			if w.stepResidentLedgerPlanner(e) || viewWish615W(e) != before || l.planner.wish != "" ||
				m.StaleAfterCallback.Wish != 1 || m.Dispatched != 0 || m.GoldSpentAtDispatch != 0 {
				t.Fatal("stale wish reply substituted another action")
			}
		})
	})

	t.Run("keep_leaves_current_intent_unchanged", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			w.chooseResidentIntent(e)
			r := e.aiActor.resident
			before, intent, weights := viewWish615W(e), r.intent, slices.Clone(l.Wishes)
			askWish615W(t, w, e, "keep", true)
			if w.stepResidentLedgerPlanner(e) || w.aiActors.workLedgerStats.Model.Kept != 1 ||
				w.aiActors.workLedgerStats.Model.Dispatched != 0 || viewWish615W(e) != before ||
				r.intent.Goal != intent.Goal || r.intent.Ranking != intent.Ranking || !r.intent.Until.Equal(intent.Until) ||
				l.planner.wish != "" || !slices.Equal(weights, l.Wishes) {
				t.Fatal("keep must not change intent, pay, or move")
			}
		})
	})

	t.Run("reload_drops_delivered_reply_requires_new_answer", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			q := askWish615W(t, w, e, wishAction615W, true)
			w.saveAIActor(e)
			old, before := e.aiActor, viewWish615W(e)
			w.removeAIActor(old)
			if !w.Flush(5 * time.Second) {
				t.Fatal("previous profile save did not finish")
			}
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			w.EnableAIResidentExpeditions()
			if err := w.EnableResidentWorkLedger("on"); err != nil {
				t.Fatal(err)
			}
			w.EnableResidentLedgerModel()
			p := w.aiActors.profiles[aiCompanionProfiles]
			if p == old || p.key != old.key || p.resident.workLedger == l {
				t.Fatal("reload must use a new profile from the same storage key")
			}
			e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			reloaded := p.resident.workLedger
			if e == nil || reloaded == nil || e.char.ID != l.Life || viewWish615W(e) != before || reloaded.wishWeight("quests") == 0 ||
				p.resident.scriptCheckpoint != nil || reloaded.Resume != nil || len(reloaded.ResumeNext) != 0 ||
				reloaded.planner.pending != nil || reloaded.planner.wish != "" || w.stepResidentLedgerPlanner(e) {
				t.Fatal("reload lost the wish or brought back old reply, money or cursor")
			}
			w.observeResidentWorkLedger(e)
			fresh := askWish615W(t, w, e, wishAction615W, true)
			if fresh == q || w.aiActors.workLedgerStats.Model.Dispatched != 0 {
				t.Fatal("did not get a fresh answer before any new dispatch")
			}
			dispatchRite615W(t, w, e)
		})
	})
}

// Exact same comparable test file/fixture on the old base and this branch.
// It deliberately expects the desired result on both. The baseline should
// fail at the actual offer, not at a synthesized legacy branch/assertion.
func TestResidentWishLegacyOffer615W(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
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
		askWish615W(t, w, e, wishAction615W, true)
	})
}
