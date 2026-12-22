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
