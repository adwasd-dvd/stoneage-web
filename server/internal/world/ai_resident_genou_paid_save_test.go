package world

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"sa/server/internal/store"
)

// Pure codec/instance controls; the World tests exercise real payment,
// balance, tickets and the two independent checkout paths.
func TestGenouPaidSnapshotBinding2703(t *testing.T) {
	at := time.Date(2026, 12, 30, 1, 2, 3, 4, time.UTC)
	const life = 500000044
	a, b, c, d := &Pet{HP: 1}, &Pet{HP: 1}, &Pet{HP: 7}, &Pet{HP: 8}
	bag := &petBag{Pets: [PetSlots]*Pet{a, b, c, d}, Battle: 0, Ride: 1}
	ch := store.Character{ID: life, Trans: 1, Items: `[]`, Pets: bag.String(), Gold: 25000}
	strong := residentTrainingLoadout{Health: 1500}
	paid := &genouPaidBuild{life: life, rebirth: 1, at: at, build: strong, serial: 2, order: 2}
	paid.injured[0] = genouPaidPet{order: 1, pet: a, at: at, build: strong}
	paid.unmounted[1] = genouPaidPet{order: 2, pet: b, at: at, build: strong}
	paid.restored[0][2] = genouPaidPair{order: 1, fighter: a, mount: c, at: at, build: strong}
	paid.restored[3][1] = genouPaidPair{order: 2, fighter: d, mount: b, at: at, build: strong}
	paid.fences[0] = genouPaidFence{At: at, Order: 1}
	// An unpaid scene observation must not appear as a checkout entry.
	paid.wounds[0][1] = genouMountWound{fighter: a, mount: b, fighterHP: 1, mountHP: 1, at: at}
	raw := paid.saved(ch, bag, at)
	if len(raw) == 0 {
		t.Fatal("synthetic input did not produce a private paid block")
	}
	newEntity := func(c store.Character) *entity { return &entity{char: c, pets: parsePets(c.Pets)} }
	t.Run("same_time_different_checkout_pairs_never_join", func(t *testing.T) {
		e := newEntity(ch)
		pets := e.pets.Pets
		p := loadGenouPaid(raw, ch, e.pets, at)
		if p == nil || p.injuredPet(e, pets[0], at).order != 1 || p.injuredMount(e, pets[1], at).order != 2 ||
			p.restoredPair(e, pets[0], pets[2], at).order != 1 || p.restoredPair(e, pets[3], pets[1], at).order != 2 ||
			p.restoredPair(e, pets[0], pets[1], at).mount != nil || p.restoredPair(e, a, c, at).mount != nil ||
			!p.beforeLoss(0, 1, at, at) || p.beforeLoss(0, 2, at, at) || p.wounds != ([PetSlots][PetSlots]genouMountWound{}) {
			t.Fatal("paid roles, whole pairs, same-clock defeat fence or final-instance binding drifted")
		}
	})
	t.Run("swap_slots_reencode_and_identical_replacement_never_inherits", func(t *testing.T) {
		fresh := *a // equal serialized data, not the same actual pet
		changed := *bag
		changed.Pets[0] = &fresh
		e := newEntity(ch)
		p := loadGenouPaid(paid.saved(ch, &changed, at), ch, e.pets, at)
		if p == nil || p.injuredPet(e, e.pets.Pets[0], at).pet != nil ||
			p.restoredPair(e, e.pets.Pets[0], e.pets.Pets[2], at).mount != nil ||
			p.restoredPair(e, e.pets.Pets[3], e.pets.Pets[1], at).mount == nil {
			t.Fatal("a bitwise-equal substitute must not receive either paid binding")
		}
		changed = *bag
		changed.Pets[0], changed.Pets[3] = changed.Pets[3], changed.Pets[0]
		ch2 := ch
		ch2.Pets = changed.String()
		e = newEntity(ch2)
		p = loadGenouPaid(paid.saved(ch2, &changed, at), ch2, e.pets, at)
		if p == nil || p.restoredPair(e, e.pets.Pets[3], e.pets.Pets[2], at).order != 1 ||
			p.restoredPair(e, e.pets.Pets[0], e.pets.Pets[2], at).mount != nil {
			t.Fatal("the persisted role must follow the actual carried pet, not its old slot")
		}
	})
	t.Run("mixed_snapshot_wrong_life_holdings_and_bad_reference", func(t *testing.T) {
		for _, change := range []func(*store.Character){
			func(c *store.Character) { c.ID++ }, func(c *store.Character) { c.Trans++ },
			func(c *store.Character) { c.Gold++ }, func(c *store.Character) { c.Items = `null` },
			func(c *store.Character) { c.Pets = (&petBag{}).String() },
		} {
			other := ch
			change(&other)
			if loadGenouPaid(raw, other, parsePets(other.Pets), at) != nil {
				t.Fatal("detached paid record attached to a different life, roster, wallet or tickets")
			}
		}
		var bad genouPaidSave
		if err := json.Unmarshal(raw, &bad); err != nil {
			t.Fatal(err)
		}
		bad.Entries[3].Mount = 2 // valid slot, but not the rider written with this checkout
		changed, err := json.Marshal(bad)
		if err != nil || loadGenouPaid(changed, ch, parsePets(ch.Pets), at) != nil {
			t.Fatal("changed reference must not be accepted under the original binding")
		}
		bad.Entries = []genouSavedCheckout{{Order: 1, At: at, Build: strong, Fighter: 1, Mount: PetSlots + 1}}
		bad.Snapshot = bad.binding(ch) // even a correctly encoded bad reference has no binding
		changed, err = json.Marshal(bad)
		if err != nil || loadGenouPaid(changed, ch, parsePets(ch.Pets), at) != nil {
			t.Fatal("out-of-range reference must not bind")
		}
	})
	t.Run("reload_does_not_renew_and_unpaid_wound_is_not_saved", func(t *testing.T) {
		half := at.Add(residentScriptFailMemory / 2)
		p := loadGenouPaid(raw, ch, parsePets(ch.Pets), half)
		if p == nil || !p.at.Equal(at) {
			t.Fatal("a reload refreshed or lost the original paid time")
		}
		encoded := p.saved(ch, parsePets(ch.Pets), half)
		// With a different set of instantiated pets only the overall paid
		// comparison is provable. For the full record use the same bag below.
		var only genouPaidSave
		if err := json.Unmarshal(encoded, &only); err != nil || len(only.Entries) != 1 || only.Entries[0].Fighter != 0 || only.Entries[0].Mount != 0 {
			t.Fatal("unrelated loaded pointers carried a paid pet comparison, or the overall comparison disappeared")
		}
		fresh := parsePets(ch.Pets)
		p = loadGenouPaid(raw, ch, fresh, half)
		encoded = p.saved(ch, fresh, half)
		deadline := at.Add(residentScriptFailMemory)
		if loadGenouPaid(encoded, ch, parsePets(ch.Pets), deadline.Add(-time.Nanosecond)) == nil ||
			loadGenouPaid(encoded, ch, parsePets(ch.Pets), deadline) != nil ||
			loadGenouPaid(encoded, ch, parsePets(ch.Pets), at.Add(-time.Nanosecond)) != nil {
			t.Fatal("save/load changed the exclusive deadline or accepted future evidence")
		}
		wound := &genouPaidBuild{life: life, rebirth: 1, wounds: paid.wounds}
		if len(wound.saved(ch, bag, at)) != 0 {
			t.Fatal("an unpaid combat observation produced a persistent paid record")
		}
	})
}

