package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestRideLockFall(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "ride lock", 20, 100)
	id := int(c.ID)
	tiger := petByTemp(t, game, 193)
	slot := givePet(t, w, id, tiger, 1)
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 10000 })
	w.PetRide(id, slot)
	client.take()
	w.PetState(id, slot, "lockRide")
	if m, ok := find[*proto.Pets](client.take()); !ok || m.Ride != slot || !m.Pets[0].RideLocked {
		t.Fatal("missing acknowledgement of the locked mount")
	}
	w.Do(func() {
		e := w.players[id]
		w.startBattleWith(e, []*battle.Fighter{enemyFighter(w, tiger, 1, battle.EnemySlot(0))}, nil, nil)
		ft := e.fight
		m := ft.b.F[ft.slot].Ride
		m.HP, m.Fell = 0, true
		w.endBattle(ft.room, 0)
		w.tickConfiguredFieldRecovery()
		if e.pets.Ride != -1 || e.pets.Pets[slot].HP != 1 || !w.battleScreenOpen(e) {
			t.Error("fall must settle before the remount")
		}
	})
	end, ok := find[*proto.BattleEnd](client.take())
	if !ok || end.Seq == 0 {
		t.Fatal("missing final screen")
	}
	w.BattleDone(id, end.Seq)
	w.Do(func() {
		e := w.players[id]
		w.tickConfiguredFieldRecovery()
		w.tickConfiguredFieldRecovery()
		if e.pets.Ride != slot || e.sprite != 101004 || e.pets.Pets[slot].HP != 1 || e.lockedRideSlot() != slot {
			t.Error("expected the same locked mount, without free healing")
		}
	})
	w.PetRide(id, -1)
	w.Do(func() {
		e := w.players[id]
		w.tickConfiguredFieldRecovery()
		if e.pets.Ride != -1 || e.assist.lockedRide != nil {
			t.Error("manual dismount must cancel the lock")
		}
	})
}

func TestRideLockAirplane(t *testing.T) {
	w, db, game := setup(t)
	n := findNPC(t, w, "Airplane", "福尔德～西吉鲁区")
	c, client := besideNPC(t, w, db, "ride flight", n)
	id := int(c.ID)
	slot := givePet(t, w, id, petByTemp(t, game, 193), 1)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold, e.char.Sprite = 100, 10_000, 100000
		e.pets.Pets[slot].VariableAI = 10000
	})
	w.PetState(id, slot, "battle")
	w.PetRide(id, slot)
	w.PetState(id, slot, "lockRide")
	client.take()
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		w.busTalk(e, n)
		w.tickConfiguredFieldRecovery()
		pets, ok := find[*proto.Pets](client.take())
		if !e.isPassenger() || e.pets.Ride != -1 || !ok || !pets.Pets[0].RideLocked {
			t.Error("boarding must keep the lock without riding")
			return
		}
		w.busStart(n)
		route := n.bus.routes[n.bus.cur]
		for range len(route.path) + len(route.points) {
			w.busLoop(n)
		}
		w.tickConfiguredFieldRecovery()
		if !e.isPassenger() || e.pets.Ride != -1 || e.sprite != n.sprite || n.bus.mode != 3 {
			t.Error("must stay dismounted during the flight and landing")
			return
		}
		now = n.bus.at.Truncate(time.Second).Add(busArrived + time.Second)
		w.busLoop(n)
		w.tickConfiguredFieldRecovery()
		if e.party != nil || e.pets.Ride != slot || e.pets.Battle != slot || e.sprite != 101004 {
			t.Error("expected both battle and ride roles after disembarking")
		}
	})
}

func TestRideLockPending(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "ride wait", 20, 100)
	id := int(c.ID)
	tiger := petByTemp(t, game, 193)
	slot := givePet(t, w, id, tiger, 1)
	other := givePet(t, w, id, tiger, 1)
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[slot].VariableAI, e.pets.Pets[other].VariableAI = 10000, 10000
	})
	w.PetRide(id, slot)
	w.PetState(id, other, "lockRide")
	w.Do(func() {
		if w.players[id].assist.lockedRide != nil {
			t.Error("only the current mount may be locked")
		}
	})
	w.PetState(id, slot, "lockRide")
	w.Do(func() {
		e := w.players[id]
		w.interruptRide(e)
		client.take()
		e.trade = &trade{}
		w.tickConfiguredFieldRecovery()
		e.trade = nil
		e.pets.Pets[slot].VariableAI = -10000
		w.tickConfiguredFieldRecovery()
		e.pets.Pets[slot].VariableAI = 10000
		if _, warned := find[*proto.ChatMsg](client.take()); warned || e.pets.Ride != -1 || e.lockedRideSlot() != slot {
			t.Error("wait silently for ordinary ride eligibility")
		}
	})
	w.PetState(id, slot, "unlockRide")
	w.Do(func() {
		e := w.players[id]
		w.tickConfiguredFieldRecovery()
		if e.pets.Ride != -1 || e.assist.lockedRide != nil {
			t.Error("unlocking during the wait must cancel the remount")
		}
	})
	w.PetRide(id, slot)
	w.PetState(id, slot, "lockRide")
	w.Do(func() {
		e := w.players[id]
		w.interruptRide(e)
		copyPet := *e.pets.Pets[slot]
		e.pets.Pets[slot] = &copyPet
		w.tickConfiguredFieldRecovery()
		if e.assist.lockedRide != nil || e.pets.Ride != -1 {
			t.Error("a lookalike in the original slot must never inherit the lock")
		}
	})
}
