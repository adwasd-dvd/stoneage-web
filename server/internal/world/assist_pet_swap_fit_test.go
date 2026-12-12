package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// petSwapFitResident is a Lv.60 resident standing in an encounter area whose
// monsters average at least Lv.30, with its battle pet in slot and a copy of
// that pet in spare (#652).
func petSwapFitResident(t *testing.T, w *World) (e *entity, now *time.Time, here *data.EncountArea, slot, spare int, main, reserve *Pet) {
	t.Helper()
	e, now, _ = decisionResident(t, w, "")
	slot = e.pets.Battle
	main = w.petAt(e, slot)
	if main == nil {
		t.Skip("the fixture resident has no battle pet")
	}
	bd := w.game.Battle
	for i := range bd.Areas {
		a := &bd.Areas[i]
		if a.ProbMax <= 0 || w.game.Floors[a.Floor] == nil {
			continue
		}
		x, y := (a.X1+a.X2)/2, (a.Y1+a.Y2)/2
		if bd.AreaAt(a.Floor, x, y) != a {
			continue
		}
		if q := w.residentPetQualityAgainst(e, main, a); q.known && q.level >= 30 && q.level <= 70 {
			w.placeOnFloor(e, a.Floor, x, y, e.dir)
			here = a
			break
		}
	}
	if here == nil || w.game.Battle.AreaAt(e.floor, e.x, e.y) != here {
		t.Skip("no Lv.30–70 encounter area to stand in")
	}
	spare = -1
	for i := range e.pets.Pets {
		if e.pets.Pets[i] == nil && i != e.pets.Ride {
			spare = i
			break
		}
	}
	if spare < 0 {
		t.Skip("no free pet slot")
	}
	copyPet := *main
	copyPet.Items = nil
	reserve = &copyPet
	e.pets.Pets[spare] = reserve
	e.pets.Standby &^= 1 << spare
	r := e.aiActor.resident
	r.practicePet, r.abuPracticePet, r.script, r.nativeRouteID, r.petSwap = nil, nil, nil, "", nil
	return
}

func setSwapPet(w *World, p *Pet, level, raw int) {
	p.Level, p.Vital, p.Str, p.Tgh, p.Dex = level, raw, raw, raw, raw
	p.HP, p.VariableAI = w.petMaxHP(p), 10000
}

// The #652 case: a Lv.60 resident's main pet falls and the only other pet
// is a Lv.6 catch. The assist does not send it out; the resident decides.
func TestResidentPetSwapSkipsAPetThatCannotHoldTheArea(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, here, slot, spare, main, reserve := petSwapFitResident(t, w)
		r := e.aiActor.resident
		setSwapPet(w, main, 60, 1_000_000)
		setSwapPet(w, reserve, 6, 50)
		if w.residentPetFightsAt(e, reserve, here) || !w.residentPetFightsAt(e, main, here) {
			t.Skip("the fixture pets do not split on this area")
		}
		w.EnableResidentPetSwap()
		st := &e.assist.petSwap
		if w.assistPetSwap(e) == nil {
			t.Fatal("the assist should be on for the resident")
		}
		st.fallen, main.HP = main, 1
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot {
			t.Fatalf("a Lv.6 pet must not replace the fallen main pet here: battle=%d", e.pets.Battle)
		}
		if reserve.AutoSwap || st.declined.IsZero() {
			t.Fatalf("the resident should untick the weak pet and note the handback: autoSwap=%v", reserve.AutoSwap)
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle == spare {
			t.Fatal("the resident's own choice must not send the weak pet out either")
		}

		// Levelling that pet on purpose: a low pet is the point.
		e.pets.Battle = slot
		r.abuPracticePet, r.abuPracticeTarget, r.abuPracticeRouteUntil = reserve, 20, now.Add(time.Hour)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != spare || !reserve.AutoSwap {
			t.Fatalf("a pet the resident is levelling may go out: battle=%d", e.pets.Battle)
		}
		// And then the assist leaves it out, even at low HP.
		*now = now.Add(time.Hour)
		setPetHP(w, reserve, 5)
		if w.tickAssistPetSwap(e) || e.pets.Battle != spare {
			t.Fatal("the assist must not take out a pet the resident is levelling")
		}
	})
}

