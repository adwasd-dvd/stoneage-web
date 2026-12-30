package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const riteStep615W = "step:quests:完成成人礼"

// Seed the low-review precondition only. The production review picks its
// own replacement, both before and after the native quest flag reset.
func lowWishReview615W(l *residentWorkLedger) {
	lowFirst(l)
	l.Wishes[0].Low, l.Wishes[0].Last = 1, -1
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
	lowWishReview615W(l)
	w.reviewResidentWorkLedger(e, l, *now, "")
	if d, ok := l.WishDeferred["quests"]; !ok || d.Progress != 5.0/6.0 ||
		l.wishWeight("quests") != 0 || l.Wishes[0].ID == "quests" || residentLedgerQuestsDone(e) != 5 {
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
		lowWishReview615W(l)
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

type wishAssets615W struct {
	bag, pool        string
	spent, itemSpent float64
}

func assetsWish615W(e *entity) wishAssets615W {
	book := &e.aiActor.resident.ledger
	return wishAssets615W{e.inv.String(), e.char.Pool, book.Spent, book.ItemSpent}
}

func dispatchRite615W(t *testing.T, w *World, e *entity) {
	t.Helper()
	r, before := e.aiActor.resident, viewWish615W(e)
	assets := assetsWish615W(e)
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
		r.destination.x != 146 || r.destination.y != 632 || after.gold != before.gold || m.GoldSpentAtDispatch != charged || assetsWish615W(e) != assets {
		t.Fatal("wish must dispatch its actual free native first step once, not just propose a quest")
	}
	if w.stepResidentLedgerPlanner(e) || m.Dispatched != count+1 || viewWish615W(e) != after || assetsWish615W(e) != assets {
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
			checkedWishWorld615W(t, w, func() {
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
				assets := assetsWish615W(e)
				result[i].acted = w.stepResidentSelectedSkill(e)
				if assetsWish615W(e) != assets {
					t.Fatal("off arm changed held items or spent behavior points")
				}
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
		checkedWishWorld615W(t, w, func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			reviewWishCycle615W(t, w, e, now, true)
			askWish615W(t, w, e, wishAction615W, true)
			dispatchRite615W(t, w, e)
		})
	})

	t.Run("reply_for_completed_step_cannot_dispatch_another_quest", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			askWish615W(t, w, e, wishAction615W, true)
			e.setEventDone(4) // The previously offered task ceased to be the live step.
			w.rebuildResidentWorkPlan(e, l, *now)
			before, assets := viewWish615W(e), assetsWish615W(e)
			m := &w.aiActors.workLedgerStats.Model
			if w.stepResidentLedgerPlanner(e) || viewWish615W(e) != before || assetsWish615W(e) != assets || l.planner.wish != "" ||
				m.StaleAfterCallback.Wish != 1 || m.Dispatched != 0 || m.GoldSpentAtDispatch != 0 {
				t.Fatal("stale wish reply substituted another action")
			}
		})
	})

	t.Run("same_event_new_row_refuses_the_old_reply", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			q := askWish615W(t, w, e, wishAction615W, true, "action/quest/adult-rite/")
			old := l.currentPlanLine(residentTierMid, riteStep615W)
			if old == nil || old.ID != q.mainQuestStep {
				t.Fatal("fixture did not quote the original adult-rite row")
			}
			old.Status = residentWorkDropped
			w.rebuildResidentWorkPlan(e, l, *now)
			state := w.residentDecisionState(e)
			ranking := w.residentLedgerPlanRanking(e, state)
			i, row := w.residentLedgerMainQuestStep(e, l, ranking, state)
			if e.eventDone(4) || i < 0 || residentLedgerBid(ranking[i]) != q.mainQuestBid || row == q.mainQuestStep {
				t.Fatal("control requires the same still-legal quest and a new live row")
			}
			before, assets, weights := viewWish615W(e), assetsWish615W(e), slices.Clone(l.Wishes)
			m := &w.aiActors.workLedgerStats.Model
			if w.stepResidentLedgerPlanner(e) || viewWish615W(e) != before || assetsWish615W(e) != assets || l.planner.wish != "" || !slices.Equal(l.Wishes, weights) ||
				m.StaleAfterCallback.Wish != 1 || m.Dispatched != 0 || m.GoldSpentAtDispatch != 0 {
				t.Fatal("still-legal quest must not carry consent to its new row")
			}
		})
	})

	t.Run("keep_leaves_current_intent_unchanged", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			w.chooseResidentIntent(e)
			r := e.aiActor.resident
			before, assets, intent, weights := viewWish615W(e), assetsWish615W(e), r.intent, slices.Clone(l.Wishes)
			askWish615W(t, w, e, "keep", true)
			acted := w.stepResidentLedgerPlanner(e)
			m := &w.aiActors.workLedgerStats.Model
			t.Logf("keep before=%+v after=%+v dispatched=%d unchangedAssets=%t", before, viewWish615W(e), m.Dispatched, assetsWish615W(e) == assets)
			if acted || m.Kept != 1 || m.Dispatched != 0 || m.GoldSpentAtDispatch != 0 || viewWish615W(e) != before || assetsWish615W(e) != assets ||
				r.intent.Goal != intent.Goal || r.intent.Ranking != intent.Ranking || !r.intent.Until.Equal(intent.Until) ||
				l.planner.wish != "" || !slices.Equal(weights, l.Wishes) {
				t.Fatal("keep must not change intent, pay, or move")
			}
		})
	})

	t.Run("reload_drops_delivered_reply_requires_new_answer", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
			e, now := wishActionResident615W(t, w)
			w.EnableResidentLedgerModel()
			l := reviewWishCycle615W(t, w, e, now, true)
			q := askWish615W(t, w, e, wishAction615W, true)
			w.saveAIActor(e)
			old, before, assets := e.aiActor, viewWish615W(e), assetsWish615W(e)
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
			if e == nil || reloaded == nil {
				t.Fatal("reload did not restore the resident and ledger")
			}
			m := &w.aiActors.workLedgerStats.Model
			t.Logf("reload before=%+v after=%+v dispatched=%d unchangedAssets=%t", before, viewWish615W(e), m.Dispatched, assetsWish615W(e) == assets)
			if e.char.ID != l.Life || viewWish615W(e) != before || assetsWish615W(e) != assets || reloaded.wishWeight("quests") == 0 ||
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

// On the native Ruri approach only the adult rite is required. Five Brothers
// stays unfinished and unquoted. Do not write a plan row or a scored bid for
// Ruri: both must come from the real actor and map admission.
func TestResidentWishCaveOffer615W(t *testing.T) {
	for _, mode := range []string{"legal_cave", "no_plan_row", "missing_adult_rite", "non_main_bid"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			checkedWishWorld615W(t, w, func() {
				e, now := wishActionResident615W(t, w)
				w.EnableResidentLedgerModel()
				w.placeOnFloor(e, 200, 228, 988, e.dir)
				e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 70, 250, 250, 250, 80
				e.char.MP = 100
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.Str, pet.Tgh, pet.Vital = 65, 15000, 12000, 10000
				pet.HP = w.petMaxHP(pet)
				for _, event := range []int{40, 46, 42} {
					e.setEventDone(event)
				}
				if mode != "missing_adult_rite" {
					e.setEventDone(4)
				}
				plan := activityPlanByID(t, "ruri-cave")
				p := &activities.Script{ID: "test-ruri-615w", Title: plan.Title, Category: "任务", Code: [][]string{{"activity", plan.ID}}}
				w.aiActors.scripts[p.ID] = p
				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
				l := w.ensureResidentWorkLedger(e)
				w.observeResidentLedgerPlanner(e, l, *now)
				const ruriRow = "step:quests:完成转生前置任务二"
				row := l.currentPlanLine(residentTierMid, ruriRow)
				state := w.residentDecisionState(e)
				if mode == "non_main_bid" {
					// Isolate classification from rank selection using a
					// real native side-quest ID with a positive test score.
					bid := residentBid{Goal: "quest", Quest: "hero-shell", Rate: 5}
					side := activityPlanByID(t, bid.Quest)
					if e.eventDone(side.Event) || !w.residentLedgerPlanBidEligible(e, bid, bid, state, false) {
						t.Fatal("control side quest did not pass the ordinary bid gate")
					}
					if i, _ := w.residentLedgerMainQuestBid(e, &[13]residentBid{bid}, state); i >= 0 {
						t.Fatal("side quest classified as a main step")
					}
					return
				}
				if mode == "missing_adult_rite" {
					q := askWishOptions615W(t, w, e, "keep")
					if row != nil || q.mainQuestBid.Quest == plan.ID || slices.Contains(q.options, "action/quest/ruri-cave/"+p.ID) || e.eventDone(4) {
						t.Fatal("without the adult rite the wish must not make Ruri available")
					}
					return
				}
				if row == nil || e.eventDone(31) || e.eventDone(39) {
					t.Fatal("expected the plan to use the unfinished legal cave rather than Five Brothers")
				}
				if mode == "no_plan_row" {
					row.Status = residentWorkDropped
					askWish615W(t, w, e, "keep", false, "action/quest/ruri-cave/")
					return
				}
				q := askWish615W(t, w, e, wishAction615W, true, "action/quest/ruri-cave/")
				if q.mainQuestStep != row.ID || q.mainQuestBid.Quest != plan.ID || slices.ContainsFunc(q.options, func(s string) bool {
					return strings.HasPrefix(s, "action/quest/five-brothers/")
				}) {
					t.Fatal("only the genuine cave offer may back this wish")
				}
				before, assets := viewWish615W(e), assetsWish615W(e)
				flags := [2]string{e.char.NowEvents, e.char.EndEvents}
				if !w.stepResidentLedgerPlanner(e) {
					t.Fatal("cave offer did not dispatch")
				}
				r, m := e.aiActor.resident, &w.aiActors.workLedgerStats.Model
				after, held := viewWish615W(e), assetsWish615W(e)
				moved := before.floor != after.floor || before.x != after.x || before.y != after.y
				questChanged := assets.bag != held.bag || flags != [2]string{e.char.NowEvents, e.char.EndEvents}
				t.Logf("cave before=%+v after=%+v dispatched=%d moved=%t questChanged=%t", before, after, m.Dispatched, moved, questChanged)
				if residentSelectedBid(r.intent).Quest != plan.ID || r.script == nil || r.script.activityID != plan.ID || (!moved && !questChanged) ||
					m.Dispatched != 1 || m.DispatchedFromWish != 1 || e.char.Gold != before.gold || m.GoldSpentAtDispatch != 0 ||
					held.spent != assets.spent || held.itemSpent != assets.itemSpent {
					t.Fatal("wish did not walk or advance its matched native cave step exactly once without payment")
				}
				if w.stepResidentLedgerPlanner(e) || m.Dispatched != 1 || viewWish615W(e) != after || assetsWish615W(e) != held {
					t.Fatal("cave reply repeated a dispatch or a payment")
				}
			})
		})
	}
}

