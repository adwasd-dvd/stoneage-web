package world

import (
	"context"
	"encoding/json"
	"fmt"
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

func (m ledgerPlannerTestModel) Reply(ctx context.Context, prompt, input string) (string, error) {
	var observation actorObservation
	if strings.HasPrefix(prompt, "台账规划") {
		if err := json.Unmarshal([]byte(input), &observation); err != nil {
			return "", err
		}
		if !slices.Equal(LedgerChoices(ctx), observation.Options) {
			return "", fmt.Errorf("ledger choices differ from observation")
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
	for _, name := range []string{"recovery_dispatch", "recovery_expired", "recovery_busy", "recovery_hurt", "dispatch", "renewal", "short_event", "quest_knowledge", "wish", "blocked_wish", "illegal", "deadline", "pending_deadline", "request_deadline", "pending_move", "event", "moved", "level", "goal", "lost_budget", "new_intent", "blocked", "assist", "stock", "market", "packed", "pet_storage"} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := setup(t)
			var e, peer *entity
			var now *time.Time
			const action = "action/team//"
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + action + `"}`}
			release := make(chan struct{}, 1)
			recovery := strings.HasPrefix(name, "recovery_")
			if recovery || name == "pending_move" || name == "pending_deadline" {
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
				if name == "quest_knowledge" {
					ranking := &[13]residentBid{{Goal: "quest", Quest: "adult-rite"}}
					if !w.setResidentIntentRanking(e, "quest", "rule", ranking, nil) {
						t.Error("failed to set quest intent")
					}
					e.aiActor.resident.activity = activityQuest
				} else {
					w.setResidentIntent(e, "explore", "rule")
				}
				w.observeResidentWorkLedger(e)
				l := e.aiActor.resident.workLedger
				l.Wishes = []residentWish{{ID: "rebirth", Weight: 65}, {ID: "helper", Weight: 35}}
				if recovery || name == "blocked_wish" {
					l.planner.queue(ledgerPlanBlocked, w.now())
				}
				if name == "renewal" || name == "short_event" {
					r := e.aiActor.resident
					r.intent.Until = now.Add(time.Second)
					r.nextIntent = now.Add(3 * time.Second)
					if name == "short_event" {
						l.planner.until = now.Add(2 * time.Second)
					} else {
						until, events := l.planner.until, l.planner.events
						w.stepResidentLedgerPlanner(e)
						*now = now.Add(2 * time.Second)
						w.stepResidentLedgerPlanner(e)
						if l.planner.pending != nil || w.aiActors.workLedgerStats.Model.Calls != 0 ||
							l.planner.events != events || l.planner.until != until || e.aiActor.planning {
							t.Error("spent a call on the retiring intent or lost the trigger")
						}
						*now = now.Add(time.Second)
						w.chooseResidentIntent(e)
						if !r.intent.Until.After(*now) {
							t.Error("rule did not renew intent")
						}
					}
				}
				w.stepResidentLedgerPlanner(e)
			})
			select {
			case input := <-model.input:
				if name == "quest_knowledge" {
					if k := input.QuestKnowledge; k == nil || k.Phase != "accept" || k.RequiredLevel != 30 || k.Level != 8 {
						t.Fatalf("planner missed quest: %+v", k)
					}
					w.Do(func() {
						e.aiActor.resident.intent.Until = w.now()
						if w.actorObservation(e).QuestKnowledge != nil {
							t.Error("expired quest still attached to observation")
						}
					})
					return
				}
				if input.Ledger == nil || !slices.Contains(input.Options, action) || !slices.Contains(input.Options, "wish/helper") {
					t.Fatalf("eligible decision missing from planner input: %+v", input.Options)
				}
			case <-time.After(time.Second):
				t.Fatal("the initial event did not call the model")
			}

			if recovery {
				w.Do(func() {
					r := e.aiActor.resident
					q := r.workLedger.planner.pending
					if q == nil || !q.blocked {
						t.Error("missing blocked request")
						return
					}
					*now = now.Add(residentLedgerRequestTimeout - time.Millisecond)
					if !w.stepResidentLedgerPlanner(e) || r.workLedger.planner.pending != q ||
						e.party != nil || e.char.Gold != 10000 || r.intent.Goal != "explore" {
						t.Error("unrelated action allowed or state changed while waiting")
					}
					switch name {
					case "recovery_expired":
						*now = now.Add(time.Millisecond)
					case "recovery_hurt":
						e.char.HP = 1
					case "recovery_busy":
						r.stockTrip = &residentStockTrip{}
					default:
						return
					}
					if w.stepResidentLedgerPlanner(e) || r.workLedger.planner.pending != nil {
						t.Error("stale recovery still owns action")
					}
				})
				release <- struct{}{}
				if name != "recovery_dispatch" {
					waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
					w.Do(func() {
						s := w.aiActors.workLedgerStats.Model
						if s.Callbacks.Discarded != 1 || s.Calls != 1 || s.Dispatched != 0 || e.party != nil || e.char.Gold != 10000 ||
							name == "recovery_expired" && s.TimeoutReasons.BeforeCallback != 1 ||
							(name == "recovery_busy" || name == "recovery_hurt") && s.StaleBeforeCallback.Busy != 1 {
							t.Errorf("late reply: %+v", s)
						}
					})
					return
				}
			}
			if name == "pending_move" || name == "pending_deadline" {
				w.Do(func() {
					if w.stepResidentLedgerPlanner(e) {
						t.Error("ordinary planning must not stop rule actions")
					}
					if name == "pending_deadline" {
						*now = now.Add(residentLedgerPlanDeadline)
					} else {
						w.placeOnFloor(e, fishingVillage, 91, 90, 0)
					}
					w.stepResidentLedgerPlanner(e)
				})
				release <- struct{}{}
				waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
				w.Do(func() {
					w.stepResidentLedgerPlanner(e)
					s := w.aiActors.workLedgerStats.Model
					if s.Callbacks.Discarded != 1 || s.Callbacks.Under2s+s.Callbacks.From2To5s+s.Callbacks.From5s != 1 {
						t.Errorf("late callback: %+v", s.Callbacks)
					}
					if name == "pending_deadline" {
						if s.Timeout != 1 || s.TimeoutReasons != (ledgerTimeoutReasons{BeforeCallback: 1}) || s.Stale != 0 || s.Dispatched != 0 {
							t.Errorf("late timeout %+v", s)
						}
						return
					}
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
				case "request_deadline":
					r.workLedger.planner.pending.timedOut = true
					*now = now.Add(residentLedgerPlanDeadline)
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
				case "stock":
					r.stockTrip = &residentStockTrip{}
				case "market":
					r.gateForageUntil = now.Add(time.Minute)
				case "packed":
					r.packedForage = &packedForage{}
				case "pet_storage":
					r.captureStorage = &captureStorageTrip{}
				case "assist":
					r.sharedAssist = &residentSharedAssist{}
				}
				w.stepResidentLedgerPlanner(e)
				w.stepResidentLedgerPlanner(e) // consumed reply cannot dispatch twice
				s := w.aiActors.workLedgerStats.Model
				want := map[string]ledgerStaleReasons{
					"level": {Life: 1}, "goal": {Goal: 1}, "moved": {Floor: 1}, "new_intent": {IntentUntil: 1}, "assist": {Busy: 1},
					"stock": {Busy: 1}, "market": {Busy: 1}, "packed": {Busy: 1}, "pet_storage": {Busy: 1},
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
				case "recovery_dispatch", "dispatch", "renewal", "short_event":
					if s.Dispatched != 1 || s.DispatchByAction != (ledgerDispatchActions{Team: 1}) || s.DispatchedFromWish != 0 || s.PartiesFormed != 1 || r.intent.Goal != "team" || e.party == nil || peer.party != e.party {
						t.Errorf("model did not change goal and form a native party: intent=%s stats=%+v", r.intent.Goal, s)
					}
				case "wish":
					if s.DispatchedFromWish != s.Dispatched || s.Wishes != 1 || r.workLedger.wishWeight("helper") != 65 {
						t.Errorf("wish priority did not update the ledger: %+v", s)
					}
				default:
					if s.DispatchByAction != (ledgerDispatchActions{}) || s.Dispatched != 0 || s.Stale+s.Invalid+s.Timeout != 1 || r.intent.Goal != "explore" {
						t.Errorf("unsafe response changed the plan: %+v", s)
					}
					if name == "request_deadline" {
						if s.Timeout != 1 || s.TimeoutReasons != (ledgerTimeoutReasons{Request: 1}) {
							t.Errorf("overlapping deadlines: %+v", s)
						}
						return
					}
					if name == "deadline" && (s.Timeout != 1 || s.TimeoutReasons != (ledgerTimeoutReasons{AfterCallback: 1})) || name == "illegal" && s.Invalid != 1 ||
						name != "deadline" && name != "illegal" && s.Stale != 1 {
						t.Errorf("incorrect rejection class: %+v", s)
					}
				}
			})
		})
	}
}

