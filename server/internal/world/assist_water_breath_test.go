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
		// Already leaving: the hold is not armed again.
		until := r.waterComeBack
		now = now.Add(time.Minute)
		w.stepResidentWaterBreath(e)
		if r.waterComeBack != until {
			t.Error("a resident already returning must not re-arm the hold")
		}
		// No timer: with HP held up, drowning for a long time does not send it out.
		r.returning, r.waterComeBack = false, time.Time{}
		e.char.HP = maxHP
		w.stepResidentWaterBreath(e)
		now = now.Add(2 * time.Hour)
		w.stepResidentWaterBreath(e)
		if r.returning {
			t.Error("only low HP should end a drowning stay")
		}
		// WAST:-1 (a water suit) never drowns: GMSV CHAR_CheckWaterStatus returns at once.
		e.water, e.char.HP = -1, maxHP*10/100
		if w.drowning(e) || w.stepResidentWaterBreath(e) || r.returning {
			t.Error("a WAST:-1 wearer is never drowning")
		}
		before := e.char.HP
		w.tickWater(e)
		if e.char.HP != before {
			t.Error("a WAST:-1 wearer takes no drain")
		}
	})
}

// A party member drowning at low HP sends the leader out, though the leader breathes.
func TestResidentLeaderLeavesForDrowningMember(t *testing.T) {
	w, _, game := setup(t)
	if game.Floors[tearSeaFloor] == nil {
		t.Fatal("missing the Tear Sea floor")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		route := residentNativeRouteByID("jaruga-namida-reef-training")
		x, y := route.Destination.At[0], route.Destination.At[1]
		lead := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], tearSeaFloor, x, y)
		ally := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], tearSeaFloor, x, y+1)
		ally.aiActor.owner = lead
		w.joinPartyMain(ally, lead)
		if !lead.isLeader() {
			t.Fatal("test residents must form a party")
		}
		lead.water = 30
		ally.water = 0
		maxHP, _ := w.maxHPMP(ally)
		ally.char.HP = maxHP
		w.stepResidentWaterBreath(lead)
		if lead.aiActor.resident.returning || lead.aiActor.resident.drownSince.IsZero() {
			t.Fatal("a drowning member with HP to spare keeps the party fighting")
		}
		ally.char.HP = maxHP * 20 / 100
		w.stepResidentWaterBreath(lead)
		if !lead.aiActor.resident.returning || !w.residentWaterRouteWait(lead, tearSeaFloor) {
			t.Error("the leader should take the party out for a drowning member at low HP")
		}
	})
}

// A herb-less resident may take the transport straight into the Tear Sea
// (the fish drop 鱼鳃草); only the hold after a drowning exit stops it.
func TestHerblessResidentReachesTearSeaByTransport(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		npc := w.fishingTrainingTransport()
		if npc == nil {
			t.Fatal("missing the fishing village training transport")
		}
		var sea trainingTransportStop
		for _, stop := range trainingTransportStops {
			if stop.floor == tearSeaFloor {
				sea = stop
			}
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], npc.floor, npc.x+1, npc.y)
		if e == nil {
			t.Fatal("failed to place the resident by the transport")
		}
		e.char.Level, e.char.HP = sea.level+5, -1
		landing, ok := w.trainingTransportLanding(sea)
		if !ok || w.waterBreathSlot(e) >= 0 {
			t.Fatal("expected an available water stop and no grass")
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		e.aiActor.resident.waterComeBack = now.Add(residentDrownComeBack)
		if !w.residentTrainingTransportBlocked(e, landing) || w.residentWaterTransportBlocked(e, trainingTransportStop{floor: npc.floor}) {
			t.Error("drowning hold should apply only to water stops")
		}
		if _, ok := w.residentTrainingFallbackLanding(e, sea); ok {
			t.Error("fallback training cannot bypass the drowning hold")
		}
		if w.stepResidentTrainingTransport(e, npc, landing) || e.floor != npc.floor {
			t.Error("the drowning hold blocks the water stop")
		}
		now = now.Add(residentDrownComeBack)
		if w.residentWaterTransportBlocked(e, landing) {
			t.Fatal("no grass alone must not block the water stop")
		}
		if !w.stepResidentTrainingTransport(e, npc, landing) || e.floor != tearSeaFloor {
			t.Fatalf("expected to land in the Tear Sea, at %d (%d,%d)", e.floor, e.x, e.y)
		}
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP
		if w.stepResidentWaterBreath(e) || e.aiActor.resident.returning {
			t.Error("arriving without grass, the resident stays to fight for a drop")
		}
	})
}
