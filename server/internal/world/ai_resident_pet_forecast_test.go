package world

import (
	"testing"
	"time"
)

func TestResidentPetForecastUsesSameTargetAndNativeLevelCap(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		pet := w.petFromEnemy(game.Battle.Enemies[983])
		pet.Level, pet.GetLevel = 40, 40
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 1200, 800, 650, 530
		forecast := w.residentPetForecast(pet)
		grow := w.petExt(pet).Grow
		base := derive100([4]float64{1200, 800, 650, 530})
		if forecast.At120.Level != 120 || forecast.At140.Level != 140 ||
			forecast.At140.Attack != (base[0]+100*grow[0])/100 || forecast.At120.HP != (base[3]+80*grow[3])/100 {
			t.Fatalf("incorrect rank and current base projection: %+v / %+v", forecast.At120, forecast.At140)
		}
		pet.LimitLevel = 110
		limited := w.residentPetForecast(pet)
		if limited.At120.Level != 110 || *limited.At120 != *limited.At140 {
			t.Fatalf("forecast exceeded native cap: %+v", limited)
		}
		pet.GetLevel, pet.Trans, pet.Level, pet.LimitLevel = 46, 1, 6, 0
		pet.Born = &[4]int{700, 300, 150, 30}
		reborn := w.residentPetForecast(pet)
		if reborn.Rebirth != 1 || reborn.Source != "本次成长阶段实测" ||
			reborn.At140.Speed != (base[2]+(140-6)*100)/100 || w.petExt(pet).GetLevel != 46 {
			t.Fatalf("rebirth should use the new Lv.1 growth baseline and retain capture provenance: %+v", reborn)
		}
		pet.Trans = 0
		pet.LimitLevel, pet.Level = 0, 130
		if forecast := w.residentPetForecast(pet); forecast.At120 != nil || forecast.At140.Level != 140 {
			t.Fatalf("should not guess previous levels: %+v", forecast)
		}
	})
}

func TestResidentPlansPetPracticeWithGrowthWithoutSwitchingBattlePet(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level, e.char.Charm = 48, 100
		oldBattleSlot := e.pets.Battle
		veteran := w.petAt(e, oldBattleSlot)
		veteran.Level, veteran.GetLevel = 48, 1
		veteran.Vital, veteran.Str, veteran.Tgh, veteran.Dex = 4500, 4500, 4500, 4500
		veteran.Born = &[4]int{4000, 4000, 4000, 4000}
		veteran.HP, veteran.VariableAI = w.petMaxHP(veteran), 10000

		prospect := w.petFromEnemy(game.Battle.Enemies[983])
		prospect.Owner, prospect.Level, prospect.GetLevel = e.char.ID, 6, 1
		prospect.Vital, prospect.Str, prospect.Tgh, prospect.Dex = 2000, 2000, 2000, 2000
		prospect.Born = &[4]int{1000, 1000, 1000, 1000}
		prospect.HP, prospect.VariableAI = w.petMaxHP(prospect), 10000
		e.pets.Pets[1] = prospect

		state := w.residentDecisionState(e)
		var young, mature residentPetForecast
		for _, forecast := range state.PetForecasts {
			switch forecast.Slot {
			case 1:
				young = forecast
			case oldBattleSlot:
				mature = forecast
			}
		}
		if young.At120 == nil || mature.At120 == nil || young.At140 == nil || mature.At140 == nil ||
			young.At120.trainingValue() <= mature.At120.trainingValue() ||
			young.At140.trainingValue() <= mature.At140.trainingValue() ||
			young.Source != "本次成长阶段实测" || state.Charm != 100 {
			t.Fatalf("young and mature pets should compare by native growth: %+v versus %+v", young, mature)
		}
		if target := w.residentPetPracticeTarget(e, prospect); target != 16 {
			t.Errorf("should plan to raise prospect to 16, target=%d", target)
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle != oldBattleSlot {
			t.Error("long-term forecast must not promote an unready pet into live battle")
		}
	})
}

