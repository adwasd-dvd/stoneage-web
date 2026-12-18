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

func testShinzoClaim(t *testing.T, ford bool) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		now := w.now()
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		e.setEventNow(2)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		e.pets.Pets[4] = nil
		e.char.HP, e.char.MP = w.maxHPMP(e)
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
		if direct == nil || box == nil || !w.shinzoClaimReady(e) || r.ledger.GiftStage == nil {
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
		for w.freeBagSlots(e) > 1 {
			if w.addItem(e.inv, w.newItem(w.game.Items[13043])) < 0 {
				t.Fatal("fill")
			}
		}
		if code, _, why := w.residentSpendBlockReason(e, box, 100000); code != spendBlockBagFull || w.commitResidentExchange(e, box, "test", "test", "") || r.ledger.Spent != spent {
			t.Fatal("last bag slot", why)
		}
		r.intent = residentIntent{Goal: "train", Until: w.now().Add(time.Minute)}
		if w.shinzoClaimReady(e) || w.residentSpendBlock(e, direct, 100000) != "" || w.residentSpendBlock(e, box, 100000) != "" {
			t.Fatal("unrelated goal")
		}
		r.intent = residentIntent{}
		w.addItem(e.inv, w.newItem(w.game.Items[13043]))
		if w.shinzoClaimReady(e) || !w.stepResidentGiftPet(e) || r.ledger.GiftStage != nil {
			t.Fatal("unavailable claim held gift")
		}
	})
}
