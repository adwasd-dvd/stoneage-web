package battle

import (
	"reflect"
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionStatusRecovery(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		status, turns, rank, hp int
		dizzy, pet, proc        bool
		wantHP                  int
	}{
		{name: "paralysis", status: StParalysis, turns: 2, rank: 5, hp: 100, proc: true, wantHP: 150},
		{name: "sleep", status: StSleep, turns: 2, rank: 11, hp: 100, proc: true, wantHP: 200},
		{name: "petrification capped at max hp", status: StStone, turns: 3, rank: 9, hp: 480, proc: true, wantHP: 500},
		{name: "dizziness", turns: 2, dizzy: true, rank: 1, hp: 100, proc: true, wantHP: 110},
		{name: "ice arrow", status: StIceArrow, turns: 2, rank: 2, hp: 200, proc: true, wantHP: 220},
		{name: "full hp still trains", status: StSleep, turns: 2, rank: 1, hp: 500, proc: true, wantHP: 500},
		{name: "expired sleep", status: StSleep, turns: 1, rank: 10, hp: 100, wantHP: 100},
		{name: "expired dizziness", turns: 1, dizzy: true, rank: 5, hp: 100, wantHP: 100},
		{name: "silence alone", status: StNocast, turns: 2, rank: 5, hp: 200, wantHP: 200},
		{name: "no skill", status: StStone, turns: 2, hp: 100, wantHP: 100},
		{name: "pet", status: StStone, turns: 2, rank: 5, hp: 100, pet: true, wantHP: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(1))
			f := player(0)
			f.Player, f.Pet = !tc.pet, tc.pet
			f.HP, f.MaxHP, f.ProfessionRecoveryRank = tc.hp, 500, tc.rank
			f.MP = 27
			f.Ride = &Mount{HP: 30, MaxHP: 100}
			if tc.dizzy {
				f.dizzy = tc.turns
			} else {
				f.status[tc.status] = tc.turns
			}
			practice := 0
			b.OnProfessionPractice = func(who *Fighter, kind ProfessionPractice) {
				if who != f || kind != PracticeProfessionStatusRecovery {
					t.Fatalf("unexpected practice: %+v %d", who, kind)
				}
				practice++
			}
			var events []Event
			_, acted := b.statusSeq(f, Command{Kind: Attack}, &events)
			var regen int
			for _, event := range events {
				if event.Kind == Regen {
					regen++
					if event.HP != tc.wantHP || event.Damage != tc.wantHP-tc.hp || event.RideHP != 30 || event.ActorMP != 27 {
						t.Fatalf("incorrect recovery event: %+v", event)
					}
				}
			}
			if f.HP != tc.wantHP || f.Ride.HP != 30 || (regen == 1) != tc.proc || regen != practice {
				t.Fatalf("hp %d mount %d recovery events %d practice %d", f.HP, f.Ride.HP, regen, practice)
			}
			if tc.proc && (tc.dizzy || tc.status == StSleep || tc.status == StStone || tc.status == StParalysis) && acted {
				t.Fatal("recovery must not let the player act through a disabling status")
			}
		})
	}
}

// Preserve Go equality for all pre-existing Event fields (including pointer
// identity), and compare the slice explicitly without folding nil into empty.
func sameProfessionParryEvent(a, b Event) bool {
	if (a.RideUpdates == nil) != (b.RideUpdates == nil) || !slices.Equal(a.RideUpdates, b.RideUpdates) {
		return false
	}
	x, y := reflect.ValueOf(a), reflect.ValueOf(b)
	for i := 0; i < x.NumField(); i++ {
		if x.Type().Field(i).Name != "RideUpdates" && !x.Field(i).Equal(y.Field(i)) {
			return false
		}
	}
	return true
}

