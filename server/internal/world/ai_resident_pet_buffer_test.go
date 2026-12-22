package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func petBufferRoster(e *entity) *petBag {
	bag := marketPets(e.char.ID)
	main := bag.Pets[0]
	main.Born, main.GetLevel, main.TempNo, main.Name = bag.Pets[1].Born, 1, 20, "凯比"
	bag.Ride = 2
	bag.Standby = 1 << 3
	for i := 2; i < PetSlots; i++ {
		spare := *bag.Pets[1]
		spare.Owner = 0
		bag.Pets[i] = &spare
	}
	return bag
}

func TestResidentPetBufferStorage(t *testing.T) {
	for _, mode := range []string{"walk", "contract", "changed", "reserved", "script", "poor", "pool", "funded"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				w.aiActors.adaptiveTraining = true
				e.char.Gold = 100000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets = petBufferRoster(e)
				original := e.pets.Pets
				fee := petPoolCost(e)
				want := 2
				switch mode {
				case "contract", "funded":
					program.Floor = e.floor
					program.Contract = &activities.ScriptContract{Requires: activities.ContractRequires{FreePetSlots: 1, Gold: 500}}
					r.intent = residentIntent{Until: now.Add(time.Hour), Goal: "quest", Ranking: &[13]residentBid{{Goal: "quest", Script: program.ID}}}
					want = 1
					if mode == "funded" {
						e.char.Gold = w.residentProtectedGold(e) + fee + 499
					}
				case "reserved":
					original[1].AutoSwap = true
					r.previousBattlePet = original[4]
				case "script":
					r.script = &residentScriptRun{}
				case "poor":
					e.char.Gold = w.residentProtectedGold(e) + fee - 1
				case "pool":
					e.pets.Pool = make([]*Pet, poolLimit(e))
				}
				before, ranking := e.char.Gold, r.intent.Ranking
				started := w.stepResidentPetBuffer(e)
				switch mode {
				case "reserved", "script", "poor", "pool", "funded":
					if started || r.petBuffer != nil || e.char.Gold != before || e.pets.Pets != original {
						t.Error("unsafe operation")
					}
					return
				}
				if !started || r.petBuffer == nil {
					t.Errorf("no trip, spare=%t %t", w.residentPetBufferSpare(e, 1), w.residentPetBufferSpare(e, 4))
					return
				}
				if mode == "changed" {
					replaced := *original[1]
					e.pets.Pets[1] = &replaced
					if w.stepResidentPetBuffer(e) || len(e.pets.Pool) != 0 || e.char.Gold != before {
						t.Error("reused a stale slot")
					}
					return
				}
				for tick := 0; tick < 185 && r.petBuffer != nil; tick++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepResidentPetBuffer(e)
				}
				if e.floor != fishingVillage || r.petBuffer != nil || e.char.Gold != before-want*fee || e.pets.freeCount() != want ||
					e.pets.Battle != 0 || e.pets.Ride != 2 || e.pets.Pets[0] != original[0] || e.pets.Pets[2] != original[2] || e.pets.Pets[3] != original[3] ||
					len(e.pets.Pool) != want || !slices.Contains(e.pets.Pool, original[1]) || want == 2 && !slices.Contains(e.pets.Pool, original[4]) ||
					r.intent.Ranking != ranking || w.stepResidentPetBuffer(e) {
					t.Errorf("trip floor=%d gold=%d pool=%d free=%d goal=%s", e.floor, e.char.Gold, len(e.pets.Pool), e.pets.freeCount(), e.aiActor.goal)
				}
				if mode == "contract" && len(w.scriptShortfalls(e, program)) != 0 {
					t.Error("contract still blocked")
				}
				if b := w.loginPets(e.pets.String()); len(b.Pool) != want || b.freeCount() != want {
					t.Error("reload lost stored pets")
				}
			})
		})
	}
}

func TestResidentPetBufferGift(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.aiActors.adaptiveTraining = true
		a := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 68, 61)
		b := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingVillage, 67, 61)
		a.aiActor.resident.disposition.Sociability = 4
		a.char.Gold, a.char.Level, a.pets = 0, 35, petBufferRoster(a)
		b.char.Gold, b.char.Level = 0, 20
		b.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{{Name: "乌力", TempNo: 1, Owner: b.char.ID, Level: 1, GetLevel: 1, HP: 10, Vital: 100, Str: 100, Tgh: 100, Dex: 100}}}
		spare := a.pets.Pets[1]
		spare.Owner = 0
		if w.stepResidentPetBuffer(a) {
			t.Error("gift without ownership")
		}
		spare.Owner = a.char.ID
		for i := 1; i <= 2; i++ {
			p := *b.pets.Pets[0]
			b.pets.Pets[i] = &p
		}
		if w.residentPetBufferAllows(b) || w.stepResidentPetBuffer(a) {
			t.Error("receiver would lose second slot")
		}
		b.pets.Pets[2] = nil
		b.pets.Following = &Pet{}
		if w.residentPetBufferAllows(b) || w.stepResidentPetBuffer(a) {
			t.Error("follower needs a slot")
		}
		b.pets.Following = nil
		if !w.residentPetBufferAllows(b) || !w.stepResidentPetBuffer(a) || a.pets.Pets[1] != nil || b.pets.freeCount() != 2 ||
			!hasPetOwnedBy(b.pets, "凯比", b.char.ID) || a.char.Gold != 0 || b.char.Gold != 0 {
			t.Error("surplus pet did not reach a suitable resident")
		}
	})
}
