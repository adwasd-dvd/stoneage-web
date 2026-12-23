package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestShinzoClaimAfterReload(t *testing.T) {
	t.Run("village", func(t *testing.T) { testShinzoClaim(t, false) })
	t.Run("ford", func(t *testing.T) { testShinzoClaim(t, true) })
}

func prepareShinzoClaim(w *World, e *entity) {
	e.setEventDone(4)
	e.setEventDone(69)
	e.setEventNow(70)
	e.setEventNow(2)
	e.inv = &inventory{}
	w.addItem(e.inv, w.newItem(w.game.Items[2414]))
	e.pets.Pets[4] = nil
	e.char.HP, e.char.MP = w.maxHPMP(e)
}

func testShinzoClaim(t *testing.T, ford bool) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		now := w.now()
		prepareShinzoClaim(w, e)
		gold := e.char.Gold
		if ford {
			w.addItem(e.inv, w.newItem(w.playerFeatherOffer(e, fishingVillage).good.def))
			w.placeOnFloor(e, 5000, 45, 53, e.dir)
		}
		w, e = reloadPracticeResident(t, w, e, &now)
		w.aiActors.workLedger = residentLedgerOn
		if e == nil || ford && e.floor != 5000 || e.aiActor.resident.ledger.GiftStage == nil || w.shinzoLeg(e) != shinzoGrandma || e.pets.freeCount() != 1 {
			t.Fatal("claim not ready")
		}
		for range 250 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
			}
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
			if e.eventDone(70) {
				break
			}
		}
		_, held := w.playerHeldFeather(e, fishingVillage)
		if e.floor != fishingVillage || held != nil || !e.eventDone(70) || !hasShinzoMarefia(e) || w.countItem(e, 19624) != 1 || e.aiActor.resident.ledger.GiftStage == nil || len(e.pets.Pool) != 0 || e.char.Gold != gold {
			t.Fatal("claim", e.floor, e.aiActor.goal, e.eventDone(70), e.pets.freeCount(), e.aiActor.resident.ledger.GiftStage != nil, len(e.pets.Pool), e.char.Gold, gold)
		}
		w, e = reloadPracticeResident(t, w, e, &now)
		if e == nil || !e.eventDone(70) || !hasShinzoMarefia(e) || w.countItem(e, 19624) != 1 || e.aiActor.resident.ledger.GiftStage == nil || e.char.Gold != gold || w.shinzoBidLeg(e) != "" {
			t.Fatal("reward not preserved")
		}
	})
}

func TestShinzoClaimCompetingRewards(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		e.inv = &inventory{}
		e.pets.Pets[4] = nil
		r := e.aiActor.resident
		r.training.points = 100000
		r.disposition.Risk = 3
		direct, box := residentOffer(w, "pet", 55), residentOffer(w, "pet", 933)
		if direct == nil || box == nil || !w.shinzoClaimPending(e) || r.ledger.GiftStage == nil {
			t.Fatal("missing offers or claim")
		}
		gift := w.residentGiftCandidates(w.residentPetCatalog(), *r.ledger.GiftStage)[0]
		spent := r.ledger.Spent
		if w.giveResidentGiftPet(e, gift, "test", "test", "") || r.ledger.GiftStage == nil || w.commitResidentExchange(e, direct, "test", "test", "") || e.pets.freeCount() != 1 || r.ledger.Spent != spent {
			t.Fatal("late reply took reserved pet slot")
		}
		if why := w.residentSpendBlock(e, box, 100000); why != "" {
			t.Fatal("unrelated box", why)
		}
		gear := w.supplyQuote(e, r.circuit, supplyGear, e.char.Gold)
		if gear.shop == nil {
			t.Fatal("missing ordinary gear upgrade")
		}
		for w.freeBagSlots(e) > 1 {
			if w.addItem(e.inv, w.newItem(w.game.Items[13043])) < 0 {
				t.Fatal("fill")
			}
		}
		if code, _, why := w.residentSpendBlockReason(e, box, 100000); code != spendBlockBagFull || w.commitResidentExchange(e, box, "test", "test", "") || r.ledger.Spent != spent {
			t.Fatal("last bag slot", why)
		}
		r.intent = residentIntent{Goal: "train", Until: w.now().Add(time.Minute)}
		r.nextPetQuest = w.now().Add(time.Minute)
		if w.upgradeResidentEquipment(e, []*entity{gear.shop}) || w.supplyQuote(e, r.circuit, supplyGear, e.char.Gold).shop != nil {
			t.Fatal("gear took necklace slot")
		}
		if !w.shinzoClaimPending(e) || w.shinzoLeg(e) != "" || w.stepResidentGiftPet(e) || w.residentSpendBlock(e, direct, 100000) == "" {
			t.Fatal("cooldown or different activity released last slot")
		}
		def := w.game.Items[25833]
		w.putGround(e.floor, e.x, e.y, "item", def.Name, def.Image, &ground{item: w.newItem(def), owner: 999})
		if w.collectResidentLoot(e) {
			t.Fatal("picked up a box into the necklace slot")
		}
		w.placeOnFloor(e, r.circuit.homeFloor, r.circuit.home.x, r.circuit.home.y, e.dir)
		if !w.residentAtExchangeCounter(e) || w.stepResidentGiftPet(e) || r.ledger.GiftStage == nil {
			t.Fatal("gift in elder house")
		}
		w.placeOnFloor(e, r.circuit.gearShopFloor, 14, 15, e.dir)
		if w.supplyQuote(e, r.circuit, supplyGear, e.char.Gold).shop != nil {
			t.Fatal("shop requote took necklace slot")
		}
		w.addItem(e.inv, w.newItem(def))
		w.stepResidentUsefulItems(e)
		if w.countItem(e, 25833) != 1 || e.pets.freeCount() != 1 || w.stepResidentGiftPet(e) || r.ledger.GiftStage == nil {
			t.Fatal("full bag released pet slot")
		}
		w.placeOnFloor(e, r.circuit.homeFloor, r.circuit.home.x, r.circuit.home.y, e.dir)
		e.setEventDone(70)
		if w.shinzoClaimPending(e) || !w.stepResidentGiftPet(e) || r.ledger.GiftStage != nil {
			t.Fatal("completed claim held gift")
		}
	})
}

