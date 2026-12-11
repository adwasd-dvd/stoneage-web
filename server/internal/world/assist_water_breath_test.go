package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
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
		if w.drowning(e) {
			t.Error("a resident carrying breathing items is not drowning")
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

func TestBreathingItemSourceIsSeaDrops(t *testing.T) {
	w, _, game := setup(t)
	if def := game.Items[waterBreathHerb]; def == nil || def.Name != "鱼鳃草" || waterBreathMinutes(def) != 60 {
		t.Fatalf("鱼鳃草 should last 60 minutes as in itemset6: %+v", def)
	}
	// enemy1.txt: the Tear Sea fish carry 鱼鳃草 at per-mille rates.
	for enemy, prob := range map[int]int{2149: 50, 2154: 30, 2156: 30, 2158: 30} {
		e := game.Battle.Enemies[enemy]
		found := false
		for i, item := range e.Items {
			found = found || item == waterBreathHerb && e.ItemProbs[i] == prob
		}
		if !found {
			t.Errorf("enemy %d should drop 鱼鳃草 at %d/1000: %v %v", enemy, prob, e.Items, e.ItemProbs)
		}
	}
	w.Do(func() {
		e := &entity{inv: &inventory{}}
		hint := w.itemSourceHint(e, itemShortfall(activities.ContractItem{ID: waterBreathHerb}, 0), 0)
		if !strings.Contains(hint, "打怪会掉落") || strings.Contains(hint, "有售") {
			t.Errorf("hint should name the sea drops, got %q", hint)
		}
	})
}

// Without breath or grass underwater, a resident keeps fighting for a drop
// while HP holds, leaves when the drain wins, and waits before coming back.
func TestResidentDrowningKeepsFightingThenLeaves(t *testing.T) {
	w, _, game := setup(t)
	if game.Floors[tearSeaFloor] == nil {
		t.Fatal("missing the Tear Sea floor")
	}
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		route := residentNativeRouteByID("jaruga-namida-reef-training")
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], tearSeaFloor, route.Destination.At[0], route.Destination.At[1])
		if e == nil {
			t.Error("failed to place the resident")
			return
		}
		r := e.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		maxHP, _ := w.maxHPMP(e)
		e.water, e.char.HP = 0, maxHP
		if w.stepResidentWaterBreath(e) || r.returning || r.drownSince.IsZero() {
			t.Fatal("with HP to spare the resident should keep fighting for a drop")
		}
		w.giveDrops(e, []int{waterBreathHerb}, nil)
		w.stepResidentWaterBreath(e)
		if !r.drownSince.IsZero() || r.returning {
			t.Fatal("a dropped herb ends the drowning watch")
		}
		w.tickWater(e)
		if e.water != 60 {
			t.Fatalf("the dropped herb should be eaten at once, water=%d", e.water)
		}
		e.water = 0
		w.stepResidentWaterBreath(e)
		e.char.HP = maxHP * 30 / 100
		w.stepResidentWaterBreath(e)
		if !r.returning || !w.residentWaterRouteWait(e, tearSeaFloor) || w.residentWaterRouteWait(e, 100) {
			t.Fatal("low HP while drowning should send the resident out and hold water routes")
		}
		now = now.Add(residentDrownComeBack + time.Second)
		if w.residentWaterRouteWait(e, tearSeaFloor) {
			t.Error("the hold should expire")
		}
		// Patience: HP held up by healing, but no drop for too long.
		r.returning = false
		e.char.HP = maxHP
		w.stepResidentWaterBreath(e)
		now = now.Add(residentDrownPatience)
		w.stepResidentWaterBreath(e)
		if !r.returning {
			t.Error("drowning past the patience should also leave")
		}
	})
}

// The training transport straight to the Tear Sea middle is only taken with
// a breathing item in every resident's bag and outside the drowning hold;
// otherwise the native route goes by the old fisher.
func TestResidentWaterTransportNeedsBreathingItem(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 91, 90)
		if e == nil {
			t.Error("failed to place the resident")
			return
		}
		var sea, land trainingTransportStop
		for _, stop := range trainingTransportStops {
			if stop.floor == tearSeaFloor {
				sea = stop
			}
			if stop.floor == 100 && land.floor == 0 {
				land = stop
			}
		}
		if sea.floor == 0 {
			t.Fatal("missing the Tear Sea transport stop")
		}
		e.char.Level = sea.level + 5
		if !w.residentWaterTransportBlocked(e, sea) || w.residentWaterTransportBlocked(e, land) {
			t.Fatal("without a breathing item only the water stop is blocked")
		}
		if _, ok := w.residentTrainingFallbackLanding(e, sea); ok {
			t.Error("the fallback must not pick the water stop without a breathing item")
		}
		w.giveDrops(e, []int{waterBreathHerb}, nil)
		if w.residentWaterTransportBlocked(e, sea) {
			t.Error("a resident carrying 鱼鳃草 may take the water stop")
		}
		e.aiActor.resident.waterComeBack = w.now().Add(time.Minute)
		if !w.residentWaterTransportBlocked(e, sea) {
			t.Error("the drowning hold also blocks the water stop")
		}
	})
}
