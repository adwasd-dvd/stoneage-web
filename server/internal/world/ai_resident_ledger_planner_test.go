package world

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

type ledgerPlannerTestModel struct {
	input   chan actorObservation
	reply   string
	release <-chan struct{}
}

func (m ledgerPlannerTestModel) Reply(_ context.Context, prompt, input string) (string, error) {
	var observation actorObservation
	if strings.HasPrefix(prompt, "台账规划") {
		if err := json.Unmarshal([]byte(input), &observation); err != nil {
			return "", err
		}
		m.input <- observation
		if m.release != nil {
			<-m.release
		}
	}
	return m.reply, nil
}

func TestResidentLedgerPlannerEvents(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		if l.planner.observed {
			t.Error("ledger alone started the planner")
		}
		w.EnableResidentLedgerModel()
		for _, mode := range []string{"off", "shadow"} {
			if err := w.EnableResidentWorkLedger(mode); err != nil {
				t.Error(err)
			}
			w.observeResidentWorkLedger(e)
			if l.planner.observed {
				t.Errorf("%s started the planner", mode)
			}
		}
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Error(err)
		}
		w.observeResidentWorkLedger(e)
		if l.planner.events != ledgerPlanLife {
			t.Errorf("initial events: %v", l.planner.events)
		}
		l.planner.events = 0
		for range 4 {
			w.observeResidentWorkLedger(e)
		}
		if l.planner.events != 0 {
			t.Error("ordinary observations requested planning")
		}
		run := &residentScriptRun{entryID: program.ID}
		l.planner.script = run
		w.noteResidentWorkScriptEnd(e, run, "native completion", true, true)
		if l.planner.events != ledgerPlanCompleted || w.aiActors.workLedgerStats.Model.ScriptCompleted != 1 {
			t.Error("native completion did not queue and settle")
		}
		l.planner.events = 0
		w.noteResidentWorkScriptEnd(e, run, "duplicate receipt", true, true)
		if l.planner.events != 0 || w.aiActors.workLedgerStats.Model.ScriptCompleted != 1 {
			t.Error("duplicate completion requeued or settled")
		}
		e.char.Level += 5
		w.observeResidentWorkLedger(e)
		w.blockResidentWork(e, "goal:train", residentBlockNoSpot, "没有安全练级点", residentWorkNeed{})
		w.observeResidentWorkLedger(e)
		w.observeResidentWorkLedger(e)
		if l.planner.events != ledgerPlanChanged|ledgerPlanBlocked {
			t.Errorf("merged events: %v", l.planner.events)
		}
		l.planner.events = 0
		w.observeResidentWorkLedger(e)
		if l.planner.events != 0 {
			t.Error("same blocked episode was queued again")
		}
		*now = now.Add(residentLedgerReviewEvery)
		w.observeResidentWorkLedger(e)
		if l.planner.events != ledgerPlanReview {
			t.Errorf("review events: %v", l.planner.events)
		}

		p := e.aiActor
		next, _ := w.reincarnateResidentWorkLedger(e, p.resident.disposition, p.key, e.char.ID+1)
		e.char.ID++
		p.resident.workLedger = next
		w.observeResidentWorkLedger(e)
		if next.planner.events != ledgerPlanLife || next.planner.pending != nil {
			t.Error("new life did not start with a fresh planner")
		}
	})
}

