package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionCavalryCostsElevenAndSplitsByRank(t *testing.T) {
	b := New(rnd(4))
	skill := data.ProfessionSkill{ID: 54, Use: 1, MP: 11}
	a := &Fighter{Slot: 0, Player: true, HP: 200, MaxHP: 200}
	d := &Fighter{Slot: 10, Player: true, HP: 200, MaxHP: 200}
	b.Add(a)
	b.Add(d)
	for _, tc := range []struct{ proficiency, rank, pet int }{{100, 0, 60}, {5100, 5, 70}, {10000, 10, 80}} {
		use, ok := ProfessionUse(skill, tc.proficiency)
		if !ok || use.MP != 11 || use.Rank != tc.rank || !b.ValidProfessionTarget(a, d.Slot, use) || b.ValidProfessionTarget(a, a.Slot, use) {
			t.Fatalf("incorrect skill %d parameters at %d: %+v", skill.ID, tc.proficiency, use)
		}
		d.HP = 200
		d.Ride = &Mount{HP: 200, MaxHP: 200}
		e := b.finishProfessionCavalry(a, d, 100, 60+2*use.Rank, Event{Result: Normal})
		if d.HP != 100+tc.pet || d.Ride.HP != 200-tc.pet || e.Damage != 100-tc.pet || e.PetDamage != tc.pet {
			t.Fatalf("incorrect native shares at rank %d: %+v", use.Rank, e)
		}
	}
	d.HP, d.Ride = 200, nil
	e := b.finishProfessionCavalry(a, d, 101, 80, Event{Result: Normal})
	if d.HP != 129 || e.Damage != 101 || e.PetDamage != 0 {
		t.Fatalf("incorrect 70%% no-mount HP and legacy damage display: %+v", e)
	}
}

func TestProfessionCavalryMountFallDoesNotDefeatRider(t *testing.T) {
	b := New(rnd(4))
	a := &Fighter{Slot: 0, Player: true, HP: 200, MaxHP: 200}
	d := &Fighter{Slot: 10, Player: true, HP: 100, MaxHP: 100, Ride: &Mount{HP: 35, MaxHP: 80}}
	e := b.finishProfessionCavalry(a, d, 200, 80, Event{Result: Normal})
	if !e.Fall || d.Ride.HP != 0 || !d.Ride.Fell || d.HP != 60 || e.Dead || e.Fly != 0 {
		t.Fatalf("a broken mount must leave the surviving rider in battle: %+v", e)
	}
	e = b.finishProfessionCavalry(a, d, 200, 80, Event{Result: Normal})
	if !e.Dead || d.HP != 0 || e.Fly != 2 || d.KilledBy != a.Slot {
		t.Fatalf("lethal follow-up did not settle the rider's defeat: %+v", e)
	}
}

func TestProfessionCavalryDamageReactionsDoNotUseTheCavalrySplit(t *testing.T) {
	b := New(rnd(4))
	a := &Fighter{Slot: 0, Player: true, HP: 200, MaxHP: 200, Def: 30, Ride: &Mount{HP: 60, MaxHP: 100, Def: 70}}
	d := &Fighter{Slot: 10, Player: true, HP: 100, MaxHP: 200, Def: 30, Absorb: 1, Vanish: 1,
		Ride: &Mount{HP: 60, MaxHP: 100, Def: 70}}
	e := b.finishProfessionCavalry(a, d, 100, 80, Event{Result: Normal})
	if e.Result != Vanished || d.Vanish != 0 || d.Absorb != 1 || e.HP != 100 || e.RideHP != 60 {
		t.Fatalf("wrong defensive effect priority: %+v", e)
	}
	e = b.finishProfessionCavalry(a, d, 100, 80, Event{Result: Normal})
	if e.Result != Absorbed || e.Damage != 71 || e.PetDamage != 30 || e.HP != 171 || e.RideHP != 90 || d.Absorb != 0 {
		t.Fatalf("absorb must use the defense proportions: %+v", e)
	}
	d.Reflect = 1
	e = b.finishProfessionCavalry(a, d, 100, 80, Event{Result: Normal})
	if e.Result != Reflected || e.Damage != 71 || e.PetDamage != 30 || e.ActorHP != 129 || a.Ride.HP != 30 || d.Reflect != 0 {
		t.Fatalf("reflection must distribute damage to the attacker and their mount: %+v", e)
	}
	d.Reflect, d.professionTrapTurns, d.professionTrapDamage = 1, 2, 30
	a.Weapon = data.ItemBow
	e = b.finishProfessionCavalry(a, d, 25, 80, Event{Result: Normal})
	if e.Result != Normal || e.Damage != 5 || e.PetDamage != 20 || d.Reflect != 1 || d.professionTrapTurns != 2 {
		t.Fatalf("throwing attacks must bypass reflection and traps: %+v", e)
	}
	a.Weapon = 0
	d.Reflect = 0
	e = b.finishProfessionCavalry(a, d, 100, 80, Event{Result: Normal})
	if e.Result != Trapped || e.Damage != 22 || e.PetDamage != 9 || d.professionTrapTurns != 0 {
		t.Fatalf("traps must use their own damage and the defense proportions: %+v", e)
	}
}