// Hold a genuinely queued detour resume across the periodic review boundary.
// A scan can see that the script lacks space, but the dispatcher has not attempted
// to resume the script on this tick. Merely reviewing must not cancel it.
func TestResidentWishReviewPreservesScriptResume615W(t *testing.T) {
	for _, tc := range []struct {
		name         string
		delay        time.Duration // shift only the initialization/review schedule
		dispatchFree int           // zero stops after the original review assertions
	}{
		{name: "no_review_yet", delay: time.Second},
		{name: "periodic_review"},
		{name: "review_then_space_restored", dispatchFree: 4},
		{name: "review_then_space_still_missing", dispatchFree: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			checkedWishWorld615W(t, w, func() {
				e, now := wishActionResident615W(t, w)
				reviewAt := *now
				*now = reviewAt.Add(-residentLedgerReviewEvery + tc.delay)
				r := e.aiActor.resident
				_, e.char.MP = w.maxHPMP(e)
				w.EnableResidentLedgerModel()
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				if !w.residentLedgerPlannerEnabled() || l.wishWeight("quests") == 0 ||
					residentLedgerQuestsDone(e) >= len(residentLedgerQuestEvents) || !l.Reviewed.Equal(*now) {
					t.Fatal("fixture requires the planner and its existing unfinished main wish")
				}

				// This catalog program needs four slots. Fill with ordinary
				// travel feathers that preparation must not sell as junk.
				def := w.residentFeatherOffer(e, fishingVillage, "feather:3000", e.char.Gold).good.def
				if !residentTravelFeather(def) {
					t.Fatal("fixture needs a protected native travel feather")
				}
				e.inv = &inventory{}
				fillTo := func(free int) {
					for w.freeBagSlots(e) > free {
						if w.addItem(e.inv, w.newItem(def)) < 0 {
							t.Fatal("fixture could not add the protected bag stock")
						}
					}
					if w.freeBagSlots(e) != free {
						t.Fatal("fixture did not set the intended bag space")
					}
				}
				fillTo(4)
				p := contractProgram(e, activities.ContractRequires{FreeBag: 4})
				p.ID, p.Category = "review-resume-615w", "任务"
				p.Code = [][]string{{"delay", "30000"}, {"end"}}
				w.aiActors.scripts[p.ID] = p
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: p.Anchor, trial: true}}}
				key := "script:" + p.ID
				*now = reviewAt.Add(-21 * time.Minute)
				offered, score := w.residentScriptOffer(e, w.residentDecisionState(e))
				if offered != p || score <= 0 {
					t.Fatal("the same program must be reachable and initially offered")
				}
				if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: offered.ID, Rate: score}) {
					t.Fatal("the offered script did not start through the normal dispatcher")
				}
				w.observeResidentWorkLedger(e)
				line := l.find(residentTierShort, key)
				if r.script == nil || r.script.script != p || !now.Before(r.script.waitUntil) || line == nil || line.Status != residentWorkActive {
					t.Fatal("the original program did not become active work")
				}
				id := line.ID
				// Feed the same supply-detour boundaries as the resident loop.
				// The production observer pushes and pops the frame; the test
				// does not create or replace a resume or bypass its cooldown.
				r.returning = true
				if w.stepResidentScript(e) || r.script != nil {
					t.Fatal("the running script did not pause through the supply-detour path")
				}
				w.observeResidentWorkLedger(e)
				if len(l.Stack) != 1 || l.Stack[0].Entry != id || l.Stack[0].Key != key || !l.Stack[0].Resumable || l.Resume != nil {
					t.Fatal("the detour must retain the original resumable work before return")
				}
				fillTo(2) // independent stock change while the work is paused
				*now = reviewAt.Add(-time.Second)
				r.returning = false
				w.observeResidentWorkLedger(e)
				head := l.Resume
				if head == nil || head.Entry != id || head.Key != key || head.Bid.Goal != "script" || head.Bid.Script != p.ID ||
					!reviewAt.Before(head.Deadline) || !reviewAt.Before(head.NextTry) ||
					r.script != nil || r.sharedAssist != nil || e.aiActor.resident != r || r.workLedger != l ||
					len(l.Stack)+len(l.ResumeNext) != 0 || l.block(key) != nil {
					t.Fatal("return must leave the original live resume, with no retry due at review")
				}
				if row := l.entry(id); row == nil || residentWorkClosed(row.Status) || row.Key != key ||
					w.aiActors.scripts[p.ID] != p || !w.residentScriptReady(e, p) ||
					w.residentScriptStartDistance(e, aiWaypoint{x: p.Anchor[0], y: p.Anchor[1], radius: residentScriptStartRadius}) != 0 {
					t.Fatal("ranking must be able to reach preparation of this same live program")
				}
				if remedies, gap := w.residentScriptPreparation(e, p); len(remedies) != 0 || gap == nil ||
					gap.Kind != shortfallBag || gap.Have != 2 || gap.Need != 4 {
					t.Fatalf("expected an unremedied four-slot requirement on that program: %+v", gap)
				}

				stats := &w.aiActors.workLedgerStats
				before, assets, deadline, tries := viewWish615W(e), assetsWish615W(e), head.Deadline, head.Tries
				reviews, missed, failed := stats.Reviews, stats.ResumeMisses.Blocked, stats.ResumeFailed
				*now = reviewAt
				w.observeResidentWorkLedger(e)
				wantReviews := reviews
				if tc.delay == 0 {
					wantReviews++
				}
				if stats.Reviews != wantReviews || l.Reviewed.Equal(*now) != (tc.delay == 0) {
					t.Fatalf("did not hit the expected review boundary: reviews=%d want=%d", stats.Reviews-reviews, wantReviews-reviews)
				}
				row := l.entry(id)
				t.Logf("review=%t sameResume=%t sameWork=%t openRow=%t blockedMisses=%d failedResumes=%d unchangedAssets=%t",
					tc.delay == 0, l.Resume == head, w.aiActors.scripts[p.ID] == p, row != nil && !residentWorkClosed(row.Status),
					stats.ResumeMisses.Blocked-missed, stats.ResumeFailed-failed, viewWish615W(e) == before && assetsWish615W(e) == assets)
				if l.Resume != head || head.Entry != id || head.Key != key || head.Bid.Script != p.ID ||
					head.Deadline != deadline || head.Tries != tries || row == nil || row.Key != key || residentWorkClosed(row.Status) ||
					e.aiActor.resident != r || r.workLedger != l || w.aiActors.scripts[p.ID] != p || l.block(key) != nil ||
					stats.ResumeMisses.Blocked != missed || stats.ResumeFailed != failed || r.script != nil ||
					viewWish615W(e) != before || assetsWish615W(e) != assets {
					t.Fatal("review of an unmet contract must not evict the pending original work or treat it as a failed dispatch")
				}
				if tc.dispatchFree != 0 {
					if tc.dispatchFree == 4 {
						removed := 0
						for i, item := range e.inv {
							if i >= data.EquipSlots && item != nil && item.ID == def.ID {
								e.inv[i] = nil // outside the dispatch; no sale or credit
								removed++
								if removed == 2 {
									break
								}
							}
						}
						if removed != 2 {
							t.Fatal("fixture could not release two protected feathers")
						}
					}
					if w.freeBagSlots(e) != tc.dispatchFree {
						t.Fatalf("before dispatch: free slots=%d want %d", w.freeBagSlots(e), tc.dispatchFree)
					}
					dispatchWishScriptAfterReview615W(t, w, e, now, head, p, tc.dispatchFree == 4)
				}
			})
		})
	}
}

