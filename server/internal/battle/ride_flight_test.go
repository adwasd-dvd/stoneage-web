package battle

import "testing"

func TestMountedSplitRequiresRiderDefeatForFlight(t *testing.T) {
	for _, tc := range []struct {
		name             string
		riderHP, mountHP int
		fall             bool
		fly              int
	}{
		{name: "rider and mount survive", riderHP: 100, mountHP: 5000},
		{name: "mount falls but rider survives", riderHP: 100, mountHP: 1, fall: true},
		{name: "rider is defeated", riderHP: 1, mountHP: 5000, fly: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(17))
			enemy := &Fighter{Slot: SideOffset, Level: 60, HP: 1200, MaxHP: 1200, Atk: 600, Quick: 1, Weapon: -1}
			rider := &Fighter{Slot: 0, Player: true, Level: 60, HP: tc.riderHP, MaxHP: 100, Def: 150, Quick: 1, Weapon: -1,
				Ride: &Mount{HP: tc.mountHP, MaxHP: 5000, Def: 2}}
			b.Add(enemy)
			b.Add(rider)
			rider.ultimate = 11
			// Damage before the mounted split must cross the strike threshold.
			hit, _ := b.attackOnce(enemy, rider, attackOpts{}, false)
			full := hit.Damage + hit.PetDamage - 1
			if full < 140 || hit.Damage <= 0 || hit.Damage >= 20 {
				t.Fatalf("fixture must deliver a strong attack with low rider damage: %+v", hit)
			}
			if hit.Fly != tc.fly || hit.Fall != tc.fall || rider.Flown != (tc.fly != 0) ||
				hit.Dead != (tc.fly != 0) || rider.HP != max(0, tc.riderHP-hit.Damage) || rider.ultimate != 0 {
				t.Fatalf("mounted damage must resolve before flight: riderHP=%d hit=%+v", rider.HP, hit)
			}
		})
	}
}