func TestProfessionParryEventComparison(t *testing.T) {
	fallen := RideUpdate{Slot: 10, HP: 0, Fell: true}
	standing := RideUpdate{Slot: 15, HP: 7}
	wake, otherWake := 1, 1
	for _, tc := range []struct {
		name  string
		a, b  Event
		equal bool
	}{
		{"same legacy fields", Event{Damage: 2, ActorWakeStatus: &wake}, Event{Damage: 2, ActorWakeStatus: &wake}, true},
		{"legacy scalar", Event{Damage: 2}, Event{Damage: 3}, false},
		{"legacy pointer identity", Event{ActorWakeStatus: &wake}, Event{ActorWakeStatus: &otherWake}, false},
		{"nil and empty", Event{}, Event{RideUpdates: []RideUpdate{}}, false},
		{"empty and nil", Event{RideUpdates: []RideUpdate{}}, Event{}, false},
		{"both empty", Event{RideUpdates: []RideUpdate{}}, Event{RideUpdates: []RideUpdate{}}, true},
		{"same entries", Event{RideUpdates: []RideUpdate{fallen, standing}}, Event{RideUpdates: []RideUpdate{fallen, standing}}, true},
		{"length", Event{RideUpdates: []RideUpdate{fallen}}, Event{RideUpdates: []RideUpdate{fallen, standing}}, false},
		{"order", Event{RideUpdates: []RideUpdate{fallen, standing}}, Event{RideUpdates: []RideUpdate{standing, fallen}}, false},
		{"slot", Event{RideUpdates: []RideUpdate{fallen}}, Event{RideUpdates: []RideUpdate{{Slot: 11, HP: 0, Fell: true}}}, false},
		{"hp", Event{RideUpdates: []RideUpdate{fallen}}, Event{RideUpdates: []RideUpdate{{Slot: 10, HP: 1, Fell: true}}}, false},
		{"fell at zero hp", Event{RideUpdates: []RideUpdate{fallen}}, Event{RideUpdates: []RideUpdate{{Slot: 10, HP: 0, Fell: false}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameProfessionParryEvent(tc.a, tc.b); got != tc.equal {
				t.Fatalf("sameProfessionParryEvent = %v, want %v", got, tc.equal)
			}
		})
	}
}

func TestProfessionEquipmentParryUsesNativeCapAndDamage(t *testing.T) {
	strike := func(seed uint64, parry int, configure func(*Fighter)) (Event, int) {
		b := New(rnd(seed))
		a, d := player(0), player(10)
		a.Atk, d.Parry, d.HP, d.MaxHP = 300, parry, 1000, 1000
		if configure != nil {
			configure(d)
		}
		b.Add(a)
		b.Add(d)
		practice := 0
		b.OnProfessionPractice = func(f *Fighter, kind ProfessionPractice) {
			if kind == PracticeProfessionParry {
				if f != d {
					t.Fatal("a successful parry should teach the defender")
				}
				practice++
			}
		}
		e, _ := b.attackOnce(a, d, attackOpts{}, false)
		return e, practice
	}
	parried, missed := 0, 0
	for seed := uint64(1); seed <= 80; seed++ {
		high, practice := strike(seed, 1000, nil)
		cap, _ := strike(seed, 700, nil)
		if !sameProfessionParryEvent(high, cap) {
			t.Fatalf("gear over the 700‰ cap changed the result: %+v versus %+v", high, cap)
		}
		if high.Result == Parried {
			normal, _ := strike(seed, 0, nil)
			if normal.Damage/10 != high.Damage || practice != 1 {
				t.Fatalf("block must leave one tenth of damage and train once: normal %+v, blocked %+v", normal, high)
			}
			parried++
		} else {
			if practice != 0 {
				t.Fatal("an ordinary hit or dodge trained parry")
			}
			missed++
		}
	}
	if parried == 0 || missed == 0 {
		t.Fatal("sample did not exercise both successful and unsuccessful parries")
	}
	for _, configure := range []func(*Fighter){
		func(f *Fighter) { f.guard = true },
		func(f *Fighter) { f.dizzy = 1 },
		func(f *Fighter) { f.Vanish = 1 },
		func(f *Fighter) { f.professionTrapTurns = 1 },
	} {
		for seed := uint64(1); seed <= 8; seed++ {
			if ev, practice := strike(seed, 1000, configure); ev.Result == Parried || practice != 0 {
				t.Fatalf("defender should not parry under an exclusive state: %+v", ev)
			}
		}
	}
}

func TestProfessionPassivePhysicalPractice(t *testing.T) {
	b := New(rnd(11))
	a, d := player(0), player(10)
	a.Quick, d.Quick = 10, 10000
	var counts [2]int
	practices := 0
	b.OnProfessionPractice = func(f *Fighter, practice ProfessionPractice) {
		if f != d || practice != PracticeProfessionDodge {
			t.Fatalf("wrong subject or practice for dodge: %+v, %v", f, practice)
		}
		practices++
	}
	for i, bonus := range []int{0, 15} {
		d.ProfessionDodge = bonus
		b.Rnd = rnd(11)
		for range 200 {
			if b.duck(a, d, 0) {
				counts[i]++
			}
		}
	}
	if counts[1] <= counts[0] || practices != counts[0]+counts[1] {
		t.Fatalf("dodge bonus and practice did not match: counts %v, practice %d", counts, practices)
	}
	d.skillDuck, d.duckP = 1, 100
	if !b.duck(a, d, 0) || practices != counts[0]+counts[1] {
		t.Fatal("a dodge from the active skill should not train passive dodge")
	}
	d.Vanish = 1
	if b.duck(a, d, 0) {
		t.Fatal("an active barrier must take precedence over dodge")
	}

	b = New(rnd(12))
	a, d = player(0), player(10)
	a.Atk, a.Luck = 500, 5
	d.guard = true
	d.HP, d.MaxHP = 1000000, 1000000
	b.Add(a)
	b.Add(d)
	critical, practices := 0, 0
	b.OnProfessionPractice = func(f *Fighter, practice ProfessionPractice) {
		if f != a || practice != PracticeProfessionWeapon {
			t.Fatalf("wrong subject or practice for critical: %+v, %v", f, practice)
		}
		practices++
	}
	for range 250 {
		e, _ := b.attackOnce(a, d, attackOpts{}, false)
		if e.Result == Critical {
			critical++
		}
	}
	if critical == 0 || practices != critical {
		t.Fatalf("weapon practice must follow criticals only: critical %d, practice %d", critical, practices)
	}
}

func TestProfessionTrapReflectsFixedDamage(t *testing.T) {
	b := New(rnd(6))
	a := player(0)
	a.Atk, a.Def, a.HP, a.MaxHP = 200, 60, 1000, 1000
	a.Ride = &Mount{HP: 140, MaxHP: 140, Def: 40}
	d := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000}
	b.Add(a)
	b.Add(d)
	d.status[StSleep] = 3
	skill := &data.ProfessionSkill{ID: 47, Use: 1, MP: 11, Name: "陷阱"}
	var events []Event
	use, ok := ProfessionUse(*skill, 10000)
	if !ok || !use.Self || use.MP != 11 || use.Rank != 10 {
		t.Fatalf("bad trap command: %+v, available=%v", use, ok)
	}
	b.useProfessionSkill(d, Command{Kind: Profession, Target: 10, ProfessionRank: use.Rank, ProfessionSkill: skill}, &events)
	if len(events) != 1 || d.professionTrapTurns != 3 {
		t.Fatalf("trap did not arm for three actions: %+v", events)
	}
	e, _ := b.attackOnce(a, d, attackOpts{}, false)
	if e.Result != Trapped || e.Damage != 161 || e.PetDamage != 240 || !e.Fall || e.RideHP != 0 ||
		e.ActorHP != 839 || d.HP != 1000 || d.status[StSleep] != 3 || d.professionTrapTurns != 0 ||
		!a.Ride.Fell {
		t.Fatalf("trap did not redirect and split its 400 damage: %+v", e)
	}
}