// Recreate the old typed JSON writer's field set (this is not a run of the old
// server binary). A field unknown to encoding/json is ignored on read and lost
// on re-encode; no live or migrated save participates.
func TestGenouPaidSnapshotCompatibility2703(t *testing.T) {
	var fields []reflect.StructField
	shape := reflect.TypeFor[aiActorSave]()
	for i := 0; i < shape.NumField(); i++ {
		if f := shape.Field(i); f.Name != "GenouPaid" {
			fields = append(fields, f)
		}
	}
	legacyShape := reflect.StructOf(fields)
	writeLegacy := func(raw []byte) []byte {
		t.Helper()
		p := reflect.New(legacyShape).Interface()
		if err := json.Unmarshal(raw, p); err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	at := time.Date(2026, 12, 30, 1, 2, 3, 4, time.UTC)
	bag := &petBag{Pets: [PetSlots]*Pet{{HP: 1}, {HP: 2}}, Battle: 0, Ride: 1}
	ch := store.Character{ID: 500000044, Pets: bag.String(), Items: `[]`, Gold: 17500}
	build := residentTrainingLoadout{Health: 100}
	paid := &genouPaidBuild{life: ch.ID, at: at, serial: 1, order: 1, build: build}
	legacy := aiActorSave{Character: ch, GenouGuardLosses: map[int]genouGuardLoss{11208: {Life: ch.ID, At: at, Build: build}}}
	oldRaw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	newState := legacy
	newState.GenouPaid = paid.saved(ch, bag, at)
	newRaw, err := json.Marshal(newState)
	if err != nil {
		t.Fatal(err)
	}
	decode := func(raw []byte) aiActorSave {
		t.Helper()
		var x aiActorSave
		if err := json.Unmarshal(raw, &x); err != nil || x.Gold != legacy.Gold || x.Items != legacy.Items || x.Pets != legacy.Pets ||
			x.GenouGuardLosses[11208] != legacy.GenouGuardLosses[11208] {
			t.Fatalf("reader changed legacy wallet/ticket/pet/loss fields: %v", err)
		}
		return x
	}
	t.Run("old_write_new_read_no_guessed_history", func(t *testing.T) {
		state := decode(writeLegacy(oldRaw))
		if len(state.GenouPaid) != 0 || loadGenouPaid(state.GenouPaid, state.Character, bag, at) != nil {
			t.Fatal("old write must not manufacture a paid comparison")
		}
	})
	t.Run("new_write_old_read_preserves_input_bytes", func(t *testing.T) {
		decode(writeLegacy(newRaw)) // inspect old-known values, but do not replace the new bytes
		state := decode(newRaw)
		if loadGenouPaid(state.GenouPaid, state.Character, bag, at) == nil {
			t.Fatal("read-only old decode must not remove the original saved protection")
		}
	})
	t.Run("old_rewrite_loses_protection_negative_control", func(t *testing.T) {
		state := decode(writeLegacy(newRaw))
		if len(state.GenouPaid) != 0 || loadGenouPaid(state.GenouPaid, state.Character, bag, at) != nil {
			t.Fatal("fixture must expose, not hide, the known loss of protection under an old writer")
		}
	})
}