func TestResidentLongTermPetPractice(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Charm = 100
		w.Rules.ShareExp = true
		r := e.aiActor.resident
		r.training.gateLayover = false
		e.pets.Ride = -1
		old := e.pets.Battle
		for i := range e.pets.Pets {
			if i != old {
				e.pets.Pets[i] = nil
			}
		}
		v := w.petAt(e, old)
		v.Level, v.GetLevel = 48, 1
		v.Vital, v.Str, v.Tgh, v.Dex = 4500, 4500, 4500, 4500
		v.Born = &[4]int{4000, 4000, 4000, 4000}
		v.HP, v.VariableAI = w.petMaxHP(v), 10000
		p := w.petFromEnemy(g.Battle.Enemies[983])
		p.Owner, p.Level, p.GetLevel = e.char.ID, 16, 1
		p.Vital, p.Str, p.Tgh, p.Dex = 4000, 4000, 4000, 4000
		p.Born = &[4]int{1000, 1000, 1000, 1000}
		p.HP, p.VariableAI = w.petMaxHP(p), 10000
		slot := e.pets.free()
		e.pets.Pets[slot] = p
		if w.residentPetPracticeTarget(e, p) != 25 || w.residentTrainee(e, false) == slot || w.residentPetPracticeOffer(e) != slot || e.pets.Battle != old {
			t.Fatalf("target=%d supervised=%d offer=%d", w.residentPetPracticeTarget(e, p), w.residentBabyForPractice(e), w.residentPetPracticeOffer(e))
			return
		}
		w.placeOnFloor(e, fishingOutskirts, residentPetTrailAnchor.x, residentPetTrailAnchor.y, 0)
		e.noenemy = 1
		if !w.stepResidentPetPracticeFor(e, nil) || r.practicePet != p || r.previousBattlePet != v || e.pets.Battle != slot || w.residentPetPracticeTarget(e, p) != 25 {
			t.Fatal("practice did not preserve veteran")
			return
		}
		p.Level = 25
		if w.residentBabyForPractice(e) == slot {
			t.Error("unbounded practice")
		}
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		r.practicePet, r.previousBattlePet, e.pets.Battle = nil, nil, old
		e.pets.LearnRide = 0
		if target := w.residentPetPracticeTarget(e, p); target != 29 || !w.residentMountAbuReady(e, slot) || w.residentPetPracticeOffer(e) != slot {
			t.Fatalf("battle prospect target=%d compatible=%d abu=%t offer=%d", target, w.mountSprite(e, w.petSprite(p)), w.residentMountAbuReady(e, slot), w.residentPetPracticeOffer(e))
		}
		r.intent = residentIntent{Goal: "pet", Until: w.now().Add(time.Minute)}
		if !w.stepResidentPetPracticeFor(e, nil) || r.previousBattlePet != v || e.pets.Battle != slot || w.residentAbuPetPractice(e).target != 29 {
			t.Fatal("no supervised Abu handoff")
		}
		if r.abuPracticePet != p || r.abuPracticeTarget != 29 {
			t.Fatal("ordinary departure lost practice plan")
		}
		r.resupplied = true
		for i := 0; i < 300 && e.floor == fishingVillage; i++ {
			*now = now.Add(200 * time.Millisecond)
			e.stepTokens, e.noenemy = 2, 1
			w.improveResidentBattlePet(e)
			if !w.stepResidentCommittedAbuPractice(e) {
				break
			}
		}
		if e.floor != fishingOutskirts || e.pets.Battle != slot {
			t.Fatalf("departure at %d %d %d pet %d target %d cash %d goal %s", e.floor, e.x, e.y, e.pets.Battle, r.abuPracticeTarget, w.residentCashShortfall(e), e.aiActor.goal)
		}
		if w.residentSubstituteLimit(e, p) != 29 {
			t.Fatal("lost the committed trainee on departure")
		}
		for _, pair := range [][2]int{{26, 29}, {29, 33}, {45, 48}, {48, 48}} {
			level, want := pair[0], pair[1]
			p.Level = level
			if got := w.residentPetPracticeTarget(e, p); got != want {
				t.Fatalf("at %d target %d", level, got)
			}
		}
		p.Level = 29
		born := p.Born
		p.Born = &[4]int{3999, 3999, 3999, 3999}
		if w.residentPetPracticeTarget(e, p) > p.Level {
			t.Fatal("ignored poor measured growth")
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle != old || r.practicePet != nil {
			t.Fatal("veteran not restored")
		}
		p.Born = born
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		p.CommissionID = 1
		if w.residentPetPracticeTarget(e, p) > p.Level {
			t.Fatal("training commissioned pet")
		}
		p.Level = 16
		p.CommissionID = 1
		if w.residentBabyForPractice(e) == slot {
			t.Error("commissioned pet")
		}
	})
}