// Exercise the original selected intent, not a freshly scored substitute or
// a direct script start. Count from after the review and fixture stock change.
func dispatchWishScriptAfterReview615W(t *testing.T, w *World, e *entity, now *time.Time, head *residentWorkResume, p *activities.Script, ready bool) {
	t.Helper()
	r := e.aiActor.resident
	l, stats := r.workLedger, &w.aiActors.workLedgerStats
	at, bid := *now, residentSelectedBid(r.intent)
	if l.Resume != head || bid.Goal != "script" || bid.Script != p.ID ||
		!at.Before(r.intent.Until) || !at.Before(head.NextTry) || w.residentWorkBlocked(e, bid) {
		t.Fatal("post-review dispatch requires the still-selected original script and live resume")
	}
	w.RecordAIHistory = true
	before, assets := viewWish615W(e), assetsWish615W(e)
	resumed, missed, failed, blocks, opened := stats.Resumed, stats.ResumeMisses.Blocked, stats.ResumeFailed, stats.Blocks, stats.Started
	check := func(stage string, wantResumed, wantBlocked uint64, wantStatus string) {
		t.Helper()
		starts := uint64(0)
		for _, h := range e.aiActor.history {
			if h.At >= at.Unix() && h.Kind == "脚本开始" {
				starts++
			}
		}
		row := l.find(residentTierShort, head.Key)
		t.Logf("%s: resumed=%d blocked=%d failed=%d unchangedAssets=%t", stage,
			stats.Resumed-resumed, stats.ResumeMisses.Blocked-missed, stats.ResumeFailed-failed,
			viewWish615W(e) == before && assetsWish615W(e) == assets)
		if r.workLedger != l || l.Resume != nil || len(l.ResumeNext)+len(l.Stack) != 0 ||
			row == nil || row.ID != head.Entry || row.Status != wantStatus || starts != wantResumed ||
			stats.Resumed != resumed+wantResumed || stats.ResumeMisses.Blocked != missed+wantBlocked ||
			stats.ResumeFailed != failed+wantBlocked || stats.Blocks != blocks+wantBlocked || stats.Started != opened ||
			viewWish615W(e) != before || assetsWish615W(e) != assets {
			t.Fatalf("%s: changed the wrong work, count, resume, or assets", stage)
		}
	}
	if acted := w.stepResidentSelectedSkill(e); acted != ready {
		t.Fatalf("first selected dispatch acted=%t want %t", acted, ready)
	}
	if ready {
		run := r.script
		if run == nil || run.script != p || run.entryID != p.ID || !run.entryAt.Equal(at) || !at.Before(run.waitUntil) {
			t.Fatal("selected dispatch did not execute the same program's first delay")
		}
		w.observeResidentWorkLedger(e)
		check("first dispatch", 1, 0, residentWorkActive)
		*now = now.Add(time.Second)
		w.observeResidentWorkLedger(e)
		check("next observation", 1, 0, residentWorkActive)
		if r.script != run || l.block(head.Key) != nil {
			t.Fatal("second observation replaced the run or introduced a block")
		}
		return
	}
	check("first dispatch", 0, 1, residentWorkWaiting)
	*now = now.Add(time.Second)
	if w.stepResidentSelectedSkill(e) {
		t.Fatal("second selected dispatch acted while the bag requirement was still unmet")
	}
	check("second dispatch", 0, 1, residentWorkWaiting)
	if b := l.block(head.Key); b == nil || b.Reason != residentBlockItem || b.Failures != 1 ||
		!b.At.Equal(at) || !w.residentWorkBlocked(e, bid) || r.script != nil || r.sharedAssist != nil {
		t.Fatal("missing bag space must create one genuine block with no script start")
	}
}

