package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// TestSamePetRidesAndFightsAndSettlesBothShares locks a deliberate server
// feature (owner decision 2026-12-10, #623). Do not "fix" it.
//
// In the original a player can mount the pet that is already out to fight
// (FAMILY_RidePet's check against the battle pet is disabled), so one pet is
// both the ride pet and the battle pet. BATTLE_AddExp then adds two shares to
// that pet's one pending total: its own as a fighter, and 60% of the mount's
// level-scaled award for carrying its owner. BATTLE_GetExpGold settles the
// total once, as one result row. Players used this to train a pet faster and
// the owner keeps it as a way to play.
func TestSamePetRidesAndFightsAndSettlesBothShares(t *testing.T) {
	for _, tc := range []struct {
		name    string
		shared  bool
		wantExp int
	}{
		// Both enemies count for everyone standing: 2 × 100 as the fighter
		// plus 2 × 60 as the mount.
		{name: "shared", shared: true, wantExp: 320},
		// The owner's kill pays the mount 60; the pet's own kill pays it 100.
		{name: "last hit", wantExp: 160},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			tiger := petByTemp(t, g, 193)
			c, client := petOwner(t, w, db, "ridefight", 25, 100)
			id := int(c.ID)
			slot := givePet(t, w, id, tiger, 20)
			w.Do(func() {
				w.Rules.ShareExp = tc.shared
				w.players[id].pets.Pets[slot].VariableAI = 10000
			})
			// The ordinary requests, in the original order: fight, then ride.
			w.PetState(id, slot, "battle")
			client.take()
			w.PetRide(id, slot)
			pets, _ := find[*proto.Pets](client.take())
			if pets == nil || pets.Battle != slot || pets.Ride != slot {
				t.Fatalf("the battle pet should also be the ride pet: %+v", pets)
			}
			first, second := battle.EnemySlot(0), battle.EnemySlot(1)
			w.Do(func() {
				e := w.players[id]
				foes := []*battle.Fighter{
					{Slot: first, Name: "first foe", HP: 1, MaxHP: 1, Exp: 100, Level: 20, Tactics: "gu:1"},
					{Slot: second, Name: "second foe", HP: 1, MaxHP: 1, Exp: 100, Level: 20, Tactics: "gu:1"},
				}
				w.startBattleWith(e, foes, nil, nil)
				ft := e.fight
				if ft == nil || ft.pet != slot || ft.b.F[ft.slot].Ride == nil || ft.b.F[ft.slot+5] == nil {
					t.Error("the pet should enter both as the mount and as a fighter")
					return
				}
				for _, f := range []*battle.Fighter{ft.b.F[ft.slot], ft.b.F[ft.slot+5]} {
					f.FixAtk, f.FixQuick = 2000, 2000
				}
			})
			if t.Failed() {
				return
			}
			w.BattleCommand(id, "attack", first, -1)
			w.BattlePetCommand(id, 0, second)
			end, ok := find[*proto.BattleEnd](client.take())
			if !ok || end.Result != "win" {
				t.Fatalf("expected victory: %+v", end)
			}
			if len(end.Pets) != 1 || end.Pets[0].Slot != slot || end.Pets[0].Exp != tc.wantExp {
				t.Fatalf("the pet should settle both shares once, %d in one row: %+v", tc.wantExp, end.Pets)
			}
			w.Leave(id, client)
			if !w.Flush(3 * time.Second) {
				t.Fatal("save did not finish")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			bag := parsePets(saved.Pets)
			if p := bag.Pets[slot]; bag.Battle != slot || bag.Ride != slot || p == nil || p.Exp != tc.wantExp {
				t.Fatalf("the pet should keep both roles and the experience: battle=%d ride=%d pet=%+v", bag.Battle, bag.Ride, p)
			}
		})
	}
}

// The pet has one HP in the original, so what it loses as the mount and what
// it loses as a fighter both come off the same number (#623).
func TestSamePetRidesAndFightsLosesHPFromBothRoles(t *testing.T) {
	w, db, g := setup(t)
	tiger := petByTemp(t, g, 193)
	c, _ := petOwner(t, w, db, "ridefighthp", 25, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, tiger, 20)
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 10000 })
	w.PetState(id, slot, "battle")
	w.PetRide(id, slot)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[slot]
		before := p.HP
		if before < 30 {
			t.Skipf("fixture pet has only %d HP", before)
		}
		w.startBattleWith(e, []*battle.Fighter{enemyFighter(w, tiger, 1, battle.EnemySlot(0))}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet != slot || ft.b.F[ft.slot].Ride == nil || ft.b.F[ft.slot].Ride.Fighter != ft.b.F[ft.slot+5] {
			t.Fatal("the pet should enter as the mount and as a fighter with one HP")
		}
		ft.b.F[ft.slot].Ride.HP -= 10
		ft.b.F[ft.slot+5].HP -= 7
		w.abandonBattle(e)
		if p.HP != before-17 {
			t.Fatalf("HP %d → %d, want both losses (17) taken off", before, p.HP)
		}
	})
}

