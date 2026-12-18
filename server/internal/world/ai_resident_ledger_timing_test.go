package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func ledgerDoorResident(t *testing.T, w *World, model ledgerPlannerTestModel, y int, script bool) (*entity, *time.Time, *activities.Script) {
	t.Helper()
	e, now, program := ledgerResident(t, w, "on")
	w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
	r := e.aiActor.resident
	r.doorOffset = 0
	r.circuit = &fishingCircuit
	e.char.Charm = 100
	// Keep unrelated exchange calls and supply detours out of the walk.
	r.nextGift, r.nextBehaviorSpend = now.Add(time.Hour), now.Add(time.Hour)
	r.nextGearSupply, r.nextEnergySupply = now.Add(time.Hour), now.Add(time.Hour)
	r.nextDoctor = now.Add(time.Hour)
	r.nextPetQuest = now.Add(time.Hour)
	e.char.Level, e.char.Gold, e.char.Points = 8, 10000, 0
	if script {
		e.char.Level = 10
	}
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.stepTokens = StepBurst
	w.placeOnFloor(e, fishingElderHouse, 20, y, 0)
	r.intent = residentIntent{Goal: "explore", Until: now.Add(time.Minute)}
	return e, now, program
}

func TestResidentLedgerSameStep(t *testing.T) {
	for _, mode := range []string{"exit", "walk", "two steps", "approach", "script", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 4), reply: `{"goal":"keep"}`}
			w.Do(func() {
				y := 20
				if mode == "approach" {
					y = 19
				} else if mode == "walk" {
					y = 17
				} else if mode == "two steps" {
					y = 18
				}
				e, now, program := ledgerDoorResident(t, w, model, y, mode == "script")
				w.EnableResidentLedgerModel()
				r := e.aiActor.resident
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				stats := &w.aiActors.workLedgerStats.Model
				switch mode {
				case "walk":
					w.stepAIResident(e)
					if e.y != 18 || len(r.path) != 3 || stats.Calls != 1 {
						t.Fatalf("ordinary walk: y=%d remaining=%d calls=%d", e.y, len(r.path), stats.Calls)
					}
					return
				case "two steps":
					w.stepAIResident(e)
					if e.y != 19 || len(r.path) != 2 || stats.Calls != 0 || stats.Budget != 0 || l.planner.events&ledgerPlanLife == 0 || !w.ledgerExitNext(e, 20, 18) {
						t.Fatalf("two steps y=%d path=%v calls=%d", e.y, r.path, stats.Calls)
					}
					if w.ledgerExitNext(e, e.x, e.y) {
						t.Fatal("deferred without movement")
					}
					dir := r.path[0]
					obstacle := &entity{id: -9876, kind: "player", floor: e.floor, x: e.x + MOVE[dir][0], y: e.y + MOVE[dir][1]}
					w.floors[e.floor][obstacle.id] = obstacle
					if w.ledgerExitNext(e, 20, 18) {
						t.Error("blocked step delayed planning")
					}
					delete(w.floors[e.floor], obstacle.id)
					l.planner.events |= ledgerPlanGapRetry
					if w.ledgerExitNext(e, 20, 18) {
						t.Error("delayed budget recheck")
					}
					l.planner.events = ledgerPlanLife
					l.planner.until = now.Add(time.Second)
					if w.ledgerExitNext(e, 20, 18) {
						t.Error("delayed expiring question")
					}
					return
				case "approach":
					w.stepAIResident(e)
					if e.floor != fishingElderHouse || e.y != 20 || len(r.path) != 1 || r.destination.exitFloor != fishingVillage {
						t.Fatalf("expected final step to door: at=%d,%d floor=%d remaining=%d goal=%+v", e.x, e.y, e.floor, len(r.path), r.destination)
					}
					if stats.Calls != 0 || stats.Budget != 0 || l.planner.pending != nil || l.planner.events&ledgerPlanLife == 0 || !l.planner.next.IsZero() {
						t.Errorf("asked before exit: calls=%d budget=%d events=%d", stats.Calls, stats.Budget, l.planner.events)
					}
					if !w.ledgerExitNext(e, 20, 19) || w.ledgerExitNext(e, e.x, e.y) {
						t.Fatal("expected deferral only on actual movement")
					}
					r.pathFloor++
					if w.ledgerExitNext(e, 20, 19) {
						t.Fatal("stale path deferred planning")
					}
					r.pathFloor--
					r.destination.exitFloor = e.floor
					if w.ledgerExitNext(e, 20, 19) {
						t.Fatal("same map deferred planning")
					}
					r.destination.exitFloor = fishingVillage
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
				case "script":
					program.Code = [][]string{{"delay", "2000"}, {"end"}}
					w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: program, anchor: activities.Point{e.x, e.y}, trial: true}}}
					r.intent.Goal = "script"
					r.intent.Ranking = &[13]residentBid{{Goal: "script", Script: program.ID, Rate: 2}}
					w.stepAIResident(e)
					if r.script == nil || stats.Calls != 0 || l.planner.pending != nil || l.planner.events&ledgerPlanLife == 0 {
						t.Errorf("script started=%t calls=%d events=%d", r.script != nil, stats.Calls, l.planner.events)
					}
					return
				case "receipt":
					l.planner.events = 0
					l.planner.pending = &residentLedgerPlanRequest{floor: e.floor, lifeLevel: e.char.Level, lifeTrans: e.char.Trans, goal: residentLedgerBid(residentSelectedBid(r.intent)), intentUntil: r.intent.Until, deadline: now.Add(time.Minute), options: []string{"keep"}, reply: "keep", replied: true}
					w.stepAIResident(e)
					if stats.Kept != 1 || stats.Stale != 0 || e.floor != fishingVillage {
						t.Errorf("kept=%d stale=%d floor=%d", stats.Kept, stats.Stale, e.floor)
					}
					return
				}
				w.stepAIResident(e)
				if e.floor != fishingVillage || stats.Calls != 0 || l.planner.pending != nil || l.planner.events&ledgerPlanLife == 0 || !l.planner.next.IsZero() {
					t.Errorf("exit floor=%d calls=%d events=%d next=%v", e.floor, stats.Calls, l.planner.events, l.planner.next)
				}
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				if q := l.planner.pending; q == nil || q.floor != fishingVillage || stats.Calls != 1 || l.planner.events != 0 {
					t.Errorf("fresh village plan missing at %d (%d,%d), calls=%d events=%d stale=%d", e.floor, e.x, e.y, stats.Calls, l.planner.events, stats.Stale)
				}
			})
		})
	}
}

