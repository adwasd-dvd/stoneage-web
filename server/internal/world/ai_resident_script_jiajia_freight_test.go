package world

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestJiajiaFreightBalancesNativeCounters(t *testing.T) {
	for _, tc := range []struct {
		name, pack  string
		interruptAt []int // remaining legs at successive paid pickups
		stocked     int
		autoSave    bool
	}{
		{"original data", "", nil, 0, false},
		{"live fishing area with interrupted script", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{4}, 0, false},
		{"existing group feather and interrupted script", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{4}, 1, false},
		{"stacked group feathers and interrupted script", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{4}, 2, false},
		{"stacked group feathers and interrupted return", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{3}, 2, false},
		{"stacked group feathers and interrupted final return", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{1}, 2, false},
		{"automatic save at final pickup and settlement", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{1}, 2, true},
		{"automatic saves across both second-round pickups and settlement", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{2, 1}, 2, true},
		{"automatic save at second outbound pickup", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{2}, 2, true},
		{"stacked group feathers and both second-round pickups interrupted", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), []int{2, 1}, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := os.Getenv("STONEAGE_TEST_DATA")
			if base == "" || len(tc.interruptAt) > 0 && tc.pack == "" {
				t.Skip("set the original and fishing-area data directories")
			}
			game, err := data.Load(base)
			if err != nil {
				t.Fatal(err)
			}
			if tc.pack != "" {
				if err := game.ApplyFishingArea(tc.pack); err != nil {
					t.Fatal(err)
				}
			}
			testJiajiaFreight(t, game, tc.interruptAt, tc.stocked, tc.autoSave)
		})
	}
}

