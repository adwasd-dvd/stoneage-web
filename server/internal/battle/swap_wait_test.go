package battle

import "testing"

// The pet owns a turn boundary only if still present when its slot is
// reached. An earlier swap must not give that boundary to the replacement.
func TestSwapWaitTurn(t *testing.T) {
	for _, fast := range []bool{false, true} {
		for _, loyalty := range []int{0, 100} {
			for _, kind := range []Kind{Attack, Guard, Charge} {
				for seed := uint64(0); seed < 16; seed++ {
					b := New(rnd(seed))
					owner, other := player(0), player(10)
					out, in := pet(5, loyalty), pet(5, 100)
					if fast {
						out.Quick = 10000
					} else {
						owner.Quick = 10000
					}
					b.Add(owner)
					b.Add(out)
					b.Add(other)
					out.status[StPoison] = 4
					if kind == Charge {
						out.charge = 1
					}
					events := b.Resolve(map[int]Command{
						0:  {Kind: PetSwap, Swap: in},
						5:  {Kind: kind, Target: 10},
						10: {Kind: Guard},
					})
					for _, ev := range events {
						if ev.Actor == 5 && ev.Kind != Poison {
							t.Fatalf("unexpected pet action %+v", ev)
						}
					}
					if b.F[5] != in || len(b.Recalled) != 1 || b.Recalled[0] != out || out.guard || out.Escaped ||
						owner.HP != owner.MaxHP || other.HP != other.MaxHP || in.HP != in.MaxHP {
						t.Fatalf("unsafe swap fast=%v loyalty=%d cmd=%s seed=%d", fast, loyalty, kind, seed)
					}
					want := 4
					if fast {
						want--
					}
					if out.status[StPoison] != want {
						t.Fatalf("outgoing status fast=%v got=%d want=%d", fast, out.status[StPoison], want)
					}
					// Three occupied positions roll initiative. Only the faster
					// outgoing pet reaches the loyalty check before recall.
					ref := rnd(seed)
					for range 3 {
						ref.Float64()
					}
					if fast {
						ref.Float64()
					}
					if b.Rnd.Uint64() != ref.Uint64() {
						t.Fatalf("turn stream shifted fast=%v loyalty=%d cmd=%s seed=%d", fast, loyalty, kind, seed)
					}
				}
			}
		}
	}
}

// The outgoing pet acts first in the queue, then an enemy targets that
// slot before the owner can recall it. Instigation normally sets com=Attack.
func TestSwapWaitCannotCounter(t *testing.T) {
	for _, status := range []int{StInstigate, StConfusion} {
		hits := 0
		for seed := uint64(0); seed < 64; seed++ {
			b := New(rnd(seed))
			owner, attacker := player(0), player(10)
			out, in := pet(5, 100), pet(5, 100)
			out.Quick, attacker.Quick = 200000, 1000
			out.HP, out.MaxHP = 20000, 20000
			b.Add(owner)
			b.Add(out)
			b.Add(attacker)
			out.status[status] = 4
			events := b.Resolve(map[int]Command{
				0:  {Kind: PetSwap, Swap: in},
				5:  {Kind: Attack, Target: 10},
				10: {Kind: Attack, Target: 5},
			})
			for _, ev := range events {
				if ev.Actor == 5 && (ev.Kind == Counter || ev.Kind == Attack || ev.Kind == Disobey) {
					t.Fatalf("outgoing pet acted on status %d seed %d: %+v", status, seed, ev)
				}
				if ev.Actor == 10 && ev.Target == 5 && ev.Damage > 0 {
					hits++
				}
			}
			if b.F[5] != in || out.status[status] != 3 || out.com != None || out.guard || in.HP != in.MaxHP {
				t.Fatalf("swap status=%d seed=%d com=%s guard=%t", status, seed, out.com, out.guard)
			}
		}
		if hits == 0 {
			t.Fatalf("no hit on outgoing pet for status %d", status)
		}
	}
}
