package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Exercise the actual gap selection, loot credit, return point, village
// doors and parent interpreter. Only the outbound walk and drop roll are fixed.
func TestArrivalGapReturn(t *testing.T) {
	for _, tc := range []struct {
		id   string
		home int
	}{{"s2-b896a9db9acc", 0}, {"s2-b94f1adcbd62", 2}} {
		t.Run(tc.id, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				village := 1000 * (tc.home + 1)
				e := arrivalHunter(t, w, arrivalTarget{floor: village, x: 90, y: 95})
				if e == nil {
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				w.Rules.EncounterRate, w.Rules.DropRate = 1, 1
				e.char.Elder, e.char.Hometown = -1, tc.home
				e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv = &inventory{}
				e.setEventDone(4)
				r := e.aiActor.resident
				target := arrivalTargets[tc.id]
				parent := &activities.Script{ID: "make", Title: "制作", Floor: village, Anchor: activities.Point{90, 95}, RequiredItems: []int{target.item}, Code: [][]string{{"delay", "5000"}, {"end"}}}
				trip := &activities.Script{ID: tc.id, Title: "采集", Category: "素材", Floor: village, Anchor: parent.Anchor, Code: [][]string{{"delay", "5000"}, {"end"}}}
				w.aiActors.scripts = map[string]*activities.Script{parent.ID: parent, trip.ID: trip}
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{village: {{program: parent, anchor: parent.Anchor, trial: true}, {program: trip, anchor: trip.Anchor, trial: true}}}
				w.observeResidentWorkLedger(e)
				for _, gap := range w.scriptShortfalls(e, parent) {
					if gap.Kind == shortfallItem {
						w.noteResidentScriptSkip(e, parent, &gap)
						break
					}
				}
				w.observeResidentWorkLedger(e)
				if !w.stepResidentSelectedSkill(e) || r.script == nil || r.script.entryID != trip.ID {
					t.Error("missing material outing")
					return
				}
				run := r.script
				w.placeOnFloor(e, target.floor, target.x, target.y, e.dir)
				run.observedFloor = e.floor
				run.arrival = &arrivalJob{arrivalTarget: target}
				run.patrolEncounter = w.game.Battle.AreaAt(e.floor, e.x, e.y)
				w.giveDrops(e, []int{target.item}, run.patrolEncounter)
				w.observeResidentWorkLedger(e)
				if r.workLedger.Resume != nil {
					t.Error("returned before trip settled")
					return
				}
				w.stepResidentScript(e)
				w.observeResidentWorkLedger(e)
				if r.script != nil || !w.materialResume(e, parent) || w.materialResume(e, trip) || !now.Before(r.nextScriptTrial) {
					t.Error("wrong handoff")
					return
				}
				r.nextScriptTrial = r.nextScriptTrial.Add(time.Second)
				if w.materialResume(e, parent) {
					t.Error("reused later cooldown")
				}
				r.nextScriptTrial = r.nextScriptTrial.Add(-time.Second)
				e.char.Hometown = 1
				if w.returnFromMaterialTrip(e, parent) || !target.at(e) {
					t.Error("returned to unrelated village")
					return
				}
				e.char.Hometown = tc.home
				h := w.elderPos(e)
				doors := w.warpTiles(h.Floor, village)
				if len(doors) != 2 {
					t.Errorf("expected two public exits, got %d", len(doors))
					return
				}
				for i, door := range doors {
					w.addToFloor(&entity{id: -900 - i, kind: "wall", floor: h.Floor, x: door.x, y: door.y})
				}
				if w.returnFromMaterialTrip(e, parent) || !target.at(e) {
					t.Error("returned with both doors blocked")
					return
				}
				if tc.home == 0 {
					// Model an obstruction seen by the movement check even if path
					// selection already has a cached route to the first warp.
					delete(w.floors[h.Floor], -900)
					w.blockingGround = map[[3]int]int{{h.Floor, doors[0].x, doors[0].y}: 1}
					if w.returnFromMaterialTrip(e, parent) || !target.at(e) {
						t.Error("returned toward blocked warp")
						return
					}
				}
				delete(w.floors[h.Floor], -901)
				// Leave the first door occupied. Both the preflight and the actual
				// walk out of the house must select the remaining door.
				for range 120 {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if !w.stepResidentSelectedSkill(e) {
						t.Errorf("blocked on %d at %d,%d", e.floor, e.x, e.y)
						return
					}
					w.observeResidentWorkLedger(e)
					if r.script != nil {
						break
					}
				}
				if r.script == nil || r.script.entryID != parent.ID || e.floor != village || w.aiActors.workLedgerStats.Resumed != 1 || r.workLedger.Resume != nil || w.countItem(e, target.item) < 1 {
					t.Error("original script did not actually resume with the loot")
				}
			})
		})
	}
}