// A pet that rides and fights and goes down gets no experience at
// settlement, whichever role took the damage: the original settles one
// pending total per pet and skips a pet that is down. Brought down by its
// share as the mount, its owner is on foot afterwards; struck down as a
// fighter with its owner never hit again, the owner is still mounted.
func TestSamePetRidesAndFightsDownedGetsNoExperience(t *testing.T) {
	for _, tc := range []struct {
		name     string
		asMount  bool
		wantRide bool
	}{
		{name: "downed by its share as the mount", asMount: true},
		{name: "struck down as the fighter", wantRide: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			tiger := petByTemp(t, g, 193)
			c, client := petOwner(t, w, db, "ridefightdown", 25, 100)
			id := int(c.ID)
			slot := givePet(t, w, id, tiger, 20)
			w.Do(func() {
				w.Rules.ShareExp = true
				w.players[id].pets.Pets[slot].VariableAI = 10000
			})
			w.PetState(id, slot, "battle")
			w.PetRide(id, slot)
			client.take()
			first, second := battle.EnemySlot(0), battle.EnemySlot(1)
			w.Do(func() {
				e := w.players[id]
				foes := []*battle.Fighter{
					{Slot: first, Name: "first foe", HP: 1, MaxHP: 1, Exp: 100, Level: 20, Tactics: "gu:1"},
					{Slot: second, Name: "second foe", HP: 1, MaxHP: 1, Exp: 100, Level: 20, Tactics: "gu:1"},
				}
				w.startBattleWith(e, foes, nil, nil)
				ft := e.fight
				if ft == nil || ft.pet != slot || ft.b.F[ft.slot].Ride == nil {
					t.Error("the pet should enter both as the mount and as a fighter")
					return
				}
				owner := ft.b.F[ft.slot]
				owner.FixAtk, owner.FixQuick = 2000, 2000
			})
			if t.Failed() {
				return
			}
			// The first enemy falls while the pet still stands in both roles.
			w.BattleCommand(id, "attack", first, -1)
			w.BattlePetCommand(id, -1, -1)
			w.Do(func() {
				ft := w.players[id].fight
				if ft == nil || ft.b.F[first].HP > 0 {
					t.Error("the first enemy should fall")
					return
				}
				owner, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
				if tc.asMount {
					owner.Ride.HP, owner.Ride.Fell = 0, true
				} else {
					pet.HP = 0
				}
				owner.Ride.Sync()
			})
			if t.Failed() {
				return
			}
			client.take()
			w.BattleCommand(id, "attack", second, -1)
			msgs := client.take()
			for _, m := range msgs {
				if turn, ok := m.(*proto.BattleTurn); ok {
					for _, ev := range turn.Events {
						if ev.Actor == 5 && ev.Kind == string(battle.Attack) {
							t.Fatalf("the downed pet acted: %+v", ev)
						}
					}
				}
			}
			end, ok := find[*proto.BattleEnd](msgs)
			if !ok || end.Result != "win" || end.Exp <= 0 {
				t.Fatalf("the owner should win and be paid: %+v", end)
			}
			if len(end.Pets) != 0 {
				t.Fatalf("a downed pet gets no experience in either role: %+v", end.Pets)
			}
			w.Do(func() {
				e := w.players[id]
				p := e.pets.Pets[slot]
				if p.Exp != 0 || p.HP != 1 || (e.pets.Ride == slot) != tc.wantRide || e.pets.Battle != slot {
					t.Fatalf("exp=%d hp=%d ride=%d battle=%d", p.Exp, p.HP, e.pets.Ride, e.pets.Battle)
				}
			})
		})
	}
}

// The original closes the other order: lssproto_KS refuses the ride pet as
// the battle pet, and lssproto_SPET skips it for standby.
func TestRidePetCannotBePickedToFightOrStandBy(t *testing.T) {
	w, db, g := setup(t)
	tiger := petByTemp(t, g, 193)
	c, client := petOwner(t, w, db, "rideonly", 25, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, tiger, 20)
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 10000 })
	w.PetRide(id, slot)
	w.PetState(id, slot, "battle")
	w.PetState(id, slot, "standby")
	w.Do(func() {
		if b := w.players[id].pets; b.Ride != slot || b.Battle == slot || b.Standby != 0 {
			t.Fatalf("the ride pet must stay a mount only: ride=%d battle=%d standby=%b", b.Ride, b.Battle, b.Standby)
		}
	})
	client.take()
	w.PetState(id, slot, "rest") // the pet window's state button on the mount: get off
	w.Do(func() {
		if b := w.players[id].pets; b.Ride != -1 {
			t.Fatalf("resting the mount should dismount: ride=%d", b.Ride)
		}
	})
}
