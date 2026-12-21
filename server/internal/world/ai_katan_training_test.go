package world

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func checkKatanPractice(t *testing.T, w *World, e *entity, p *Pet, lib string, now time.Time) *rand.PCG {
	t.Helper()
	if _, err := w.LoadAIResidentScripts(lib); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.aiActors.adaptiveTraining = true
	w.Rules.EncounterRate = 1
	w.Rules.ShareExp = true
	source := rand.NewPCG(234, uint64(p.TempNo))
	w.rnd = rand.New(source)
	w.now = func() time.Time { return now }
	camp := 10001
	if p.Level == 15 {
		camp = fishingOutskirts
		w.placeOnFloor(e, camp, residentPetTrailAnchor.x, residentPetTrailAnchor.y, 0)
	} else {
		w.placeOnFloor(e, camp, 40, 7, 0)
	}
	for range 40 {
		w.addItem(e.inv, w.newItem(w.game.Items[1501]))
	}
	e.noenemy = 0
	slot := e.pets.Battle
	if w.petAt(e, slot) != p || !w.katanTrainee(e, slot) {
		t.Fatal("missing trainee after reload")
	}
	checkKatanRite(t, w, e)
	w.Rules.ShareExp = false
	if w.katanTrainee(e, slot) {
		t.Fatal("training without shared experience")
	}
	w.Rules.ShareExp = true
	for name, change := range map[string]func(*Pet){
		"not assigned":     func(p *Pet) { p.KatanCatch = false },
		"renamed":          func(p *Pet) { p.FreeName = "保留" },
		"dead":             func(p *Pet) { p.HP = 0 },
		"unrelated origin": func(p *Pet) { p.GetLevel = 1 },
		"other owner":      func(p *Pet) { p.Owner++ },
		"on commission":    func(p *Pet) { p.CommissionID = 5 },
		"not trainable":    func(p *Pet) { p.LimitLevel = 23 },
	} {
		saved := *p
		change(p)
		if w.katanTrainee(e, slot) {
			t.Fatal("accepted", name)
		}
		*p = saved
	}
	// Wild catches may first need healing. Check exclusions when an
	// otherwise valid supervised offer is actually available.
	checkedOffer := p.Level != 15
	area := 72
	if camp == fishingOutskirts {
		_, trail := w.residentPetPracticeAnchor(e, p.Level)
		if trail == nil {
			t.Fatal("missing village practice area")
		}
		area = trail.Index
	}
	verified := false
	start, battles := p.Level, 0
	visitedClinic, resumedXP := false, false
	for step := 0; step < 8000 && p.Level < 25; step++ {
		if e.floor == 2005 {
			visitedClinic = true
		}
		now = now.Add(time.Second)
		if e.fight != nil {
			battles++
			before, xp := p.Level, p.Exp
			practiced, continued := false, false
			for turn := 0; e.fight != nil && turn < 80; turn++ {
				now = now.Add(time.Second)
				ft := e.fight
				w.aiBattleCommands(e)
				if ft.pet == slot && e.floor == 10001 && ft.room.practiceArea != nil && ft.room.practiceArea.Index == 72 &&
					(visitedClinic || camp == fishingOutskirts) && ft.petCmd != nil && ft.petCmd.Kind == battle.Guard {
					continued = true
				}
				if ft.pet == slot && ft.room.practiceArea != nil && ft.room.practiceArea.Index == area {
					if camp == fishingOutskirts && e.aiActor.resident.practicePet == p ||
						camp == 10001 && e.aiActor.goal == residentAbuPetPracticeGoal && ft.petCmd != nil && ft.petCmd.Kind == battle.Guard {
						practiced = true
					}
				}
				w.resolveTurn(ft.room)
			}
			if e.fight != nil {
				t.Fatal("battle did not settle")
			}
			if continued && (p.Level > before || p.Exp > xp) {
				resumedXP = true
			}
			if practiced && (p.Level > before || p.Exp > xp) {
				verified = true
			}
			continue
		}
		e.stepTokens = StepBurst
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		if !checkedOffer && w.residentPetPracticeOffer(e) == slot {
			checkedOffer = true
			if w.residentBabyForPractice(e) != -1 {
				t.Fatal("quest practice must be limited to the supervised route")
			}
			r := e.aiActor.resident
			saved := r.practicePet
			r.practicePet = &Pet{}
			if w.residentPetPracticeOffer(e) != -1 {
				t.Fatal("displaced existing trainee")
			}
			r.practicePet = saved
			e.pets.Battle = -1
			if w.residentPetPracticeOffer(e) != -1 || w.residentBabyForPractice(e) != -1 {
				t.Fatal("swapped reserve fish into training")
			}
			e.pets.Battle = slot
		}
		w.stepAIResident(e)
	}
	t.Log("practice", p.TempNo, "level", start, p.Level, "battles", battles, "remaining", w.countItem(e, 1501), "floor", e.floor, "hp", p.HP)
	if !checkedOffer || !verified || battles == 0 || p.Level != 25 || p.HP <= 0 || w.countItem(e, 1501) >= 40 {
		t.Fatalf("no safe progress: offer=%t practice XP=%t", checkedOffer, verified)
	}
	if p.TempNo == 221 && start != 15 || (p.TempNo == 221 || p.TempNo == 222) && !resumedXP {
		t.Fatal("missing return to Abu after trail or clinic")
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("practice flush")
	}
	raw, err := w.db.GetKV(t.Context(), e.aiActor.key)
	if err != nil {
		t.Fatal(err)
	}
	var state aiActorSave
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	bag := parsePets(state.Character.Pets)
	got := bag.Pets[slot]
	if got == nil || !got.KatanCatch || got.TempNo != p.TempNo || got.Level != p.Level || got.Exp != p.Exp || got.Level == 25 && bag.Battle == slot {
		t.Fatal("practice not saved")
	}
	return source
}

// Check the rite boundary on a copy of the actual post-capture roster.
func checkKatanRite(t *testing.T, w *World, e *entity) {
	t.Helper()
	probe, bag := *e, *e.inv
	probe.inv = &bag
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		bag[i] = nil
		if i < data.ItemSlots-adultRiteBagSlots {
			bag[i] = w.newItem(w.game.Items[1501])
		}
	}
	if w.hasItem(e, 2607) {
		bag[data.EquipSlots] = w.newItem(w.game.Items[2607])
	}
	if w.deferRiteForKatan(&probe, "adult-rite") {

		t.Fatal("enough space for all beads")
	}
	bag[data.ItemSlots-adultRiteBagSlots] = w.newItem(w.game.Items[1501])
	if !w.deferRiteForKatan(&probe, "adult-rite") || w.deferRiteForKatan(&probe, "five-brothers") {
		t.Fatal("only an unstarted rite should wait")
	}
	probe.floor, probe.x, probe.y = fishingOutskirts, 114, 662
	program := w.aiActors.activityScripts["adult-rite"]
	if program == nil || w.runResidentScoredAction(&probe, residentBid{Goal: "quest", Quest: "adult-rite", Script: program.ID}) || probe.aiActor.resident.script != nil {
		t.Fatal("scored rite displaced the trainee")
	}
	probe.setEventNow(4)
	if w.deferRiteForKatan(&probe, "adult-rite") {
		t.Fatal("interrupted an active rite")
	}
	probe.clearEventNow(4)
	probe.floor = adultRiteHall
	if w.deferRiteForKatan(&probe, "adult-rite") {
		t.Fatal("blocked in-hall inventory management")
	}
}
