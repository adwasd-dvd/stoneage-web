package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionToxinUsesNativeRangedTargetOrder(t *testing.T) {
	a := &Fighter{Slot: 0, Weapon: data.ItemBow}
	b := New(rnd(1))
	bow := b.professionToxinTargets(a, 17)
	if !slices.Equal(bow, []int{17, 12, 19, 14, 15, 10, 16, 11, 18, 13}) &&
		!slices.Equal(bow, []int{17, 12, 15, 10, 19, 14, 16, 11, 18, 13}) {
		t.Fatalf("wrong alternating bow order: %v", bow)
	}
	a.Weapon = data.ItemBoomerang
	if got := b.professionToxinTargets(a, 14); !slices.Equal(got, []int{14, 12, 10, 11, 13}) {
		t.Fatalf("wrong boomerang row: %v", got)
	}
}

func TestProfessionToxinAppliesToActualGuardAndHonorsExistingStatus(t *testing.T) {
	for _, tc := range []struct {
		name    string
		protect func(*Fighter)
		want    int
		result  Result
		direct  bool
	}{
		{name: "ordinary contact", protect: func(*Fighter) {}, want: StPoison},
		{name: "already abnormal", protect: func(f *Fighter) { f.status[StWeaken] = 2 }, want: StWeaken},
		{name: "barrier contact", protect: func(f *Fighter) { f.Vanish = 1 }, want: StPoison, result: Vanished},
		{name: "same strike wakes a sleeper", protect: func(f *Fighter) { f.status[StSleep] = 2 }, want: StPoison, direct: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(3))
			a := &Fighter{Slot: 0, Player: true, HP: 500, MaxHP: 500, Atk: 500, Quick: 200, MP: 15}
			nominal := &Fighter{Slot: 10, Player: true, HP: 2000, MaxHP: 2000}
			guard := &Fighter{Slot: 11, Player: true, HP: 2000, MaxHP: 2000, guard: true}
			for _, f := range []*Fighter{a, nominal, guard} {
				b.Add(f)
			}
			// Guardian selection requires a movable defender; sleep applies
			// directly to the designated target in its corresponding case.
			target := nominal
			if tc.direct {
				guard = nominal
			} else {
				nominal.guard = true
				b.guardian = map[int]int{nominal.Slot: guard.Slot}
			}
			tc.protect(guard)
			skill := data.ProfessionSkill{ID: 50, Name: "毒素武器", Use: 1, MP: 5, Options: "毒|成%100|回%5"}
			use, ok := ProfessionUse(skill, 10000)
			if !ok || use.MP != 5 || use.Rank != 10 {
				t.Fatalf("incorrect native skill cost or rank: %+v", use)
			}
			var events []Event
			b.useProfessionSkill(a, Command{Kind: Profession, Target: target.Slot, ProfessionSkill: &skill, ProfessionRank: use.Rank}, &events)
			if len(events) != 1 || events[0].Status != tc.want || guard.Status() != tc.want ||
				guard != nominal && (events[0].Guardian != guard.Slot || nominal.status[StPoison] != 0) ||
				tc.result != "" && events[0].Result != tc.result {
				t.Fatalf("incorrect toxin result: %+v", events)
			}
			if tc.want == StPoison && guard.status[StPoison] != 6 {
				t.Fatalf("incorrect poison duration: %d", guard.status[StPoison])
			}
		})
	}
}

func TestProfessionToxinDoesNotPoisonADodgeOrLethalHit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dodge bool
	}{{"dodge", true}, {"lethal", false}} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(3))
			a := &Fighter{Slot: 0, Player: true, HP: 500, MaxHP: 500, Atk: 500, Quick: 200}
			d := &Fighter{Slot: 10, Player: true, HP: 1, MaxHP: 500, guard: !tc.dodge}
			if tc.dodge {
				d.skillDuck, d.duckP = 1, 100
			}
			b.Add(a)
			b.Add(d)
			var events []Event
			b.useProfessionSkill(a, Command{Kind: Profession, Target: d.Slot, ProfessionRank: 10,
				ProfessionSkill: &data.ProfessionSkill{ID: 50, Options: "毒|成%100|回%5"}}, &events)
			if len(events) != 1 || d.status[StPoison] != 0 || tc.dodge && events[0].Result != Dodge ||
				!tc.dodge && (d.Alive() || !events[0].Dead) {
				t.Fatalf("unexpected settlement: %+v", events)
			}
		})
	}
}

func TestProfessionToxinVolleyHasNoCountersAndTicksEachTarget(t *testing.T) {
	b := New(rnd(9))
	a := &Fighter{Slot: 0, Player: true, HP: 500, MaxHP: 500, Atk: 500, Quick: 200, Weapon: data.ItemBow}
	b.Add(a)
	for _, slot := range []int{12, 17, 14, 19} {
		b.Add(&Fighter{Slot: slot, Player: true, HP: 5000, MaxHP: 5000, guard: true})
	}
	var events []Event
	b.useProfessionSkill(a, Command{Kind: Profession, Target: 17, ProfessionRank: 10,
		ProfessionSkill: &data.ProfessionSkill{ID: 50, Options: "毒|成%100|回%5"}}, &events)
	if len(events) != 4 || events[0].Target != 17 || events[1].Target != 12 {
		t.Fatalf("expected a bow volley starting with the chosen column: %+v", events)
	}
	for i, e := range events {
		if e.Kind != Attack || e.Shoot != 1 || e.Combo != (i < len(events)-1) || e.Damage <= 0 || e.Status != StPoison {
			t.Fatalf("wrong volley hit %d: %+v", i, e)
		}
	}
}

func TestProfessionToxinVolleyHitsHiddenLivingTargets(t *testing.T) {
	for _, tc := range []struct {
		name   string
		weapon int
	}{
		{name: "bow", weapon: data.ItemBow},
		{name: "boomerang", weapon: data.ItemBoomerang},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(9))
			a := &Fighter{Slot: 0, Player: true, HP: 500, MaxHP: 500, Atk: 500, Quick: 200, Weapon: tc.weapon}
			primary := &Fighter{Slot: 14, Player: true, HP: 5000, MaxHP: 5000, guard: true}
			hidden := &Fighter{Slot: 12, Player: true, HP: 5000, MaxHP: 5000, guard: true, hidden: true}
			down := &Fighter{Slot: 10, Player: true, MaxHP: 5000, hidden: true}
			for _, f := range []*Fighter{a, primary, hidden, down} {
				b.Add(f)
			}
			var events []Event
			b.useProfessionSkill(a, Command{Kind: Profession, Target: primary.Slot, ProfessionRank: 10,
				ProfessionSkill: &data.ProfessionSkill{ID: 50, Options: "毒|成%100|回%5"}}, &events)
			if len(events) != 2 || events[0].Target != primary.Slot || events[1].Target != hidden.Slot {
				t.Fatalf("expected the selected target and the living hidden target: %+v", events)
			}
			if hidden.HP >= hidden.MaxHP || hidden.Status() != StPoison || events[1].Damage <= 0 || events[1].Status != StPoison {
				t.Fatalf("hidden target did not take toxin damage and poison: %+v", events[1])
			}
		})
	}
}
