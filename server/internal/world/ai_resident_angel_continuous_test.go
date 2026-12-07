package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestResidentAngelMissionContinuousEarthPreparation(t *testing.T) {
	w, db := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.started, w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.rnd = rand.New(rand.NewPCG(190, 17))
		w.Rules.AngelPlayerMin = 1
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		aProfile, hProfile := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		aProfile.char.Level, aProfile.char.EndEvents, aProfile.char.Gold = 30, "4", 50000
		hProfile.char.Level, hProfile.char.Trans, hProfile.char.EndEvents, hProfile.char.Gold = 140, 5, "4,81,102", 250000
		hProfile.char.Vital, hProfile.char.Str, hProfile.char.Tgh, hProfile.char.Dex = 80, 140, 140, 100
		hProfile.char.HP, hProfile.char.MP, hProfile.char.Charm = -1, -1, 100
		// The hero previously earned the shell and caught the fish required
		// by the city's inn. No active quest flag or deliverable is seeded.
		a := w.placeAIActor(aProfile, fishingVillage, 105, 87)
		h := w.placeAIActor(hProfile, fishingVillage, 105, 86)
		for _, id := range []int{earthAccessShell, 19369, 13062, 13061} {
			w.addItem(h.inv, w.newItem(w.game.Items[id]))
		}
		// Start with ordinary medicines and an already-trained native
		// combat pet, using the usual growth routine for every level.
		for range 8 {
			w.addItem(h.inv, w.newItem(w.game.Items[1506]))
		}
		pet := w.petFromEnemy(w.game.Battle.Enemies[55])
		pet.Owner = h.char.ID
		for pet.Level < 135 {
			pet.Level++
			w.petLevelUp(pet)
		}
		pet.HP = w.petMaxHP(pet)
		h.pets.Battle = w.addPet(h, pet)
		w.itemsChanged(h)
		now = now.Add(time.Minute)
		w.tickAngelSummons()
		actor := h.angelMissionActor()
		for range 32 {
			a.char.Points = 1
			w.distributeResidentPoints(a, 1, a.char.Level)
			if aProfile.angelHandoff {
				break
			}
		}
		if !aProfile.angelHandoff {
			t.Error("qualified residents did not receive their native assignment")
			return
		}

		var result store.AngelMission
		boughtLunch := false
		for i := range 14400 {
			now = now.Add(time.Second)
			w.tickBuses()
			w.stepAIActors(now, true, false, true)
			boughtLunch = boughtLunch || h.floor == earthEdenInnShop && w.hasItem(h, earthLunchSet)
			if i%60 != 0 {
				continue
			}
			var err error
			result, err = db.FindAngelMission(t.Context(), actor)
			if err != nil {
				t.Error(err)
				return
			}
			if result.Mission == earthAngelMission && result.State == store.AngelMissionActive &&
				h.eventDone(earthReport) && h.eventDone(earthMeal) && h.eventNow(earthHunt) && boughtLunch &&
				w.elderPos(h).Floor == earthInn && h.char.Gold < 250000 {
				return
			}
		}
		var skills [][7]int
		for _, pet := range h.pets.Pets {
			if pet != nil {
				skills = append(skills, pet.Skills)
			}
		}
		t.Errorf("continuous preparation stalled: state=%d map=%d(%d,%d) goal=%q flags=%q/%q gold=%d record=%d purchased lunch=%t skills=%v",
			result.State, h.floor, h.x, h.y, hProfile.goal, h.char.NowEvents, h.char.EndEvents, h.char.Gold, h.char.Elder, boughtLunch, skills)

	})
	if w.Panics() != 0 {
		t.Fatal("continuous journey caught a world panic")
	}
}
