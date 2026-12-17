package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentLedgerSameStep(t *testing.T) {
	for _, mode := range []string{"exit", "walk", "approach", "script", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 4), reply: `{"goal":"keep"}`}
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
				r := e.aiActor.resident
				r.doorOffset = 0
				r.circuit = &fishingCircuit
				e.char.Charm = 100
				// Keep unrelated exchange calls and supply detours out of both steps.
				r.nextGift, r.nextBehaviorSpend = now.Add(time.Hour), now.Add(time.Hour)
				r.nextGearSupply, r.nextEnergySupply = now.Add(time.Hour), now.Add(time.Hour)
				r.nextDoctor = now.Add(time.Hour)
				r.nextPetQuest = now.Add(time.Hour)
				e.char.Level, e.char.Gold, e.char.Points = 8, 10000, 0
				if mode == "script" {
					e.char.Level = 10
				} // Minimum level for an autonomous script.
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.stepTokens = StepBurst
				y := 20
				if mode == "approach" {
					y = 19
				} else if mode == "walk" {
					y = 18
				}
				w.placeOnFloor(e, fishingElderHouse, 20, y, 0)
				r.intent = residentIntent{Goal: "explore", Until: now.Add(time.Minute)}
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				stats := &w.aiActors.workLedgerStats.Model
				switch mode {
				case "walk":
					w.stepAIResident(e)
					if e.y != 19 || len(r.path) != 2 || stats.Calls != 1 {
						t.Fatalf("ordinary walk: y=%d remaining=%d calls=%d", e.y, len(r.path), stats.Calls)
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
