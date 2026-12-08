package battle

import "testing"

func TestEquipmentSuitRoundRecovery(t *testing.T) {
	b := New(rnd(41))
	f := player(0)
	f.HP, f.MaxHP, f.MP, f.MaxMP = 45, 100, 39, 40
	f.Ride = &Mount{Name: "mount", HP: 20, MaxHP: 80}
	f.Suit = EquipmentSuit{RoundHP: 50, RoundMP: 15}
	f.imprecate[1] = [2]int{10, 1}
	f.imprecate[2] = [2]int{10, 1}
	b.Add(f)
	b.Add(&Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"})
	events := b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.HP != 100 || f.MP != 40 || f.Ride.HP != 80 {
		t.Fatalf("round recovery: player %d HP and %d MP, mount %d HP", f.HP, f.MP, f.Ride.HP)
	}
	count := 0
	for _, event := range events {
		if event.Kind == Regen && event.Actor == 0 {
			count++
			if event.Damage != 55 || event.MPDamage != 1 || event.RideHP != 80 {
				t.Fatalf("recovery event: %+v", event)
			}
		}
	}
	if count != 1 {
		t.Fatalf("expected one combined recovery, got %+v", events)
	}
}

func TestEquipmentSuitElementsApplyOnlyToPhysicalDamage(t *testing.T) {
	f := player(0)
	f.Attr = [4]int{90, 10, 0, 0}
	f.Suit.Attr = [4]int{30, -30, 0, 0}
	f.reversed = true
	if got := f.physicalAttrs(); got != [4]int{0, 0, 100, 0} {
		t.Errorf("physical battle attributes = %v", got)
	}
	if got, none := magicAttrs(f); got != [4]int{0, 0, 90, 10} || none != 0 {
		t.Errorf("spell attributes = %v, neutral %d", got, none)
	}
}

func TestEquipmentSuitPoisonAndNativeAttackStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   int
		turns  int
	}{
		{StNone, StPoison, 4},
		{StSleep, StSleep, 6},
	} {
		b := New(rnd(41))
		f := player(0)
		f.Level, f.Atk, f.Suit.Poison = 140, 300, 50
		b.Add(f)
		foe := &Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Level: 1}
		b.Add(foe)
		for range 20 {
			b.attackOnce(f, foe, attackOpts{status: tc.status, turns: 5}, false)
			if foe.Status() != StNone {
				break
			}
		}
		if foe.status[tc.want] != tc.turns || foe.Status() != tc.want {
			t.Errorf("native status %d: want status %d for %d ticks, got %v", tc.status, tc.want, tc.turns, foe.status)
		}
	}
}
