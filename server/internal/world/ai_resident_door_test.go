package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentFreightDoorWindow(t *testing.T) {
	for _, mode := range []string{"tooEarly", "reserved", "jiajia", "opening", "carrying"} {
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
				if mode == "tooEarly" {
					now = now.Add(-5 * time.Minute)
					if w.residentFreightScriptReady(e) {
						t.Error("offered pickup when door stays closed beyond deadline")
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
