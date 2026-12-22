package world

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func petBufferRoster(w *World, e *entity) *petBag {
	bag := marketPets(e.char.ID)
	main := bag.Pets[0]
	main.Born, main.GetLevel, main.TempNo, main.Name = bag.Pets[1].Born, 1, 1, "乌力"
	main.HP = w.petMaxHP(main)
	bag.Pets[1].TempNo, bag.Pets[1].Name = main.TempNo, main.Name
	bag.Pets[1].HP = w.petMaxHP(bag.Pets[1])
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
	for _, mode := range []string{"walk", "contract", "changed", "reserved", "script", "poor", "pool", "funded", "expired", "bag", "medical", "rare", "ordinary", "brothers", "rare2"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				w.aiActors.adaptiveTraining = true
				e.char.Gold = 100000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets = petBufferRoster(w, e)
				original := e.pets.Pets
				fee := petPoolCost(e)
				want := 2
				switch mode {
				case "contract", "funded", "expired":
					program.Floor = e.floor
					program.Contract = &activities.ScriptContract{Requires: activities.ContractRequires{FreePetSlots: 1, Gold: 500}}
					r.intent = residentIntent{Until: now.Add(time.Hour), Goal: "quest", Ranking: &[13]residentBid{{Goal: "quest", Script: program.ID}}}
					want = 1
					if mode == "expired" {
						r.intent.Until = now.Add(175 * time.Second)
					}
					if mode == "funded" {
						e.char.Gold = w.residentProtectedGold(e) + fee + 499
					}
				case "ordinary":
					original[4].TempNo, original[4].Rare = 20, 1
				case "brothers":
					original[1].TempNo, original[4].TempNo = 95, 95
				case "rare2":
					original[1].TempNo, original[1].Rare = 55, 2
					original[4].TempNo, original[4].Rare = 1119, 2
				case "rare":
					original[1].Rare = 2
					original[4].Rare = 2
				case "medical":
					original[0].HP = 1
				case "bag":
					r.bagBuffer = &residentBagTrip{}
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
				case "reserved", "script", "poor", "pool", "funded", "bag", "medical", "rare", "brothers":
					if started || r.petBuffer != nil || e.char.Gold != before || e.pets.Pets != original {
						t.Error("unsafe operation")
					}
					return
				}
				if !started || r.petBuffer == nil {
					petBufferDiagnostics(t, w, e)
					t.Error("no trip")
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
				if mode == "expired" {
					clerk := w.residentPetStorageClerk(e)
					for tick := 0; tick < 170 && r.petBuffer != nil && (e.floor != r.circuit.petShopFloor || !residentCounter(clerk).reached(e.x, e.y)); tick++ {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.stepResidentPetBuffer(e)
					}
					if e.floor != r.circuit.petShopFloor || !residentCounter(clerk).reached(e.x, e.y) || r.petBuffer == nil || len(e.pets.Pool) != 0 || e.char.Gold != before || e.pets.freeCount() != 0 {
						t.Error("expired fixture did not reach prepayment counter")
						return
					}
					*now = r.intent.Until
					for tick := 0; tick < 65 && r.petBuffer != nil; tick++ {
						e.stepTokens = StepBurst
						w.stepResidentPetBuffer(e)
						*now = now.Add(time.Second)
					}
					if e.floor != fishingVillage || len(e.pets.Pool) != 0 || e.char.Gold != before || e.pets.Pets != original || r.petBuffer != nil || r.intent.Ranking != ranking {
						t.Error("expired contract charged")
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
					petBufferDiagnostics(t, w, e)
					t.Errorf("trip floor=%d gold=%d pool=%d free=%d goal=%s", e.floor, e.char.Gold, len(e.pets.Pool), e.pets.freeCount(), e.aiActor.goal)
				}
				if mode == "contract" && len(w.scriptShortfalls(e, program)) != 0 {
					t.Error("contract still blocked")
				}
				if b := w.loginPets(e.pets.String()); len(b.Pool) != want || b.freeCount() != want {
					t.Errorf("reload pool=%d free=%d want=%d", len(b.Pool), b.freeCount(), want)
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
		a.char.Gold, a.char.Level, a.pets = 0, 35, petBufferRoster(w, a)
		b.char.Gold, b.char.Level = 0, 20
		b.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{{Name: "乌力斯坦", TempNo: 3, Owner: b.char.ID, Level: 1, GetLevel: 1, HP: 10, Vital: 100, Str: 100, Tgh: 100, Dex: 100}}}
		a.char.HP, a.char.MP = w.maxHPMP(a)
		b.char.HP, b.char.MP = w.maxHPMP(b)
		b.pets.Pets[0].HP = w.petMaxHP(b.pets.Pets[0])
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
		b.aiActor.resident.intent = residentIntent{Goal: "quest", Until: w.now().Add(time.Minute)}
		if w.stepResidentPetBuffer(a) {
			t.Error("gift interrupted quest")
		}
		b.aiActor.resident.intent = residentIntent{}
		spare.TempNo, spare.Rare = 55, 2
		a.pets.Pets[0].TempNo, a.pets.Pets[0].Rare = 55, 2
		if w.stepResidentPetBuffer(a) {
			t.Error("storage-only pet gifted")
		}
		spare.TempNo, spare.Rare = 1, 0
		a.pets.Pets[0].TempNo, a.pets.Pets[0].Rare = 1, 0
		if !w.residentPetBufferAllows(b) || !w.stepResidentPetBuffer(a) || a.pets.Pets[1] != nil || b.pets.freeCount() != 2 ||
			!hasPetOwnedBy(b.pets, "乌力", b.char.ID) || a.char.Gold != 0 || b.char.Gold != 0 {
			petBufferDiagnostics(t, w, a)
			t.Logf("recipient idle=%t free=%d trade=%t partners=%t price0=%q donor surplus=%t market=%t", w.residentPetBufferIdle(b), b.pets.freeCount(), b.fs&fsTrade != 0, aiTradePartners(b, a), w.residentPetPurchaseBlock(b, &residentPetOffer{pet: spare, slot: 1}), w.residentPetSurplus(a, 1), w.residentPetMarketOffer(a) != nil)
			t.Error("surplus pet did not reach a suitable resident")
		}
	})
}

func petBufferDiagnostics(t *testing.T, w *World, e *entity) {
	t.Helper()
	main := w.petAt(e, e.pets.Battle)
	t.Logf("idle=%t floor=%d free=%d clerk=%t budget=%d fee=%d poolFree=%d battle=%d ready=%t ride=%d busy=%t care=%t", w.residentPetBufferIdle(e), e.floor, e.pets.freeCount(), w.residentPetStorageClerk(e) != nil, w.residentDiscretionaryGold(e), petPoolCost(e), poolFree(e), e.pets.Battle, w.residentBattlePetAvailable(e, e.pets.Battle), e.pets.Ride, e.busy(), w.belowEncounterHP(e, 50))
	if main == nil {
		return
	}
	for i, p := range e.pets.Pets {
		if p == nil {
			continue
		}
		t.Logf("slot=%d temp=%d grade=%d spare=%t protected=%t dragon=%t training=%t heal=%d score=%d main=%d growth=%t", i, p.TempNo, p.Rare, w.residentPetBufferSpare(e, i), w.residentPetSlotProtected(e, i), residentHumanDragon(p.TempNo), w.residentKeepForPractice(e, p), w.residentPetHealPower(p), w.residentPetRoleValue(e, p), w.residentPetRoleValue(e, main), w.residentPetInvestmentUpgrade(p, []*Pet{main}))
	}
}

// Recreate only the aggregate roster shape: a starter, an experienced escort
// and three young prospects. Leave the prospect already selected for training.
func TestResidentPetBufferVillage(t *testing.T) {
	for _, ids := range [][3]int{{55, 56, 108}, {1116, 1117, 1118}, {1119, 725, 910}} {
		t.Run(fmt.Sprint(ids[0]), func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				w.aiActors.adaptiveTraining = true
				r := e.aiActor.resident
				e.pets = petBufferRoster(w, e)
				bag := e.pets
				bag.Pets[0], bag.Pets[1] = bag.Pets[1], bag.Pets[0]
				bag.Battle, bag.Ride, bag.Standby = 1, -1, 0
				escort := bag.Pets[1]
				escort.Level, escort.Vital, escort.Str, escort.Tgh, escort.Dex = 125, 21500, 19200, 17200, 16800
				escort.HP = w.petMaxHP(escort)
				for i, id := range ids {
					def := w.game.Battle.Temps[id]
					p := bag.Pets[i+2]
					p.TempNo, p.Name, p.Rare, p.Sprite, p.Skills = id, def.Name, def.Rare, def.Image, def.Skills
					if p.Rare != 2 || p.Level != 6 || p.Owner != 0 {
						t.Error("unexpected young prospect")
						return
					}
				}
				original := bag.Pets
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Gold = w.residentProtectedGold(e) + 2*petPoolCost(e)
				program.Floor = e.floor
				program.Contract = &activities.ScriptContract{Requires: activities.ContractRequires{FreePetSlots: 2}}
				ranking := &[13]residentBid{{Goal: "quest", Script: program.ID}}
				ranking[0].practiceGoals[3] = original[3]
				r.intent = residentIntent{Until: now.Add(time.Hour), Goal: "quest", Ranking: ranking}
				if len(w.scriptShortfalls(e, program)) == 0 {
					t.Error("expected missing slots")
					return
				}
				for step := 0; step < 185; step++ {
					e.stepTokens = StepBurst
					if !w.stepResidentPetBuffer(e) {
						break
					}
					*now = now.Add(time.Second)
				}
				if r.petBuffer != nil || e.floor != fishingVillage || e.pets.freeCount() != 2 || len(e.pets.Pool) != 2 ||
					!slices.Contains(e.pets.Pool, original[2]) || !slices.Contains(e.pets.Pool, original[4]) ||
					e.pets.Pets[0] != original[0] || w.petAt(e, e.pets.Battle) != escort || e.pets.Pets[3] != original[3] ||
					r.intent.Ranking != ranking || len(w.scriptShortfalls(e, program)) != 0 || e.char.Gold != w.residentProtectedGold(e) {
					petBufferDiagnostics(t, w, e)
					t.Error("two-slot contract must preserve the starter, escort, planned trainee and clinic budget")
				}
			})
		})
	}
}

