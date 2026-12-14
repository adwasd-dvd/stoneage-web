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
		if w.residentSwapCandidate(e, spare) || st.declined.IsZero() {
			t.Fatal("the weak pet must not be a candidate, and the handback should be noted")
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle == spare {
			t.Fatal("the resident's own choice must not send the weak pet out either")
		}

		// Levelling that pet on purpose: a low pet is the point.
		e.pets.Battle = slot
		r.abuPracticePet, r.abuPracticeTarget, r.abuPracticeRouteUntil = reserve, 20, now.Add(time.Hour)
		if !w.tickAssistPetSwap(e) || e.pets.Battle != spare {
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
		if e.pets.Battle != slot || w.residentSwapCandidate(e, spare) {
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
		if w.tickAssistPetSwap(e) || e.pets.Battle != slot || w.residentSwapCandidate(e, spare) {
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

// petSwapAreaNear finds an encounter area whose usual monster level is within
// [lo, hi] and that the resident can stand in, with a centre tile for it.
func petSwapAreaNear(w *World, e *entity, pet *Pet, lo, hi int) (*data.EncountArea, int, int) {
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
		if q := w.residentPetQualityAgainst(e, pet, a); q.known && q.level >= lo && q.level <= hi {
			return a, x, y
		}
	}
	return nil, 0, 0
}

// Codex on #661: a resident joining a battle chooses its pet for that
// battle's area, not for the tile it joins from.
func TestResidentJoiningABattleChoosesThePetForItsArea(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, high, slot, spare, main, reserve := petSwapFitResident(t, w)
		// main: Lv.60, holds the battle's area. reserve: Lv.1 with huge
		// stats, the higher value, holding only a low area.
		setSwapPet(w, main, 60, 200_000)
		setSwapPet(w, reserve, 1, 5_000_000)
		low, x, y := petSwapAreaNear(w, e, reserve, 1, 15)
		if low == nil || !w.residentPetFightsAt(e, reserve, low) || w.residentPetFightsAt(e, reserve, high) ||
			!w.residentPetFightsAt(e, main, high) {
			t.Skip("no pair of areas with opposite pet fit")
		}
		w.EnableResidentPetSwap()
		// Standing in the low area, the normal choice takes the reserve.
		w.placeOnFloor(e, low.Floor, x, y, e.dir)
		*now = now.Add(time.Hour)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != spare {
			t.Skip("the normal choice keeps the main pet even in the low area")
		}
		// Joining a battle of the high area from the same tile: the pet is
		// chosen for the high area.
		e.pets.Battle = slot
		*now = now.Add(time.Hour)
		foe := enemyFighter(w, petByTemp(t, g, 193), 1, battle.EnemySlot(0))
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, high)
		if e.fight == nil {
			t.Fatal("expected a battle")
		}
		if e.fight.pet != slot || e.pets.Battle != slot {
			t.Fatalf("the pet must suit the battle's area: fight pet=%d battle=%d main=%d", e.fight.pet, e.pets.Battle, slot)
		}
		if e.aiActor.resident.petChoiceRoom != nil {
			t.Fatal("the battle area must only apply while joining")
		}
	})
}

// Codex on #661: after a low-HP or downed swap the normal choice keeps the
// assist's pick, also when battle value and speed affinity rank the two
// replacements in opposite order.
func TestResidentPetSwapStaysWhenValueAndTempoDisagree(t *testing.T) {
	for _, down := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			e, now, here, slot, spare, main, x := petSwapFitResident(t, w)
			r := e.aiActor.resident
			second := -1
			for i := range e.pets.Pets {
				if e.pets.Pets[i] == nil && i != e.pets.Ride && i != spare {
					second = i
					break
				}
			}
			if second < 0 {
				t.Skip("no second free pet slot")
			}
			yPet := *x
			y := &yPet
			e.pets.Pets[second] = y
			e.pets.Standby &^= 1 << second
			r.intent.Goal = "train" // speed affinity counts
			setSwapPet(w, main, 60, 1_000_000)
			// Build a pair: y matches the character's speed, x is slower but a
			// little stronger, so ranking by value alone and the normal choice
			// (value plus speed affinity) disagree.
			const base = 400_000
			setSwapPet(w, y, 60, base)
			y.Dex = base * 2
			y.HP = w.petMaxHP(y)
			dy, _ := w.petDerive(y)
			own := 0
			for step := 1 << 16; step > 0; step /= 2 { // raise the character's speed to y's
				for own < dy.Quick+20 && e.char.Dex < 1<<24 {
					e.char.Dex += step
					own, _ = w.residentMeleeSpeeds(e)
					if own >= dy.Quick+20 {
						e.char.Dex -= step
						own, _ = w.residentMeleeSpeeds(e)
						break
					}
				}
			}
			if own <= 0 {
				t.Skip("the fixture character has no melee initiative")
			}
			score, _ := w.residentPetChoiceScore(e)
			found := false
			for raw := base; raw <= base*4 && !found; raw += base / 100 {
				setSwapPet(w, x, 60, raw)
				x.Dex = 0
				x.HP = w.petMaxHP(x)
				fx, ax, sx := score(x)
				fy, ay, sy := score(y)
				if fx > fy {
					found = fy*100 >= fx*95 && ay >= ax+30 && sy > sx &&
						w.residentPetFightsAt(e, x, here) && w.residentPetFightsAt(e, y, here)
					if !found {
						t.Logf("first stronger x: fx=%d ax=%d sx=%d fy=%d ay=%d sy=%d own=%d", fx, ax, sx, fy, ay, sy, own)
						break
					}
				}
			}
			if !found {
				t.Skip("no pet pair with opposite value and speed ranking")
			}
			w.EnableResidentPetSwap()
			*now = now.Add(time.Hour)
			if down {
				e.assist.petSwap.fallen, main.HP = main, 1
			} else {
				setPetHP(w, main, 5)
			}
			if w.assistPetSwap(e) == nil || !w.tickAssistPetSwap(e) || e.pets.Battle == slot {
				t.Fatalf("down=%v: the assist should relieve the main pet", down)
			}
			picked := e.pets.Battle
			if picked != second {
				t.Fatalf("down=%v: the assist should pick by the normal choice's score: picked=%d want=%d", down, picked, second)
			}
			for range 3 {
				*now = now.Add(petSwapCooldown + time.Second)
				w.improveResidentBattlePet(e)
				if e.pets.Battle != picked {
					t.Fatalf("down=%v: the normal choice reversed the swap: battle=%d", down, e.pets.Battle)
				}
			}
		})
	}
}

