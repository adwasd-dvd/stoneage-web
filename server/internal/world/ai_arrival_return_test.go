package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Exercise the actual gap selection, loot credit, return point, village
// doors and parent interpreter. Only the outbound walk and drop roll are fixed.
func TestArrivalGapReturn(t *testing.T) {
	for _, tc := range []struct {
		id    string
		home  int
		retry string
	}{{"s2-b896a9db9acc", 0, ""}, {"s2-b94f1adcbd62", 2, ""}, {"s2-b896a9db9acc", 0, "-partial"}, {"s2-b896a9db9acc", 0, "-empty"}, {"s2-b896a9db9acc", 0, "-backoff"}} {
		t.Run(tc.id+tc.retry, func(t *testing.T) {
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
				if tc.home == 0 {
					// One in stock, two more needed before the parent can run.
					parent.Contract = &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{{ID: target.item, Count: 3}}}}
					w.giveDrops(e, []int{target.item}, nil)
				}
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
				w.aiActors.adaptiveTraining = true
				e.eqRand = 100 // keep the first stationary tick from starting an unscripted fight
				if !w.beginArrival(e, run) || r.script != run || run.patrolEncounter == nil {
					t.Error("failed to start gathering")
					return
				}
				if tc.retry != "" {
					if tc.retry == "-backoff" {
						b := r.workLedger.block("script:" + parent.ID)
						b.Failures = 3
						b.RetryAfter = b.At.Add(residentBlockRetry(b.Failures))
					}
					if tc.retry != "-empty" {
						w.giveDrops(e, []int{target.item}, run.patrolEncounter)
					}
					run.huntBattles = 12
					w.stepArrival(e, run)
					w.observeResidentWorkLedger(e)
					b := r.workLedger.block("script:" + parent.ID)
					if r.script != nil || b == nil || r.workLedger.Resume != nil {
						t.Error("partial trip credited")
						return
					}
					if tc.retry == "-empty" {
						if b.materialRetry != nil {
							t.Error("empty trip scheduled a retry")
						}
						return
					}
					if b.materialRetry == nil {
						t.Error("partial stock forgotten")
						return
					}
					failures := b.Failures
					w.placeOnFloor(e, village, 90, 95, e.dir)
					now = r.lastScriptUntil.Add(-time.Second)
					w.observeResidentWorkLedger(e)
					for _, gap := range w.scriptShortfalls(e, parent) {
						w.noteResidentScriptSkip(e, parent, &gap)
					}
					if b.materialRetry == nil || b.Failures != failures {
						t.Error("rescoring erased partial harvest")
						return
					}
					if w.retryPartialArrival(e) {
						t.Error("ignored cooldown")
					}
					now = now.Add(2 * time.Second)
					if tc.retry == "-backoff" {
						if w.retryPartialArrival(e) {
							t.Error("ignored parent backoff")
						}
						now = b.RetryAfter.Add(time.Second)
						w.observeResidentWorkLedger(e)
					}
					r.intent.Goal, r.intent.Until = "quest", now.Add(time.Minute)
					if w.retryPartialArrival(e) {
						t.Error("displaced active quest")
					}
					now = now.Add(2 * time.Minute)
					if !w.retryPartialArrival(e) || !w.stepResidentSelectedSkill(e) || r.script == nil || r.script.entryID != trip.ID {
						t.Error("missed idle retry")
						return
					}
					b = r.workLedger.block("script:" + parent.ID)
					if b == nil || b.Failures != failures || b.materialRetry == nil || b.materialRetry.trip != "" {
						t.Error("not a one-time rebooking")
					}
					w.placeOnFloor(e, target.floor, target.x, target.y, e.dir)
					r.script.observedFloor = e.floor
					e.eqRand = 100
					if !w.beginArrival(e, r.script) || r.script == nil || r.script.arrival.need != 1 {
						t.Error("did not keep the first drop")
					}
					return
				}
				var fillers []int
				if tc.home == 0 {
					// One free slot is enough for the final drop, but not for departure.
					for i := data.EquipSlots; i < data.ItemSlots && w.freeBagSlots(e) > 2; i++ {
						if e.inv[i] == nil {
							fillers = append(fillers, i)
							e.inv[i] = w.newItem(w.game.Items[2469])
						}
					}
					w.giveDrops(e, []int{1235, target.item}, run.patrolEncounter)
					if run.arrival.done(w, e, run) || w.freeBagSlots(e) != 1 || run.arrival.received != 1 {
						t.Error("first battle did not preserve room for the second material")
						return
					}
					if w.arrivalSpace(e, target) || !w.canContinueArrival(e, run.arrival) {
						t.Error("last slot not available for final drop")
						return
					}
					w.stepArrival(e, run)
					if r.script != run {
						t.Error("abandoned the last drop")
						return
					}
					for i := data.EquipSlots; i < data.ItemSlots; i++ {
						if e.inv[i] == nil {
							e.inv[i] = w.newItem(w.game.Items[2469])
							if w.canContinueArrival(e, run.arrival) {
								t.Error("full bag allowed")
							}
							e.inv[i] = nil
							break
						}
					}

					// Meat can be awarded before the material in the same battle.
					loot := []int{1235, target.item}
					if got := w.giveDrops(e, loot, run.patrolEncounter); len(got) != 1 || w.countItem(e, 1235) != 0 || run.arrival.received != 2 || loot[0] != 1235 {
						t.Error("mixed drops displaced the final material")
						return
					}
				} else {
					w.giveDrops(e, []int{target.item}, run.patrolEncounter)
				}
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
				if tc.home == 0 {
					if w.freeBagSlots(e) != 0 || w.stepResidentSelectedSkill(e) || r.script != nil {
						t.Error("full bag should delay parent restart")
						return
					}
					// Simulate storing the test filler items before resuming.
					for _, i := range fillers {
						e.inv[i] = nil
					}
				}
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

func TestArrivalSecondMaterialGap(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		e.inv = &inventory{}
		w.observeResidentWorkLedger(e)
		w.startResidentScript(e, p)
		r := e.aiActor.resident
		run := r.script
		area := &data.EncountArea{Index: 17, Floor: e.floor}
		run.patrolEncounter = area
		target := arrivalTarget{floor: e.floor, x: e.x, y: e.y, item: 2469, secondItem: 2470}
		w.giveDrops(e, []int{2470}, nil)
		b := residentWorkBlock{Reason: residentBlockItem, NeedItem: activities.ContractItem{ID: 2470}, NeedCount: 3,
			Filler: &residentWorkFiller{Bid: residentBid{Goal: "script", Script: run.entryID}, Until: now.Add(time.Minute)}}
		r.workLedger.Blocked = []residentWorkBlock{b}
		run.arrival = &arrivalJob{arrivalTarget: target}
		w.setArrivalMaterials(e, run)
		j := run.arrival
		if j.item != 2470 || j.secondItem != 0 || j.need != 2 {
			t.Errorf("wrong target %+v", j)
			return
		}
		w.giveDrops(e, []int{2470}, area)
		run.arrival = &arrivalJob{arrivalTarget: target}
		w.setArrivalMaterials(e, run)
		if run.arrival.item != 2470 || run.arrival.need != 1 {
			t.Error("next outing did not account for existing stock")
		}
		run.arrival = j
		w.giveDrops(e, []int{2470}, nil)
		if j.done(w, e, run) {
			t.Error("unrelated acquisition credited as a second drop")
		}
		w.giveDrops(e, []int{2470}, area)
		if !j.done(w, e, run) || w.countItem(e, 2469) != 0 {
			t.Error("unneeded companion material still required")
		}
		for _, reason := range []string{"expired", "other script"} {
			run.arrival = &arrivalJob{arrivalTarget: target}
			b.NeedCount = 6
			if reason == "expired" {
				b.Filler.Until = *now
			} else {
				b.Filler.Until = now.Add(time.Minute)
				b.Filler.Bid.Script = "other"
			}
			r.workLedger.Blocked[0] = b
			w.setArrivalMaterials(e, run)
			if run.arrival.item != 2469 || run.arrival.secondItem != 2470 || run.arrival.need != 1 {
				t.Error(reason, "overrode ordinary collection")
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestArrivalMixedLoot(t *testing.T) {
	for _, tc := range []struct {
		name           string
		need, free     int
		loot           []int
		meat, material int
	}{
		{"meat between", 2, 2, []int{1568, 1235, 1568}, 0, 2},
		{"two assigned", 2, 2, []int{1235, 1568, 1235, 1568}, 0, 2},
		{"one assigned", 2, 2, []int{1235, 1235, 1568}, 0, 1},
		{"no material", 2, 2, []int{1235, 1235}, 0, 0},
		{"surplus slot", 2, 3, []int{1235, 1235}, 1, 0},
		{"space for all", 2, 3, []int{1235, 1568, 1568}, 1, 2},
		{"ordinary trip", 1, 2, []int{1235, 1235, 1568}, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, _, p := ledgerResident(t, w, "on")
				e.inv = &inventory{}
				w.startResidentScript(e, p)
				run := e.aiActor.resident.script
				area := &data.EncountArea{Index: 17, Floor: e.floor}
				run.patrolEncounter = area
				run.arrival = &arrivalJob{arrivalTarget: arrivalTarget{floor: e.floor, x: e.x, y: e.y, item: 1568}, need: tc.need}
				for i := data.EquipSlots; i < data.ItemSlots-tc.free; i++ {
					e.inv[i] = w.newItem(w.game.Items[2469])
				}
				w.giveDrops(e, tc.loot, area)
				if w.countItem(e, 1235) != tc.meat || w.countItem(e, 1568) != tc.material || run.arrival.received != tc.material {
					t.Errorf("meat %d, material %d, credited %d", w.countItem(e, 1235), w.countItem(e, 1568), run.arrival.received)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