func TestProfessionTrapPriorityAndRemoval(t *testing.T) {
	b := New(rnd(9))
	a := player(0)
	a.Atk, a.HP, a.MaxHP = 200, 2000, 2000
	d := &Fighter{Slot: 10, HP: 2000, MaxHP: 2000, Vanish: 1, Absorb: 1, Reflect: 1}
	b.Add(a)
	b.Add(d)
	d.dizzy = 1
	d.professionTrapTurns, d.professionTrapDamage = 1, 130
	for _, want := range []Result{Vanished, Absorbed, Reflected} {
		e, _ := b.attackOnce(a, d, attackOpts{}, false)
		if e.Result != want || d.professionTrapTurns != 1 {
			t.Fatalf("trap took priority over %s: %+v", want, e)
		}
	}
	a.Weapon = data.ItemBow
	e, _ := b.attackOnce(a, d, attackOpts{}, false)
	if e.Result == Trapped || d.professionTrapTurns != 1 || d.HP == 2000 {
		t.Fatalf("bow should damage the target without triggering the trap: %+v", e)
	}
	a.Weapon = -1
	var ev []Event
	b.useProfessionSkill(a, Command{Kind: Profession, Target: 10, ProfessionRank: 1,
		ProfessionSkill: &data.ProfessionSkill{ID: 24, Name: "双重攻击"}}, &ev)
	if len(ev) != 2 || ev[0].Result != Feint || ev[1].Result == Trapped || d.professionTrapTurns != 0 {
		t.Fatalf("double attack failed to remove a trap: %+v", ev)
	}
	d.professionTrapTurns = 1
	d.tickProfessionModifiers(&ev)
	if d.professionTrapTurns != 0 {
		t.Fatal("trap persisted after expiry")
	}
}

