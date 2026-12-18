package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestShinzoFare(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.setEventDone(4)
		e.setEventNow(2)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		r := e.aiActor.resident
		now := w.now()
		w.Rules.EncounterRate = 0
		w.now = func() time.Time { return now }
		fee := petPoolCost(e)
		back, out := w.playerFeatherOffer(e, 2000).good.price, w.playerFeatherOffer(e, 5000).good.price
		target := fee + back + out + w.residentProtectedGold(e)
		e.char.Gold = target - 1
		w.chooseResidentIntent(e)
		b := residentSelectedBid(r.intent)
		if b.shinzoSavings != target || r.earnGoal != nil || !w.stepResidentSelectedSkill(e) || r.earnGoal == nil || r.earnGoal.Target != target || e.char.Gold != target-1 || r.shinzoStorage != nil {
			t.Fatal("selection", b.Goal, b.Quest, b.shinzoSavings, target, w.shinzoSavingsTarget(e), r.earnGoal)
		}
		for range 6 {
			w.addItem(e.inv, w.newItem(w.game.Items[21684]))
		}
		offer, _ := w.residentBestTownSale(e)
		if !w.shinzoSaleCoversFare(e) || offer.batchTotal != 3200 {
			t.Fatal("expected surplus", offer.batchTotal)
		}
		pet := e.pets.Pets[4]
		peak := e.char.Gold
		for range 300 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
			}
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
			peak = max(peak, e.char.Gold)
			if e.floor == 5000 {
				break
			}
		}
		_, held := w.playerHeldFeather(e, fishingVillage)
		if peak != target-1+offer.batchTotal || r.earnGoal != nil || held == nil || e.char.Gold != peak-fee-back-out || !e.eventNow(69) || e.floor != 5000 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet {
			t.Fatal("flight", e.floor, e.char.Gold, r.earnGoal, e.aiActor.goal)
		}
	})
}

func TestShinzoFareRechecks(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.setEventDone(4)
		e.setEventNow(2)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		e.char.Gold = petPoolCost(e) + w.playerFeatherOffer(e, fishingVillage).good.price + w.playerFeatherOffer(e, 5000).good.price + w.residentProtectedGold(e) - 1
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 30, 30, 50, 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.shinzoSavingsTarget(e) != 0 {
			t.Fatal("unsafe solo fight")
		}
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		r := e.aiActor.resident
		w.chooseResidentIntent(e)
		b := residentSelectedBid(r.intent)
		if b.shinzoSavings == 0 || r.earnGoal != nil {
			t.Fatal("missing savings bid", b.Goal, b.Quest)
		}
		other := &residentEarnGoal{Target: b.shinzoSavings + 1, Until: w.now().Add(time.Hour), For: "other"}
		r.earnGoal = other
		if w.stepShinzo(e) || r.earnGoal != other {
			t.Fatal("replaced another goal")
		}
		r.earnGoal = nil
		r.intent.Until = w.now().Add(time.Minute)
		e.char.Gold = b.shinzoSavings
		if w.stepShinzo(e) || r.shinzoStorage != nil || r.earnGoal != nil {
			t.Fatal("stale savings bid spent money")
		}
		e.char.Gold = 100
		e.pets.Pets[4] = nil
		held := w.playerFeatherOffer(e, fishingVillage)
		w.addItem(e.inv, w.newItem(held.good.def))
		if got := w.shinzoSavingsTarget(e); got != b.shinzoSavings-petPoolCost(e)-held.good.price {
			t.Fatal("free slot and held return", got)
		}
		e.setEventNow(69)
		if w.shinzoSavingsTarget(e) != 0 {
			t.Fatal("already accepted")
		}
	})
}

func TestShinzoTicketCheckpoints(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		now := w.now()
		w.now = func() time.Time { return now }
		e.setEventDone(4)
		e.setEventNow(2)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		e.pets.Pets[4] = nil
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.char.Gold = 50000
		back, out := w.playerFeatherOffer(e, fishingVillage).good.price, w.playerFeatherOffer(e, 5000).good.price
		for stage, want := range []int{50000 - back, 50000 - back - out, 50000 - back - out} {
			for range 150 {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				if stage == 0 {
					w.chooseResidentIntent(e)
					if residentSelectedBid(e.aiActor.resident.intent).Quest != shinzoQuest || !w.stepResidentSelectedSkill(e) {
						t.Fatal("initial selection")
					}
				} else {
					if task := e.assistTask; task != nil {
						w.advanceAssistTask(e, task)
					}
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
				}
				if stage < 2 && e.char.Gold == want || e.eventNow(69) {
					break
				}
			}
			w, e = reloadPracticeResident(t, w, e, &now)
			w.aiActors.workLedger = residentLedgerOn
			w.Rules.EncounterRate = 0
			if e == nil {
				t.Fatal("reload", stage)
			}
			_, b := w.playerHeldFeather(e, fishingVillage)
			_, o := w.playerHeldFeather(e, 5000)
			if e.char.Gold != want || b == nil || (o != nil) != (stage >= 1) || e.eventNow(69) != (stage == 2) {
				t.Fatal("checkpoint", stage, e.char.Gold, b != nil, o != nil, e.eventNow(69))
			}
		}
		for range 200 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
			}
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
			if e.floor == 5000 {
				break
			}
		}
		if e.floor != 5000 || e.char.Gold != 50000-back-out || e.aiActor.resident.ledger.GiftStage == nil || e.pets.freeCount() != 1 {
			t.Fatal("resume", e.floor, e.char.Gold, e.aiActor.goal)
		}
	})
}

func TestShinzoGiftSlot(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.setEventDone(4)
		e.inv = &inventory{}
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets.Pets[4] = nil
		back := w.playerFeatherOffer(e, fishingVillage)
		w.addItem(e.inv, w.newItem(back.good.def))
		r := e.aiActor.resident
		if !w.shinzoNeedsLastSlot(e) || w.stepResidentGiftPet(e) || r.ledger.GiftStage == nil || e.pets.freeCount() != 1 {
			t.Fatal("pending gift took the last slot")
		}
		r.intent = residentIntent{Goal: "train", Until: w.now().Add(time.Minute)}
		if w.shinzoNeedsLastSlot(e) || !w.stepResidentGiftPet(e) || r.ledger.GiftStage != nil || e.pets.freeCount() != 0 || w.stepResidentGiftPet(e) {
			t.Fatal("gift should be delivered once after switching goals")
		}
	})
}
