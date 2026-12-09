package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

func bowBattle(seed uint64, archer int) (*Battle, *Fighter) {
	b := New(rnd(seed))
	a := player(archer)
	a.Weapon = data.ItemBow
	b.Add(a)
	for slot := 0; slot < Slots; slot++ {
		if slot != archer {
			b.Add(&Fighter{Slot: slot, Name: "t", HP: 100000, MaxHP: 100000, Level: 1})
		}
	}
	return b, a
}

func shotTargets(ev []Event) []int {
	var out []int
	for _, e := range ev {
		if e.Kind == Attack {
			out = append(out, e.Target)
		}
	}
	return out
}

// aBowW (battle/battle.c:8144-8151) and BATTLE_TargetListSet (8222-8248):
// the target's column picks one of two column orders; each column is paired
// with the other row of the same side.
func TestBowTargetListFollowsNativeTable(t *testing.T) {
	for _, tc := range []struct {
		archer, target int
		orders         [2][]int
	}{
		{0, 17, [2][]int{{17, 12, 19, 14, 15, 10, 16, 11, 18, 13}, {17, 12, 15, 10, 19, 14, 16, 11, 18, 13}}},
		{0, 11, [2][]int{{11, 16, 10, 15, 13, 18, 12, 17, 14, 19}, {11, 16, 13, 18, 10, 15, 12, 17, 14, 19}}},
		{10, 8, [2][]int{{8, 3, 6, 1, 5, 0, 7, 2, 9, 4}, {8, 3, 6, 1, 5, 0, 7, 2, 9, 4}}},
	} {
		seen := [2]bool{}
		for seed := uint64(1); seed <= 40; seed++ {
			b, a := bowBattle(seed, tc.archer)
			list := b.bowTargetList(a, tc.target)
			if list[10] != -1 {
				t.Fatalf("missing terminator: %v", list)
			}
			got := list[:10]
			switch {
			case slices.Equal(got, tc.orders[0]) && slices.Equal(tc.orders[0], tc.orders[1]):
				seen = [2]bool{true, true} // column 3 has the same order both ways
			case slices.Equal(got, tc.orders[0]):
				seen[0] = true
			case slices.Equal(got, tc.orders[1]):
				seen[1] = true
			default:
				t.Fatalf("target %d: list %v is not a native order %v", tc.target, got, tc.orders)
			}
		}
		if !seen[0] || !seen[1] {
			t.Errorf("target %d: both RAND(0,1) orders should occur: %v", tc.target, seen)
		}
	}
}

// The attack loop (battle/battle.c:9473-9518) shoots the list entries in order.
func TestBowShotsWalkTheScatterList(t *testing.T) {
	for seed := uint64(1); seed <= 10; seed++ {
		b, a := bowBattle(seed, 0)
		var ev []Event
		b.attackSeq(a, 17, attackOpts{hits: 4}, &ev)
		got := shotTargets(ev)
		if !slices.Equal(got, []int{17, 12, 19, 14}) && !slices.Equal(got, []int{17, 12, 15, 10}) {
			t.Fatalf("seed %d: four shots should land on the first four list entries: %v", seed, got)
		}
		for i, e := range ev {
			if e.Combo != (i < len(ev)-1) {
				t.Fatalf("all shots but the last chain into one volley: %+v", ev)
			}
		}
	}
}

func TestBowSkipsFallenEntriesWithoutCounting(t *testing.T) {
	b, a := bowBattle(1, 0)
	b.F[12].HP = 0
	b.F[19].HP = 0
	b.F[15].HP = 0
	var ev []Event
	b.attackSeq(a, 17, attackOpts{hits: 3}, &ev)
	got := shotTargets(ev)
	if !slices.Equal(got, []int{17, 14, 10}) {
		t.Fatalf("fallen entries must be skipped and not counted: %v", got)
	}
	// A fallen selected target is skipped too; the volley starts at the next entry.
	b, a = bowBattle(1, 0)
	b.F[17].HP = 0
	ev = nil
	b.attackSeq(a, 17, attackOpts{hits: 1}, &ev)
	if got := shotTargets(ev); !slices.Equal(got, []int{12}) {
		t.Fatalf("the shot should move to the next live entry: %v", got)
	}
}

// The run ends after attack_max shots or at the -1 terminator in slot 10.
func TestBowStopsAtAttackMaxOrListEnd(t *testing.T) {
	b, a := bowBattle(2, 0)
	var ev []Event
	b.attackSeq(a, 17, attackOpts{hits: 20}, &ev)
	if got := shotTargets(ev); len(got) != 10 {
		t.Fatalf("ten list entries allow ten shots at most: %v", got)
	}
	b, a = bowBattle(2, 0)
	ev = nil
	b.attackSeq(a, 17, attackOpts{hits: 1}, &ev)
	if got := shotTargets(ev); len(got) != 1 || got[0] != 17 {
		t.Fatalf("attack_max 1 shoots only the selected target: %v", got)
	}
}

// BATTLE_TargetListSet writes -1 over the attacker's slot (8236-8241), and the
// loop stops at the first -1, so a bow never hits its user.
func TestBowNeverHitsItsUser(t *testing.T) {
	// Archer in slot 1 shooting ally slot 3: column 3 orders are both 3,1,0,2,4,
	// so the list is 3, 8, -1, ... and the volley stops after two shots.
	b, a := bowBattle(5, 1)
	var ev []Event
	b.attackSeq(a, 3, attackOpts{hits: 10}, &ev)
	got := shotTargets(ev)
	if !slices.Equal(got, []int{3, 8}) || slices.Contains(got, a.Slot) {
		t.Fatalf("the volley must stop at the archer's own entry: %v", got)
	}
}

func TestBowWithNoLiveEntryDoesNothing(t *testing.T) {
	b, a := bowBattle(1, 0)
	for slot := 10; slot < Slots; slot++ {
		b.F[slot].HP = 0
	}
	var ev []Event
	b.attackSeq(a, 17, attackOpts{hits: 5}, &ev)
	if len(ev) != 1 || ev[0].Kind != None {
		t.Fatalf("no live entry among the first ten means no action (9403-9414): %+v", ev)
	}
}

// Toxin weapons take the same list and walk it while entries are not -1
// (battle_event.c:9371-9375, 9391).
func TestProfessionToxinBowListStopsAtUser(t *testing.T) {
	b, a := bowBattle(5, 1)
	if got := b.professionToxinTargets(a, 3); !slices.Equal(got, []int{3, 8}) {
		t.Fatalf("toxin bow list should stop at the archer's own entry: %v", got)
	}
}