func TestResidentLedgerPlannerReply(t *testing.T) {
	for _, name := range []string{"dispatch", "wish", "blocked_wish", "illegal", "deadline", "pending_move", "event", "moved", "level", "goal", "lost_budget", "new_intent", "blocked", "assist"} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := setup(t)
			var e, peer *entity
			var now *time.Time
			const action = "action/team//"
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + action + `"}`}
			release := make(chan struct{}, 1)
			if name == "pending_move" {
				model.release = release
				defer close(release)
			}
			if name == "illegal" {
				model.reply = `{"goal":"action/exchange//","reason":"arbitrary instructions"}`
			} else if name == "wish" || name == "blocked_wish" {
				model.reply = `{"goal":"wish/helper"}`
			}

			w.Do(func() {
				w.UseAIDialogue(t.Context())
				if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				clock := w.now()
				now = &clock
				w.now = func() time.Time { return clock }
				w.aiActors.nextTick = clock.Add(24 * time.Hour)
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 633, 492)
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
				e.char.Level, e.char.Gold, e.char.Points = 8, 10000, 0
				p := w.aiActors.profiles[aiCompanionProfiles+1]
				p.char.Level = 8
				peer = w.placeAIActor(p, fishingOutskirts, 634, 492)
				w.setResidentIntent(e, "explore", "rule")
				w.observeResidentWorkLedger(e)
				l := e.aiActor.resident.workLedger
				l.Wishes = []residentWish{{ID: "rebirth", Weight: 65}, {ID: "helper", Weight: 35}}
				if name == "blocked_wish" {
					l.planner.queue(ledgerPlanBlocked, w.now())
				}
				w.stepResidentLedgerPlanner(e)
			})
			select {
			case input := <-model.input:
				if input.Ledger == nil || !slices.Contains(input.Options, action) || !slices.Contains(input.Options, "wish/helper") {
					t.Fatalf("eligible decision missing from planner input: %+v", input.Options)
				}
			case <-time.After(time.Second):
				t.Fatal("the initial event did not call the model")
			}

			if name == "pending_move" {
				w.Do(func() {
					w.placeOnFloor(e, fishingVillage, 91, 90, 0)
					w.stepResidentLedgerPlanner(e)
				})
				release <- struct{}{}
				waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
				w.Do(func() {
					w.stepResidentLedgerPlanner(e)
					s := w.aiActors.workLedgerStats.Model
					if s.Stale != 1 || s.StaleBeforeCallback != (ledgerStaleReasons{Floor: 1}) ||
						s.StaleAfterCallback != (ledgerStaleReasons{}) || s.Dispatched != 0 || e.party != nil {
						t.Errorf("late callback counted twice or dispatched: %+v", s)
					}
				})
				return
			}
			waitActorCondition(t, w, func() bool {
				q := e.aiActor.resident.workLedger.planner.pending
				return q != nil && q.replied
			})
			w.Do(func() {
				r := e.aiActor.resident
				switch name {
				case "deadline":
					*now = now.Add(residentLedgerPlanDeadline)
				case "moved":
					w.placeOnFloor(e, fishingVillage, 91, 90, 0)
				case "lost_budget", "blocked_wish":
					e.char.Gold = 0
				case "event":
					r.workLedger.planner.queue(ledgerPlanBlocked, w.now())
					e.char.Level++ // also changed, but the pending event wins
				case "level":
					e.char.Level++
				case "goal":
					r.workLedger.planner.pending.goal.Goal = "train"
				case "new_intent":
					r.intent.Until = r.intent.Until.Add(time.Second)
				case "blocked":
					w.blockResidentWork(e, "goal:team", residentBlockRoute, "route closed", residentWorkNeed{})
				case "assist":
					r.sharedAssist = &residentSharedAssist{}
				}
				w.stepResidentLedgerPlanner(e)
				w.stepResidentLedgerPlanner(e) // consumed reply cannot dispatch twice
				s := w.aiActors.workLedgerStats.Model
				want := map[string]ledgerStaleReasons{
					"level": {Life: 1}, "goal": {Goal: 1}, "moved": {Floor: 1}, "new_intent": {IntentUntil: 1}, "assist": {Busy: 1},
					"event": {Event: 1}, "blocked": {Action: 1}, "lost_budget": {Action: 1}, "blocked_wish": {Wish: 1},
				}
				if s.StaleBeforeCallback != (ledgerStaleReasons{}) || s.StaleAfterCallback != want[name] {
					t.Errorf("unexpected stale reasons: before=%+v after=%+v", s.StaleBeforeCallback, s.StaleAfterCallback)
				}
				if name == "blocked_wish" && (s.Wishes != 0 || r.workLedger.wishWeight("helper") != 35 || r.workLedger.planner.wish != "") {
					t.Error("unavailable wish changed ledger during blocked reply")
				}
				if s.Calls != 1 || s.Life != 1 || r.workLedger.planner.pending != nil {
					t.Errorf("unexpected planner counters: %+v", s)
				}
				switch name {
				case "dispatch":
					if s.Dispatched != 1 || s.PartiesFormed != 1 || r.intent.Goal != "team" || e.party == nil || peer.party != e.party {
						t.Errorf("model did not change goal and form a native party: intent=%s stats=%+v", r.intent.Goal, s)
					}
				case "wish":
					if s.Wishes != 1 || r.workLedger.wishWeight("helper") != 65 {
						t.Errorf("wish priority did not update the ledger: %+v", s)
					}
				default:
					if s.Dispatched != 0 || s.Stale+s.Invalid+s.Timeout != 1 || r.intent.Goal != "explore" {
						t.Errorf("unsafe response changed the plan: %+v", s)
					}
					if name == "deadline" && s.Timeout != 1 || name == "illegal" && s.Invalid != 1 ||
						name != "deadline" && name != "illegal" && s.Stale != 1 {
						t.Errorf("incorrect rejection class: %+v", s)
					}
				}
			})
		})
	}
}