// Codex on #661: a resident rescuing into a battle from another area, whose
// current pet has the higher general score but does not hold the battle's
// area, sends out a lower-scored reserve that does.
func TestResidentRescueSendsThePetThatHoldsTheRoomArea(t *testing.T) {
	w, db, g := setup(t)
	char, _ := petOwner(t, w, db, "rescued652", 30, 100)
	w.Do(func() {
		e, now, high, slot, spare, current, reserve := petSwapFitResident(t, w)
		setSwapPet(w, current, 1, 5_000_000) // huge stats, far below the battle's monsters
		setSwapPet(w, reserve, 60, 200_000)
		var low *data.EncountArea
		var lx, ly int
		bd := w.game.Battle
		for i := range bd.Areas { // prefer a low area on the battle's floor
			a := &bd.Areas[i]
			x, y := (a.X1+a.X2)/2, (a.Y1+a.Y2)/2
			if a.ProbMax <= 0 || a.Floor != high.Floor || bd.AreaAt(a.Floor, x, y) != a {
				continue
			}
			if w.residentPetFightsAt(e, current, a) {
				low, lx, ly = a, x, y
				break
			}
		}
		if low == nil {
			low, lx, ly = petSwapAreaNear(w, e, current, 1, 15)
		}
		if low == nil || !w.residentPetFightsAt(e, current, low) || w.residentPetFightsAt(e, current, high) ||
			!w.residentPetFightsAt(e, reserve, high) {
			t.Skip("no pair of areas with opposite pet fit")
		}
		score, _ := w.residentPetChoiceScore(e)
		if _, _, sc := score(current); func() bool { _, _, sr := score(reserve); return sc <= sr }() {
			t.Skip("the current pet does not have the higher general score")
		}
		w.EnableResidentPetSwap()
		*now = now.Add(time.Hour)
		w.placeOnFloor(e, low.Floor, lx, ly, e.dir)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot {
			t.Fatalf("in its own area the high-score pet stays out: battle=%d", e.pets.Battle)
		}

		// A player fights in the high area; the resident rescues from the low one.
		target := w.players[int(char.ID)]
		w.placeOnFloor(target, high.Floor, (high.X1+high.X2)/2, (high.Y1+high.Y2)/2, target.dir)
		foe := enemyFighter(w, petByTemp(t, g, 193), 1, battle.EnemySlot(0))
		w.startBattleEncounter(target, []*battle.Fighter{foe}, nil, nil, high)
		if target.fight == nil {
			t.Fatal("expected the player's battle")
		}
		if !w.rescueEntry(e, target) || e.fight == nil {
			t.Fatal("the resident should join the battle")
		}
		if e.fight.pet != spare {
			t.Fatalf("the pet sent into the room must hold its area: sent=%d reserve=%d current=%d", e.fight.pet, spare, slot)
		}
	})
}

func TestResidentPetSwapDeclineSummary(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _, slot, spare, _, reserve := petSwapFitResident(t, w)
		w.EnableResidentPetSwap()
		st := w.assistPetSwap(e)
		if st == nil {
			t.Fatal("swap disabled")
		}
		for i := range e.pets.Pets {
			if i != slot {
				e.pets.Pets[i] = nil
			}
		}
		check := func(want string) {
			t.Helper()
			var blocks petSwapBlocks
			if s := w.petSwapCandidate(e, st, &blocks); s != -1 || blocks.summary() != want {
				t.Fatalf("candidate %d, got %q want %q", s, blocks.summary(), want)
			}
		}
		check("没有其他宠物")
		e.pets.Pets[spare] = reserve
		setSwapPet(w, reserve, 6, 50)
		check("不适合此区1只")
		setSwapPet(w, reserve, 60, 1_000_000)
		reserve.HP = 1
		check("体力不足1只")
		reserve.HP = 0
		check("已倒下1只")
		reserve.Guard = true
		check("状态或用途受限1只")
		if got := (petSwapBlocks{"已倒下", "骑乘中", "已倒下"}).summary(); got != "已倒下2只、骑乘中1只" {
			t.Fatal(got)
		}
	})
}
