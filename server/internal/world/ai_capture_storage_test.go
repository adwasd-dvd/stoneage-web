package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestCaptureStorageTrip(t *testing.T) {
	for _, scenario := range []string{"resume", "refilled-after-deposit", "timeout-after-deposit", "replaced-after-deposit", "free-en-route", "free-in-shop", "short-in-shop", "exact-in-shop", "full-in-shop", "replaced-script", "swapped", "standby", "alternate", "short-by-one", "pool-full", "timeout"} {
		t.Run(scenario, func(t *testing.T) { testCaptureStorageTrip(t, scenario) })
	}
}

func testCaptureStorageTrip(t *testing.T, scenario string) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		r.circuit = &samugirCircuit
		w.aiActors.adaptiveTraining = true
		delete(w.floors[e.floor], e.id)
		e.floor, e.x, e.y = 1000, 86, 98
		w.floors[e.floor][e.id] = e
		p.ID, p.Category, p.Floor = "s2-0a4f0100af8b", "抓宠", 1000
		w.aiActors.scripts[p.ID] = p
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{1000: {{program: p, anchor: activities.Point{86, 98}, trial: true}}}
		e.char.Gold, e.char.MP = 100000, 1000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 100, 100, 100
		for i := range e.pets.Pets {
			if e.pets.Pets[i] != nil {
				continue
			}
			pet := w.petFromEnemy(g.Battle.Enemies[95])
			pet.Owner, pet.Level, pet.HP = e.char.ID, 1, 20
			pet.TempNo, pet.Rare, pet.LimitLevel = 95, 0, 0
			e.pets.Pets[i] = pet
		}
		e.pets.Standby = 30
		if w.captureStorageSlot(e, p) >= 0 {
			t.Error("standby pet selected")
		}
		e.pets.Standby = 14
		e.char.Gold = w.residentCashReserve(e)
		if w.captureStorageSlot(e, p) >= 0 {
			t.Error("would spend reserve")
		}
		e.char.Gold = 100000
		slot := w.captureStorageSlot(e, p)
		if slot != 4 {
			t.Errorf("expected slot 4, got %d; clerk=%v", slot, w.residentPetStorageClerk(e) != nil)
			return
		}
		pet := e.pets.Pets[4]
		pet.EventPet = true
		if w.captureStorageSlot(e, p) >= 0 {
			t.Error("event pet selected")
		}
		pet.EventPet = false
		p.Code = [][]string{{"waitmap", "100", "60"}, {"end"}}
		if offer, _ := w.residentScriptOffer(e, residentDecisionState{Level: 50}); offer != p {
			t.Error("selected capture route was not offered")
		}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) {
			probe, pets := *e, *e.pets
			pets.Pets[4] = nil
			probe.pets = &pets
			t.Errorf("no trip: %v %v", w.arrivalDeparture(&probe, p), w.scriptShortfalls(&probe, p))
			return
		}
		if r.captureStorage == nil || r.captureStorage.pet != pet {
			t.Error("expected pending trip for slot 4")
			return
		}
		switch scenario {
		case "refilled-after-deposit", "timeout-after-deposit", "replaced-after-deposit":
			cost := petPoolCost(e)
			for i := 0; i < 110 && r.captureStorage != nil && len(e.pets.Pool) == 0; i++ {
				*now = now.Add(time.Second)
				w.stepCaptureStorage(e)
			}
			if r.captureStorage == nil || r.script != nil || e.pets.free() != slot ||
				len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != 100000-cost {
				t.Error("expected one paid deposit before the return trip")
				return
			}
			if scenario != "refilled-after-deposit" {
				// The deposit committed before the trip was canceled. Its cooldown
				// must outlast the shorter retry delay for an aborted trip.
				roster, cooldown := e.pets.Pets, now.Add(2*time.Hour)
				if scenario == "timeout-after-deposit" {
					*now = r.captureStorage.until
				} else {
					// Reload the same ID while the original trip is still valid.
					replacement := *p
					w.aiActors.scripts[p.ID] = &replacement
				}
				for i := 0; i < 2; i++ {
					if w.stepCaptureStorage(e) || r.captureStorage != nil || r.script != nil ||
						e.pets.Pets != roster || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet ||
						e.char.Gold != 100000-cost || !r.nextBackupStorage.Equal(cooldown) {
						t.Errorf("step %d: canceled return must preserve the paid deposit and cooldown without departing", i+1)
						return
					}
				}
				return
			}
			replacement := *pet
			replacement.Owner = e.char.ID
			e.pets.Pets[slot] = &replacement
			roster := e.pets.Pets
			if w.stepCaptureStorage(e) || r.captureStorage != nil || r.script != nil ||
				e.pets.Pets != roster || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != 100000-cost {
				t.Error("refilled roster must cancel departure without another deposit or charge")
			}
			return
		}
		switch scenario {
		case "free-in-shop", "short-in-shop", "exact-in-shop", "full-in-shop":
			for i := 0; i < 110 && r.captureStorage != nil && e.floor != r.circuit.petShopFloor; i++ {
				*now = now.Add(time.Second)
				w.stepCaptureStorage(e)
			}
			if e.floor != r.circuit.petShopFloor || r.captureStorage == nil || r.script != nil ||
				e.pets.free() >= 0 || e.pets.Pets[slot] != pet || len(e.pets.Pool) != 0 || e.char.Gold != 100000 {
				t.Error("expected to enter the shop with a full roster before depositing")
				return
			}
		}
		vacancy := scenario == "free-en-route" || scenario == "free-in-shop"
		if vacancy {
			// A different slot opened before the clerk could take the selected pet.
			e.pets.Pets[3] = nil
		} else if scenario == "exact-in-shop" {
			e.char.Gold = w.residentProtectedGold(e) + petPoolCost(e)
		} else if scenario != "resume" {
			switch scenario {
			case "replaced-script":
				replacement := *p
				w.aiActors.scripts[p.ID] = &replacement
			case "swapped":
				replacement := *pet
				e.pets.Pets[4] = &replacement
			case "standby":
				e.pets.Standby |= 1 << slot
			case "alternate":
				// Protect the selected pet and make another eligible en route.
				e.pets.Standby |= 1 << slot
				e.pets.Standby &^= 1 << 3
				if got := w.captureStorageSlot(e, p); got != 3 {
					t.Errorf("expected alternate slot 3, got %d", got)
					return
				}
			case "short-by-one", "short-in-shop":
				e.char.Gold = w.residentProtectedGold(e) + petPoolCost(e) - 1
			case "pool-full", "full-in-shop":
				e.pets.Pool = make([]*Pet, poolLimit(e))
			case "timeout":
				*now = now.Add(3 * time.Minute)
			}
			before, gold, roster := len(e.pets.Pool), e.char.Gold, e.pets.Pets
			for i := 0; i < 2; i++ {
				if w.stepCaptureStorage(e) || r.captureStorage != nil || r.script != nil || e.pets.free() >= 0 ||
					len(e.pets.Pool) != before || e.char.Gold != gold || e.pets.Pets != roster {
					t.Errorf("step %d: stale trip must not pay, deposit or depart", i+1)
					return
				}
			}
			return
		}
		roster, gold := e.pets.Pets, e.char.Gold
		for i := 0; i < 110 && r.captureStorage != nil; i++ {
			*now = now.Add(time.Second)
			w.stepCaptureStorage(e)
		}
		if r.script == nil || r.script.entryID != p.ID || r.script.script != p {
			t.Errorf("goal lost at %d/%d: %s", e.x, e.y, e.aiActor.goal)
			return
		}
		active := r.script
		if w.stepCaptureStorage(e) || r.script != active {
			t.Error("finished trip must not restart the script")
		}
		if vacancy {
			if r.captureStorage != nil || e.floor != 1000 || e.pets.Pets != roster || len(e.pets.Pool) != 0 || e.char.Gold != gold {
				t.Error("existing vacancy must allow departure without storing or charging")
			}
			return
		}
		if r.captureStorage != nil || e.floor != 1000 || e.pets.free() != 4 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != gold-petPoolCost(e) {
			t.Errorf("trip=%v at %d/%d/%d gold=%d pool=%d goal=%s", r.captureStorage != nil, e.floor, e.x, e.y, e.char.Gold, len(e.pets.Pool), e.aiActor.goal)
		}
	})
}
