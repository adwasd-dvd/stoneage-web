package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

// The pet window shows enemy ID 1381, not template 1381. The mount
// still requires the mechanical dinosaur licence after rebirth.
func TestRideRebornPet(t *testing.T) {
	w, db, g := setup(t)
	enemy := g.Battle.Enemies[1381]
	if enemy == nil || enemy.TempNo != 304 {
		t.Fatal("missing 1381 ride fixture")
	}
	owner, client := petOwner(t, w, db, "reborn rider", 20, 100)
	id := int(owner.ID)
	slot := givePet(t, w, id, enemy, 15)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[slot]
		p.Trans = 0
		p.VariableAI = 10000
		e.pets.Licence[0] |= 1
		if !w.requestPetRide(e, slot) || e.sprite != 101305 {
			t.Errorf("before rebirth: %q", w.rideInfo(e, p))
			return
		}
		w.requestPetRide(e, -1)
		w.petReborn(e, p, g.Battle.Temps[p.TempNo], p.Alloc)
		if p.Trans != 1 || p.Level != 1 {
			t.Error("rebirth fixture did not reset level")
			return
		}
		if !w.requestPetRide(e, slot) {
			t.Errorf("after rebirth: %q", w.rideInfo(e, p))
		}
		w.requestPetRide(e, -1)
		p.Level = 15
		p.HP = w.petMaxHP(p)
		client.take()
		w.sendPets(e)
	})
	msg, ok := find[*proto.Pets](client.take())
	if !ok || len(msg.Pets) != 1 || !msg.Pets[0].Rideable || msg.Pets[0].RideInfo != "ok" {
		t.Error("one-turn pet window must show the licensed mount as ready")
	}
	w.PetRide(id, slot)
	w.PetState(id, slot, "lockRide")
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[slot]
		if e.pets.Ride != slot || e.lockedRideSlot() != slot {
			t.Error("manual ride or lock failed")
		}
		w.interruptRide(e)
		w.resumeLockedRide(e)
		if e.pets.Ride != slot || e.sprite != 101305 {
			t.Error("locked ride did not resume")
		}
		w.requestPetRide(e, -1)
		p.Trans = 6 // synthetic above the former RIDETRANS ceiling
		if !w.requestPetRide(e, slot) {
			t.Error("arbitrary rebirth count blocked riding")
		}
		w.requestPetRide(e, -1)
		deny := func(reason string) {
			t.Helper()
			if info := w.rideInfo(e, p); !strings.Contains(info, reason) || w.requestPetRide(e, slot) || e.pets.Ride != -1 {
				t.Errorf("expected %s refusal, got %q", reason, info)
			}
		}
		e.pets.Licence[0] &^= 1
		deny("骑乘书")
		e.pets.Licence[0] |= 1
		e.pets.LearnRide = 14
		deny("课程")
		e.pets.LearnRide = 100
		e.char.Level = 4
		deny("最多比你高")
		e.char.Level = 20
		p.VariableAI = -10000
		deny("忠诚度")
	})
}
