package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestScriptHelpInterpreter(t *testing.T) {
	for _, tc := range []string{"button", "path-check", "walk-keep", "walk-check", "timeout", "declined", "disabled", "walk", "walk-reserved", "walk-moved", "full", "stale", "cancelled", "cooldown", "budget", "planning"} {
		t.Run(tc, func(t *testing.T) {
			w, _, _ := setup(t)
			defer func() {
				if w.Panics() != 0 {
					t.Error("world recovered panic")
				}
			}()
			var e *entity
			var run *residentScriptRun
			var m scriptHelpModel
			var now time.Time
			var gold int
			retryWalk := tc == "walk" || tc == "walk-reserved"
			walk := retryWalk || tc == "walk-moved" || tc == "walk-keep" || tc == "walk-check" || tc == "stale" || tc == "cancelled"
			w.Do(func() {
				p, actor, program := sharedAssistResidentFixture(t, w)
				e = actor
				now = w.now()
				w.now = func() time.Time { return now }
				gold = e.char.Gold
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				if tc != "disabled" {
					w.EnableResidentLedgerModel()
				}
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				switch tc {
				case "planning":
					p.planning = true
				case "cooldown":
					p.resident.nextScriptHelp = now.Add(time.Minute)
				case "budget":
					for i := range p.modelCalls {
						p.modelCalls[i] = now
					}
				}
				m = useTestScriptHelp(w, t.Context())
				brain := w.aiActors.brain
				if tc == "walk-reserved" || tc == "full" {
					for i := range brain.planningCalls {
						brain.planningCalls[i] = now.Add(-time.Second)
					}
				}
				if tc == "full" {
					for i := range brain.stallCalls {
						brain.stallCalls[i] = now
					}
				}
				line := []string{"button", "private"}
				if walk {
					line = program.Code[3]
				} else if tc == "path-check" {
					line = []string{"chmap", itoa(e.x), itoa(e.y)}
				}
				w.startResidentScript(e, &activities.Script{ID: "s2-stuck", Title: "private", Category: "任务", Code: [][]string{line, {"end"}}})
				run = p.resident.script
				for i := 0; i < residentScriptRetries; i++ {
					if walk || tc == "path-check" {
						w.retryResidentScript(e, "private path", "")
					} else {
						w.executeResidentScriptLine(e, run, line[0], line[1:])
					}
					if i < residentScriptRetries-1 && w.aiActors.scriptHelp.Resident.Requested != 0 {
						t.Error("called before retries exhausted")
					}
				}
				if got := w.aiActors.scriptHelp.Routing; got != (scriptHelpRouting{InterpreterRetries: residentScriptRetries - 1, InterpreterChecks: 1}) {
					t.Errorf("bad retry routing %+v", got)
				}
				if tc == "disabled" || tc == "cooldown" || tc == "budget" || tc == "full" || tc == "planning" {
					want := map[string]scriptHelpSkips{"disabled": {Disabled: 1}, "budget": {ActorBudget: 1}, "full": {SharedBudget: 1}, "cooldown": {Cooldown: 1}, "planning": {Planning: 1}}
					if got := w.aiActors.scriptHelp.Skips; got != want[tc] {
						t.Errorf("unexpected skips %+v", got)
					}
					if p.resident.script != nil || w.aiActors.scriptHelp.Resident.Requested != 0 || w.aiActors.scriptHelp.Choices != (interpreterChoices{}) {
						t.Error("disabled model must fall back")
					}
					return
				}
				if tc == "walk-reserved" && (!brain.stallCalls[len(brain.stallCalls)-1].Equal(now) || brain.planningCalls[len(brain.planningCalls)-1].Equal(now) || !brain.exchangeCalls[len(brain.exchangeCalls)-1].IsZero()) {
					t.Error("charged wrong pool")
				}
				if tc == "walk" && !brain.stallCalls[len(brain.stallCalls)-1].IsZero() {
					t.Error("used reserve before shared budget")
				}
				if p.resident.script != run || run.help == nil || !w.stepResidentScript(e) || w.aiActors.scriptHelp.Resident.Requested != 1 {
					t.Fatal("expected a single pending diagnosis")
				}
			})
			if tc == "disabled" || tc == "cooldown" || tc == "budget" || tc == "full" || tc == "planning" {
				return
			}
			facts := nextScriptHelpFacts(t, m)
			if walk {
				if !facts.PathReachableNow || !strings.Contains(facts.PathRecheck, "普通步行") || strings.Contains(facts.PathRecheck, "入口资格") {
					t.Errorf("unexpected walk evidence: %+v", facts)
				}
			} else if facts.PathRecheck != "" {
				t.Errorf("unexpected route for a diagnosis: %+v", facts)
			}
			if facts.Attempts != residentScriptRetries || slices.Contains(facts.Options, "retry") != walk || slices.Contains(facts.Options, "fill") {
				t.Fatalf("bad options %+v", facts)
			}
			w.Do(func() {
				switch tc {
				case "timeout":
					now = now.Add(assistHelpDeadline)
					w.stepResidentScript(e)
				case "stale":
					e.x++
				case "cancelled":
					w.finishResidentScript(e, "offline", false)
				}
			})
			reply := "retry"
			if tc == "walk-keep" {
				reply = "keep"
			}
			if tc == "declined" || tc == "walk-check" || tc == "path-check" {
				reply = "check"
			}
			m.reply <- "{\"goal\":\"" + reply + "\"}"
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				if e.aiActor.resident.script != nil {
					w.stepResidentScript(e)
				}
				if tc == "walk-check" {
					checkWalkHistory(t, e, facts.Checkpoint.Target)
				}
				if tc == "walk-moved" {
					e.x, e.y = facts.At[0], facts.At[1]
					now = now.Add(4 * time.Second)
					w.stepResidentScript(e)
				}
				if retryWalk {
					for range 32 {
						if run.pc > 0 || e.aiActor.resident.script == nil {
							break
						}
						now = now.Add(time.Second)
						w.stepResidentScript(e)
					}
				}
				want := ScriptHelpStats{Requested: 1, Handback: 1}
				switch tc {
				case "walk-moved":
					want = ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1, Handback: 1}
				case "walk", "walk-reserved":
					want = ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1, Advanced: 1}
				case "declined", "walk-keep", "walk-check", "path-check":
					want.Valid = 1
				case "timeout":
					want.Timeout = 1
				}
				if got := w.aiActors.scriptHelp.Resident; got != want || gold != e.char.Gold {
					t.Errorf("at %d,%d pc=%d got %+v want %+v", e.x, e.y, run.pc, got, want)
				}
				var groups interpreterChoices
				counts := &groups.NPC
				if tc == "path-check" {
					counts = &groups.Path
				}
				if walk {
					counts = &groups.Retryable
				}
				counts.Requested = 1
				if retryWalk || tc == "walk-moved" {
					counts.Retry = 1
				} else if tc == "walk-keep" {
					counts.Keep = 1
				} else if tc == "declined" || tc == "walk-check" || tc == "path-check" {
					counts.Check = 1
				}
				if w.aiActors.scriptHelp.Choices != groups {
					t.Errorf("choices %+v, want %+v", w.aiActors.scriptHelp.Choices, groups)
				}
				if !retryWalk && run.pc != 0 {
					t.Error("did not preserve blocked instruction")
				}
			})
		})
	}
}

func TestScriptHelpPlayerCannotSpendStallReserve(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		useTestScriptHelp(w, t.Context())
		b := w.aiActors.brain
		for i := range b.planningCalls {
			b.planningCalls[i] = w.now()
		}
		if w.requestScriptHelp(&entity{}, &assistHelpRequest{}, func(string, bool) {}) || len(b.decisions) != 0 {
			t.Error("player bypassed shared budget or leaked a slot")
		}
	})
}
