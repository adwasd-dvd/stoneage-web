package world

import (
	"context"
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
		interrupted bool
	}{
		{"original data", "", false},
		{"live fishing area with interrupted script", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := os.Getenv("STONEAGE_TEST_DATA")
			if base == "" || tc.interrupted && tc.pack == "" {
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
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "jiajia.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			w := New(game, db, slog.Default(), 1)
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() { defer close(done); w.Run(ctx) }()
			defer func() { cancel(); <-done }()
			w.Do(func() { testJiajiaFreight(t, w, tc.interrupted) })
		})
	}
}

func testJiajiaFreight(t *testing.T, w *World, interrupted bool) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return
	}
	w.aiActors.residentRescue = true
	w.aiActors.scripts = map[string]*activities.Script{
		residentJiajiaFreightScript.ID: &residentJiajiaFreightScript,
		residentFreightScript.ID:       &residentFreightScript,
	}
	w.RecordAIHistory = true
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.resident.circuit = &fishingCircuit
	e := w.placeAIActor(p, samugirCircuit.villageFloor, 12, 12)
	e.char.Hometown, e.char.Elder, e.char.Level, e.char.HP, e.noenemy = 1, -1, 35, -1, 1
	e.inv = &inventory{}
	now := w.now()
	w.now = func() time.Time { return now }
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
	plan, travel := w.residentJiajiaFreightReady(e)
	if plan != (residentFreightShuttle{legs: 4, units: 43, net: 9720}) || travel != 120 {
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
	reloaded := false
	totals := map[int]int{}
	for range 3000 {
		now = now.Add(time.Second)
		e.stepTokens = 2
		remaining := p.resident.freightAccount.ShuttleLegs
		if interrupted && !reloaded && p.resident.freightAccount.Cargo == jiajiaShuttleAway.cargo {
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
			p.resident.freightAccount, p.resident.script = restored.FreightAccount, nil
			reloaded = true
		}
		if p.resident.script != nil {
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
	want := initial + 9720 - 4000
	if (interrupted && !reloaded) || e.floor != jiajiaShuttleHome.floor || e.char.Gold != want ||
		residentHasFreight(e) || p.resident.freightAccount.LongRoute ||
		w.residentFreightFeatherSlot(e, &jiajiaShuttleHome) < 0 || w.residentFreightFeatherSlot(e, &jiajiaShuttleAway) < 0 {
		t.Errorf("expected four settled deliveries, cash %d and stocked return feathers; got floor %d, cash %d, account %+v",
			want, e.floor, e.char.Gold, p.resident.freightAccount)
	}
	if totals[jiajiaShuttleHome.floor] != 2 || totals[jiajiaShuttleAway.floor] != 2 {
		t.Errorf("expected two native settlements at each village, got %v", totals)
	}
}