func testJiajiaFreight(t *testing.T, game *data.Game, interruptAt []int, stocked int, autoSave bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jiajia.db")
	now := time.Unix(saEra+3700, 0)
	openWorld := func() *World {
		t.Helper()
		db, err := store.OpenSQLite(path)
		if err != nil {
			t.Fatal(err)
		}
		w := New(game, db, slog.Default(), 1)
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			close(w.saves)
			db.Close()
			t.Fatal(err)
		}
		w.aiActors.residentRescue = true
		w.aiActors.scripts = map[string]*activities.Script{
			residentJiajiaFreightScript.ID: &residentJiajiaFreightScript,
			residentFreightScript.ID:       &residentFreightScript,
		}
		w.RecordAIHistory = true
		return w
	}
	w := openWorld()
	// Only the current world owns the file and its save queue.
	closeWorld := func() {
		t.Helper()
		flushed := w.Flush(5 * time.Second)
		close(w.saves)
		err := w.db.Close()
		w = nil
		if !flushed {
			t.Fatal("freight saves did not finish")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if w != nil {
			closeWorld()
		}
	}()
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.resident.circuit = &fishingCircuit
	e := w.placeAIActor(p, samugirCircuit.villageFloor, 12, 12)
	e.char.Hometown, e.char.Elder, e.char.Level, e.char.HP, e.noenemy = 1, -1, 35, -1, 1
	e.inv = &inventory{}
	reserve := w.residentCashReserve(e)
	e.char.Gold = reserve + 12039
	if plan, _ := w.residentJiajiaFreightReady(e); plan.legs != 0 {
		t.Error("should not invest below the cash needed for 36 profitable boxes")
	}
	e.char.Gold++
	if plan, _ := w.residentJiajiaFreightReady(e); plan.units != 36 || plan.legs != 4 || plan.net != 5940 {
		t.Errorf("wrong minimum-capital plan: %+v", plan)
	}
	const fullCash = 12145
	e.char.Gold = reserve + fullCash
	initial := e.char.Gold
	e.inv[data.EquipSlots] = w.newItem(game.Items[2609])
	if plan, _ := w.residentJiajiaFreightReady(e); plan.legs != 0 || w.startResidentFreightShuttle(e, &jiajiaShuttleHome, &jiajiaShuttleAway) || e.char.Gold != initial || p.resident.freightAccount.LongRoute {
		t.Error("unsafe shuttle investment")
	}
	e.inv[data.EquipSlots] = nil
	units, net := 43, 9720
	if stocked > 1 {
		units, net = 42, 9180
	}
	if stocked > 0 {
		// A previous trip already paid for the first flight. Keep exactly
		// the cash needed for the remaining purchases and deposits.
		e.inv[data.ItemSlots-1] = &Item{ID: 13043, Pile: stocked}
		// The last pickup checks room before the final local restock.
		// A home feather bought before departure already frees 2,000.
		for _, tc := range []struct {
			home *Item
			room int
		}{{nil, net + 5500}, {&Item{ID: 13062}, net + 7500}} {
			e.inv[data.EquipSlots] = tc.home
			e.char.Gold = maxGold(e.char.Trans) - 1 - tc.room
			if fit, _, _ := w.residentFreightShuttlePlan(e, &jiajiaShuttleHome, &jiajiaShuttleAway); fit.legs != 4 || fit.units != units {
				t.Errorf("prepaid flight should fit with room %d: %+v", tc.room, fit)
			}
			e.char.Gold++
			if capped, _, _ := w.residentFreightShuttlePlan(e, &jiajiaShuttleHome, &jiajiaShuttleAway); capped.legs != 0 {
				t.Errorf("prepaid flight would exceed room %d: %+v", tc.room-1, capped)
			}
		}
		e.inv[data.EquipSlots] = nil
		e.char.Gold = initial - 7500
	}
	plan, travel := w.residentJiajiaFreightReady(e)
	if plan != (residentFreightShuttle{legs: 4, units: units, net: net}) || travel != 120 {
		t.Errorf("expected a funded native trip plus return to the fishing village: %+v, travel %d", plan, travel)
		return
	}
	state := w.residentDecisionState(e)
	ranking := w.rankResidentActions(e, state)
	bid := residentSelectedBid(residentIntent{Goal: "freight", Ranking: ranking})
	if bid.Script != residentJiajiaFreightScript.ID || !w.runResidentScoredAction(e, bid) {
		t.Errorf("the remote resident should choose the high-yield script and return to the fishing village: %+v", bid)
		return
	}
	reload := func() {
		t.Helper()
		wantAccount := p.resident.freightAccount
		closeWorld()
		w = openWorld()
		p = w.aiActors.profiles[aiCompanionProfiles]
		// Placement can save again and clear a stale receipt for empty cargo.
		if p.resident.freightAccount != wantAccount {
			t.Fatalf("stored freight receipt before placement: got %+v, want %+v", p.resident.freightAccount, wantAccount)
		}
		e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if e == nil {
			t.Fatal("cannot place reloaded actor")
		}
	}
	reloads := 0
	totals := map[int]int{}
	for range 3000 {
		now = now.Add(time.Second)
		e.stepTokens = 2
		remaining := p.resident.freightAccount.ShuttleLegs
		if reloads < len(interruptAt) && remaining == interruptAt[reloads] && p.resident.freightAccount.Cargo != 0 {
			destination := &jiajiaShuttleAway
			if remaining%2 == 1 {
				destination = &jiajiaShuttleHome
			}
			account := p.resident.freightAccount
			if account.Cargo != destination.cargo || account.Deposit != 15*account.Units || account.Units != units || w.countItem(e, account.Cargo) != account.Units {
				t.Errorf("expected a paid shipment before interruption, got %+v", account)
				return
			}
			// Rebuild at both paid pickups of the second round, then once more after settlement.
			if remaining == 2 || remaining == 1 {
				old := e
				// Automatic cases rely solely on the production save queue.
				if !autoSave {
					w.saveAIActor(e)
				}
				reload()
				if p.resident.script != nil || p.resident.freightAccount != account ||
					e.floor != old.floor || e.x != old.x || e.y != old.y || e.char.Gold != old.char.Gold ||
					w.countItem(e, account.Cargo) != units {
					t.Errorf("paid shipment changed after SQLite reload with %d legs left: %+v", remaining, p.resident.freightAccount)
					return
				}
				e.noenemy = 1
			} else {
				state := w.aiActorSnapshot(e, e.char)
				raw, err := json.Marshal(state)
				if err != nil {
					t.Error(err)
					return
				}
				var restored aiActorSave
				if err := json.Unmarshal(raw, &restored); err != nil {
					t.Error(err)
					return
				}
				if restored.FreightAccount != account {
					t.Errorf("freight receipt changed on reload: got %+v, want %+v", restored.FreightAccount, account)
					return
				}
				p.resident.freightAccount, p.resident.script = restored.FreightAccount, nil
			}
			reloads++
		}
		if autoSave && reloads > 0 {
			// After a paid reload only the world actor tick may
			// resume the route. Stop before it can choose a new job.
			if !p.resident.freightAccount.LongRoute && p.resident.script == nil {
				break
			}
			w.tickAIActors()
		} else if p.resident.script != nil {
			w.stepResidentScript(e)
		} else if p.resident.freightAccount.LongRoute {
			if !w.residentDeliveryStep(e) {
				t.Errorf("saved cargo stopped at floor %d, (%d,%d)", e.floor, e.x, e.y)
				return
			}
		} else {
			break
		}
		if remaining > p.resident.freightAccount.ShuttleLegs {
			totals[e.floor]++
		}
	}
	if reloads != len(interruptAt) {
		t.Errorf("restored %d paid shipments, expected interruptions at %v", reloads, interruptAt)
	}
	if reloads > 0 && interruptAt[reloads-1] == 1 {
		checkSettled := func(stage string) {
			t.Helper()
			if p.resident.freightAccount != (residentFreightAccount{}) || residentHasFreight(e) ||
				e.char.Gold != initial+net-4000 || e.floor != jiajiaShuttleHome.floor {
				t.Errorf("%s: floor %d, cash %d, account %+v", stage, e.floor, e.char.Gold, p.resident.freightAccount)
			}
			if w.stepResidentJiajiaFreight(e) || p.resident.freightAccount != (residentFreightAccount{}) ||
				w.countItem(e, jiajiaShuttleHome.cargo) != 0 || w.countItem(e, jiajiaShuttleAway.cargo) != 0 {
				t.Errorf("%s: late continuation left an active route or cargo: %+v", stage, p.resident.freightAccount)
			}
		}
		x, y := e.x, e.y
		checkSettled("after final sale")
		if !autoSave {
			w.saveAIActor(e)
		}
		reload()
		if e.x != x || e.y != y {
			t.Errorf("settlement position changed from (%d,%d) to (%d,%d)", x, y, e.x, e.y)
		}
		checkSettled("after SQLite reload")
	}
	if stocked > 0 && w.countItem(e, 13043) != stocked-1 {
		t.Error("the first flight did not consume the stocked group feather")
	}
	want := initial + net - 4000
	if e.floor != jiajiaShuttleHome.floor || e.char.Gold != want ||
		residentHasFreight(e) || p.resident.freightAccount.LongRoute ||
		w.residentFreightFeatherSlot(e, &jiajiaShuttleHome) < 0 || w.residentFreightFeatherSlot(e, &jiajiaShuttleAway) < 0 {
		t.Errorf("expected four settled deliveries, cash %d and stocked return feathers; got floor %d, cash %d, account %+v",
			want, e.floor, e.char.Gold, p.resident.freightAccount)
	}
	if totals[jiajiaShuttleHome.floor] != 2 || totals[jiajiaShuttleAway.floor] != 2 {
		t.Errorf("expected two native settlements at each village, got %v", totals)
	}
}