func TestResidentLedgerPlannerScriptOutcomes(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, program := ledgerResident(t, w, "on")
		w.EnableResidentLedgerModel()
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		p := &r.workLedger.planner
		m := &w.aiActors.workLedgerStats.Model
		for _, tc := range []struct {
			name             string
			complete, useful bool
			reason           string
			want             residentPlanScriptOutcomes
		}{
			{"productive", true, true, "", residentPlanScriptOutcomes{Useful: 1}},
			{"no change", true, false, "", residentPlanScriptOutcomes{NoProgress: 1}},
			{"occupied", false, false, "路线占用", residentPlanScriptOutcomes{BeforeAttempt: 1}},
			{"pickup", false, false, "", residentPlanScriptOutcomes{BeforeAttempt: 1}},
			{"supply", false, false, "先处理补给或队伍活动", residentPlanScriptOutcomes{SupplyPause: 1}},
			{"death", false, false, "路线", residentPlanScriptOutcomes{Defeat: 1}},
			{"blocked", false, false, "路线中断", residentPlanScriptOutcomes{Blocked: 1}},
			{"unknown", false, false, "private-text-must-stay-local", residentPlanScriptOutcomes{Interrupted: 1}},
		} {
			*m = residentLedgerPlanStats{}
			run := &residentScriptRun{entryID: program.ID, entryGold: e.char.Gold - 3, occupiedPaused: tc.name == "occupied", freightPickupPaused: tc.name == "pickup"}
			if tc.name == "death" {
				run.deaths = 1
			}
			p.script = run
			for range 2 {
				w.noteResidentWorkScriptEnd(e, run, tc.reason, tc.complete, tc.useful)
			}
			if m.ScriptOutcomes != tc.want || m.ScriptNetGold != 3 || m.ScriptCompleted != tc.want.Useful || m.ScriptFailed != 1-tc.want.Useful-tc.want.BeforeAttempt {
				t.Errorf("%s: %+v gold=%d legacy=%d/%d", tc.name, m.ScriptOutcomes, m.ScriptNetGold, m.ScriptCompleted, m.ScriptFailed)
			}
		}
		raw, err := json.Marshal(m)
		if err != nil || strings.Contains(string(raw), "private-text") || strings.Contains(string(raw), program.ID) || !strings.Contains(string(raw), `"script_outcomes":`) || !strings.Contains(string(raw), `"interrupted":1`) {
			t.Error("public script status")
		}
		// A previous run, a detached same-name receipt, and a new synchronous
		// run can all share the key. Count only the latter, once.
		*m = residentLedgerPlanStats{}
		old := &residentScriptRun{entryID: program.ID}
		next := &residentScriptRun{entryID: program.ID, entryGold: e.char.Gold - 7}
		p.dispatching = residentLedgerBidID{Goal: "script", Script: program.ID}
		p.beforeDispatch = old
		r.script = old
		w.noteResidentWorkScriptEnd(e, old, "", false, false)
		r.script = next
		w.noteResidentWorkScriptEnd(e, old, "", false, false)
		for range 2 {
			w.noteResidentWorkScriptEnd(e, next, "", false, false)
		}
		if m.ScriptOutcomes != (residentPlanScriptOutcomes{Interrupted: 1}) || m.ScriptNetGold != 7 || m.ScriptFailed != 1 {
			t.Errorf("synchronous receipt %+v", m.ScriptOutcomes)
		}
		r.script = nil
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestResidentLedgerCallbackTiming(t *testing.T) {
	var c ledgerCallbacks
	c.record(2*time.Second-time.Nanosecond, false, false)
	c.record(2*time.Second, false, false)
	c.record(5*time.Second-time.Nanosecond, false, true)
	c.record(5*time.Second, false, false)
	c.record(8*time.Second, true, true)
	if c != (ledgerCallbacks{Under2s: 1, From2To5s: 2, From5s: 2, RequestDeadline: 1, Discarded: 2}) {
		t.Fatal(c)
	}
}

func TestResidentLedgerDispatchActions(t *testing.T) {
	var s residentLedgerPlanStats
	for _, goal := range []string{"quest", "script", "team", "help", "craft", "forage", "fare_forage", "buy", "withdraw", "training", "unrecognized"} {
		s.recordDispatch(goal)
	}
	want := ledgerDispatchActions{Quest: 1, Script: 1, Team: 1, Help: 1, Craft: 1, Forage: 1, FareForage: 1, Buy: 1, Withdraw: 1, Training: 1, Other: 1}
	raw, err := json.Marshal(s)
	var out struct {
		Total   uint64            `json:"dispatched"`
		Actions map[string]uint64 `json:"dispatch_by_action"`
	}
	if err != nil || json.Unmarshal(raw, &out) != nil || len(out.Actions) != 11 || out.Actions["fare_forage"] != 1 {
		t.Fatal("missing public dispatch breakdown")
	}
	var sum uint64
	for _, n := range out.Actions {
		sum += n
	}
	if sum != out.Total {
		t.Fatalf("action sum=%d, total=%d", sum, out.Total)
	}
	if s.Dispatched != 11 || s.DispatchByAction != want {
		t.Fatalf("dispatch breakdown: %d %+v", s.Dispatched, s.DispatchByAction)
	}
}
