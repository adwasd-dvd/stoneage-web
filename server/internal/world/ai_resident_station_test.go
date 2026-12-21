package world

import (
	"log/slog"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Start at a foreign station with enough money to buy cargo.
// A price quote alone used to take the resident through the door on
// every visit, before a saved local quest could resume.
func TestResidentStationTransit(t *testing.T) {
	for _, mode := range []string{"plain", "reverse", "closed", "shell", "shell-closed", "reload-inside", "reload-outside", "stale", "unprofitable"} {
		t.Run(mode, func(t *testing.T) {
			world, _, _ := setup(t)
			world.Do(func() {
				w := world
				if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
					t.Error(err)
					return
				}
				now := time.Unix(saEra+3800, 0)
				closed := mode == "closed" || mode == "shell-closed"
				if closed {
					now = time.Unix(saEra+5100, 0)
				}
				configure := func() {
					w.now = func() time.Time { return now }
					w.EnableAIResidentExpeditions()
					w.aiActors.residentRescue = true
					w.Rules.EncounterRate = 0
					w.RecordAIHistory = true
					w.aiActors.scripts = map[string]*activities.Script{residentHeroShellScript.ID: &residentHeroShellScript}
				}
				configure()
				from, home := &fishingFreight, &samugirFreight
				p := w.aiActors.profiles[aiCompanionProfiles]
				if mode == "reverse" {
					from, home = home, from
					p = w.aiActors.profiles[aiCompanionProfiles+1]
				}
				warp, ok := w.freightEntrance(from)
				if !ok || (w.warpClosedReason(warp) != "") != closed {
					t.Error("door state")
					return
				}
				e := w.placeAIActor(p, from.circuit.villageFloor, from.in.x-1, from.in.y+1)
				r := p.resident
				r.circuit = home.circuit
				e.char.Hometown = 0
				if mode == "reverse" {
					e.char.Hometown = 1
					r.credit = residentCredit{Principal: 60}
				}
				e.char.Level, e.char.Gold, e.char.HP, e.char.MP = 80, 3700, -1, 100
				e.setEventDone(4)
				e.char.SavePoints = 1
				e.inv = &inventory{}
				reload := mode == "reload-inside" || mode == "reload-outside"
				exchange := mode == "shell" || mode == "shell-closed" || reload
				if exchange {
					w.addItem(e.inv, w.newItem(w.game.Items[2415]))
					e.setEventNow(2)
					run := w.newResidentScriptRun(e, &residentHeroShellScript, 15*time.Minute)
					run.activityID = "hero-shell"
					r.scriptCheckpoint = w.residentScriptCheckpoint(e, run, true)
					if r.scriptCheckpoint == nil {
						t.Error("missing shell checkpoint")
						return
					}
				}
				if mode == "stale" {
					r.scriptCheckpoint = w.newScriptCheckpoint(e, "retired", "", 1)
				}
				if mode == "unprofitable" {
					w.addItem(e.inv, w.newItem(w.game.Items[residentFreightFeatherID(home, false)]))
					_, good, _ := w.residentFreightQuote(w.freightClerk(from), home)
					e.char.Gold = w.residentCashReserve(e) + good.price
				}
				p.goal = "送货 · 入口仅在游戏内早晨开放"
				if reload {
					if mode == "reload-inside" {
						w.placeOnFloor(e, from.floor, warp.ToX, warp.ToY, 0)
					}
					w.removeAIActor(p)
					if !w.Flush(8 * time.Second) {
						t.Error("save")
						return
					}
					w = New(w.game, w.db, slog.Default(), 1)
					t.Cleanup(func() { w.Flush(8 * time.Second); close(w.saves) })
					if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
						t.Error(err)
						return
					}
					configure()
					p = w.aiActors.profiles[aiCompanionProfiles]
					w.startAIResident(p)
					e, r = p.entity, p.resident
					if e == nil || r.scriptCheckpoint == nil || r.circuit.villageFloor != home.circuit.villageFloor || !w.hasItem(e, 2415) || (e.floor == from.floor) != (mode == "reload-inside") {
						t.Error("reload lost starting state")
						return
					}
				}
				r.nextGearSupply, r.nextEnergySupply = now.Add(time.Hour), now.Add(time.Hour)
				if _, count := w.residentFreightOffer(e, w.freightClerk(from), home); count == 0 || residentHasFreight(e) {
					t.Error("need affordable quote without cargo")
					return
				}
				gold, credit := e.char.Gold, r.credit
				entries, exits := 0, 0
				for sec := 1; sec <= 180; sec++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					old := e.floor
					w.stepAIResident(e)
					if old != e.floor {
						if e.floor == from.floor {
							entries++
						}
						if old == from.floor {
							exits++
						}
					}
					if e.char.Gold != gold || r.credit != credit || residentHasFreight(e) || r.freightAccount.Cargo != 0 {
						t.Error("unplanned freight or payment")
						return
					}
					if exchange && w.hasItem(e, 2414) || !exchange && e.floor == fishingOutskirts {
						t.Logf("%s reached goal at %d, entries=%d exits=%d", mode, sec, entries, exits)
						if entries != 0 || exits > 1 || (exits == 1) != (mode == "reload-inside") {
							t.Error("unexpected visit")
						}
						if r.scriptCheckpoint != nil || w.hasItem(e, 2415) || exchange && w.countItem(e, 2414) != 1 {
							t.Error("stale checkpoint or incorrect exchange")
						}
						if mode == "unprofitable" && w.residentFreightFeatherSlot(e, home) < 0 {
							t.Error("spent reserved feather")
						}
						return
					}
				}
				t.Errorf("no progress: entries=%d exits=%d goal=%s", entries, exits, p.goal)
			})
			if world.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func TestResidentStationBackhaul(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { testStationBackhaul(t, false) })
	t.Run("shuttle", func(t *testing.T) { testStationBackhaul(t, true) })
}
func testStationBackhaul(t *testing.T, shuttle bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.residentRescue = true
		w.RecordAIHistory = true
		now := time.Unix(saEra+3600, 0)
		w.now = func() time.Time { return now }
		from, home := &fishingFreight, &samugirFreight
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, from.circuit.villageFloor, from.in.x-1, from.in.y+1)
		e.char.Level, e.char.HP, e.char.Gold = 25, -1, 5000
		r := p.resident
		r.circuit = home.circuit
		r.nextGearSupply, r.nextEnergySupply = now.Add(2*time.Hour), now.Add(2*time.Hour)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[residentFreightFeatherID(home, false)]))
		// The projected visitor still owns the third carrier slot.
		for i, other := range w.aiActors.profiles[aiCompanionProfiles+1 : aiCompanionProfiles+3] {
			carrier := w.placeAIActor(other, from.circuit.villageFloor, 90+i, 90)
			w.addItem(carrier.inv, w.newItem(w.game.Items[home.cargo]))
		}
		fare, priced := w.residentFreightFeatherCost(e, home)
		if !priced || fare <= 0 {
			t.Error("no return quote")
			return
		}
		restock := 0
		if shuttle {
			r.freightAccount.ShuttleLegs = 1
			restock = fare
		}
		_, good, margin := w.residentFreightQuote(w.freightClerk(from), home)
		_, units := w.residentFreightOffer(e, w.freightClerk(from), home)
		if units <= 0 || margin <= 0 {
			t.Error("invalid quote")
			return
		}
		before := e.char.Gold
		step := func() { now = now.Add(time.Second); e.stepTokens = StepBurst; w.stepAIResident(e) }

		for range 12 {
			step()
		}
		if _, ok := w.nearFreightDoor(e, from); !ok || e.char.Gold != before || residentHasFreight(e) {
			t.Errorf("premature pickup or lost return leg %d %s", e.floor, p.goal)
			return
		}
		now = time.Unix(saEra+3800, 0)
		entries := 0
		for range 180 {
			old := e.floor
			step()
			if old != from.floor && e.floor == from.floor {
				entries++
			}
			if e.floor == home.circuit.villageFloor {
				break
			}
		}
		paid := before - units*good.price
		if entries != 1 || e.floor != home.circuit.villageFloor || e.char.Gold != paid || w.countItem(e, home.cargo) != units || r.freightAccount.Units != units {
			t.Errorf("pickup entries=%d floor=%d gold=%d units=%d goal=%s", entries, e.floor, e.char.Gold, w.countItem(e, home.cargo), p.goal)
			return
		}
		if w.residentFreightFeatherSlot(e, home) >= 0 || r.freightAccount.Travel != fare {
			t.Error("flight not accounted")
			return
		}
		now = time.Unix(saEra+5100, 0)
		for range 160 {
			step()
		}
		if _, near := w.nearFreightDoor(e, home); !near || e.char.Gold != paid-restock || w.countItem(e, home.cargo) != units || (w.residentFreightFeatherSlot(e, home) >= 0) != shuttle {
			door, _ := w.freightEntrance(home)
			t.Errorf("period=%q near=%v floor=%d gold=%d cargo=%d goal=%s", door.Period, near, e.floor, e.char.Gold, w.countItem(e, home.cargo), p.goal)
			return
		}
		now = time.Unix(saEra+saDay+3800, 0)
		for range 120 {
			step()
			if !residentHasFreight(e) {
				break
			}
		}
		if e.floor != home.floor || e.char.Gold != before+units*margin-restock || residentHasFreight(e) || r.freightAccount.Cargo != 0 || r.freightAccount.ShuttleLegs != 0 {
			t.Errorf("delivery floor=%d gold=%d units=%d", e.floor, e.char.Gold, w.countItem(e, home.cargo))
			return
		}
		for range 8 {
			step()
		}
		pickups, settled := 0, 0
		for _, event := range p.history {
			switch event.Kind {
			case "揽货":
				pickups++
			case "货运结算":
				settled++
			}
		}
		if pickups != 1 || settled != 1 || e.char.Gold != before+units*margin-restock {
			t.Errorf("receipts %d/%d gold=%d", pickups, settled, e.char.Gold)
		}
		t.Logf("units=%d net=%d cashDelta=%d pickups=%d settled=%d", units, units*margin-fare, e.char.Gold-before, pickups, settled)
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