func TestJiajiaFreightKeepsPaidCargoAndReleasesEmptyBatch(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.residentRescue = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		r.circuit = &fishingCircuit
		e := w.placeAIActor(p, fishingElderHouse, 20, 16)
		e.char.Hometown, e.char.Elder, e.char.Level, e.char.HP = 1, -1, 35, -1
		e.char.Gold = 20000
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = &Item{ID: jiajiaShuttleAway.cargo}
		receipt := residentFreightAccount{
			Cargo: jiajiaShuttleAway.cargo, Units: 1, Deposit: 15, Started: w.now().UnixNano(),
			LongRoute: true, LongRouteUnits: 36, ShuttleLegs: 3,
		}
		r.freightAccount = receipt
		r.intent.Goal = "freight"
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 60 && e.floor == fishingElderHouse; i++ {
			now = now.Add(time.Second)
			e.stepTokens = 2
			if !w.residentDeliveryStep(e) {
				t.Error("returning to the fishing record point should resume the native exit path")
				return
			}
		}
		if e.floor != fishingVillage || r.freightAccount != receipt {
			t.Errorf("walking back into the village must keep the paid cargo, floor %d, account %+v", e.floor, r.freightAccount)
			return
		}
		if w.residentDeliveryStep(e) {
			t.Error("the shipment should wait for a usable feather")
		}
		if source, _, _ := w.residentWorkRoute(e, true); source != nil ||
			r.freightAccount != receipt || w.countItem(e, jiajiaShuttleAway.cargo) != 1 ||
			w.countItem(e, samugirFreight.cargo) != 0 || e.char.Gold != 20000 {
			t.Errorf("a blocked cross-island shipment must keep its original cargo and receipt: %+v", r.freightAccount)
		}
		e.inv[data.EquipSlots] = nil
		if w.residentDeliveryStep(e) || r.freightAccount.LongRoute || r.freightAccount.ShuttleLegs != 0 ||
			r.freightAccount.Cargo != 0 || e.char.Gold != 20000 {
			t.Errorf("an empty batch with no valid feather should release its freight slot: %+v", r.freightAccount)
		}
		r.freightAccount = residentFreightAccount{LongRoute: true, LongRouteUnits: 36, ShuttleLegs: 2}
		e.char.Hometown = 0
		w.placeOnFloor(e, samugirCircuit.villageFloor, 12, 12, 0)
		if w.residentDeliveryStep(e) || r.freightAccount.LongRoute {
			t.Error("an empty batch without a route to either counter should release its freight slot")
		}
	})
}