// Compare native movement, an already in-flight request, and a fresh
// event with the same four-second simulated model latency.
func TestResidentLedgerWarpTiming(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ask, floor  int
		stale, kept uint64
	}{
		{"rules", -1, 0, 0, 0},
		{"in flight", 0, fishingElderHouse, 1, 0},
		{"fresh", 3, fishingVillage, 0, 1},
		{"deferred", 3, fishingVillage, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			release := make(chan struct{}, 1)
			defer close(release)
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 2), release: release, reply: `{"goal":"keep"}`}
			var e *entity
			var now *time.Time
			w.Do(func() {
				e, now, _ = ledgerDoorResident(t, w, model, 18, false)
				if tc.ask >= 0 {
					w.EnableResidentLedgerModel()
				}
				w.observeResidentWorkLedger(e)
				e.aiActor.resident.workLedger.Wishes = []residentWish{{ID: "wealth", Weight: 65}, {ID: "helper", Weight: 35}}
				if tc.name == "in flight" {
					w.stepResidentLedgerPlanner(e)
				}
				if tc.name == "deferred" {
					e.aiActor.resident.workLedger.planner.next = now.Add(time.Second)
				}
			})

			// Check the same native route in all arms, through one step
			// beyond the later callback. No dependency on subtest order.
			var path []int
			var x, y int
			exit := fishingCircuit.leaveVillage[0]
			for sec := 0; sec <= 8; sec++ {
				if sec > 0 {
					w.Do(func() { *now = now.Add(time.Second) })
				}
				if tc.ask >= 0 && sec == tc.ask+4 {
					release <- struct{}{}
					waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
				}
				w.Do(func() {
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
					r := e.aiActor.resident
					s := &w.aiActors.workLedgerStats.Model
					if key := residentBidWorkKey(residentSelectedBid(r.intent)); key != "goal:explore" || e.char.Gold != 10000 {
						t.Errorf("t=%d work=%s gold=%d", sec, key, e.char.Gold)
					}
					if sec < 2 && e.floor != fishingElderHouse || sec >= 2 && e.floor != fishingVillage {
						t.Errorf("t=%d unexpected floor %d", sec, e.floor)
					}
					if sec == 2 {
						x, y = e.x, e.y
						path = slices.Clone(w.aiResidentPath(e, exit))
					} else if sec > 2 {
						if len(path) == 0 {
							t.Errorf("t=%d missing route to village exit", sec)
							return
						}
						delta := MOVE[path[0]]
						path = path[1:]
						x, y = x+delta[0], y+delta[1]
						if e.x != x || e.y != y || r.destination != exit || r.activity != activityExplore {
							t.Errorf("t=%d expected exploration at (%d,%d), got (%d,%d) activity=%s", sec, x, y, e.x, e.y, r.activity)
						}
					}
					if tc.ask == -1 || sec < tc.ask {
						if s.Calls != 0 {
							t.Errorf("t=%d premature call", sec)
						}
					} else if s.Calls != 1 {
						t.Errorf("t=%d calls=%d", sec, s.Calls)
					}
				})
				if sec == tc.ask {
					select {
					case input := <-model.input:
						if input.Map != game.Floors[tc.floor].Name || input.Goal != residentIntentName("explore") ||
							input.LedgerPlanFacts == nil || !input.LedgerPlanFacts.Encounters || !slices.Equal(input.Options, []string{"keep", "wish/wealth", "wish/helper"}) {
							t.Fatalf("unexpected observation: map=%s goal=%s choices=%v", input.Map, input.Goal, input.Options)
						}
						t.Logf("t=%d map=%s choices=%v fixed=keep", sec, input.Map, input.Options)
					case <-time.After(2 * time.Second):
						t.Fatal("missing planner request")
					}
				}
				if t.Failed() {
					return
				}
			}
			w.Do(func() {
				// Exploration is an intent, not a resumed short-term ledger item.
				ledger := w.aiActors.workLedgerStats
				if ledger.ResumeInherited != 0 || ledger.ResumeQueued != 0 || ledger.ResumeApplied != 0 ||
					ledger.Resumed != 0 || ledger.ResumeFailed != 0 || ledger.ResumePending != 0 {
					t.Error("ordinary movement counted as a ledger resume")
				}
				s := &ledger.Model
				t.Logf("crossed=2s continued=3s..8s calls=%d stale=%d kept=%d dispatched=%d", s.Calls, s.Stale, s.Kept, s.Dispatched)
				if s.Stale != tc.stale || s.StaleBeforeCallback.Floor != tc.stale || s.Callbacks.Discarded != tc.stale ||
					s.Kept != tc.kept || s.Dispatched != 0 || s.Timeout != 0 || s.Invalid != 0 || e.aiActor.resident.workLedger.planner.pending != nil {
					t.Error("unexpected planner settlement after crossing")
				}
			})
		})
	}
}
