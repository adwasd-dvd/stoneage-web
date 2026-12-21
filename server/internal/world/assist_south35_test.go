package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// South Island 35 starts with the permit, before the dragon or Marlon.
func runSouth35ToMail(t *testing.T, w *World, id int, ai bool) (*entity, time.Time, south35Rewards) {
	t.Helper()
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	var earlier south35Rewards
	var e *entity
	var now time.Time
	w.Do(func() {
		e = w.players[id]
		if ai {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3300, 60, 74)
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.Level, e.char.Gold, e.char.Charm = 125, 50000, 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 200, 200, 250
		for _, i := range []int{1948, 1944, 1950} {
			it := w.newItem(w.game.Items[i])
			slot := data.EquipSlot(w.game.Items[i].Type)
			if err := w.canEquip(e, it, slot); err != nil {
				t.Error(err)
				return
			}
			e.inv[slot] = it
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[307], 125, battle.EnemySlot(0)), e.char.ID)
		pet.Skills[0], pet.VariableAI, pet.HP = 626, 10000, w.petMaxHP(pet)
		e.pets.Pets[0], e.pets.Battle = pet, 0
		w.petsChanged(e)
		earlier.free = e.pets.freeCount()
		for i, p := range e.pets.Pets {
			if p != nil {
				earlier.original[i] = p.TempNo
			}
		}
		for _, i := range []int{13063, 13063, 13071, 13071, 13069, 13064, 13064, 13066, 1507, 1507, 1507, 1507, 1507, 1507} {
			w.addItem(e.inv, w.newItem(w.game.Items[i]))
		}
		w.Rules.EncounterRate = 0
		if ai && w.canPlanCedar(e) {
			t.Error("disabled encounters")
			return
		}
		w.Rules.EncounterRate = 1
		checkSouthNext(t, w, e, southEight, southPermit)
		now = w.now()
		if ai {
			// A hero campaign needs its permit intact, even right beside Baal.
			probe := *e
			bag := *e.inv
			probe.inv = &bag
			charm := w.game.Items[18546]
			bag[data.EquipSlot(charm.Type)] = w.newItem(charm)
			if w.encounterBlocked(&probe) || w.canPlanCedar(&probe) {
				t.Error("ignored protection at logging site")
				return
			}
			probe = *e
			probe.setEventNow(56)
			if w.canPlanCedar(&probe) {
				t.Error("ignored hero reservation")
				return
			}
			w.chooseResidentIntent(e)
			b := residentSelectedBid(e.aiActor.resident.intent)
			if b.Quest != "forestry-permit" || !w.runResidentScoredAction(e, b) {
				t.Errorf("permit got %s/%s %s rank %+v", b.Goal, b.Quest, b.Reason, w.rankResidentActions(e, w.residentDecisionState(e))[:2])
				return
			}
		} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:forestry-permit", ConfirmTicket: true}); task == nil {
			t.Error(out)
			return
		}
		now = advancePermit(t, w, e, now)
		if e.floor != 3000 || !e.eventDone(18) || !e.eventDone(19) || w.countItem(e, 2478) != 1 || w.countItem(e, 13063) != 1 || !w.hasItem(e, 2484) {
			t.Errorf("permit floor %d items %v", e.floor, residentScriptItemCounts(e))
			return
		}
		clock := w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		now = now.Add(time.Minute)
		w.Rules.EncounterRate = 1
		checkSouthNext(t, w, e, southEight, cedarID)
		if !cedarStart(t, w, e) {
			return
		}
		runGemTest(t, w, e, 0)
		cedarEnd(t, w, e)
		now = e.lastStep.Add(time.Minute)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("permit or wood")
	}
	continueSouthFooba(t, w, e, id, now)
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("fooba")
	}
	w.Do(func() {
		if e.floor != 3305 || !w.hasItem(e, 1264) || !w.hasItem(e, 2447) || w.hasItem(e, 2449) || w.hasItem(e, 13071) {
			t.Errorf("clinic %d %v", e.floor, residentScriptItemCounts(e))
			return
		}
		now = e.lastStep.Add(5 * time.Minute)
		clock := w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		reward := &dragonRewards[0]
		if ai {
			if q, ok := w.planMarlonDeparture(e); !ok || !w.marlonApproachOpen(e, q) {
				t.Error("missing competing tiger flight")
				return
			}
			for _, conflict := range []int{1984, 2401} {
				probe, bag := *e, *e.inv
				probe.inv = &bag
				w.addItem(&bag, w.newItem(w.game.Items[conflict]))
				if _, score := w.residentDragon(&probe); score != 0 {
					t.Errorf("ignored conflicting herb item %d", conflict)
					return
				}
			}
			for _, missing := range []int{dragonJajaFeather, 13069, 2481} {
				probe, bag := *e, *e.inv
				probe.inv = &bag
				for i, item := range bag {
					if item != nil && item.ID == missing {
						bag[i] = nil
					}
				}
				if _, score := w.residentDragon(&probe); score != 0 {
					t.Errorf("lost Marlon priority without %d", missing)
					return
				}
			}
			w.chooseResidentIntent(e)
			b := residentSelectedBid(e.aiActor.resident.intent)
			reward = dragonChoice(b.Quest)
			checkSouthNext(t, w, e, southEight, b.Quest)
			if reward == nil || !w.runResidentScoredAction(e, b) {
				t.Errorf("clinic got %s/%s %s items %v", b.Goal, b.Quest, b.Reason, residentScriptItemCounts(e))
				return
			}
		} else if checkSouthNext(t, w, e, southEight, reward.id); !dragonStart(t, w, e, reward) {
			return
		}
		runGemTest(t, w, e, 0)
		earlier.dragon = reward.item
		dragonSettlement(t, w, e, reward, 70000)
		if t.Failed() {
			return
		}
		now = e.lastStep.Add(time.Minute)
		checkSouthNext(t, w, e, southEight, dragonReturnID)
		if ai {
			w.chooseResidentIntent(e)
			b := residentSelectedBid(e.aiActor.resident.intent)
			if b.Quest != dragonReturnID || !w.runResidentScoredAction(e, b) {
				t.Errorf("dragon return %s/%s", b.Goal, b.Quest)
				return
			}
		} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: dragonReturnID, ConfirmItems: []int{dragonJajaFeather}}); task == nil {
			t.Error(out)
			return
		}
		now = now.Add(time.Second)
		w.advanceAssistTask(e, e.assistTask)
		if ai {
			w.stepResidentSharedAssist(e)
		}
		if e.floor != 3000 || w.hasItem(e, 13063) {
			t.Errorf("dragon flight %d", e.floor)
			return
		}
		w.Rules.EncounterRate = 0
		runHaroMail(t, w, e, &now)
		if t.Failed() {
			return
		}
		checkMailReward(t, w, e)
		earlier.checkPets(t, e)
		if e.floor != 20401 || w.countItem(e, 13064) != 1 || w.hasItem(e, 13069) {
			t.Errorf("mail %d %v", e.floor, residentScriptItemCounts(e))
			return
		}
	})
	return e, now, earlier
}

type south35Rewards struct {
	dragon, free int
	original     [PetSlots]int
}

func (r south35Rewards) checkPets(t *testing.T, e *entity) {
	t.Helper()
	if e.pets.freeCount() != r.free-1 {
		t.Errorf("expected one Goaya pet, free %d -> %d", r.free, e.pets.freeCount())
	}
	for i, id := range r.original {
		if id != 0 && (e.pets.Pets[i] == nil || e.pets.Pets[i].TempNo != id) {
			t.Errorf("lost starter %d at %d", id, i)
		}
	}
}
