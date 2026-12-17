package world

import (
	"strings"
	"testing"
	"time"
)

func TestResidentPetCaveJourney(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	en := petEnemy(t, g, 2)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 300, 157, 209)
		e.char.Level, e.char.Points = 80, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		e.pets = parsePets("")
		pet, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level = e.char.ID, 100
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 79, 79
		e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
		for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(f)
		}
		if w.characterRebirthQualification(e) == "" || w.residentBlessingCandidate(e, nil) == nil || !strings.Contains(w.shinzoKnowledge(e, shinzoQuest).Next, "入洞") {
			t.Error("unexpected prerequisites", w.characterRebirthQualification(e), w.petBlessingAdvice(e))
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		fights := 0
		last := 0
		for i := 0; i < 6500 && !e.eventNow(71); i++ {
			if last != e.floor {
				last = e.floor
				t.Log(i, last, e.x, e.y, p.goal)
			}
			if e.fight != nil {
				if e.floor != 32010 && e.floor != 32020 {
					t.Errorf("unexpected fight %d", e.floor)
					return
				}
				fights++
				room := e.fight.room
				for j, f := range e.fight.b.F {
					if j >= 10 && f != nil {
						f.HP = 0
					}
				}
				w.aiBattleCommands(e)
				if e.fight != nil {
					w.tryResolve(room)
				}
			}
			e.stepTokens = StepBurst
			now = now.Add(time.Second)
			w.stepAIActors(now, true, false, false)
			if e.floor != 300 && (e.floor < 32001 || e.floor > 32021) {
				break
			}
		}
		if fights != 2 || !e.eventNow(71) || e.pets.Pets[1] != nil || e.pets.Pets[2] != pet || pet.Trans != 1 || pet.Level != 1 || e.char.Trans != 0 {
			t.Errorf("stalled %d (%d,%d) fights=%d goal=%q quest=%q script=%v battle=%d ride=%d advice=%s", e.floor, e.x, e.y, fights, p.goal, residentSelectedBid(p.resident.intent).Quest, p.resident.script != nil, e.pets.Battle, e.pets.Ride, w.petBlessingAdvice(e))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
