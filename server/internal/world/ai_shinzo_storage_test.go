package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestShinzoStorage(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		r := e.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		e.setEventDone(4)
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := e.pets.Pets[4]
		fee := petPoolCost(e)
		if w.shinzoBidLeg(e) != shinzoStart {
			t.Fatal("missing start", r.circuit.petShopFloor, e.pets.Battle, pet.Owner == e.char.ID, pet.NameKey != nil)
		}
		e.char.Gold = fee + w.playerFeatherOffer(e, 2000).good.price + w.playerFeatherOffer(e, 5000).good.price
		if w.planShinzoStorage(e) != nil {
			t.Fatal("reserve")
		}
		e.char.Gold = 50000
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 30, 30, 50, 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.planShinzoStorage(e) != nil {
			t.Fatal("unsafe flight")
		}
		e.setEventDone(69)
		e.setEventNow(70)
		if w.shinzoBidLeg(e) != shinzoGrandma || w.shinzoLeg(e) != "" || w.stepShinzo(e) {
			t.Fatal("premature action")
		}
		pet.AutoSwap = true
		if w.planShinzoStorage(e) != nil {
			t.Fatal("protected")
		}
		pet.AutoSwap = false
		// The resident already collected the hero shell, as in TestResidentShinzo.
		e.setEventNow(2)
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		w.chooseResidentIntent(e)
		if bid := residentSelectedBid(r.intent); bid.Quest != shinzoQuest || !w.stepResidentSelectedSkill(e) || r.shinzoStorage == nil {
			t.Fatal("choice", bid.Goal, bid.Quest)
		}
		clone := *pet
		e.pets.Pets[4] = &clone
		if w.stepShinzoStorage(e) || r.shinzoStorage != nil || e.char.Gold != 50000 {
			t.Fatal("substitution")
		}
		e.pets.Pets[4] = pet
		if !w.stepShinzo(e) {
			t.Fatal("retry")
		}
		for range 180 {
			if r.shinzoStorage == nil {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.stepShinzoStorage(e)
		}
		if r.shinzoStorage != nil || e.floor != fishingVillage || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != 50000-fee || !e.eventDone(70) {
			t.Fatal("storage", e.floor, e.x, e.y, e.char.Gold, e.aiActor.goal)
		}
		if !e.eventDone(70) || !hasShinzoMarefia(e) || !w.hasItem(e, 19624) || e.char.Gold != 50000-fee {
			t.Fatal("claim")
		}
		w, e = reloadPracticeResident(t, w, e, &now)
		if e == nil || !e.eventDone(70) || !hasShinzoMarefia(e) || !w.hasItem(e, 19624) || len(e.pets.Pool) != 1 || e.pets.Pool[0].Level != 2 || e.char.Gold != 50000-fee || w.shinzoBidLeg(e) != "" {
			t.Fatal("reload")
		}
	})
}

func TestShinzoStorageFullTick(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		e.setEventNow(2)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 30, 30, 50, 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		before, pet, fee := -1, e.pets.Pets[4], petPoolCost(e)
		now := w.now()
		w.now = func() time.Time { return now }
		shop := false
		for range 300 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			// The resident can shop for gear before choosing this quest.
			gold := e.char.Gold
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
			if before < 0 && e.aiActor.resident.shinzoStorage != nil {
				before = gold
			}
			if e.floor == fishingCircuit.petShopFloor {
				shop = true
			}
			if e.eventDone(70) || e.fight != nil {
				break
			}
		}
		if !shop || !e.eventDone(70) || !hasShinzoMarefia(e) || !w.hasItem(e, 19624) || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != before-fee {
			t.Fatal("autonomous claim", shop, e.floor, e.x, e.y, e.aiActor.goal, e.char.Gold, len(e.pets.Pool), residentSelectedBid(e.aiActor.resident.intent).Quest)
		}
	})
}
