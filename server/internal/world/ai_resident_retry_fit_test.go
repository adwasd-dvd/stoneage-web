package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentRetryPairRechecksWeakPet(t *testing.T) {
	w, _, _ := setup(t)
	complete := false
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		area, retry := retryFixtureWest(t, w, e, now)
		pet := w.petAt(e, e.pets.Battle)
		pet.Mag, e.magic = nil, nil
		w.rnd = rand.New(rand.NewPCG(19, 23))
		for range 2 {
			if !w.residentRetryPairFits(e, area) {
				t.Fatal("strong pair declined")
			}
		}
		if pet.Mag != nil || e.magic != nil || w.rnd.Uint64() != rand.New(rand.NewPCG(19, 23)).Uint64() {
			t.Fatal("preview modified live combat state")
		}
		pet.Vital, pet.Tgh, pet.Str, pet.Dex = 100, 100, 100, 100
		pet.HP = w.petMaxHP(pet)
		if !w.residentReadyForDangerRetry(e) {
			t.Fatal("expected full health and loyalty")
		}
		if w.residentRetryPairFits(e, area) {
			t.Fatal("same level hid lethal pet exposure")
		}
		if _, ok := w.residentDangerRetryAt(e, area); ok || w.runResidentDangerRetry(e, retry, *now) {
			t.Fatal("stale acceptance")
		}
		if e.aiActor.resident.training.known[area.Index].UnsafeLoadout == nil {
			t.Fatal("lost report")
		}
		complete = true
	})
	if !complete {
		t.Fatal("world did not complete")
	}
}

func TestResidentRetryPairOpening(t *testing.T) {
	w, _, _ := setup(t)
	complete := false
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		attack := &data.Skill{ID: 541, Field: 1, Func: "PETSKILL_WildViolentAttack", Option: "攻%+100 防%-35 回避30", Target: data.MagicTargetOtherWithoutMyself}
		hp, quick := 210, 0
		try := func(atk int, skill *data.Skill) bool {
			b := battle.New(rand.New(rand.NewPCG(11, 7)))
			b.Add(&battle.Fighter{Player: true, Slot: 0, Atk: atk, Def: 10, HP: hp, MaxHP: hp, Quick: quick, Weapon: -1})
			pet := &battle.Fighter{Pet: true, Slot: 5, Quick: quick, Atk: 100, Def: 100, HP: 200, MaxHP: 200, Weapon: -1, Loyalty: 100}
			pet.Skills[0] = skill
			b.Add(pet)
			b.Add(&battle.Fighter{Slot: battle.EnemySlot(0), Atk: 25, Def: 119, HP: 200, MaxHP: 200, Weapon: -1})
			return w.residentRetrySurvives(e, b, 1)
		}
		if try(5, nil) || !try(160, nil) {
			t.Fatal("character assistance must change outcome")
		}
		if !try(5, attack) {
			t.Fatal("missing opening skill")
		}
		hp = 95
		if try(121, nil) {
			t.Fatal("slow pair cannot skip last counter")
		}
		quick = 100
		if !try(121, nil) {
			t.Fatal("fast pair with a clear finishing blow")
		}
		hp, quick = 210, 0
		attack.Field = 0
		if try(5, attack) {
			t.Fatal("unusable skill counted")
		}
		attack.Field = 1
		w.aiActors.adaptiveTraining = false
		if try(5, attack) {
			t.Fatal("disabled tactic counted")
		}
		complete = true
	})
	if !complete {
		t.Fatal("world did not complete")
	}
}

// Killing the first enemy before it attacks must not erase its ally's hit.
func TestResidentRetryPairSurvivingCounter(t *testing.T) {
	w, _, _ := setup(t)
	complete := false
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		for _, slow := range []bool{false, true} {
			b := battle.New(rand.New(rand.NewPCG(11, 7)))
			p := &battle.Fighter{Player: true, Slot: 0, Atk: 150, Quick: 90, HP: 500, MaxHP: 500, Weapon: -1}
			q := &battle.Fighter{Pet: true, Slot: 5, Atk: 150, Quick: 90, HP: 500, MaxHP: 500, Weapon: -1, Loyalty: 100}
			if slow {
				q.Quick = 1
			}
			b.Add(p)
			b.Add(q)
			first := &battle.Fighter{Slot: battle.EnemySlot(0), Atk: 40, Quick: 50, HP: 50, MaxHP: 50, Weapon: -1}
			other := &battle.Fighter{Slot: battle.EnemySlot(1), Atk: 20, Quick: 50, HP: 100, MaxHP: 100, Weapon: -1}
			b.Add(first)
			b.Add(other)
			want := b.EstimateNormalHit(other, p)
			if slow {
				want += residentConcentratedPressure(&fight{b: b}, p, -1)
			}
			if !w.residentRetrySurvives(e, b, 2) || p.MaxHP-p.HP != want || q.MaxHP-q.HP != want {
				t.Fatalf("slow=%v losses %d/%d want %d", slow, p.MaxHP-p.HP, q.MaxHP-q.HP, want)
			}
		}
		complete = true
	})
	if !complete {
		t.Fatal("world did not complete")
	}
}

func TestResidentRetryPairAreaPressure(t *testing.T) {
	w, _, _ := setup(t)
	complete := false
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(610, 13))
		e, _, _ := waitCapResident(t, w, false)
		a := w.residentEncounterArea(470)
		if a == nil {
			t.Fatal("missing training area")
		}
		w.placeOnFloor(e, 300, 424, 147, e.dir)
		e.char.Level = w.residentAreaMonsterLevel(e, a) + 3
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, e.char.Charm = 110, 110, 110, 110, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		q := w.petAt(e, e.pets.Battle)
		q.Level, q.VariableAI = e.char.Level, 10000
		for _, value := range []int{6000, 11000} {
			q.Vital, q.Str, q.Tgh, q.Dex = value, value, value, value
			q.HP = w.petMaxHP(q)
			if !w.residentReadyForDangerRetry(e) || w.residentRetryPairFits(e, a) != (value == 11000) {
				t.Fatalf("unexpected retry fit for pet base %d", value)
			}
		}
		complete = true
	})
	if !complete {
		t.Fatal("world did not complete")
	}
}