// Event 69 is already settled. Reload in the elder's house and let the
// resident choose the street exit and the actual event69_7 exchange.
func TestShinzoClaimFromElderHouse(t *testing.T) {
	for _, tc := range []struct {
		name    string
		tickets int
	}{{"no-ticket", 0}, {"held-ticket", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
				now := w.now()
				prepareShinzoClaim(w, e)
				if tc.tickets == 1 {
					w.addItem(e.inv, w.newItem(w.game.Items[13062]))
				}
				gold := e.char.Gold
				w.placeOnFloor(e, fishingElderHouse, 20, 16, e.dir)
				w, e = reloadPracticeResident(t, w, e, &now)
				w.aiActors.workLedger = residentLedgerOn
				if e == nil || e.floor != fishingElderHouse || !w.shinzoClaimPending(e) || e.pets.freeCount() != 1 || w.shinzoLeg(e) != "" {
					t.Fatal("expected pending reward in the house, without a street walk yet")
				}
				checkFare := func() {
					t.Helper()
					if e.char.Gold != gold || w.countItem(e, 13062) != tc.tickets || w.residentQuestFeatherCount(e, "feather:2000") != tc.tickets {
						t.Fatalf("return fare changed: gold delta %d, tickets %d", e.char.Gold-gold, w.countItem(e, 13062))
					}
				}
				checkFare()
				grandma := w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
				if grandma == nil {
					t.Fatal("missing grandmother")
				}
				exitStep, legStep, claimStep := 0, 0, 0
				for step := 1; step <= 250; step++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					floor, x, y := e.floor, e.x, e.y
					if floor == fishingVillage && legStep == 0 && w.shinzoLeg(e) == shinzoGrandma {
						legStep = step
					}
					if task := e.assistTask; task != nil {
						w.advanceAssistTask(e, task)
					}
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
					checkFare()
					if e.floor != floor {
						r := e.aiActor.resident
						door, ok := w.game.WarpAt(floor, r.pathX, r.pathY)
						if exitStep != 0 || floor != fishingElderHouse || e.floor != fishingVillage || !ok || door.ToFloor != e.floor || door.ToX != e.x || door.ToY != e.y || max(abs(x-door.X), abs(y-door.Y)) != 1 {
							t.Fatalf("unexpected transition step=%d from=%d to=%d door=%t", step, floor, e.floor, ok)
						}
						exitStep = step
					}
					if e.eventDone(70) {
						if e.floor != fishingVillage || chebyshev(e, grandma) > 1 {
							t.Fatal("reward away from grandmother")
						}
						claimStep = step
						break
					}
				}
				t.Logf("elder exit=%d grandmaLeg=%d claim=%d goldDelta=%d tickets=%d", exitStep, legStep, claimStep, e.char.Gold-gold, w.countItem(e, 13062))
				if exitStep == 0 || legStep <= exitStep || claimStep < legStep {
					t.Fatalf("incomplete handoff floor=%d returning=%t", e.floor, e.aiActor.resident.returning)
				}
				checkReward := func() {
					t.Helper()
					if e == nil || !e.eventDone(69) || !e.eventDone(70) || e.pets.Pets[4] == nil || e.pets.Pets[4].TempNo != 718 || e.pets.Pets[4].Owner != e.char.ID || w.countItem(e, 19624) != 1 || len(e.pets.Pool) != 0 || w.shinzoBidLeg(e) != "" {
						t.Fatal("claim not settled exactly once")
					}
					checkFare()
				}
				checkReward()
				w, e = reloadPracticeResident(t, w, e, &now)
				checkReward()
			})
		})
	}
}
