package world

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// With every pet slot taken, a pet exchange first walks to the pet shop and
// stores the weakest idle pet, then exchanges back at the counter (owner,
// #531 option A). The battle, ride and practice pets stay.
func TestResidentPetExchangeStoresTheWeakestIdlePetFirst(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set original data and fishing area data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "resident.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.DiscardHandler), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, r.circuit.villageFloor, 75, 56)
		e.char.Level, e.char.Gold = 30, 50000
		e.inv = &inventory{}
		r.training.points = 2000
		r.disposition.Risk = 4
		r.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour)}
		e.pets = parsePets("")
		for i := range e.pets.Pets {
			pet := w.residentLevelOnePet(w.residentTemplateEnemy(161), e.char.ID)
			pet.Level = 5 + 3*i
			e.pets.Pets[i] = pet
		}
		e.pets.Battle, e.pets.Ride = 1, 2
		r.practicePet = e.pets.Pets[3]
		battle, ride, practice := e.pets.Pets[1], e.pets.Pets[2], e.pets.Pets[3]
		want := w.residentSpendRoomSlot(e)
		if want < 0 {
			t.Error("an idle pet, pool space and the fee should allow making room")
			return
		}
		if want <= 3 {
			t.Errorf("slot 0 and the battle, ride and practice pets are never stored, got slot %d", want)
			return
		}
		stored := e.pets.Pets[want]
		var box *residentExchangeOffer
		for _, offer := range w.residentPetCatalog().offers {
			if offer.kind == "pet" && offer.box != nil && offer.price <= 300 {
				box = offer
				break
			}
		}
		if box == nil || box.price <= 0 {
			t.Error("missing priced pet box")
			return
		}
		first, gold, points := e.pets.Pets[0], e.char.Gold, r.netPoints()
		wantGold := gold - petPoolCost(e)
		// Keep the same offer and funds, but protect every remaining idle pet.
		roster, standby := e.pets.Pets, e.pets.Standby
		for slot := 4; slot < len(roster); slot++ {
			e.pets.Standby |= 1 << slot
		}
		if why := w.residentSpendBlock(e, box, 2000); why != "宠物栏已满" {
			t.Errorf("protected roster: expected a full pet list, got %q", why)
			return
		}
		if w.commitResidentExchange(e, box, "测试", "规则", "") || r.spendRoom != nil || w.aiActors.spendFunnel.RoomQueued != 0 {
			t.Error("protected pets must not be queued for storage")
			return
		}
		if e.pets.Pets != roster || len(e.pets.Pool) != 0 || e.char.Gold != gold || r.netPoints() != points ||
			len(r.ledger.Entries) != 0 || w.countItem(e, box.box.ID) != 0 {
			t.Error("blocked exchange changed pets, funds, ledger or inventory")
			return
		}
		e.pets.Standby = standby
		if why := w.residentSpendBlock(e, box, 2000); why != "" {
			t.Errorf("a full pet list that can make room should not block the offer: %s", why)
			return
		}
		if !w.commitResidentExchange(e, box, "测试", "规则", "") || r.spendRoom == nil || len(r.ledger.Entries) != 0 {
			t.Error("the exchange should first go to make room")
			return
		}
		if e.char.Gold != gold || r.netPoints() != points {
			t.Error("queueing alone must not charge gold or points")
		}
		sawStorage := false
		for i := 0; i < 400 && r.spendRoom != nil; i++ {
			now = now.Add(time.Second)
			w.stepResidentSpendRoom(e)
			if !sawStorage && len(e.pets.Pool) == 1 {
				sawStorage = true
				if e.char.Gold != wantGold || r.netPoints() != points || len(r.ledger.Entries) != 0 || r.spendRoom == nil {
					t.Errorf("storage should charge only the fee: gold=%d points=%v", e.char.Gold, r.netPoints())
				}
			}
		}
		f := w.aiActors.spendFunnel
		if !sawStorage || f.RoomDropped != 0 || r.spendRoom != nil || len(e.pets.Pool) != 1 || e.pets.Pool[0] != stored || f.RoomQueued != 1 || f.RoomStored != 1 {
			t.Errorf("floor=%d (%d,%d) pool=%d funnel=%+v goal=%q", e.floor, e.x, e.y, len(e.pets.Pool), f, p.goal)
			t.Log(p.history)
			return
		}
		if e.pets.Pets[0] != first || !slices.Contains(e.pets.Pets[:], battle) || !slices.Contains(e.pets.Pets[:], ride) || !slices.Contains(e.pets.Pets[:], practice) {
			t.Error("the first, battle, ride and practice pets must stay")
		}
		if len(r.ledger.Entries) != 1 || r.ledger.Entries[0].Box != box.box.ID || w.countItem(e, box.box.ID) != 1 {
			t.Errorf("the box should be exchanged after making room: %+v", r.ledger.Entries)
			return
		}
		entry := r.ledger.Entries[0]
		wantPoints := points - float64(box.price)
		if e.char.Gold != wantGold || r.netPoints() != wantPoints || entry.Before != points || entry.After != wantPoints || entry.Price != float64(box.price) {
			t.Errorf("exchange gold=%d points=%v entry=%+v, want gold=%d points=%v", e.char.Gold, r.netPoints(), entry, wantGold, wantPoints)
		}
		t.Logf("gold %d -> %d, points %v -> %v", gold, e.char.Gold, points, r.netPoints())
	})
}