// The assist and the resident's own pet choice use one judgement: the
// normal choice does not send out a pet the assist would not, and does not
// swap back a pet the assist sent.
func TestResidentPetChoiceSharesTheSwapJudgement(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, here, slot, spare, main, reserve := petSwapFitResident(t, w)
		// A Lv.1 pet with huge stats: the highest value, but far below the
		// area's monsters.
		setSwapPet(w, main, 60, 200_000)
		setSwapPet(w, reserve, 1, 5_000_000)
		if w.residentPetFitsArea(e, reserve, here) || !w.residentPetFightsAt(e, main, here) {
			t.Skip("the fixture pets do not split on this area")
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle != spare {
			t.Skip("without the assist the normal choice keeps the main pet anyway")
		}
		e.pets.Battle = slot
		w.EnableResidentPetSwap()
		*now = now.Add(time.Hour)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot || reserve.AutoSwap {
			t.Fatalf("with the assist on the normal choice keeps to pets that hold the area: battle=%d", e.pets.Battle)
		}

		// The reserve grows into the area: the assist sends it out when the
		// main pet runs low, and the normal choice keeps it once the main
		// pet has recovered, because both rank by the same value.
		setSwapPet(w, reserve, 60, 5_000_000)
		if !w.residentPetFightsAt(e, reserve, here) {
			t.Skip("the strong reserve does not hold the area")
		}
		setPetHP(w, main, 5)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != spare {
			t.Fatalf("the low main pet should be relieved by a pet that holds the area: battle=%d", e.pets.Battle)
		}
		setPetHP(w, main, 100)
		for range 3 {
			*now = now.Add(2 * petSwapCooldown)
			w.improveResidentBattlePet(e)
			if w.tickAssistPetSwap(e) {
				t.Fatal("no further automatic swap expected")
			}
			if e.pets.Battle != spare {
				t.Fatalf("the normal choice swapped back: battle=%d", e.pets.Battle)
			}
		}
	})
}

// Each hit in the pet estimate carries BATTLE_AttrCalc's element factor.
func TestResidentPetDuelCountsElements(t *testing.T) {
	if f := battle.AttrFactor([4]int{}, [4]int{}); f != 1 {
		t.Fatalf("neutral on neutral is 1, got %v", f)
	}
	fire, water, wind := [4]int{2: 100}, [4]int{1: 100}, [4]int{3: 100}
	near := func(a, b float64) bool { return a > b-.001 && a < b+.001 }
	if f := battle.AttrFactor(fire, wind); !near(f, 1.5) {
		t.Fatalf("fire on wind is 1.5, got %v", f)
	}
	if f := battle.AttrFactor(fire, water); !near(f, .6) {
		t.Fatalf("fire on water is 0.6, got %v", f)
	}
	pet := residentCombatStats{atk: 100, def: 60, quick: 50, hp: 300}
	monster := residentCombatStats{atk: 100, def: 60, quick: 60, hp: 300}
	if residentPetWinsDuel(pet, monster) {
		t.Fatal("an equal but slower pet should lose without an element edge")
	}
	pet.attr = fire
	monster.attr = wind
	if !residentPetWinsDuel(pet, monster) {
		t.Fatal("a fire pet should beat an otherwise equal wind monster")
	}
	monster.attr = water
	if residentPetWinsDuel(pet, monster) {
		t.Fatal("a fire pet should lose to an otherwise equal water monster")
	}
}

// Codex on #661: where the assist keeps the current pet, so does the
// resident's normal choice, even when a carried pet scores far higher.
func TestResidentPetChoiceKeepsThePetWhereTheAssistWould(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, here, slot, spare, main, reserve := petSwapFitResident(t, w)
		r := e.aiActor.resident
		setSwapPet(w, main, 60, 200_000)
		setSwapPet(w, reserve, 60, 5_000_000)
		if !w.residentPetFightsAt(e, reserve, here) {
			t.Skip("the strong reserve does not hold the area")
		}
		// Baseline without the assist: the reserve goes out.
		w.improveResidentBattlePet(e)
		if e.pets.Battle != spare {
			t.Skip("the normal choice keeps the main pet anyway")
		}
		e.pets.Battle = slot
		w.EnableResidentPetSwap()

		// 1. An Abu practice plan is raising the current pet: both keep it.
		*now = now.Add(time.Hour)
		r.abuPracticePet, r.abuPracticeTarget, r.abuPracticeRouteUntil = main, 70, now.Add(time.Hour)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot {
			t.Fatalf("the normal choice must keep a pet being levelled: battle=%d", e.pets.Battle)
		}
		setPetHP(w, main, 5)
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot {
			t.Fatal("the assist must keep a pet being levelled")
		}
		setPetHP(w, main, 100)
		r.abuPracticePet, r.abuPracticeTarget, r.abuPracticeRouteUntil = nil, 0, time.Time{}

		// 2. The area it fights in next is unknown: both keep the pet.
		bd := w.game.Battle
		moved := false
		for floor := range w.game.Floors {
			if bd.AreaAt(floor, 1, 1) == nil {
				w.placeOnFloor(e, floor, 1, 1, e.dir)
				moved = true
				break
			}
		}
		r.training.assigned, r.training.start = false, time.Time{}
		if !moved || w.residentPetSwapArea(e) != nil {
			t.Skip("no spot outside every encounter area")
		}
		*now = now.Add(time.Hour)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot {
			t.Fatalf("with no known area the normal choice must keep the pet: battle=%d", e.pets.Battle)
		}
		setPetHP(w, main, 5)
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot || reserve.AutoSwap {
			t.Fatal("with no known area the assist must not swap either")
		}
		// Back in the area, both send out the pet that holds it.
		setPetHP(w, main, 100)
		w.placeOnFloor(e, here.Floor, (here.X1+here.X2)/2, (here.Y1+here.Y2)/2, e.dir)
		*now = now.Add(time.Hour)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != spare {
			t.Fatalf("in a known area the stronger pet that holds it goes out: battle=%d", e.pets.Battle)
		}
	})
}
