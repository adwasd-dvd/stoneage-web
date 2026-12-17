package world

import (
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestResidentMarefiaFirstPractice(t *testing.T) {
	for _, fixed := range []bool{false, true} {
		w, db, g := setup(t)
		var veteran int
		loadSealLibrary(t, w, true)
		w.Do(func() {
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			w.Rules.EncounterRate = 1
			w.Rules.ShareExp = true
			w.rnd = rand.New(rand.NewPCG(2087, 1))
			p := w.aiActors.profiles[aiCompanionProfiles]
			for _, o := range w.aiActors.profiles {
				o.suspended = true
			}
			p.suspended = false
			if fixed {
				if !strings.HasSuffix(p.key, ":reef") {
					t.Error("unexpected profile")
					return
				}
				w.EnableFixedResidentLevelingCampaign()
			}
			e := w.placeAIActor(p, 2000, 49, 48)
			e.char.Level = 80
			if fixed {
				e.char.Trans, e.char.Level = 1, 70
			}
			e.char.Points = 0
			e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
			e.char.Gold = 50000
			e.char.Charm = 100
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.inv = &inventory{}
			for j := 0; j < 10; j++ {
				w.addItem(e.inv, w.newItem(g.Items[1506]))
			}
			e.pets = parsePets("")
			pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
			pet.HP = w.petMaxHP(pet)
			pet.VariableAI = 10000
			veteran = pet.TempNo
			e.pets.Pets[2], e.pets.Battle = pet, 2
			w.publishPets(e)
			e.setEventDone(4)
			e.setEventDone(69)
			e.setEventNow(70)
			battles, last := 0, 0
			training := false
			for i := 0; i < 14000; i++ {
				if e.fight != nil {
					battles++
					if q := w.petAt(e, e.pets.Battle); q != nil && q.TempNo == transPetRebel && p.resident.intent.Goal == "pet" {
						if !training && (residentSelectedBid(p.resident.intent).trainee != q || w.aiActorSnapshot(e, e.char).Intent != nil) {
							t.Error("practice requires a live decision")
							return
						}
						training = true
					}
					room := e.fight.room
					for turn := 0; turn < 80 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						if e.fight != nil {
							w.tryResolve(room)
						}
					}
				}
				e.stepTokens = StepBurst
				now = now.Add(time.Second)
				w.stepAIActors(now, true, false, false)
				var m *Pet
				for _, q := range e.pets.Pets {
					if q != nil && q.TempNo == transPetRebel {
						m = q
					}
				}
				if m != nil && (m.Level != last || m.Level == 10) {
					last = m.Level
					if last == 1 && (!w.residentFirstMarefia(e, m) || w.residentPetPracticeTarget(e, m) != 10) {
						t.Error("wrong first leg")
						return
					}
					if last == 1 {
						stale := *m
						if w.stepResidentPetPractice(e) || w.stepResidentPetPracticeFor(e, &stale) {
							t.Error("stale or generic practice selected MM")
							return
						}
					}
					if last == 10 && e.pets.Battle == 2 && e.fight == nil {
						floor, next := w.marefiaScenery(m.TempNo, m.Level, e.floor)
						if !training || battles == 0 || m.LimitLevel != 10 || floor != 1000 || next != 15 || !strings.Contains(w.residentMarefiaPlan(e), "1000") || w.residentFirstMarefia(e, m) || e.pets.Pets[2] != pet || !w.hasItem(e, 19624) {
							t.Error("bad handoff", battles, w.residentMarefiaPlan(e))
							return
						}
						t.Log("campaign", fixed, "encounters", battles, "steps", i)
						w.removeAIActor(p)
						return
					}
				}
			}
			t.Error("resident stalled", fixed, last, battles, e.floor, p.goal, e.pets.Battle)
		})
		if t.Failed() {
			return
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush failed")
		}
		next := New(g, db, slog.Default(), 1)
		defer close(next.saves)
		defer next.Flush(8 * time.Second)
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		profile := next.aiActors.profiles[aiCompanionProfiles]
		e := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
		if !next.hasItem(e, 19624) || e.pets.Battle != 2 || e.pets.Pets[2] == nil || e.pets.Pets[2].TempNo != veteran || !strings.Contains(next.residentMarefiaPlan(e), "1000") {
			t.Error("lost progress at resident reload", fixed, e.pets.Battle, next.residentMarefiaPlan(e))
		}

	}
}

// Stage the training spot, veteran and travel, never MM levels or XP.
func TestMarefiaFirstPractice(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 1
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
		e.char.Charm = 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
		pet.HP = w.petMaxHP(pet)
		pet.VariableAI = 10000
		e.pets.Pets[2], e.pets.Battle = pet, 2
		w.publishPets(e)
		w.placeOnFloor(e, 100, 118, 663, 0)
		if !w.hasItem(e, 19624) || e.pets.Pets[0].Level != 1 {
			t.Error("claim")
		}
	})
	w.PetState(id, 0, "battle")
	last, battles := 0, 0
	for i := 0; i < 6000 && !t.Failed(); i++ {
		target, skill := -1, -1
		w.Do(func() {
			e := w.players[id]
			m := e.pets.Pets[0]
			if m == nil || m.HP <= 0 || e.pets.Battle != 0 {
				t.Error("lost trainee")
				return
			}
			if e.fight == nil {
				if m.Level != last {
					last = m.Level
					t.Log(last, battles, m.HP, m.Exp)
				}
				if last >= 10 {
					return
				}
				for j := 0; j < 3000 && e.fight == nil; j++ {
					w.rollEncounter(e)
				}
				if e.fight == nil {
					t.Error("no encounter")
					return
				}
				battles++
			}
			ft := e.fight
			for i, f := range ft.b.F {
				if i >= 10 && f.Alive() {
					target = i
					break
				}
			}
			if pf := ft.b.F[ft.slot+5]; pf.Alive() {
				for i, s := range pf.Skills {
					if s != nil && s.Name == "攻击" {
						skill = i
						break
					}
				}
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
		w.BattlePetCommand(id, skill, target)
		cl.take()
	}
	if last != 10 {
		t.Fatal("level", last, battles)
	}
	w.PetState(id, 2, "battle")
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	var spirit *Pet
	w.Do(func() {
		e := w.players[id]
		m := e.pets.Pets[0]
		spirit = m
		if m == nil || m.TempNo != transPetRebel || m.Level != 10 || m.LimitLevel != 10 || m.Owner != c.ID || e.pets.Battle != 2 || e.pets.Pets[2] == nil || !w.hasItem(e, 19624) {
			t.Error("reload")
		}
	})
	if t.Failed() {
		return
	}
	visitGrowthStation(t, w, g, cl, id, spirit, 10, 1000)
}
func TestResidentMarefiaPracticeConditions(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		w.EnableFixedResidentLevelingCampaign()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 49, 48)
		e.char.Level = 70
		e.inv = &inventory{}
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.bindMarefiaOwner(e.char.ID)
		if w.residentFirstMarefia(e, m) {
			t.Error("a gift alone is not a quest")
		}
		e.setEventDone(70)
		if w.residentFirstMarefia(e, m) {
			t.Error("missing necklace")
		}
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		if !w.residentFirstMarefia(e, m) {
			t.Error("eligible after campaign")
		}
		e.char.Level = 69
		if !w.fixedResidentLeveling(e) || w.residentFirstMarefia(e, m) {
			t.Error("fixed campaign interrupted")
		}
		e.char.Level = 70
		m.Owner++
		if w.residentFirstMarefia(e, m) {
			t.Error("foreign spirit")
		}
	})
}
