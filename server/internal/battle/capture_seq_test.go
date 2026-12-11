package battle

import "testing"

// BATTLE_Capture: one "BT" entry per attempt with the attacker, the target and
// the result. A caught enemy leaves the field at once (BATTLE_Exit), so nobody
// acts on it or with it later in the same round, and catching the last enemy
// ends the battle for the capturing side.
func TestCaptureEventSequence(t *testing.T) {
	caught := 0
	for seed := uint64(1); seed < 40; seed++ {
		b := New(rnd(seed))
		p := player(0)
		p.Charm, p.Level, p.Luck = 100, 30, 5
		b.Add(p)
		b.Add(pet(5, 100))
		e := foe(15)
		e.Seed = &PetSeed{Capture: true, Get: 50}
		b.Add(e)
		ev := b.Resolve(map[int]Command{0: {Kind: Capture, Target: 15}, 5: {Kind: Attack, Target: 15}})
		at := -1
		for i, x := range ev {
			if x.Kind == Capture {
				if at >= 0 || x.Actor != 0 || x.Target != 15 {
					t.Fatalf("seed %d: one capture entry from the capturer to its target: %+v", seed, ev)
				}
				at = i
			}
		}
		if at < 0 {
			continue // the pet knocked it out first
		}
		if !ev[at].OK {
			if e.Captured || !e.Alive() && e.HP > 0 {
				t.Fatalf("seed %d: a failed capture leaves the enemy in the fight", seed)
			}
			continue
		}
		caught++
		if !e.Captured || e.Alive() {
			t.Fatalf("seed %d: the caught enemy leaves the field", seed)
		}
		for _, x := range ev[at+1:] {
			if x.Actor == 15 || x.Target == 15 {
				t.Fatalf("seed %d: nothing happens to the caught enemy after the capture: %+v", seed, x)
			}
		}
		if over, side := b.Over(); !over || side != 0 {
			t.Fatalf("seed %d: catching the last enemy ends the battle for the capturer: %v %d", seed, over, side)
		}
	}
	if caught == 0 {
		t.Fatal("no capture succeeded")
	}
}
