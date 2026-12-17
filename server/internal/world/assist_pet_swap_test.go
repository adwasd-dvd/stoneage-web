package world

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// petSwapOwner is a human with three tigers: a out to fight, b in reserve
// and c ridden. Only pets set to 待 (standby) may be sent out (#623).
func petSwapOwner(t *testing.T, w *World, name string, config proto.AssistConfig) (id, a, b, c int, now *time.Time, client *fakeClient) {
	t.Helper()
	tiger := petByTemp(t, w.game, 193)
	char, client := petOwner(t, w, w.db, name, 30, 100)
	id = int(char.ID)
	a, b, c = givePet(t, w, id, tiger, 20), givePet(t, w, id, tiger, 18), givePet(t, w, id, tiger, 19)
	clock := time.Now()
	now = &clock
	w.Do(func() {
		w.now = func() time.Time { return *now }
		for _, p := range w.players[id].pets.Pets {
			if p != nil {
				p.VariableAI = 10000
			}
		}
	})
	w.PetState(id, a, "battle")
	w.PetRide(id, c)
	w.PetState(id, b, "standby")
	config.PetSwap = true
	w.ConfigureAssist(id, config)
	client.take()
	return id, a, b, c, now, client
}

func setPetHP(w *World, p *Pet, percent int) { p.HP = max(1, w.petMaxHP(p)*percent/100) }

