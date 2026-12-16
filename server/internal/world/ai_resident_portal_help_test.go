package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestScriptHelpInterpreterPortal(t *testing.T) {
	for _, tc := range []string{"adjacent", "chmap", "walkpos", "wrong-floor", "conditional", "closed", "limited-open", "landing-changed", "moved", "changed-en-route", "check"} {
		t.Run(tc, func(t *testing.T) {
			w, _, _ := setup(t)
			var e *entity
			var run *residentScriptRun
			var model scriptHelpModel
			var now time.Time
			var door data.Warp
			var pos [2]int
			var origin int
			var start activities.Point
			positive := tc == "adjacent" || tc == "walkpos" || tc == "chmap"
			blocked := tc == "wrong-floor" || tc == "conditional" || tc == "closed" || tc == "limited-open"
			w.Do(func() {
				p, actor, _ := sharedAssistResidentFixture(t, w)
				e = actor
				origin = e.floor
				now = w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				model = useTestScriptHelp(w, t.Context())
				for at, d := range w.game.Warps[e.floor] {
					if d.Free != "" || d.Period != "" || d.ToFloor <= 0 || d.ToFloor == origin || w.game.Floors[d.ToFloor] == nil {
						continue
					}
					path := w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: at[0], y: at[1], exitFloor: d.ToFloor}, 0)
					if len(path) < 3 {
						continue
					}
					pos, door = at, d
					steps := 3
					if tc == "adjacent" {
						steps = 1
					}
					for _, dir := range path[:len(path)-steps] {
						e.x += MOVE[dir][0]
						e.y += MOVE[dir][1]
					}
					break
				}
				if door.ToFloor == 0 {
					t.Error("no public door")
					return
				}
				start = activities.Point{e.x, e.y}
				op := "chmap"
				wait := []string{"waitmap", itoa(door.ToFloor)}
				if tc == "walkpos" {
					op = tc
					wait = []string{"wait", "地图", itoa(door.ToFloor)}
				}
				if tc == "adjacent" {
					wait[1] = "0" + wait[1]
				}
				if tc == "wrong-floor" {
					wait[1] = itoa(origin)
				}
				if tc == "conditional" || tc == "closed" || tc == "limited-open" {
					d := door
					if tc == "conditional" {
						d.Free = "unknown"
					} else {
						d.Period = "N"
						if (w.warpClosedReason(d) == "") == (tc == "closed") {
							d.Period = "M"
							if tc == "limited-open" && w.warpClosedReason(d) != "" {
								d.Period = "A"
							}
						}
					}
					w.game.Warps[origin][pos] = d
				}
				w.startResidentScript(e, &activities.Script{ID: "s2-portal", Title: "private", Category: "交通", Code: [][]string{{op, itoa(pos[0]), itoa(pos[1])}, {"delay", "1"}, wait, {"end"}}})
				run = p.resident.script
				plan, ok := w.interpreterPlan(e, run)
				if !ok || (plan.prompt() == verifiedExitPrompt) == blocked {
					t.Error("unexpected prompt scope")
				}
				for range residentScriptRetries {
					w.retryResidentScript(e, "private path", "")
				}
			})
			if door.ToFloor == 0 {
				return
			}
			defer w.Do(func() { w.game.Warps[origin][pos] = door })
			facts := nextScriptHelpFacts(t, model)
			if slices.Contains(facts.Options, "retry") == blocked || !blocked && (facts.Checkpoint.TargetFloor != door.ToFloor || !facts.PathReachableNow) {
				t.Fatalf("invalid offer %+v", facts)
			}
			change := func() { d := door; d.ToX++; w.game.Warps[origin][pos] = d }
			if tc == "landing-changed" {
				w.Do(change)
			}
			if tc == "check" {
				model.reply <- `{"goal":"check"}`
			} else {
				model.reply <- `{"goal":"retry"}`
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				w.stepResidentScript(e)
				if tc == "moved" {
					e.x, e.y = start[0], start[1]
				}
				if tc == "changed-en-route" {
					change()
				}
				for range 16 {
					if e.aiActor.resident.script == nil || run.pc > 0 {
						break
					}
					now = now.Add(time.Second)
					w.stepResidentScript(e)
				}
				stats := w.aiActors.scriptHelp.Resident
				if positive {
					if run.observedFloor != door.ToFloor {
						t.Error("arrival bookkeeping stale")
					}
					if stats != (ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1, Advanced: 1}) || run.pc != 1 || e.floor != door.ToFloor || e.x != door.ToX || e.y != door.ToY || run.help != nil {
						t.Errorf("did not cross exact exit: %+v pc=%d floor=%d want=%d", stats, run.pc, e.floor, door.ToFloor)
					}
					if tc == "adjacent" {
						for range 3 {
							if e.aiActor.resident.script == nil {
								break
							}
							now = now.Add(time.Second)
							w.stepResidentScript(e)
						}
						if run.pc < 3 {
							t.Errorf("did not continue after crossing pc=%d", run.pc)
						}
					}
				} else if stats.Advanced != 0 || stats.Handback != 1 || run.pc != 0 || e.floor != origin || (tc != "moved" && tc != "changed-en-route" && stats.Executed != 0) {
					t.Errorf("unsafe recovery %+v pc=%d floor=%d", stats, run.pc, e.floor)
				}
			})
		})
	}
}
