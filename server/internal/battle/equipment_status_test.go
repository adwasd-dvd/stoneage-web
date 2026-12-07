package battle

import "testing"

func TestEquipmentStatusProtection(t *testing.T) {
	for _, tc := range []struct {
		status int
		equip  EquippedMagic
	}{
		{StWeaken, EquippedMagic{Weakness: 30}},
		{StBarrier, EquippedMagic{Barrier: 30}},
		{StNocast, EquippedMagic{Silence: 30}},
	} {
		a, d := player(0), player(10)
		a.Luck, a.Level, d.Level = 0, 100, 1
		d.Base = [4]float64{0, 100, 100, 100}
		var without, with, unrelated, expected int
		for seed := uint64(1); seed <= 100; seed++ {
			roll := New(rnd(seed)).randi(1, 100)
			if roll < 25 {
				expected++
			}
			for _, check := range []struct {
				equip EquippedMagic
				st    int
				hits  *int
			}{
				{EquippedMagic{}, tc.status, &without},
				{tc.equip, tc.status, &with},
				{tc.equip, StPoison, &unrelated},
			} {
				b := New(rnd(seed))
				b.PvP = true
				d.EquippedMagic = check.equip
				if b.statusChance(a, d, check.st, 55, 30, 1) {
					(*check.hits)++
				}
			}
		}
		if with != expected || without != unrelated || with >= without {
			t.Errorf("status %d should have a 25 threshold in PvP, got %d hits (want %d), control %d, poison %d",
				tc.status, with, expected, without, unrelated)
		}
	}
}

func TestSignedEquipmentStatusResistance(t *testing.T) {
	for _, tc := range []struct {
		status    int
		resist    int
		threshold int
	}{
		{StPoison, 12, 37},
		{StPoison, -12, 61},
		{StParalysis, 12, 8},
		{StParalysis, -12, 32},
		{StParalysis, 30, 0},
		{StSleep, -100, 80},
		{StStone, 30, 19},
		{StDrunk, 0, 49},
		{StConfusion, 5, 44},
	} {
		for seed := uint64(1); seed <= 100; seed++ {
			b := New(rnd(seed))
			b.PvP = true
			a, d := player(0), player(10)
			a.Luck, a.Level, d.Level = 3, 80, 15
			// 16.0% Vital gives a 6.4 point penalty. The reference truncates
			// 53 + 3 - 6.4 to 49 before comparing the integer roll.
			d.Base = [4]float64{16, 28, 28, 28}
			d.Resist[tc.status] = tc.resist
			roll := New(rnd(seed)).randi(1, 100)
			if got := b.statusChance(a, d, tc.status, 53, 30, 1); got != (roll < tc.threshold) {
				t.Fatalf("status %d resistance %d roll %d: got %v, threshold %d", tc.status, tc.resist, roll, got, tc.threshold)
			}
		}
	}
}

func TestEquipmentDismountProtection(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts attackOpts
	}{
		{"fall ground", attackOpts{fallRide: true}},
		{"explode", attackOpts{explode: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var unprotectedFalls, protectedFalls int
			for seed := uint64(1); seed <= 30; seed++ {
				for _, protection := range []int{0, 50} {
					b := New(rnd(seed))
					b.PvP = true
					a, d := player(0), player(10)
					a.Atk, a.Quick = 100, 300
					d.HP, d.MaxHP = 9999, 9999
					d.Ride = &Mount{HP: 9999, MaxHP: 9999}
					d.EquippedMagic.Dismount = protection
					b.Add(a)
					b.Add(d)
					event, _ := b.attackOnce(a, d, tc.opts, false)
					if event.Fall != d.Ride.Fell {
						t.Fatal("dismount event and mount state disagree")
					}
					if event.Fall {
						if protection == 0 {
							unprotectedFalls++
						} else {
							protectedFalls++
						}
					}
				}
			}
			if unprotectedFalls == 0 || protectedFalls != 0 {
				t.Fatalf("got %d unprotected and %d protected falls", unprotectedFalls, protectedFalls)
			}
		})
	}
}
