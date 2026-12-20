package world

import (
	"testing"
	"time"
)

func TestResidentScriptOccupiedWaypoint(t *testing.T) {
	for _, mode := range []string{"vacated", "deadline", "still occupied", "checkpoint", "scheduler"} {
		t.Run(mode, func(t *testing.T) {
			w, _, id, _, now := gapPlayer(t, "waiting-walk")
			checked := false
			w.Do(func() {
				player := w.players[id]
				w.placeOnFloor(player, 200, 479, 501, 0)
				e := arrivalHunter(t, w, arrivalTarget{floor: 200, x: 479, y: 508})
				if e == nil {
					t.Error("missing resident")
					return
				}
				e.noenemy = 1 << 30
				p := checkpointScript(w)
				p.Category = "交通"
				p.Code = [][]string{{"walkpos", "479", "508"}, {"walkpos", "479", "501"}, {"delay", "5000"}, {"end"}}
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				l := &residentWorkLedger{Life: e.char.ID, Entries: []residentWorkEntry{{ID: 1, Tier: residentTierShort, Key: "script:" + p.ID, Status: residentWorkActive}}}
				e.aiActor.resident.workLedger = l
				w.startResidentScript(e, p)
				r := e.aiActor.resident
				run := r.script
				if mode == "checkpoint" || mode == "scheduler" {
					run.assistEntry = assistRoutePoint{200, 479, 509}
				}
				tick := func() {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if consumed := w.stepResidentScript(e); !consumed && mode != "vacated" {
						t.Error("occupancy yielded the same decision to another activity")
					}
				}
				for range 15 {
					tick()
					if r.script != run || run.pc != 1 || run.retries != 0 || run.backtrack || e.floor != 200 || e.y != 508 {
						t.Errorf("did not wait at original step: pc=%d retries=%d position=%d,%d", run.pc, run.retries, e.x, e.y)
						return
					}
				}
				if player.floor != 200 || player.x != 479 || player.y != 501 {
					t.Error("moved player")
					return
				}
				switch mode {
				case "vacated":
					w.placeOnFloor(player, fishingVillage, 91, 90, 0)
					// A vacant waypoint is insufficient while Kinzo still occupies
					// the only crossing. A plain walk cannot start a battle.
					guard := kinzoBattle.guard(w, e, kinzoBattle.point)
					if guard == nil || len(w.aiResidentPath(e, aiWaypoint{x: 479, y: 501})) != 0 {
						t.Error("expected closed bridge after player left")
						return
					}
					w.npcEnemyHide(guard) // prior victory by another traveler
					for range 35 {
						tick()
						if run.pc > 1 || r.script == nil {
							break
						}
					}
					if e.floor != 200 || e.x != 479 || e.y != 501 || run.pc <= 1 || e.fight != nil {
						t.Errorf("did not resume exact walk: pc=%d at %d,%d", run.pc, e.x, e.y)
					}
				case "scheduler":
					*now = now.Add(20 * time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					if e.floor != 200 || e.x != 479 || e.y != 508 || e.fight != nil {
						t.Error("scheduler moved resident after suspending")
					}
				case "deadline":
					run.expires = *now
					tick()
				case "still occupied", "checkpoint":
					for range 60 {
						if r.script == nil {
							break
						}
						tick()
					}
				}
				if mode == "checkpoint" || mode == "scheduler" {
					cp := r.scriptCheckpoint
					if r.script != nil || cp == nil || cp.Resident == nil || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != 1 {
						t.Error("progressing trip lost its checkpoint")
					}
					checked = true
					return
				}
				if mode != "vacated" {
					if r.script != nil || run.pc != 1 || e.floor != 200 || e.y != 508 {
						t.Error("did not yield in place")
					}
					x := l.find(residentTierShort, "script:"+p.ID)
					if x == nil || x.Status != residentWorkPaused || x.Failures != 0 || w.aiActors.workLedgerStats.Failed != 0 || l.planner.recentFailure != "" {
						t.Errorf("occupancy recorded as failure: %+v", x)
					}
					if _, ok := r.scriptExperience[p.ID]; ok {
						t.Error("temporary occupancy graded as a route outcome")
					}
					if w.aiActors.scriptHelp.Resident.Requested != 0 {
						t.Error("unnecessary model request")
					}
				}
				checked = true
			})
			if !checked {
				t.Error("incomplete scenario")
			}
		})
	}
}