func TestResidentMountPracticeUsesCombatBenefit(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		e.char.Str, e.char.Tgh, e.char.Dex, e.char.Charm = 50, 50, 50, 100
		e.pets.Ride = -1
		e.pets.LearnRide = 100
		v := w.petAt(e, e.pets.Battle)
		v.Vital, v.Str, v.Tgh, v.Dex = 20000, 20000, 20000, 20000
		v.Level, v.GetLevel = 50, 1
		v.Born = &[4]int{1000, 1000, 1000, 1000}
		m := w.petFromEnemy(g.Battle.Enemies[w.aiActorMountEnemy(e)])
		m.Owner, m.Level, m.GetLevel = e.char.ID, 16, 1
		m.Vital, m.Str, m.Tgh, m.Dex = 100, 100, 100, 100
		m.Born = &[4]int{100, 100, 100, 100}
		m.HP = w.petMaxHP(m)
		if w.residentPetPracticeTarget(e, m) > 16 {
			t.Error("weak ride should not displace better investment")
		}
		m.Vital, m.Str, m.Tgh, m.Dex = 6000, 6000, 6000, 6000
		m.Born = &[4]int{5900, 5900, 5900, 5900}
		m.HP = w.petMaxHP(m)
		if w.residentPetInvestmentUpgrade(m, []*Pet{v}) || w.residentPetPracticeTarget(e, m) != 25 {
			t.Error("valuable mount should qualify independently of battle forecast")
		}
		e.pets.LearnRide = 20
		if w.residentPetPracticeTarget(e, m) != 20 {
			t.Error("practice would outgrow the riding course")
		}
		w.Rules.ShareExp = true
		m.VariableAI = 10000
		r := e.aiActor.resident
		r.training.gateLayover = false
		for i := range e.pets.Pets {
			if i != e.pets.Battle {
				e.pets.Pets[i] = nil
			}
		}
		slot := e.pets.free()
		e.pets.Pets[slot] = m
		w.beginResidentPractice(e, slot)
		if plan, why := w.inspectResidentAbuPetPractice(e, false); plan.target > 20 {
			t.Fatalf("Abu target %d: %s", plan.target, why)
		}
		m.Level = 20
		if plan, _ := w.inspectResidentAbuPetPractice(e, false); plan.target > 0 {
			t.Error("Abu continued past course")
		}
		if w.residentPetPracticeTarget(e, m) > m.Level {
			t.Error("riding limit reached")
		}
		for _, lv := range []int{21, 25, 27} {
			m.Level = lv
			if plan, _ := w.inspectResidentAbuPetPractice(e, false); plan.target > 0 {
				t.Errorf("Abu continued after level jump to %d", lv)
			}
		}
		v.VariableAI = 10000
		v.HP = w.petMaxHP(v)
		r.intent.Goal = "pet"
		w.improveResidentBattlePet(e)
		if r.practicePet != nil || w.petAt(e, e.pets.Battle) != v {
			t.Error("did not restore the healthy veteran after training")
		}
		m.Level = 16
		e.pets.LearnRide = 10
		if w.residentPetPracticeTarget(e, m) > 16 {
			t.Error("riding requirement ignored")
		}
	})
}