func TestProfessionTrapInCombo(t *testing.T) {
	for _, vanish := range []int{0, 1} {
		b := New(rnd(9))
		a, partner := player(0), player(1)
		for _, f := range []*Fighter{a, partner} {
			f.Atk, f.HP, f.MaxHP = 200, 1000, 1000
			b.Add(f)
		}
		partner.Ride = &Mount{HP: 100, MaxHP: 100, Def: 20}
		d := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Vanish: vanish,
			professionTrapTurns: 1, professionTrapDamage: 130}
		b.Add(d)
		cmds := map[int]Command{0: {Kind: Attack, Target: 10}, 1: {Kind: Attack, Target: 10}}
		group := []turnAction{{slot: 0, f: a}, {slot: 1, f: partner}}
		var ev []Event
		b.executeCombo(group, cmds, &ev)
		if len(ev) != 2 || ev[vanish].Result != Trapped || d.professionTrapTurns != 0 {
			t.Fatalf("trap should intercept a single combo hit, initial guard=%d: %+v", vanish, ev)
		}
		if vanish == 0 && (d.HP >= 1000 || ev[1].Result == Trapped) {
			t.Fatalf("remaining combo hit should still damage the defender: %+v", ev)
		}
		if vanish == 1 && (ev[0].Result != Vanished || ev[1].RideHP != partner.rideHP() || d.HP != 1000) {
			t.Fatalf("final trapped hit lost its attacker state: %+v", ev)
		}
	}
}

func TestProfessionDoubleAttackUsesFeintBeforeStrike(t *testing.T) {
	for _, tc := range []struct {
		absorb, vanish, reflect int
		want                    Result
	}{
		{1, 1, 0, Normal},
		{1, 1, 1, Reflected},
		{2, 1, 0, Absorbed},
		{1, 2, 0, Vanished},
	} {
		b := New(rnd(12))
		f := player(0)
		f.Atk = 200
		target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Absorb: tc.absorb, Vanish: tc.vanish, Reflect: tc.reflect}
		b.Add(f)
		b.Add(target)
		target.dizzy = 1
		var ev []Event
		b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10,
			ProfessionSkill: &data.ProfessionSkill{ID: 24, Name: "双重攻击"}}, &ev)
		if len(ev) != 2 || ev[0].Result != Feint || !ev[0].Combo || ev[0].Damage != 0 ||
			ev[0].HP != 1000 || ev[1].Result != tc.want || f.Atk != 240 {
			t.Fatalf("invalid feint/strike for barriers %+v: attack=%d events=%+v", tc, f.Atk, ev)
		}
	}
}