func TestResidentWishReviewPreservesEarnGoal615W(t *testing.T) {
	for _, tc := range []struct {
		name        string
		target      int
		untilOffset time.Duration
		keep        bool
		completions int
	}{
		{name: "funded_at_target", target: 12000, untilOffset: time.Hour, completions: 1},
		{name: "expires_at_review", target: 14000},
		{name: "unfunded_before_expiry", target: 14000, untilOffset: time.Hour, keep: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			checkedWishWorld615W(t, w, func() {
				e, now := wishActionResident615W(t, w)
				r := e.aiActor.resident
				w.RecordAIHistory = true
				_, e.char.MP = w.maxHPMP(e)
				w.EnableResidentLedgerModel()
				w.observeResidentWorkLedger(e)
				l, stats := r.workLedger, &w.aiActors.workLedgerStats
				if !w.residentLedgerPlannerEnabled() || l.wishWeight("quests") == 0 ||
					residentLedgerQuestsDone(e) >= len(residentLedgerQuestEvents) || !l.Reviewed.Equal(*now) || e.char.Gold != 12000 {
					t.Fatal("fixture requires legal wish-plan preview and the shared 12000 balance")
				}
				reviewAt := now.Add(residentLedgerReviewEvery)
				const purpose = "615W 原攒钱目标"
				want := residentEarnGoal{For: purpose, Target: tc.target, Minutes: 10, Until: reviewAt.Add(tc.untilOffset)}
				goal := want
				r.earnGoal = &goal
				countCompletions := func() int {
					n := 0
					for _, h := range e.aiActor.history {
						if h.Kind == "攒钱达成" {
							n++
						}
					}
					return n
				}
				before, assets := viewWish615W(e), assetsWish615W(e)
				reviews, completions := stats.Reviews, countCompletions()
				*now = reviewAt
				w.observeResidentWorkLedger(e)
				if !l.Reviewed.Equal(reviewAt) || stats.Reviews != reviews+1 || l.wishWeight("quests") == 0 ||
					r.earnGoal != &goal || goal != want || countCompletions() != completions ||
					viewWish615W(e) != before || assetsWish615W(e) != assets {
					t.Fatal("periodic review must preserve the exact earning goal, history count and assets")
				}
				for pass := 1; pass <= 2; pass++ {
					ranking := w.rankResidentActions(e, w.residentDecisionState(e))
					boost := slices.ContainsFunc(ranking[:], func(b residentBid) bool {
						return slices.ContainsFunc(b.Factors, func(f residentScoreFactor) bool {
							return f.Label == "为「"+purpose+"」攒钱，还差 2000 石币" && f.Delta == 1.2
						})
					})
					if tc.keep && (r.earnGoal != &goal || goal != want) || !tc.keep && r.earnGoal != nil || boost != tc.keep ||
						countCompletions() != completions+tc.completions || viewWish615W(e) != before || assetsWish615W(e) != assets {
						t.Fatalf("normal ranking %d: goal=%+v earningBoost=%t completionDelta=%d", pass, r.earnGoal, boost, countCompletions()-completions)
					}
				}
				if tc.completions == 1 && !historyHas(e, "攒钱达成", purpose+" · 已有 12000 石币") {
					t.Fatal("the sole completion must record the original purpose and actual balance")
				}
			})
		})
	}
}
