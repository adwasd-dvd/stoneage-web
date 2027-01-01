package world

import (
	"encoding/json"
	"io"
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// Exercise full ledger observation cycles and real pet-slot operations on a
// tiny world; no model, NPC scripts, external map data, or live save is needed.
func TestResidentWorkLedgerPetKindWindfall615(t *testing.T) {
	fixture := func(t *testing.T) (*World, *entity, func() *residentWorkLedger) {
		t.Helper()
		now := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)
		w := &World{
			game:  &data.Game{Battle: &data.BattleData{}, Ride: &data.Ride{}, Floors: map[int]*data.Floor{1: {ID: 1, W: 1, H: 1, Tiles: []uint16{1}, Objs: []uint16{0}}}, Tiles: data.TileSet{1: {Walkable: 1}}},
			Rules: DefaultRules(), fam: &Families{}, aiActors: &aiActorRoster{},
			floors: map[int]map[int]*entity{}, players: map[int]*entity{},
			saves: make(chan func(), 16), now: func() time.Time { return now },
			rnd: rand.New(rand.NewPCG(1, 1)), log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		bag := &petBag{Battle: -1, Ride: -1, Pets: [PetSlots]*Pet{
			{TempNo: 3, Name: "A", Level: 1, Owner: 42},
			{TempNo: 20, Name: "B", Level: 1, Owner: 42},
		}}
		ledger := &residentWorkLedger{
			Life: 42, Reviewed: now, Tidied: now,
			Wishes: []residentWish{{ID: "collector", Weight: 40}, {ID: "wealth", Weight: 35}, {ID: "rebirth", Weight: 25}},
		}
		p := &aiActorProfile{key: "test-pet-kind-615", char: store.Character{ID: 42, Level: 20, HP: 100, Gold: 10000, Pets: bag.String()},
			resident: &aiResident{workLedger: ledger}}
		e := w.placeAIActor(p, 1, 0, 0)
		if e == nil || residentLedgerPetKinds(e) != 2 {
			t.Fatal("fixture did not enter with two kinds")
		}
		observe := func() *residentWorkLedger {
			now = now.Add(time.Second)
			w.observeResidentWorkLedger(p.entity)
			return p.resident.workLedger
		}
		observe()
		return w, e, observe
	}
	weight := func(t *testing.T, l *residentWorkLedger, phase string, want int) {
		t.Helper()
		if got := l.wishWeight("collector"); got != want {
			t.Errorf("%s: collector weight %d, want %d", phase, got, want)
		}
	}
	drop := func(t *testing.T, w *World, e *entity, slot int) *entity {
		t.Helper()
		pet := e.pets.Pets[slot]
		w.dropPet(e, slot)
		for _, o := range w.floors[e.floor] {
			if o.ground != nil && o.ground.pet == pet && e.pets.Pets[slot] == nil {
				return o
			}
		}
		t.Fatal("real pet drop did not remove the pet from its slot")
		return nil
	}
	pick := func(t *testing.T, w *World, e, o *entity, wantKinds int) {
		t.Helper()
		if !w.pickOne(e, o) || w.floors[e.floor][o.id] != nil || residentLedgerPetKinds(e) != wantKinds {
			t.Fatal("real pet pickup did not restore expected kinds")
		}
	}
	t.Run("five_drop_pick_cycles", func(t *testing.T) {
		w, e, observe := fixture(t)
		for i := 1; i <= 5; i++ {
			o := drop(t, w, e, 1)
			if residentLedgerPetKinds(e) != 1 {
				t.Fatal("expected one kind after drop")
			}
			observe()
			pick(t, w, e, o, 2)
			l := observe()
			t.Logf("cycle %d, collector=%d", i, l.wishWeight("collector"))
			weight(t, l, "recovered old kind", 40)
		}
		if e.char.Gold != 10000 || e.pets.freeCount() != PetSlots-2 {
			t.Fatal("drop/pick cycles changed balance or pet slots")
		}
	})
	t.Run("steady_same_kind_store_and_genuine_growth", func(t *testing.T) {
		w, e, observe := fixture(t)
		weight(t, observe(), "steady", 40)
		if w.addPet(e, &Pet{TempNo: 20, Name: "another B", Level: 1, Owner: e.char.ID}) != 2 {
			t.Fatal("fixture could not add a same-kind pet")
		}
		weight(t, observe(), "same kind", 40)
		n := &entity{name: "clerk", npc: &data.NPC{}}
		w.petPool(e, n, 1)
		if len(e.pets.Pool) != 1 || e.char.Gold != 10000-petPoolCost(e) {
			t.Fatal("storage did not move the pet and charge once")
		}
		weight(t, observe(), "storage", 40)
		w.petDraw(e, n, 0)
		if len(e.pets.Pool) != 0 || e.char.Gold != 10000-petPoolCost(e) {
			t.Fatal("withdrawal did not return the pet at the existing fee")
		}
		weight(t, observe(), "withdrawal", 40)
		if w.addPet(e, &Pet{TempNo: 74, Name: "C", Level: 1, Owner: e.char.ID}) != 3 {
			t.Fatal("fixture could not add the third kind")
		}
		weight(t, observe(), "third new kind", 42)
		weight(t, observe(), "no later change", 42)
	})
	t.Run("new_kind_below_old_peak", func(t *testing.T) {
		w, e, observe := fixture(t)
		old := drop(t, w, e, 1)
		observe()
		if w.addPet(e, &Pet{TempNo: 74, Name: "C", Level: 1, Owner: e.char.ID}) != 1 {
			t.Fatal("fixture could not add a genuinely new kind")
		}
		weight(t, observe(), "genuine novelty despite previous peak", 42)
		pick(t, w, e, old, 3)
		weight(t, observe(), "restored old kind even above previous peak", 42)
	})
	t.Run("same_count_replacement_is_not_growth", func(t *testing.T) {
		w, e, observe := fixture(t)
		old := drop(t, w, e, 1)
		if w.addPet(e, &Pet{TempNo: 74, Name: "C", Level: 1, Owner: e.char.ID}) != 1 {
			t.Fatal("fixture could not install replacement")
		}
		weight(t, observe(), "same-count replacement", 40)
		pick(t, w, e, old, 3)
		weight(t, observe(), "old kind after replacement", 40)
	})
	t.Run("main_pet_wish_and_training", func(t *testing.T) {
		w, e, observe := fixture(t)
		l := e.aiActor.resident.workLedger
		l.Wishes[0].ID = "main_pet"
		before, _ := residentWishTemplateByID("main_pet").progress(w, e)
		e.pets.Pets[0].Level++
		after, _ := residentWishTemplateByID("main_pet").progress(w, e)
		if after <= before || observe().wishWeight("main_pet") != 40 {
			t.Fatal("training must move progress, not trigger a pet-kind windfall")
		}
		if w.addPet(e, &Pet{TempNo: 74, Name: "C", Level: 1, Owner: e.char.ID}) != 2 || observe().wishWeight("main_pet") != 42 {
			t.Fatal("genuine growth did not nudge the main-pet wish")
		}
	})
	t.Run("same_profile_reentry", func(t *testing.T) {
		w, e, observe := fixture(t)
		p := e.aiActor
		o := drop(t, w, e, 1)
		observe()
		w.removeAIActor(p)
		e = w.placeAIActor(p, 1, 0, 0)
		if e == nil || residentLedgerPetKinds(e) != 1 {
			t.Fatal("profile did not re-enter while the old kind was absent")
		}
		observe()
		pick(t, w, e, o, 2)
		weight(t, observe(), "old kind after same-profile re-entry", 40)
	})
	t.Run("serialized_reload_and_new_life_baseline", func(t *testing.T) {
		w, e, observe := fixture(t)
		p := e.aiActor
		raw, err := json.Marshal(w.aiActorSnapshot(e, e.char))
		if err != nil {
			t.Fatal(err)
		}
		var save aiActorSave
		if err := json.Unmarshal(raw, &save); err != nil || save.WorkLedger == nil {
			t.Fatalf("could not reload old-format ledger: %v", err)
		}
		p.resident.workLedger = save.WorkLedger
		weight(t, observe(), "first read of saved roster", 40)
		// The successor gets a new ledger, not the previous life's baseline.
		next, _ := w.reincarnateResidentWorkLedger(e, p.resident.disposition, p.key, e.char.ID+1)
		if next == nil || next == save.WorkLedger || next.Life != e.char.ID+1 {
			t.Fatal("missing successor ledger")
		}
		p.resident.workLedger = next
		e.char.ID = next.Life
		w.removePet(e, 1) // successor starts with its own inventory
		next.Wishes = []residentWish{{ID: "collector", Weight: 40}, {ID: "wealth", Weight: 35}, {ID: "rebirth", Weight: 25}}
		next.Reviewed, next.Tidied = w.now(), w.now()
		weight(t, observe(), "first observation of new life", 40)
		if w.addPet(e, &Pet{TempNo: 20, Name: "B", Level: 1, Owner: e.char.ID}) != 1 {
			t.Fatal("successor could not acquire the kind held in a prior life")
		}
		weight(t, observe(), "new kind for this life", 42)
	})
}