func TestProfessionFocusAndDesperateAttack(t *testing.T) {
	b := New(rnd(7))
	f := player(0)
	f.HP, f.MaxHP = 200, 200
	b.Add(f)
	target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000}
	b.Add(target)
	focus := &data.ProfessionSkill{ID: 37, Name: "专注战斗"}
	desperate := &data.ProfessionSkill{ID: 40, Name: "濒死攻击"}
	var ev []Event
	b.useProfessionSkill(f, Command{Kind: Profession, Target: 0, ProfessionSkill: focus}, &ev)
	if f.professionHit != 0 || f.professionAimTurns != 2 || len(ev) != 1 || ev[0].Result != MagicHit {
		t.Fatalf("focus did not preserve the original timer-only cast: %+v", ev)
	}
	f.tickProfessionModifiers(&ev)
	if f.professionHit != 0 {
		t.Fatal("focus expired one action too early")
	}
	f.tickProfessionModifiers(&ev)
	if f.professionHit != -100 {
		t.Fatal("focus must apply the original removal adjustment")
	}
	f.professionHit = 0 // the next round's base rebuild
	ev = nil
	b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10, ProfessionSkill: desperate}, &ev)
	if len(ev) != 2 || ev[0].Stat != 1 || ev[0].StatVal != -140 || ev[1].ActorHP != 60 ||
		f.HP != 60 || f.professionHit != 100 || f.professionAimTurns != 1 {
		t.Fatalf("desperate strike failed to pay HP and increase hit: hp=%d hit=%d events=%+v", f.HP, f.professionHit, ev)
	}
	f.HP, ev = 10, nil
	b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10, ProfessionSkill: desperate}, &ev)
	if len(ev) != 1 || ev[0].Result != MagicFail || f.HP != 10 {
		t.Fatalf("desperate strike at 10 HP should fail: %+v", ev)
	}
}

func TestProfessionEquipmentHitReducesDodgeAndExtendsNativeTimer(t *testing.T) {
	var dodges [3]int
	for seed := uint64(1); seed <= 400; seed++ {
		for i, bonus := range [][2]int{{0, 0}, {5000, 0}, {5000, 2000}} {
			b := New(rnd(seed))
			a := &Fighter{Player: true, Quick: 10, HitBonus: bonus[0], professionHit: bonus[1]}
			d := &Fighter{Quick: 10000}
			if b.duck(a, d, 0) {
				dodges[i]++
			}
		}
	}
	if !(dodges[0] > dodges[1] && dodges[1] > dodges[2]) {
		t.Fatalf("expected each hit adjustment to reduce dodges: %v", dodges)
	}
	b := New(rnd(1))
	f := player(0)
	f.Def, f.HitBonus, f.professionAimTurns, f.professionAimAmount = 100, 40, 2, 100
	b.Add(f)
	b.Add(&Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Player: true})
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.professionAimTurns != 41 || f.professionHit != 0 {
		t.Fatalf("the original rebuild adds defence times gear hit / 100 before the countdown: turns=%d, hit=%d",
			f.professionAimTurns, f.professionHit)
	}
}

func TestProfessionBurstUsesCurrentAttack(t *testing.T) {
	for seed := uint64(1); seed <= 25; seed++ {
		b, control := New(rnd(seed)), New(rnd(seed))
		f, plain := player(0), player(0)
		target := Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"}
		copy := target
		b.Add(f)
		b.Add(&target)
		control.Add(plain)
		control.Add(&copy)
		want, _ := control.attackOnce(plain, &copy, attackOpts{}, false)
		var ev []Event
		b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10,
			ProfessionSkill: &data.ProfessionSkill{ID: 22, Name: "暴击"}}, &ev)
		if len(ev) != 1 || ev[0].Skill != "暴击" || ev[0].Damage != want.Damage || ev[0].Result != want.Result ||
			f.FixAtk != plain.FixAtk || f.Atk != plain.Atk {
			t.Fatalf("burst changed the current hit or persistent attack: got %+v want %+v", ev, want)
		}
	}
}

func TestProfessionShieldAttack(t *testing.T) {
	skill := &data.ProfessionSkill{ID: 38, Name: "盾击", Options: "晕|成%30|效%2|回%2", AttackSprite: 101631}
	for _, rank := range []int{0, 10} {
		stuns, hits := 0, 0
		for seed := uint64(1); seed <= 80; seed++ {
			b := New(rnd(seed))
			f := player(0)
			f.Atk = 100
			target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000}
			b.Add(f)
			b.Add(target)
			var ev []Event
			b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: rank, ProfessionSkill: skill}, &ev)
			wantAtk := 50
			if rank == 10 {
				wantAtk = 100
			}
			if f.Atk != wantAtk || len(ev) != 1 || ev[0].Skill != "盾击" {
				t.Fatalf("rank %d produced attack %d and events %+v", rank, f.Atk, ev)
			}
			hit := ev[0].Result == Normal || ev[0].Result == Critical
			if hit {
				hits++
			}
			if target.dizzy > 0 {
				stuns++
				if !hit || target.dizzy != 2 {
					t.Fatalf("stun without a hit or incorrect duration: %+v, turns %d", ev, target.dizzy)
				}
				for range 2 {
					if _, ok := b.statusSeq(target, Command{Kind: Guard}, &ev); ok {
						t.Fatal("stunned target could act")
					}
				}
				if _, ok := b.statusSeq(target, Command{Kind: Guard}, &ev); !ok {
					t.Fatal("stun failed to expire")
				}
			}
		}
		if stuns == 0 || stuns >= hits {
			t.Fatalf("rank %d: want both hit outcomes, got %d stuns in %d hits", rank, stuns, hits)
		}
	}
}

