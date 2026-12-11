package world

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

// The original breathing items (itemset6: 鱼鳃草 1721 60 min, 水肺草 1722 120,
// 氧气草 1723 180, 碧绿海藻 1863 240) all use ITEM_WaterWordStatus. The assist
// eats any of them, the longest first, and only once the old dose is gone.
func TestWaterBreathAssistEatsAnyNativeBreathingItem(t *testing.T) {
	w, _, game := setup(t)
	const sea = 8015
	for _, id := range []int{waterBreathHerb, waterBreathHerb + 1} {
		if game.Items[id] == nil || game.Items[id].UseFunc != "ITEM_WaterWordStatus" {
			t.Fatalf("missing native breathing item %d", id)
		}
	}
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], sea, 20, 20)
		if e == nil {
			t.Error("failed to place the resident")
			return
		}
		w.giveDrops(e, []int{waterBreathHerb, waterBreathHerb + 1}, nil)
		if w.waterBreathShort(e) {
			t.Error("a resident carrying breathing items is not short")
		}
		e.water = 0
		e.char.HP, _ = w.maxHPMP(e)
		before := e.char.HP
		w.tickWater(e)
		if e.water != 120 || w.countItem(e, waterBreathHerb+1) != 0 || w.countItem(e, waterBreathHerb) != 1 || e.char.HP != before {
			t.Errorf("expected the two-hour item first and no drain: water=%d hp=%d/%d", e.water, e.char.HP, before)
		}
		e.water = 5
		if w.useWaterBreathAssist(e) || w.countItem(e, waterBreathHerb) != 1 {
			t.Error("native breathing time does not stack; the herb must wait")
		}
		e.water = 1
		w.tickWater(e)
		if e.water != 60 || w.countItem(e, waterBreathHerb) != 0 || e.char.HP != before {
			t.Error("the herb should replace the expiring dose before the drain")
		}
		if !w.waterBreathShort(&entity{floor: sea, water: waterBreathMargin, inv: e.inv, aiActor: e.aiActor}) {
			t.Error("ten minutes left and nothing to eat is short")
		}
		// With nothing left the native drain applies and is recorded apart from battle downs.
		e.water = 1
		w.tickWater(e)
		if e.char.HP >= before {
			t.Fatal("an empty bag must still allow native suffocation damage")
		}
		found := false
		for _, m := range e.aiActor.history {
			if m.Kind == residentWaterDrainKind && strings.Contains(m.Text, "扣") {
				found = true
			}
		}
		if !found {
			t.Error("the drowning tick should be in the resident history")
		}
	})
}

func TestBreathingItemSourceNamesTheFisher(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := &entity{inv: &inventory{}}
		hint := w.itemSourceHint(e, itemShortfall(activities.ContractItem{ID: waterBreathHerb}, 0), 0)
		if !strings.Contains(hint, "老渔民") {
			t.Errorf("hint should name the native source, got %q", hint)
		}
	})
}

// A resident whose breath is running out at the deep Tear Sea spot, with no
// herb left, walks out through the original exits, takes a herb from the
// fisher on the shore, and keeps its plan (no return home).
func TestResidentShortOfBreathResuppliesAtFisher(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set live and reference game data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.RestoreTearSeaFisher(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "world.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	w.Rules.EncounterRate = 0
	w.RecordAIHistory = true
	if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	route := residentNativeRouteByID("jaruga-namida-reef-training")
	dest := route.Destination
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], dest.Floor, dest.At[0], dest.At[1])
	if e == nil || e.floor != tearSeaFloor {
		t.Fatal("failed to place the resident at the deep spot")
	}
	r := e.aiActor.resident
	e.water = 4
	if !w.waterBreathShort(e) {
		t.Fatal("expected the resident to be short of breath")
	}
	now := w.now()
	w.now = func() time.Time { return now }
	landed := false
	for i := 0; i < 3000 && (e.floor != 200 || r.waterResupply); i++ {
		now = now.Add(time.Second)
		e.stepTokens = 2
		if !w.stepResidentWaterBreath(e) && e.floor == tearSeaFloor {
			t.Fatalf("the resident stopped walking out at (%d,%d), returning=%t", e.x, e.y, r.returning)
		}
		landed = landed || e.floor == 200
	}
	if !landed || e.floor != 200 || r.waterResupply || r.returning {
		t.Fatalf("expected a shore resupply: floor=%d (%d,%d) resupply=%t returning=%t", e.floor, e.x, e.y, r.waterResupply, r.returning)
	}
	if w.countItem(e, waterBreathHerb) != 1 {
		t.Fatalf("expected one herb from the fisher, got %d", w.countItem(e, waterBreathHerb))
	}
	kinds := map[string]bool{}
	for _, m := range e.aiActor.history {
		kinds[m.Kind] = true
	}
	if !kinds["水下补给"] || !kinds["路线补给"] {
		t.Errorf("history should show the resupply, got %v", kinds)
	}

	// An assist training task landing at the same shore resumes the route at
	// the fisher: the route's collect step comes before the entrance.
	other := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 200, e.x, e.y)
	for _, d := range residentTrainingDestinations {
		if d.script == nil || d.script.ID != route.ID {
			continue
		}
		step, _, ok := w.nativeTrainingRouteStep(other, d, len(d.script.Steps))
		if !ok || step.Action != activities.RouteCollect {
			t.Errorf("a herbless character on the shore should visit the fisher first, got %+v ok=%t", step, ok)
		}
	}
}