func TestResidentPetBufferCaptureModes(t *testing.T) {
	for _, mode := range []string{"off", "shadow", "on"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, _, _ := ledgerResident(t, w, mode)
				w.EnableAIResidentExpeditions()
				e.char.Level = 40
				e.pets = petBufferRoster(w, e)
				for i := range e.pets.Pets {
					e.pets.Pets[i].Level = 20
				}
				e.pets.Pets[3], e.pets.Pets[4] = nil, nil
				if w.residentIntakeRoom(e).pets != 2 {
					t.Fatal("expected two uncommitted slots")
				}
				if w.residentOrdinaryProspect(e, 984, false) != (mode != "on") {
					t.Error("ordinary capture did not respect the ledger mode")
				}
				if !w.residentOrdinaryProspect(e, 984, true) {
					t.Error("blocked a directed capture")
				}
				e.pets.Pets[2] = nil
				if !w.residentOrdinaryProspect(e, 984, false) {
					t.Error("blocked an ordinary capture with three free slots")
				}
			})
		})
	}
}

func TestResidentPetBufferSealedReward(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		e.inv = &inventory{}
		e.pets.Pets[4] = nil
		box := residentOffer(w, "pet", 933)
		if !w.shinzoClaimPending(e) || box == nil || box.box == nil || e.pets.freeCount() != 1 {
			t.Fatal("missing pending reward or box")
		}
		if blockResidentExchangePet(residentIntake{pets: 1}, box, true) ||
			!blockResidentExchangePet(residentIntake{pets: 1}, box, false) ||
			!blockResidentExchangePet(residentIntake{}, box, true) {
			t.Fatal("box exception crossed the claim or contract boundary")
		}
		if w.addItem(e.inv, w.newItem(box.box)) < 0 {
			t.Fatal("missing bag space")
		}
		if w.stepResidentUsefulItems(e) || w.countItem(e, box.box.ID) != 1 || e.pets.freeCount() != 1 {
			t.Fatal("opened a sealed box into the pending reward slot")
		}
	})
}