func TestProfessionChainAttack(t *testing.T) {
	for raw, want := range map[int]int{1000: 0, 1099: 0, 1100: 1, 9000: 8, 9900: 9, 10000: 10} {
		if got := ProfessionAttackRank(raw); got != want {
			t.Fatalf("physical skill rank at %d: got %d want %d", raw, got, want)
		}
	}
	for _, skill := range []data.ProfessionSkill{
		{ID: 23, Name: "连环攻击"},
		{ID: 55, Name: "加工"},
	} {
		success, single := 0, 0
		for seed := uint64(1); seed <= 40; seed++ {
			b := New(rnd(seed))
			f := player(0)
			target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, com: Attack, ctrMod: 100, Atk: 10}
			b.Add(f)
			b.Add(target)
			var ev []Event
			b.useProfessionSkill(f, Command{Kind: Profession, Target: target.Slot, ProfessionRank: 1,
				ProfessionSkill: &skill}, &ev)
			if len(ev) < 1 || ev[0].Skill != skill.Name || ev[0].Target != target.Slot {
				t.Fatalf("missing first strike: %+v", ev)
			}
			if ev[0].Combo {
				success++
				if len(ev) != 2 || ev[1].Target != target.Slot || ev[1].Kind != Attack || ev[1].Combo {
					t.Fatalf("want one additional strike on the same target only: %+v", ev)
				}
			} else {
				single++
			}
		}
		if success == 0 || single == 0 {
			t.Fatalf("skill %s: should see ordinary and chained outcomes, single=%d chained=%d", skill.Name, single, success)
		}
	}
}

func TestProfessionSelfSupplyUsesEnrageDurationsOnTheCaster(t *testing.T) {
	for _, tc := range []struct{ rank, turns int }{{0, 3}, {5, 4}, {10, 5}} {
		b := New(rnd(14))
		caster := player(0)
		target := player(10)
		b.Add(caster)
		b.Add(target)
		skill := data.ProfessionSkill{ID: 58, Name: "自给自足"}
		var events []Event
		b.useProfessionSkill(caster, Command{Target: target.Slot, ProfessionSkill: &skill, ProfessionRank: tc.rank}, &events)
		attack, defense := 20+2*tc.rank, -10-2*tc.rank
		if caster.professionModifiers[professionAttackMod] != (professionModifier{attack, tc.turns}) ||
			caster.professionModifiers[professionDefenseMod] != (professionModifier{defense, tc.turns}) ||
			target.professionModifiers != ([3]professionModifier{}) {
			t.Fatalf("rank %d: ENRAGE did not affect only the caster", tc.rank)
		}
		events = nil
		for range tc.turns {
			caster.tickProfessionModifiers(&events)
		}
		if len(events) != 2 || events[0].StatVal != -attack || events[1].StatVal != -defense {
			t.Fatalf("rank %d: wrong expiry: %+v", tc.rank, events)
		}
	}
}

func TestProfessionWeakAttack(t *testing.T) {
	for _, human := range []bool{true, false} {
		b := New(rnd(3))
		f := player(0)
		f.Atk, f.Quick = 100, 100
		target := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Player: human}
		b.Add(f)
		b.Add(target)
		var ev []Event
		b.useProfessionSkill(f, Command{Kind: Profession, Target: target.Slot, ProfessionRank: 4,
			ProfessionSkill: &data.ProfessionSkill{ID: 51, Name: "弱点攻击"}}, &ev)
		wantAtk := 118
		if human {
			wantAtk = 100
		}
		if f.Atk != wantAtk || f.Quick != 86 || len(ev) != 2 || ev[0].StatVal != -14 || ev[1].Skill != "弱点攻击" {
			t.Fatalf("wrong weak attack modifiers, human=%v atk=%d quick=%d events=%+v", human, f.Atk, f.Quick, ev)
		}
	}
}

