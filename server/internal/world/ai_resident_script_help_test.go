package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestScriptHelpInterpreter(t *testing.T) {
	for _, tc := range []string{"button", "timeout", "declined", "disabled", "walk", "stale", "cancelled", "cooldown", "budget", "planning"} {
		t.Run(tc, func(t *testing.T) {
			w, _, _ := setup(t)
			var e *entity
			var run *residentScriptRun
			var m scriptHelpModel
			var now time.Time
			var gold int
			walk := tc == "walk" || tc == "stale" || tc == "cancelled"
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
				line := []string{"button", "private"}
				if walk {
					line = program.Code[3]
				}
				w.startResidentScript(e, &activities.Script{ID: "s2-stuck", Title: "private", Category: "任务", Code: [][]string{line, {"end"}}})
				run = p.resident.script
				for i := 0; i < residentScriptRetries; i++ {
					if walk {
						w.retryResidentScript(e, "private path", "")
					} else {
						w.executeResidentScriptLine(e, run, line[0], line[1:])
					}
					if i < residentScriptRetries-1 && w.aiActors.scriptHelp.Resident.Requested != 0 {
						t.Error("called before retries exhausted")
					}
				}
				if tc == "disabled" || tc == "cooldown" || tc == "budget" || tc == "planning" {
					want := map[string]interpreterSkips{"disabled": {Disabled: 1}, "budget": {ActorBudget: 1}, "cooldown": {Cooldown: 1}, "planning": {Planning: 1}}
					if got := w.aiActors.scriptHelp.Skips; got != want[tc] {
						t.Errorf("unexpected skips %+v", got)
					}
					if p.resident.script != nil || w.aiActors.scriptHelp.Resident.Requested != 0 {
						t.Error("disabled model must fall back")
					}
					return
				}
				if p.resident.script != run || run.help == nil || !w.stepResidentScript(e) || w.aiActors.scriptHelp.Resident.Requested != 1 {
					t.Fatal("expected a single pending diagnosis")
				}
			})
			if tc == "disabled" || tc == "cooldown" || tc == "budget" || tc == "planning" {
				return
			}
			facts := nextScriptHelpFacts(t, m)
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
			if tc == "declined" {
				reply = "check"
			}
			m.reply <- "{\"goal\":\"" + reply + "\"}"
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				if e.aiActor.resident.script != nil {
					w.stepResidentScript(e)
				}
				if tc == "walk" {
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
				case "walk":
					want = ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1, Advanced: 1}
				case "declined":
					want.Valid = 1
				case "timeout":
					want.Timeout = 1
				}
				if got := w.aiActors.scriptHelp.Resident; got != want || gold != e.char.Gold {
					t.Errorf("at %d,%d pc=%d got %+v want %+v", e.x, e.y, run.pc, got, want)
				}
				if tc != "walk" && run.pc != 0 {
					t.Error("did not preserve blocked instruction")
				}
			})
		})
	}
}
