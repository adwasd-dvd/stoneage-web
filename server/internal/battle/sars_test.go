package battle

import (
	"reflect"
	"testing"

	"sa/server/internal/data"
)

func TestSarsDamageAndDuration(t *testing.T) {
	b := New(rnd(1))
	source := player(0)
	source.HP, source.MP = 177, 39
	source.Ride = &Mount{HP: 25, MaxHP: 25}
	b.Add(source)
	source.status[StSars] = 3

	for i, want := range []struct{ hp, mp, pet, status int }{
		{160, 36, 24, StSars},
		{144, 33, 23, StSars},
		{144, 33, 23, StNone},
	} {
		var ev []Event
		b.statusSeq(source, Command{Kind: Guard}, &ev)
		if source.HP != want.hp || source.MP != want.mp || source.Ride.HP != want.pet || source.Status() != want.status {
			t.Fatalf("tick %d: HP=%d MP=%d mount=%d status=%d want %+v", i, source.HP, source.MP, source.Ride.HP, source.Status(), want)
		}
		if i < 2 && (len(ev) != 1 || ev[0].Kind != Poison || ev[0].Damage <= 0 || ev[0].MPDamage != 3 || ev[0].ActorMP != want.mp || ev[0].RideHP != want.pet) {
			t.Fatalf("tick %d: %+v", i, ev)
		}
		if i == 2 && (len(ev) != 1 || ev[0].Kind != Cure) {
			t.Fatalf("missing expiration: %+v", ev)
		}
	}
}

func TestSarsSpreadFollowsOriginalFormation(t *testing.T) {
	for _, tc := range []struct {
		source int
		want   map[int]bool
	}{
		{3, map[int]bool{1: true, 6: true, 8: true}},
		{15, map[int]bool{17: true, 16: true, 12: true, 11: true, 10: true}},
	} {
		seen := map[int]bool{}
		for seed := uint64(1); seed < 20; seed++ {
			b := New(rnd(seed))
			for i := 0; i < Slots; i++ {
				b.Add(bigFoe(i))
			}
			source := b.F[tc.source]
			source.status[StSars], source.sarsSource = 4, true
			var ev []Event
			b.tickSars(source, &ev)
			for _, e := range ev[1:] {
				target := b.F[e.Target]
				if !tc.want[e.Target] || e.Kind != SarsSpread ||
					target.status[StSars] != 3 || target.sarsSource {
					t.Fatalf("unexpected spread from slot %d: %+v", tc.source, e)
				}
				seen[e.Target] = true
				n := len(ev)
				b.tickSars(target, &ev)
				if len(ev) != n+1 {
					t.Fatalf("secondary target %d spread the effect", e.Target)
				}
			}
		}
		if !reflect.DeepEqual(seen, tc.want) {
			t.Fatalf("slot %d spread to %v, want %v", tc.source, seen, tc.want)
		}
	}
}

func TestPetSarsUsesPhysicalStatusCheck(t *testing.T) {
	for _, opt := range []string{"煞", "煞 turn 4"} {
		ok := false
		for seed := uint64(1); seed < 80 && !ok; seed++ {
			enemy := bigFoe(10)
			b, pet := skillBattle(seed, enemy)
			b.NoEnemyGuard = true
			pet.Level, enemy.Level = 100, 20
			events := petUse(b, &data.Skill{Name: "毒煞蔓延", Func: "PETSKILL_Sars", Option: opt}, 10)
			for _, e := range events {
				if e.Actor == pet.Slot && e.Target == enemy.Slot && e.Damage > 0 && e.Status == StSars {
					if !enemy.sarsSource {
						t.Fatal("directly afflicted fighter was not marked as the spread source")
					}
					ok = true
				}
			}
		}
		if !ok {
			t.Errorf("could not attach the native status with option %q", opt)
		}
	}
}