func TestProfessionSelfBuffsUseDefenseAndIndependentDurations(t *testing.T) {
	b := New(rnd(7))
	f := player(0)
	f.Atk, f.Def, f.Quick = 80, 100, 60
	b.Add(f)
	b.Add(&Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"})
	enrage := &data.ProfessionSkill{ID: 35, MP: 20, Use: 1, Name: "激化攻击"}
	collect := &data.ProfessionSkill{ID: 36, MP: 10, Use: 1, Name: "能量聚集"}

	ev := b.Resolve(map[int]Command{0: {Kind: Profession, Target: 0, ProfessionSkill: enrage, ProfessionRank: 0}})
	if len(ev) < 3 || ev[0].Skill != "激化攻击" || ev[1].StatVal != -10 || ev[2].StatVal != 20 {
		t.Fatalf("enrage announcements: %+v", ev)
	}
	if f.professionModifiers[professionAttackMod].turns != 3 || f.Atk != 80 {
		t.Fatal("the original three-turn buff starts in the next stats refresh")
	}
	ev = b.Resolve(map[int]Command{0: {Kind: Profession, Target: 0, ProfessionSkill: collect, ProfessionRank: 0}})
	if f.Atk != 100 || f.Def != 90 {
		t.Fatalf("activation uses baseline defense, got atk=%d def=%d", f.Atk, f.Def)
	}
	if len(ev) < 3 || ev[1].Stat != 40 || ev[1].StatVal != -10 || ev[2].Stat != 39 || ev[2].StatVal != 20 {
		t.Fatalf("collect animations did not carry the reference popup values: %+v", ev)
	}

	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.Atk != 100 || f.Def != 120 || f.Quick != 70 {
		t.Fatalf("collect replaces defense, inherits remaining attack, and follows source agility math: %d/%d/%d", f.Atk, f.Def, f.Quick)
	}
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.Atk != 80 || f.Def != 120 || f.Quick != 70 {
		t.Fatalf("attack should expire before the newer effects: %d/%d/%d", f.Atk, f.Def, f.Quick)
	}
	b.Resolve(map[int]Command{0: {Kind: Guard}})
	if f.Atk != 80 || f.Def != 100 || f.Quick != 60 {
		t.Fatalf("all work stats should return to baseline: %d/%d/%d", f.Atk, f.Def, f.Quick)
	}
}

func TestProfessionTransposeCostAndExistingDodge(t *testing.T) {
	skill := &data.ProfessionSkill{ID: 21, MP: 10, Use: 1, Name: "移形换位"}
	for proficiency, want := range map[int]int{1000: 10, 3100: 20, 6100: 30, 8100: 40, 9100: 50} {
		got, ok := ProfessionUse(*skill, proficiency)
		if !ok || !got.Self || got.MP != want {
			t.Fatalf("transpose at %d: %+v, want %d MP", proficiency, got, want)
		}
	}
	b := New(rnd(11))
	f := player(0)
	b.Add(f)
	var ev []Event
	f.skillDuck, f.duckP = 2, 42
	cmd := Command{Kind: Profession, Target: 0, ProfessionSkill: skill, ProfessionRank: 10}
	b.useProfessionSkill(f, cmd, &ev)
	if len(ev) != 1 || ev[0].Result != MagicFail || f.skillDuck != 2 || f.duckP != 42 {
		t.Fatalf("active dodge should be preserved: %+v", ev)
	}
	f.skillDuck = 0
	ev = nil
	b.useProfessionSkill(f, cmd, &ev)
	if len(ev) != 2 || ev[1].Stat != 37 || ev[1].StatVal != 70 || f.skillDuck != 6 || !f.professionDuck {
		t.Fatalf("max-rank transpose should publish its 70-percent dodge and 5 effective turns: %+v", ev)
	}
}
