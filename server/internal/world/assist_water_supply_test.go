package world

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentTearSeaRouteCollectsNativeHerbForParty(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set live and reference game data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := game.RestoreTearSeaFisher(pack); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for _, npc := range game.NPCs[200] {
		if npc.IsTearSeaFisher() {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly one original fisher after two loads, got %d", count)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "world.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	w.Rules.EncounterRate = 0
	if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	lead := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 200, 101, 1020)
	ally := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 200, 100, 1019)
	ally.aiActor.owner = lead
	w.joinPartyMain(ally, lead)
	lead.aiActor.resident.residentTeamUntil = w.now().Add(residentStepGap)
	if !residentOwnTeam(lead) {
		t.Fatal("test residents must form their own party")
	}
	route := residentNativeRouteByID("jaruga-namida-training")
	destination := residentTrainingDestination{script: route, floor: route.Destination.Floor}
	step, index, found := w.residentNativeRouteStep(lead, destination)
	if !found || step.Action != activities.RouteCollect {
		t.Fatalf("joining at the shore must still collect before diving: found=%t step=%+v", found, step)
	}
	lead.aiActor.resident.nativeRouteID, lead.aiActor.resident.nativeRouteStep = route.ID, index
	lead.char.Level, ally.char.Level = 30, 30
	lead.char.Gold, ally.char.Gold = 310, 420
	now := w.now()
	w.now = func() time.Time { return now }
	for attempts := 0; attempts < 10 && lead.aiActor.resident.nativeRouteStep == index; attempts++ {
		now = now.Add(time.Second)
		lead.stepTokens = 2
		w.collectResidentRouteHerb(lead, route.Title, step)
	}
	if lead.char.Gold != 310 || ally.char.Gold != 420 || w.countItem(lead, waterBreathHerb) != 1 ||
		w.countItem(ally, waterBreathHerb) != 1 || lead.aiActor.resident.nativeRouteStep != index+1 {
		t.Fatalf("expected one free herb per resident and a completed step, lead=%d ally=%d step=%d",
			w.countItem(lead, waterBreathHerb), w.countItem(ally, waterBreathHerb), lead.aiActor.resident.nativeRouteStep)
	}
	// This is the real map warp, walked through normal movement, together.
	entrance := nativeRouteWaypoint(route.Steps[index+1])
	for attempts := 0; attempts < 12 && lead.floor == 200; attempts++ {
		now = now.Add(time.Second)
		lead.stepTokens = 2
		w.walkAIResident(lead, entrance)
	}
	if lead.floor != 817 || ally.floor != 817 || lead.water != 60 || ally.water != 60 ||
		w.countItem(lead, waterBreathHerb) != 0 || w.countItem(ally, waterBreathHerb) != 0 {
		t.Fatalf("both should use their supply on the original entrance: lead=%d/%d ally=%d/%d",
			lead.floor, lead.water, ally.floor, ally.water)
	}
	pilot := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+2], 200, 100, 1019)
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		pilot.inv[slot] = w.newItem(game.Items[1568]) // not a breathing item
	}
	w.collectResidentRouteHerb(pilot, route.Title, step)
	if !pilot.aiActor.resident.returning || w.countItem(pilot, waterBreathHerb) != 0 {
		t.Fatal("a resident with no bag space must retreat without a minted herb")
	}
	pilot.inv[data.EquipSlots] = nil
	pilot.aiActor.resident.returning = false
	delete(w.floors[step.Floor], w.routeHerbFisher(step).id)
	w.collectResidentRouteHerb(pilot, route.Title, step)
	if !pilot.aiActor.resident.returning || w.countItem(pilot, waterBreathHerb) != 0 {
		t.Fatal("a missing fisher must retreat without a minted herb")
	}
}