func TestJiajiaFreightProtectedDeparture(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &fishingCircuit
		e := w.placeAIActor(p, fishingVillage, 64, 58)
		e.char.Level, e.char.Gold, e.char.HP = 35, 20000, -1
		e.inv = &inventory{}
		ticket := residentFreightFeatherID(&jiajiaShuttleAway, true)
		e.inv[data.EquipSlots] = w.newItem(g.Items[ticket])
		e.inv[data.EquipSlots+1] = w.newItem(g.Items[2704])
		e.inv[data.EquipSlots+2] = w.newItem(g.Items[jiajiaShuttleAway.cargo])
		account := residentFreightAccount{Cargo: jiajiaShuttleAway.cargo, Units: 1, Deposit: 15, Started: w.now().UnixNano(), LongRoute: true, LongRouteUnits: 36, ShuttleLegs: 3, StartFlight: true}
		p.resident.freightAccount = account
		if slot, _, _ := w.residentFreightFlightOffer(e, &jiajiaShuttleHome, &jiajiaShuttleAway); slot >= 0 || w.residentDeliveryStep(e) || p.resident.freightAccount != account || e.char.Gold != 20000 || !w.hasItem(e, ticket) || !w.hasItem(e, 2704) || !w.hasItem(e, account.Cargo) {
			t.Error("unsafe paid cargo departure")
			return
		}
		// External resolution of the conflicting quest. Keep the same receipt.
		e.inv[data.EquipSlots+1] = nil
		if !w.residentDeliveryStep(e) || e.floor != jiajiaShuttleAway.circuit.villageFloor || w.hasItem(e, ticket) || !w.hasItem(e, account.Cargo) || e.char.Gold != 20000 || p.resident.freightAccount.Deposit != account.Deposit {
			t.Error("resume paid freight", e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
