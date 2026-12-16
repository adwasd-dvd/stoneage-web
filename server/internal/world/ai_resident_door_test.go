package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentFreightDoorWindow(t *testing.T) {
	for _, mode := range []string{"tooEarly", "village", "outskirts", "inside", "reserved", "jiajia", "opening", "carrying"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.EnableResidentPacing()
				w.aiActors.scripts = map[string]*activities.Script{residentFreightScript.ID: &residentFreightScript}
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				r.circuit = &fishingCircuit
				e := w.placeAIActor(p, 2000, 104, 81)
				e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 25, 1800, -1, 1
				now := time.Unix(saEra+3600, 0)
				w.now = func() time.Time { return now }
				switch mode {
				case "village":
					w.placeOnFloor(e, fishingVillage, 91, 90, 0)
				case "outskirts":
					door := r.circuit.returnVillage[0]
					w.placeOnFloor(e, fishingOutskirts, door.x+1, door.y, 0)
				case "inside":
					w.placeOnFloor(e, fishingFreight.floor, 15, 20, 0)
					now = now.Add(-5 * time.Minute)
					if !w.residentFreightScriptReady(e) {
						t.Error("already inside the freight office")
					}
					return
				}
				if mode == "village" || mode == "outskirts" {
					// Morning starts at SA hour 701. The pickup deadline is exclusive.
					const openingSecond = (701*saDay + 1023) / 1024
					opening := time.Unix(saEra+openingSecond, 0)
					now = opening.Add(-residentFreightPickupWindow)
					if w.residentFreightScriptReady(e) {
						t.Error("offered pickup when the door opens exactly at expiry")
					}
					gold, floor, x, y := e.char.Gold, e.floor, e.x, e.y
					if acted, reason := w.tryResidentFreightPickup(e, true); acted || reason != "揽货时限内货站不会开门" || e.char.Gold != gold || e.floor != floor || e.x != x || e.y != y {
						t.Errorf("pickup at expiry: acted=%v reason=%q", acted, reason)
					}
					now = now.Add(time.Nanosecond)
					if !w.residentFreightScriptReady(e) {
						t.Error("rejected pickup when the door opens just before expiry")
					}
					// A pending pickup keeps its original deadline even on a later tick.
					r.script = &residentScriptRun{entryID: residentFreightScript.ID, entryAt: now.Add(-time.Nanosecond)}
					now = now.Add(time.Minute)
					if acted, reason := w.tryResidentFreightPickup(e, true); acted || reason != "揽货时限内货站不会开门" || e.char.Gold != gold || e.floor != floor || e.x != x || e.y != y {
						t.Errorf("delayed pickup extended original window: acted=%v reason=%q", acted, reason)
					}
					r.script.entryAt = r.script.entryAt.Add(time.Nanosecond)
					if source, _, _, reason := w.residentPickupOffer(e, true); source != &fishingFreight {
						t.Errorf("pending pickup with opening before expiry rejected: %q", reason)
					}
					r.script = nil
					now = time.Unix(saEra+3600, 0)
					if !w.residentFreightScriptReady(e) || w.waitFreightDoor(e, &fishingFreight) {
						t.Error("distant pickup must be offered near opening without waiting in place")
					}
				}
				if mode == "tooEarly" || mode == "village" || mode == "outskirts" {
					now = now.Add(-5 * time.Minute)
					if w.residentFreightScriptReady(e) {
						t.Error("offered pickup when door stays closed beyond deadline")
					}
					gold, floor, x, y := e.char.Gold, e.floor, e.x, e.y
					if acted, reason := w.tryResidentFreightPickup(e, true); acted || reason != "揽货时限内货站不会开门" || e.char.Gold != gold || e.floor != floor || e.x != x || e.y != y {
						t.Errorf("unexpected pickup attempt: acted=%v reason=%q", acted, reason)
					}
					return
				}
				if !w.residentFreightScriptReady(e) {
					t.Error("no pickup before opening")
					return
				}
				w.startResidentScript(e, &residentFreightScript)
				run := r.script
				if run == nil {
					t.Error("missing run")
					return
				}
				if mode == "reserved" {
					r.freightAccount.ShuttleLegs, r.freightAccount.StartFlight = 2, true
					now = now.Add(-5 * time.Minute)
					run.entryAt = now
					w.stepResidentScript(e)
					if r.script != nil || r.freightAccount.ShuttleLegs != 0 || r.freightAccount.StartFlight || !run.freightPickupPaused {
						t.Error("empty shuttle still reserved")
					}
					return
				}
				if mode == "jiajia" {
					run.entryID = residentJiajiaFreightScript.ID
					run.stagnant = 640
					if !w.waitFreightDoor(e, &jiajiaShuttleHome) || run.stagnant != 0 {
						t.Error("long route ignored scheduled wait")
					}
					return
				}
				if mode == "carrying" {
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[2405])
				}
				for i := 0; i < 800; i++ {
					now = now.Add(100 * time.Millisecond)
					w.stepResidentScript(e)
				}
				if r.script != run || run.retries != 0 || e.char.Gold != 1800 || residentHasFreight(e) != (mode == "carrying") {
					t.Errorf("closed door changed run, retries=%d gold=%d cargo=%v", run.retries, e.char.Gold, residentHasFreight(e))
					return
				}
				now = time.Unix(saEra+3700, 0)
				e.stepTokens = StepBurst
				w.stepResidentScript(e)
				if e.floor != 2011 {
					t.Errorf("did not enter after opening: %d %s", e.floor, p.goal)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