func TestAssistSwapsALowPetOutsideBattle(t *testing.T) {
	w, _, _ := setup(t)
	id, a, b, c, now, client := petSwapOwner(t, w, "swaphp", proto.AssistConfig{PetSwapHP: 30})
	w.Do(func() {
		e := w.players[id]
		if w.tickAssistPetSwap(e) || e.pets.Battle != a {
			t.Fatal("a healthy battle pet stays out")
		}
		// HP under the line: the reserve goes out, through the assist tick.
		setPetHP(w, e.pets.Pets[a], 20)
		if !w.tickAssistRecovery(e) || e.pets.Battle != b || e.pets.Ride != c {
			t.Fatalf("the reserve should replace the low pet: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
	})
	msgs := client.take()
	if m, _ := find[*proto.ChatMsg](msgs); m == nil || !strings.Contains(m.Text, "【辅助】") {
		t.Fatalf("the player should be told about the swap: %+v", m)
	}
	if p, _ := findLast[*proto.Pets](msgs); p == nil || p.Battle != b || p.Pets[a].State != "standby" {
		t.Fatalf("the pet window should show the new battle pet and the old one waiting (待): %+v", p)
	}
	w.Do(func() {
		e := w.players[id]
		pa, pb := e.pets.Pets[a], e.pets.Pets[b]
		// No flipping back: the cooldown first, then the margin over the line.
		setPetHP(w, pa, 100)
		setPetHP(w, pb, 20)
		if w.tickAssistPetSwap(e) || e.pets.Battle != b {
			t.Fatal("no second swap inside the cooldown")
		}
		*now = now.Add(petSwapCooldown + time.Second)
		setPetHP(w, pa, 45)
		if w.tickAssistPetSwap(e) || e.pets.Battle != b {
			t.Fatal("a pet barely over the line is not a replacement")
		}
		setPetHP(w, pa, 100)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != a {
			t.Fatalf("a recovered pet may come back after the cooldown: battle=%d", e.pets.Battle)
		}
	})
}

func TestAssistPetSwapLeavesTheRidePetAlone(t *testing.T) {
	w, _, _ := setup(t)
	id, a, b, c, now, _ := petSwapOwner(t, w, "swapride", proto.AssistConfig{PetSwapHP: 30})
	w.Do(func() {
		e := w.players[id]
		e.pets.Standby &^= 1 << b
		e.pets.Standby |= 1 << c // marked 待, but it is being ridden
		setPetHP(w, e.pets.Pets[a], 10)
		if w.tickAssistPetSwap(e) || e.pets.Battle != a || e.pets.Ride != c {
			t.Fatalf("the ride pet must not be taken: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
		// No pet is eligible at all: nothing happens, and nothing is recalled.
		e.pets.Standby &^= 1 << c
		if w.tickAssistPetSwap(e) || e.pets.Battle != a {
			t.Fatal("without an eligible pet the battle pet stays")
		}
		// The mount that also fights is the player's own arrangement (#623).
		e.pets.Standby |= 1 << b
		e.pets.Battle = c
		setPetHP(w, e.pets.Pets[c], 10)
		if w.tickAssistPetSwap(e) || e.pets.Battle != c || e.pets.Ride != c {
			t.Fatalf("the pet that rides and fights must stay: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
	})
	// With the setting on, the pet that rides and fights may be relieved;
	// it stays the mount. The mount itself is never 待, so it is never sent.
	w.ConfigureAssist(id, proto.AssistConfig{PetSwap: true, PetSwapHP: 30, PetSwapRide: true})
	w.Do(func() {
		e := w.players[id]
		*now = now.Add(time.Hour)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != b || e.pets.Ride != c {
			t.Fatalf("with the setting on the low mount stops fighting: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
	})
}

func TestAssistPetSwapNeverRunsInBattle(t *testing.T) {
	w, _, g := setup(t)
	id, a, _, _, _, _ := petSwapOwner(t, w, "swapfight", proto.AssistConfig{PetSwapHP: 30, PetSwapDown: true})
	w.Do(func() {
		e := w.players[id]
		foe := enemyFighter(w, petByTemp(t, g, 193), 1, battle.EnemySlot(0))
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		if e.fight == nil {
			t.Fatal("expected a battle")
		}
		setPetHP(w, e.pets.Pets[a], 5)
		e.assist.petSwap.fallen = e.pets.Pets[a]
		if w.tickAssistPetSwap(e) || w.tickAssistRecovery(e) || e.pets.Battle != a {
			t.Fatalf("no swap during a battle: battle=%d", e.pets.Battle)
		}
	})
}

func TestAssistSwapsOnLowLoyaltyAndAfterAFall(t *testing.T) {
	w, _, _ := setup(t)
	id, a, b, _, now, _ := petSwapOwner(t, w, "swaployal", proto.AssistConfig{PetSwapLoyalty: 50, PetSwapDown: true})
	w.Do(func() {
		e := w.players[id]
		pa, pb := e.pets.Pets[a], e.pets.Pets[b]
		// HP line off: low HP alone does not swap.
		setPetHP(w, pa, 10)
		if w.tickAssistPetSwap(e) || e.pets.Battle != a {
			t.Fatal("with the HP line off a low pet stays")
		}
		// Low loyalty swaps, to a pet clear of the line.
		setPetHP(w, pa, 100)
		pa.VariableAI = -100 * 100
		if got := w.petLoyalty(e, pa); got >= 50 {
			t.Skipf("fixture loyalty stayed at %d", got)
		}
		if !w.tickAssistPetSwap(e) || e.pets.Battle != b {
			t.Fatalf("low loyalty should swap: battle=%d", e.pets.Battle)
		}
		// A pet that fell in battle is replaced before the next battle.
		*now = now.Add(time.Hour)
		pa.VariableAI = 10000 // a went to 待 when it was taken out
		e.assist.petSwap.fallen = pb
		pb.HP = 1
		if !w.tickAssistPetSwap(e) || e.pets.Battle != a || e.assist.petSwap.fallen != nil {
			t.Fatalf("the fallen pet should be replaced: battle=%d", e.pets.Battle)
		}
		// A player who fights without a pet keeps doing so.
		*now = now.Add(time.Hour)
		e.pets.Battle = -1
		if w.tickAssistPetSwap(e) || e.pets.Battle != -1 {
			t.Fatal("an empty battle slot is not filled without a fall")
		}
	})
}

// A real battle marks the fallen pet (settlePet), and the assist then sends
// the reserve out before the next battle.
func TestAssistReplacesAPetThatFellInBattle(t *testing.T) {
	w, _, _ := setup(t)
	id, a, b, ride, now, client := petSwapOwner(t, w, "swapdown", proto.AssistConfig{PetSwapDown: true})
	// Hold the periodic assist tick until we can observe the fall.
	w.Do(func() { w.players[id].assist.petSwap.last = *now })
	winWithFallenPet(t, w, id, a, client)
	w.Do(func() {
		e := w.players[id]
		st := &e.assist.petSwap
		last := *now
		*now = last.Add(petSwapCooldown - time.Nanosecond)
		if w.tickAssistPetSwap(e) || e.pets.Battle != a || e.pets.Ride != ride ||
			st.fallen != e.pets.Pets[a] || !st.last.Equal(last) {
			t.Errorf("before cooldown: battle=%d ride=%d pending=%t last=%v", e.pets.Battle, e.pets.Ride, st.fallen != nil, st.last)
		}
		*now = last.Add(petSwapCooldown)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != b || e.pets.Ride != ride ||
			st.fallen != nil || !st.last.Equal(*now) {
			t.Errorf("at cooldown: battle=%d ride=%d pending=%t last=%v", e.pets.Battle, e.pets.Ride, st.fallen != nil, st.last)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during replacement")
	}
	if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != b || pets.Ride != ride {
		t.Fatalf("unexpected replacement receipt: %+v", pets)
	}
}

func TestAssistRetriesFallenPetWhenStandbyReturns(t *testing.T) {
	w, _, _ := setup(t)
	id, active, reserve, ride, _, client := petSwapOwner(t, w, "swapretry", proto.AssistConfig{PetSwapDown: true})
	w.PetState(id, reserve, "rest")
	winWithFallenPet(t, w, id, active, client)
	w.Do(func() {
		e := w.players[id]
		if w.tickAssistPetSwap(e) || e.pets.Battle != active || e.pets.Ride != ride {
			t.Errorf("unexpected swap without standby: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
		if e.assist.petSwap.fallen != e.pets.Pets[active] || !e.assist.petSwap.last.IsZero() {
			t.Error("no replacement should keep the fall pending without starting cooldown")
		}

		// Keep the periodic assist tick from running between these two operations.
		if !w.requestPetState(e, reserve, "standby") {
			t.Error("could not restore standby")
			return
		}
		if !w.tickAssistPetSwap(e) || e.pets.Battle != reserve || e.pets.Ride != ride || e.assist.petSwap.fallen != nil {
			t.Errorf("retry: battle=%d ride=%d pending=%t", e.pets.Battle, e.pets.Ride, e.assist.petSwap.fallen != nil)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during retry")
	}
	if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != reserve || pets.Ride != ride {
		t.Fatalf("unexpected retry receipt: %+v", pets)
	}
}

func TestAssistFallenPetRecoveryBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		short int
		swap  bool
	}{
		{"one HP below half", 1, true},
		{"first HP at or above half", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			id, active, reserve, ride, _, client := petSwapOwner(t, w, "swapheal", proto.AssistConfig{PetSwapDown: true})
			w.PetState(id, reserve, "rest")
			winWithFallenPet(t, w, id, active, client)
			w.Do(func() {
				e := w.players[id]
				p := e.pets.Pets[active]
				// Heal before the reserve returns, without an intervening assist tick.
				p.HP = (w.petMaxHP(p)+1)/2 - tc.short
				if !w.requestPetState(e, reserve, "standby") {
					t.Error("could not restore standby")
					return
				}
				want := active
				if tc.swap {
					want = reserve
				}
				swapped := w.tickAssistPetSwap(e)
				if swapped != tc.swap || e.pets.Battle != want || e.pets.Ride != ride {
					t.Errorf("swapped=%t battle=%d ride=%d, want %t/%d/%d", swapped, e.pets.Battle, e.pets.Ride, tc.swap, want, ride)
				}
				st := &e.assist.petSwap
				if st.fallen != nil || !st.last.IsZero() != tc.swap {
					t.Errorf("pending fall=%t cooldown=%t, want false/%t", st.fallen != nil, !st.last.IsZero(), tc.swap)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panicked during recovery")
			}
		})
	}
}

func winWithFallenPet(t *testing.T, w *World, id, a int, client *fakeClient) {
	t.Helper()
	foeSlot := battle.EnemySlot(0)
	tiger := petByTemp(t, w.game, 193)
	entered := false
	w.Do(func() {
		e := w.players[id]
		foe := enemyFighter(w, tiger, 1, foeSlot)
		foe.HP, foe.Tactics = 1, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet != a {
			return
		}
		entered = true
		ft.b.F[ft.slot+5].HP = 0
		player := ft.b.F[ft.slot]
		player.FixAtk, player.FixQuick = 2000, 2000
	})
	if !entered {
		t.Fatal("expected the battle pet to enter")
	}
	w.BattleCommand(id, "attack", foeSlot, -1)
	w.BattlePetCommand(id, -1, -1)
	if end, ok := find[*proto.BattleEnd](client.take()); !ok || end.Result != "win" {
		t.Fatalf("expected victory: %+v", end)
	}
	var fallen bool
	var hp int
	w.Do(func() {
		e := w.players[id]
		fallen = e.assist.petSwap.fallen == e.pets.Pets[a]
		hp = e.pets.Pets[a].HP
	})
	if !fallen || hp != 1 {
		t.Fatalf("the fall should be remembered: fallen=%v hp=%d", fallen, hp)
	}
}

func TestResidentUsesTheSameAutomaticPetSwap(t *testing.T) {
	w, _, game := setup(t)
	var skipReason string
	completed := false
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.placeOnFloor(e, 300, 356, 178, e.dir)
		here := game.Battle.AreaAt(e.floor, e.x, e.y)
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		if here == nil || pet == nil {
			skipReason = "fixture requires the Danna encounter and a battle pet"
			return
		}
		spare := -1
		for i := range e.pets.Pets {
			if e.pets.Pets[i] == nil && i != e.pets.Ride {
				spare = i
				break
			}
		}
		if spare < 0 {
			skipReason = "no free pet slot"
			return
		}
		set := func(p *Pet, raw int) {
			p.Level, p.Vital, p.Str, p.Tgh, p.Dex = 120, raw, raw, raw, raw
			p.HP, p.VariableAI = w.petMaxHP(p), 10000
		}
		reserve := *pet
		reserve.Items = nil
		e.pets.Pets[spare] = &reserve
		e.pets.Standby &^= 1 << spare
		set(pet, 1_000_000)
		set(&reserve, 1_000_000)
		r.practicePet, r.script, r.nativeRouteID, r.petSwap = nil, nil, "", nil

		// Off until the server enables it for residents.
		setPetHP(w, pet, 5)
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot {
			t.Error("residents swap only after EnableResidentPetSwap")
			return
		}
		w.EnableResidentPetSwap()
		// Defaults follow the disposition, and the same settings apply.
		for risk, want := range map[int]int{0: 40, 2: 30, 4: 20} {
			if got := residentPetSwapDefaults(residentDisposition{Risk: risk}); !got.enabled || got.hp != want || !got.down || !got.quality || got.ride {
				t.Errorf("risk %d defaults: %+v", risk, got)
				return
			}
		}
		// A script can reserve its battle pet. Releasing that choice must
		// allow relief on the same tick, without waiting for a cooldown.
		run := &residentScriptRun{}
		r.script = run
		ride := e.pets.Ride
		e.pets.Battle = spare
		if w.executeResidentScriptLine(e, run, "set", []string{"锁定战宠", strconv.Itoa(slot + 1)}) ||
			run.pc != 1 || !run.battleChosen || e.pets.Battle != slot {
			t.Error("script did not select the low pet")
			return
		}
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot || e.pets.Ride != ride {
			t.Error("assist changed the script's chosen pets")
			return
		}
		if w.executeResidentScriptLine(e, run, "set", []string{"锁定战宠", "0"}) ||
			run.pc != 2 || run.battleChosen || e.pets.Battle != slot {
			t.Error("unlock should release the choice without changing the battle pet")
			return
		}
		if !w.tickAssistPetSwap(e) || e.pets.Battle != spare || e.pets.Ride != ride {
			t.Errorf("after unlock: battle=%d ride=%d, want %d and %d", e.pets.Battle, e.pets.Ride, spare, ride)
			return
		}
		r.script = nil
		// The residents' normal choice leaves the swap alone for the cooldown.
		set(pet, 5_000_000)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != spare {
			t.Errorf("the normal pet choice undid the swap at once: battle=%d", e.pets.Battle)
			return
		}

		// Third check, residents only: the pet's level fits this area but its
		// stats do not hold it, and a carried pet does (#610).
		*now = now.Add(time.Hour)
		e.pets.Battle = slot
		set(pet, 100)
		set(&reserve, 1_000_000)
		if w.residentBattlePetQualityGap(e, here) == "" {
			skipReason = "the fixture pet is not diagnosed as too weak here"
			return
		}
		if !w.tickAssistPetSwap(e) || e.pets.Battle != spare || r.petSwap == nil || r.petSwap.area != here.Index {
			t.Errorf("the diagnosed pet should be swapped and the choice kept: battle=%d hold=%+v", e.pets.Battle, r.petSwap)
			return
		}
		// A pet being trained on purpose is never swapped out.
		*now = now.Add(time.Hour)
		r.petSwap = nil
		e.pets.Battle = slot
		r.practicePet = pet
		setPetHP(w, pet, 5)
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot {
			t.Error("a practice pet stays out")
			return
		}
		completed = true
	})
	if skipReason != "" && w.Panics() == 0 {
		t.Skip(skipReason)
	}
	if !completed || w.Panics() != 0 {
		t.Fatalf("resident swap callback completed=%t panics=%d", completed, w.Panics())
	}
}

func TestAssistPetSwapReorderDuringCooldown(t *testing.T) {
	w, _, game := setup(t)
	config := proto.AssistConfig{PetSwap: true, PetSwapHP: 30}
	id, active, preferred, ride, now, client := petSwapOwner(t, w, "swapedit", config)
	higher := givePet(t, w, id, petByTemp(t, game, 193), 22)
	w.PetState(id, higher, "standby")
	w.Do(func() {
		e := w.players[id]
		setPetHP(w, e.pets.Pets[active], 10)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != higher || e.pets.Ride != ride {
			t.Errorf("automatic ranking: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
			return
		}
		setPetHP(w, e.pets.Pets[active], 100)
		setPetHP(w, e.pets.Pets[higher], 10)
		*now = now.Add(petSwapCooldown - time.Second)
	})
	client.take()

	// Prefer the lower-level standby over the recovered original pet.
	config.PetSwapOrder = []int{preferred, active}
	w.ConfigureAssist(id, config)
	w.Do(func() {
		e := w.players[id]
		if w.tickAssistPetSwap(e) || e.pets.Battle != higher || e.pets.Ride != ride {
			t.Errorf("reordering bypassed cooldown: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
		*now = now.Add(time.Second)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != preferred || e.pets.Ride != ride {
			t.Errorf("at cooldown expiry: battle=%d ride=%d, want %d and %d", e.pets.Battle, e.pets.Ride, preferred, ride)
		}
	})
	if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != preferred || pets.Ride != ride || pets.Pets[higher].State != "standby" {
		t.Fatalf("unexpected pet swap receipt: %+v", pets)
	}
}

func TestAssistPetSwapRanksOnlyEligibleStandbys(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		ordered, tired, wantPreferred bool
		loyalty                       int
	}{
		{name: "default prefers higher level"},
		{name: "player order overrides level", ordered: true, wantPreferred: true},
		{name: "tired first choice skipped", ordered: true, tired: true},
		{name: "one below loyalty margin", ordered: true, loyalty: 59},
		{name: "exact loyalty margin", ordered: true, loyalty: 60, wantPreferred: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			id, active, preferred, ride, _, client := petSwapOwner(t, w, "swaporder", proto.AssistConfig{})
			higher := givePet(t, w, id, petByTemp(t, game, 193), 22)
			w.PetState(id, higher, "standby")
			config := proto.AssistConfig{PetSwap: true, PetSwapHP: 30}
			if tc.loyalty != 0 {
				config.PetSwapLoyalty = 50
			}
			if tc.ordered {
				config.PetSwapOrder = []int{ride, preferred, higher}
			}
			w.ConfigureAssist(id, config)
			client.take()
			want := higher
			if tc.wantPreferred {
				want = preferred
			}
			w.Do(func() {
				e := w.players[id]
				setPetHP(w, e.pets.Pets[active], 10)
				if tc.loyalty != 0 {
					first := e.pets.Pets[preferred]
					first.VariableAI = 0
					first.VariableAI = (tc.loyalty - w.petLoyalty(e, first)) * 100
					e.pets.Pets[higher].VariableAI = 10000
					if got := w.petLoyalty(e, first); got != tc.loyalty {
						t.Errorf("first choice loyalty=%d, want %d", got, tc.loyalty)
						return
					}
				}
				if tc.tired {
					setPetHP(w, e.pets.Pets[preferred], 40)
				}
				if !w.tickAssistPetSwap(e) || e.pets.Battle != want || e.pets.Ride != ride {
					t.Errorf("battle=%d ride=%d, want %d and %d", e.pets.Battle, e.pets.Ride, want, ride)
				}
			})
			if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != want || pets.Ride != ride || pets.Pets[active].State != "standby" {
				t.Fatalf("unexpected pet swap receipt: %+v", pets)
			}
		})
	}
}

func TestAssistPetSwapSameLevelStandbys(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		firstHP, firstAI, secondAI int
	}{
		{"HP share beats raw HP and loyalty", 75, 10000, -1000},
		{"loyalty breaks equal HP share", 100, -1000, 10000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			id, active, first, ride, _, client := petSwapOwner(t, w, "swaptie", proto.AssistConfig{PetSwapHP: 30})
			second := givePet(t, w, id, petByTemp(t, game, 193), 18)
			w.PetState(id, second, "standby")
			client.take()
			w.Do(func() {
				e := w.players[id]
				a, b := e.pets.Pets[first], e.pets.Pets[second]
				a.Vital += 10000 // Give the first slot more raw HP even at 75%.
				a.VariableAI, b.VariableAI = tc.firstAI, tc.secondAI
				setPetHP(w, a, tc.firstHP)
				setPetHP(w, b, 100)
				setPetHP(w, e.pets.Pets[active], 10)
				la, lb := w.petLoyalty(e, a), w.petLoyalty(e, b)
				st := w.assistPetSwap(e)
				if !w.petSwapEligible(e, st, first) || !w.petSwapEligible(e, st, second) ||
					a.Level != b.Level || a.HP <= b.HP || la == lb || (la > lb) != (tc.firstAI > tc.secondAI) {
					t.Errorf("invalid tie fixture: HP %d/%d loyalty %d/%d", a.HP, b.HP, la, lb)
					return
				}
				if !w.tickAssistPetSwap(e) || e.pets.Battle != second || e.pets.Ride != ride {
					t.Errorf("battle=%d ride=%d, want %d and %d", e.pets.Battle, e.pets.Ride, second, ride)
				}
			})
			if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != second || pets.Ride != ride || pets.Pets[active].State != "standby" || pets.Pets[first].State != "standby" {
				t.Fatalf("unexpected pet swap receipt: %+v", pets)
			}
		})
	}
}

func setSwapLoyalty(t *testing.T, w *World, e *entity, slot, value int) {
	t.Helper()
	pet := e.pets.Pets[slot]
	pet.VariableAI = 0
	pet.VariableAI = (value - w.petLoyalty(e, pet)) * 100
	if got := w.petLoyalty(e, pet); got != value {
		t.Errorf("loyalty %d want %d", got, value)
	}
}

func TestAssistPetSwapCombinedThresholds(t *testing.T) {
	for _, trigger := range []string{"HP", "loyalty"} {
		t.Run(trigger, func(t *testing.T) {
			w, _, _ := setup(t)
			id, active, reserve, ride, _, client := petSwapOwner(t, w, "swapboth", proto.AssistConfig{PetSwapHP: 40, PetSwapLoyalty: 50})
			w.Do(func() {
				e := w.players[id]
				out, waiting := e.pets.Pets[active], e.pets.Pets[reserve]
				out.HP = (w.petMaxHP(out)*40 + 99) / 100
				minHP := (w.petMaxHP(waiting)*60 + 99) / 100
				waiting.HP = minHP
				setSwapLoyalty(t, w, e, active, 50)
				setSwapLoyalty(t, w, e, reserve, 60)
				// Trigger one check while the reserve falls short on the other.
				if trigger == "HP" {
					out.HP--
					setSwapLoyalty(t, w, e, reserve, 59)
				} else {
					setSwapLoyalty(t, w, e, active, 49)
					waiting.HP--
				}
				if w.tickAssistPetSwap(e) || e.pets.Battle != active || e.pets.Ride != ride {
					t.Error("selected a standby meeting only one recovery threshold")
					return
				}
				waiting.HP = minHP
				setSwapLoyalty(t, w, e, reserve, 60)
				if !w.tickAssistPetSwap(e) || e.pets.Battle != reserve || e.pets.Ride != ride {
					t.Errorf("eligible standby: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
			if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != reserve || pets.Ride != ride || pets.Pets[active].State != "standby" {
				t.Error("missing battle, ride or standby receipt")
			}
		})
	}
}

func TestAssistPetSwapLoyaltyCeiling(t *testing.T) {
	for _, line := range []int{89, 90, 91, 100} {
		t.Run(strconv.Itoa(line), func(t *testing.T) {
			w, _, _ := setup(t)
			id, active, reserve, ride, _, cl := petSwapOwner(t, w, "swaplimit", proto.AssistConfig{PetSwapLoyalty: line})
			w.Do(func() {
				e := w.players[id]
				setSwapLoyalty(t, w, e, active, line)
				setSwapLoyalty(t, w, e, reserve, 100)
				if w.tickAssistPetSwap(e) {
					t.Error("swapped at the trigger line")
					return
				}
				setSwapLoyalty(t, w, e, active, line-1)
				required := min(100, line+10)
				setSwapLoyalty(t, w, e, reserve, required-1)
				if w.tickAssistPetSwap(e) {
					t.Error("reserve below the margin was selected")
					return
				}
				setSwapLoyalty(t, w, e, reserve, required)
				if !w.tickAssistPetSwap(e) || e.pets.Battle != reserve || e.pets.Ride != ride {
					t.Errorf("line=%d reserve=%d battle=%d ride=%d", line, required, e.pets.Battle, e.pets.Ride)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
			if pets, ok := findLast[*proto.Pets](cl.take()); !ok || pets.Battle != reserve || pets.Ride != ride || pets.Pets[active].State != "standby" {
				t.Error("missing battle, ride or standby receipt")
			}
		})
	}
}

func TestAssistPetSwapHPBoundaries(t *testing.T) {
	for _, tc := range []struct{ trigger, required int }{{30, 50}, {95, 100}} {
		t.Run(strconv.Itoa(tc.trigger), func(t *testing.T) {
			w, _, _ := setup(t)
			id, active, reserve, ride, _, client := petSwapOwner(t, w, "swaphpline", proto.AssistConfig{PetSwapHP: tc.trigger})
			w.Do(func() {
				e := w.players[id]
				out, waiting := e.pets.Pets[active], e.pets.Pets[reserve]
				// The first whole HP meeting a percentage may be above the exact line.
				out.HP = (w.petMaxHP(out)*tc.trigger + 99) / 100
				waiting.HP = w.petMaxHP(waiting)
				if w.tickAssistPetSwap(e) || e.pets.Battle != active || e.pets.Ride != ride {
					t.Error("a battle pet meeting the HP line should stay")
					return
				}
				out.HP--
				waiting.HP = (w.petMaxHP(waiting)*tc.required+99)/100 - 1
				if w.tickAssistPetSwap(e) || e.pets.Battle != active || e.pets.Ride != ride {
					t.Error("reserve one HP short of recovery was selected")
					return
				}
				waiting.HP++
				if !w.tickAssistPetSwap(e) || e.pets.Battle != reserve || e.pets.Ride != ride {
					t.Errorf("at %d%% recovery: battle=%d ride=%d", tc.required, e.pets.Battle, e.pets.Ride)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
			if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != reserve || pets.Ride != ride || pets.Pets[active].State != "standby" {
				t.Fatalf("unexpected pet swap receipt: %+v", pets)
			}
		})
	}
}

func TestAssistManualSwapAfterFall(t *testing.T) {
	w, _, _ := setup(t)
	id, active, reserve, ride, _, client := petSwapOwner(t, w, "swapmanual", proto.AssistConfig{PetSwapDown: true})
	w.PetState(id, reserve, "rest")
	winWithFallenPet(t, w, id, active, client)
	w.Do(func() {
		e := w.players[id]
		st := &e.assist.petSwap
		if !w.requestPetState(e, reserve, "battle") || e.pets.Battle != reserve {
			t.Error("manual replacement failed")
			return
		}
		if w.tickAssistPetSwap(e) || st.fallen != nil || !st.last.IsZero() || e.pets.Battle != reserve || e.pets.Ride != ride {
			t.Error("manual replacement should clear the pending fall without an automatic swap")
			return
		}

		// Returning the 1 HP pet with a healthy standby must not replay the old fall.
		if !w.requestPetState(e, active, "battle") || !w.requestPetState(e, reserve, "standby") {
			t.Error("could not restore the original lineup")
			return
		}
		if w.tickAssistPetSwap(e) || !st.last.IsZero() || e.pets.Battle != active || e.pets.Ride != ride {
			t.Errorf("unexpected swap after manual return: battle=%d ride=%d last=%v", e.pets.Battle, e.pets.Ride, st.last)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during manual replacement")
	}
	if pets, ok := findLast[*proto.Pets](client.take()); !ok || pets.Battle != active || pets.Ride != ride || pets.Pets[reserve].State != "standby" {
		t.Error("missing manual return receipt with original battle, ride and standby pets")
	}
}

func TestAssistRapidManualSwapAfterFall(t *testing.T) {
	w, _, _ := setup(t)
	id, active, reserve, ride, _, client := petSwapOwner(t, w, "swaprapid", proto.AssistConfig{PetSwapDown: true})
	w.PetState(id, reserve, "rest")
	winWithFallenPet(t, w, id, active, client)

	// Keep the periodic assist from observing either intermediate lineup.
	w.Do(func() {
		e := w.players[id]
		st := &e.assist.petSwap
		// Rejection, changing standby and reselecting the same fighter must keep the fall.
		if w.requestPetState(e, ride, "battle") || !w.requestPetState(e, reserve, "standby") ||
			!w.requestPetState(e, active, "battle") ||
			st.fallen != e.pets.Pets[active] || e.pets.Battle != active {
			t.Error("unrelated requests lost the pending fall")
			return
		}
		// Leaving the slot empty briefly does not give it to another pet.
		for _, state := range []string{"rest", "standby"} {
			if !w.requestPetState(e, active, state) || e.pets.Battle != -1 ||
				!w.requestPetState(e, active, "battle") || st.fallen != e.pets.Pets[active] {
				t.Errorf("reselecting the same pet after %s lost the pending fall", state)
				return
			}
		}
		if !w.requestPetState(e, reserve, "battle") || e.pets.Battle != reserve || st.fallen != nil {
			t.Error("successful replacement should retire the fall immediately")
		}
		if !w.requestPetState(e, active, "battle") || !w.requestPetState(e, reserve, "standby") ||
			e.pets.Battle != active || e.pets.Standby&(1<<reserve) == 0 {
			t.Error("expected the original fighter and a ready replacement")
			return
		}
		if w.tickAssistPetSwap(e) || e.assist.petSwap.fallen != nil || !e.assist.petSwap.last.IsZero() || e.pets.Battle != active || e.pets.Ride != ride {
			t.Error("the old fall overrode the player's rapid manual return")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during rapid manual replacement")
	}
}

func TestAssistDefersFallenPetUntilWindowCloses(t *testing.T) {
	checkDeferredFallenPet(t, false)
}

func TestAssistDefersFallenPetUntilTradeCancelled(t *testing.T) {
	checkDeferredFallenPet(t, true)
}

func checkDeferredFallenPet(t *testing.T, trading bool) {
	t.Helper()
	w, _, _ := setup(t)
	id, active, reserve, ride, now, client := petSwapOwner(t, w, "swapwindow", proto.AssistConfig{PetSwapDown: true})
	var peerID int
	if trading {
		peer, _ := petOwner(t, w, w.db, "swappeer", 30, 100)
		peerID = int(peer.ID)
	}
	w.Do(func() { w.players[id].assist.petSwap.last = *now })
	winWithFallenPet(t, w, id, active, client)
	w.Do(func() {
		e := w.players[id]
		st := &e.assist.petSwap
		last := *now
		*now = last.Add(petSwapCooldown)
		if trading {
			w.openTrade(e, w.players[peerID])
		} else {
			e.window = &npcWindow{}
		}
		for range 2 {
			if w.tickAssistPetSwap(e) || (trading && e.trade == nil) || e.pets.Battle != active || e.pets.Ride != ride ||
				st.fallen != e.pets.Pets[active] || !st.last.Equal(last) {
				t.Errorf("before close: battle=%d ride=%d pending=%t last=%v", e.pets.Battle, e.pets.Ride, st.fallen != nil, st.last)
			}
		}
		if trading {
			w.tradeCancel(w.players[peerID])
			if e.trade != nil || w.players[peerID].trade != nil {
				t.Error("trade still open after peer cancelled")
			}
		} else {
			e.window = nil
		}
		if !w.tickAssistPetSwap(e) || w.tickAssistPetSwap(e) || e.pets.Battle != reserve ||
			e.pets.Ride != ride || st.fallen != nil || !st.last.Equal(*now) {
			t.Errorf("after close: battle=%d ride=%d pending=%t last=%v", e.pets.Battle, e.pets.Ride, st.fallen != nil, st.last)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during deferred replacement")
	}
}

func TestAssistDefersFallenPetUntilTradeSettles(t *testing.T) {
	w, db, _ := setup(t)
	id, active, reserve, ride, now, client := petSwapOwner(t, w, "swapdeal", proto.AssistConfig{PetSwapDown: true})
	peer, _ := petOwner(t, w, db, "swapbuyer", 30, 100)
	peerID := int(peer.ID)
	last := *now
	w.Do(func() { w.players[id].assist.petSwap.last = last })
	winWithFallenPet(t, w, id, active, client)
	w.Do(func() {
		*now = last.Add(petSwapCooldown)
		e, buyer := w.players[id], w.players[peerID]
		e.char.Gold, buyer.char.Gold = 10, 50
		w.openTrade(e, buyer)
	})
	w.Trade(peerID, "gold", 0, 20)
	w.Trade(peerID, "lock", 0, 0)
	w.Trade(id, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Do(func() {
		e, buyer := w.players[id], w.players[peerID]
		st := &e.assist.petSwap
		if e.trade == nil || e.trade != buyer.trade {
			t.Error("trade closed before peer confirmation")
			return
		}
		me, other := e.trade.side(e)
		if !me.ok || other.ok || w.tickAssistPetSwap(e) || e.pets.Battle != active || e.pets.Ride != ride ||
			st.fallen != e.pets.Pets[active] || !st.last.Equal(last) || e.char.Gold != 10 || buyer.char.Gold != 50 {
			t.Error("expected pending swap and unsettled gold after one confirmation")
		}
	})
	client.take()
	w.Trade(peerID, "ok", 0, 0)
	w.Do(func() {
		e, buyer := w.players[id], w.players[peerID]
		st := &e.assist.petSwap
		if e.trade != nil || buyer.trade != nil || e.char.Gold != 30 || buyer.char.Gold != 30 {
			t.Errorf("expected completed trade, balances %d/%d", e.char.Gold, buyer.char.Gold)
		}
		// A field recovery tick may already have swapped between Trade and Do.
		w.tickAssistPetSwap(e)
		if w.tickAssistPetSwap(e) || e.pets.Battle != reserve ||
			e.pets.Ride != ride || st.fallen != nil || !st.last.Equal(*now) {
			t.Errorf("after settlement: battle=%d ride=%d pending=%t last=%v", e.pets.Battle, e.pets.Ride, st.fallen != nil, st.last)
		}
	})
	if got := strings.Count(fmtMsgs(client.take()), "换上"); got != 1 {
		t.Errorf("got %d swap notices after settlement, want one", got)
	}
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestAssistTradedStandbyAfterFall(t *testing.T) {
	t.Run("one standby", func(t *testing.T) { tradeStandbyAfterFall(t, false) })
	t.Run("both standby", func(t *testing.T) { tradeStandbyAfterFall(t, true) })
}

func tradeStandbyAfterFall(t *testing.T, peerStandby bool) {
	t.Helper()
	w, db, game := setup(t)
	id, active, reserve, ride, now, client := petSwapOwner(t, w, "swapoffer", proto.AssistConfig{PetSwapDown: true})
	peer, _ := petOwner(t, w, db, "swappeer", 30, 100)
	peerID := int(peer.ID)
	offer := givePet(t, w, peerID, petByTemp(t, game, 193), 17)
	last := *now
	w.Do(func() {
		w.players[peerID].pets.Pets[offer].VariableAI = 10000
		w.players[id].assist.petSwap.last = last
	})
	if peerStandby {
		w.PetState(peerID, offer, "standby")
	}
	winWithFallenPet(t, w, id, active, client)
	w.Do(func() {
		if w.players[id].pets.Standby&(1<<reserve) == 0 || (w.players[peerID].pets.Standby&(1<<offer) != 0) != peerStandby {
			t.Error("unexpected standby flags before trade")
		}
		*now = last.Add(petSwapCooldown)
		w.openTrade(w.players[id], w.players[peerID])
	})
	w.Trade(id, "pet", reserve, 0)
	w.Trade(peerID, "pet", offer, 0)
	w.Trade(id, "lock", 0, 0)
	w.Trade(peerID, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Trade(peerID, "ok", 0, 0)
	w.Do(func() {
		e, other := w.players[id], w.players[peerID]
		in, out := e.pets.Pets[reserve], other.pets.Pets[offer]
		if e.trade != nil || other.trade != nil || in == nil || in.Level != 17 || out == nil || out.Level != 18 {
			t.Error("expected the two pets to trade places")
			return
		}
		if other.pets.Standby&(1<<offer) != 0 {
			t.Error("peer received a replacement pet marked standby")
		}
		// Standby belongs to the outgoing pet, not its slot.
		st := &e.assist.petSwap
		if e.pets.Standby&(1<<reserve) != 0 || w.tickAssistPetSwap(e) || e.pets.Battle != active ||
			e.pets.Ride != ride || st.fallen != e.pets.Pets[active] || !st.last.Equal(last) {
			t.Error("replacement inherited standby or consumed the pending swap")
		}
		if !w.requestPetState(e, reserve, "standby") || !w.tickAssistPetSwap(e) || w.tickAssistPetSwap(e) ||
			e.pets.Battle != reserve || e.pets.Ride != ride || st.fallen != nil || !st.last.Equal(*now) {
			t.Error("expected exactly one swap after marking the new pet standby")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during pet exchange")
	}
}

func TestAssistToggleAfterFall(t *testing.T) {
	for _, tc := range []struct {
		name    string
		config  proto.AssistConfig
		reorder bool
	}{
		{"swap off", proto.AssistConfig{PetSwapDown: true}, false},
		{"down off", proto.AssistConfig{PetSwap: true}, false},
		{"change order while off", proto.AssistConfig{PetSwapDown: true}, true},
		{"clear order while off", proto.AssistConfig{PetSwap: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			on := proto.AssistConfig{PetSwap: true, PetSwapDown: true}
			id, active, reserve, ride, now, client := petSwapOwner(t, w, "swaptoggle", on)
			w.PetState(id, reserve, "rest")
			winWithFallenPet(t, w, id, active, client)
			w.ConfigureAssist(id, tc.config)
			want := reserve
			if tc.reorder {
				higher := givePet(t, w, id, petByTemp(t, game, 193), 22)
				off := tc.config
				off.PetSwapOrder = []int{reserve, higher}
				if off.PetSwap {
					want = higher // Clearing the list restores automatic ranking.
				} else {
					off.PetSwapOrder = []int{higher, reserve}
					on.PetSwapOrder = []int{reserve, higher}
				}
				w.ConfigureAssist(id, off)
				w.PetState(id, higher, "standby")
			}
			w.PetState(id, reserve, "standby")
			w.Do(func() {
				e := w.players[id]
				st := &e.assist.petSwap
				if w.tickAssistPetSwap(e) || e.pets.Battle != active || e.pets.Ride != ride ||
					st.fallen != e.pets.Pets[active] || !st.last.IsZero() {
					t.Error("disabled trigger should leave the fall pending without cooldown")
				}
			})

			w.ConfigureAssist(id, on)
			w.Do(func() {
				e := w.players[id]
				// A periodic tick may already have acted after ConfigureAssist.
				w.tickAssistPetSwap(e)
				st := &e.assist.petSwap
				if e.pets.Battle != want || e.pets.Ride != ride || st.fallen != nil || !st.last.Equal(*now) {
					t.Error("expected the pending swap and cooldown on re-enable")
				}
				*now = now.Add(petSwapCooldown)
				if w.tickAssistPetSwap(e) || e.pets.Battle != want || e.pets.Ride != ride {
					t.Error("the same fall triggered a second swap")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic during swap toggle")
			}
			swaps := 0
			for _, msg := range client.take() {
				if m, ok := msg.(*proto.ChatMsg); ok && strings.Contains(m.Text, "【辅助】") && strings.Contains(m.Text, "换上") {
					swaps++
				}
			}
			if swaps != 1 {
				t.Fatalf("got %d swap notices, want one", swaps)
			}
		})
	}
}
