package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentBuysMissingGearBeforeTakingNativeExpedition(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.char.Level, e.char.Gold, e.char.HP, e.char.MP = 60, 9282, -1, 100
		e.setEventDone(4)
		e.noenemy = 1 // Observe supply routing without random fights along the road.
		e.inv = &inventory{}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 47, 10000
		pet.HP = w.petMaxHP(pet)
		now := w.now()
		w.now = func() time.Time { return now }

		if !w.startResidentSupplyScript(e) || p.goal != "远行前回村补齐武器或护甲" {
			t.Error("the ready resident should visit a village store before committing to the expedition")
			return
		}
		for range 200 {
			if e.inv[data.SlotArm] != nil && e.inv[data.SlotBody] != nil {
				break
			}
			now = now.Add(time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(e)
		}
		if e.inv[data.SlotArm] == nil || e.inv[data.SlotBody] == nil ||
			e.char.Gold >= 9282 || e.char.Gold < w.residentCashReserve(e) {
			t.Errorf("expected the resident to buy and equip the two missing basics through the shop before leaving: floor=%d (%d,%d) goal=%q", e.floor, e.x, e.y, p.goal)
		}
	})
}

func TestResidentBuysUpgradeWhenTrainingIsBlocked(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.char.Level, e.char.Gold, e.char.HP, e.char.MP = 54, 9282, -1, 100
		e.setEventDone(4)
		e.noenemy = 1
		e.inv = &inventory{data.SlotArm: &Item{ID: 140}, data.SlotBody: &Item{ID: 1011}}
		r, now := p.resident, w.now()
		w.now = func() time.Time { return now }
		before := w.residentTrainingLoadout(e)
		r.training.known = map[int]residentTrainingSample{478: {UnsafeLoadout: &before, UnsafeUntil: now}}
		r.training.noPracticeFloor, r.training.noPracticeAt = e.floor, aiWaypoint{x: e.x, y: e.y}
		r.training.noPracticeUntil = now.Add(2 * time.Minute)
		if !w.startResidentSupplyScript(e) || p.goal != "回村升级装备，再试原练级路线" {
			t.Fatalf("the resident should invest savings in existing village stock, goal=%q", p.goal)
		}
		for range 200 {
			if w.residentTrainingLoadout(e).improvesOn(before) {
				break
			}
			now = now.Add(time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(e)
		}
		if !w.residentTrainingLoadout(e).improvesOn(before) || e.char.Gold >= 9282 || w.residentCashShortfall(e) > 0 {
			t.Fatalf("the store should improve the failed build within budget: floor=%d, goal=%q, gold=%d", e.floor, p.goal, e.char.Gold)
		}
		if w.residentRecentTrainingDanger(e, r.training.known[478]) {
			t.Fatal("an actual combat upgrade should reopen the previously failed route")
		}
	})
}

func TestResidentKeepsEquipmentThatReopensAbu(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, r.circuit.villageFloor, r.circuit.counter.x, r.circuit.counter.y)
		e.char.Level, e.char.Gold, e.char.HP = 29, 5939, -1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, e.char.Charm = 36, 8, 35, 35, 94
		old := &Item{ID: 120, Mods: [data.ModCount]int{data.ModAtk: 11, data.ModQuick: 18, data.ModCritical: 1}}
		e.inv = &inventory{data.SlotArm: old, data.SlotHead: &Item{ID: 810, Mods: [data.ModCount]int{data.ModDef: 4}},
			data.SlotBody: &Item{ID: 1111, Mods: [data.ModCount]int{data.ModDef: 3}}}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex = 28, 4063, 3409, 3171, 4330
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 7496
		now := w.now()
		w.now = func() time.Time { return now }
		before := w.residentTrainingLoadout(e)
		abu := &residentDungeons[1]
		r.training.known = map[int]residentTrainingSample{-abu.floor: {UnsafeLoadout: &before, UnsafeUntil: now}}
		r.training.gateLayover = true
		if w.residentDungeonTrainingFits(e, abu) {
			t.Fatal("the remembered combat failure should block the previous weapon")
		}
		offer := w.residentSupplyAt(e, r.circuit.gearShopFloor, false)
		if offer.shop == nil || w.residentEquipmentOfferValue(offer.good.def) >= w.residentItemValue(old) {
			t.Fatal("the gear shop should quote a route-opening trade-off at a lower general score")
		}
		wantGold := e.char.Gold - offer.good.price
		for range 200 {
			now = now.Add(time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(e)
			if e.inv[data.SlotArm] != old && !w.residentRecentTrainingDanger(e, r.training.known[-abu.floor]) {
				break
			}
		}
		weapon := e.inv[data.SlotArm]
		if weapon == nil || weapon == old || !w.residentDungeonTrainingFits(e, abu) ||
			e.char.Gold != wantGold || w.residentItemValue(weapon) >= w.residentItemValue(old) {
			t.Fatalf("the resident should buy the affordable route-opening trade-off: floor=%d, gold=%d, goal=%q", e.floor, e.char.Gold, p.goal)
		}
		w.equipResidentLoot(e)
		if e.inv[data.SlotArm] != weapon {
			t.Fatal("a higher general score should not bring back the failed loadout")
		}
	})
}

func TestResidentShopPathsFromNativeDoor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.Gold = 35, 5000
		for _, c := range []*aiResidentCircuit{&fishingCircuit, &samugirCircuit} {
			p.resident.circuit = c
			p.resident.nextGearSupply = time.Time{}
			e.inv = &inventory{}
			door, ok := w.game.WarpAt(c.villageFloor, c.enterGearShop.x, c.enterGearShop.y)
			if !ok {
				t.Error("no native shop entrance")
				continue
			}
			w.placeOnFloor(e, door.ToFloor, door.ToX, door.ToY, 0)
			offer := w.residentSupplyAt(e, e.floor, false)
			if offer.shop == nil {
				t.Errorf("no supply at floor %d", e.floor)
				continue
			}
			n := offer.shop
			if len(w.aiResidentPath(e, aiWaypoint{x: n.x, y: n.y, radius: 1})) != 0 ||
				len(w.aiResidentPath(e, residentCounter(n))) == 0 {
				t.Errorf("%s should be reached across its native counter", n.name)
				continue
			}
			gold := e.char.Gold
			for range 60 {
				if e.floor == c.villageFloor {
					break
				}
				now = now.Add(2 * time.Second)
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				w.stepAIResident(e)
			}
			if e.floor != c.villageFloor || e.char.Gold >= gold || !w.residentHasHealingSpirit(e) {
				t.Errorf("%s: resident must buy, equip and leave, got floor %d (%d,%d), gold %d, goal %q", n.name, e.floor, e.x, e.y, e.char.Gold, p.goal)
			}
		}
	})
}

func TestResidentLeavesWhenSupplyCounterIsBlocked(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingCircuit.gearShopFloor, 10, 15)
		e.char.Level, e.char.Gold = 35, 5000
		e.inv = &inventory{}
		offer := w.residentSupplyAt(e, e.floor, false)
		if offer.shop == nil {
			t.Error("expected native shop inventory")
			return
		}
		counter := residentCounter(offer.shop)
		id := 40000000
		for x := counter.x - 2; x <= counter.x+2; x++ {
			for y := counter.y - 2; y <= counter.y+2; y++ {
				if counter.reached(x, y) && w.residentWalkable(e, x, y) {
					id++
					w.addToFloor(&entity{id: id, kind: "npc", floor: e.floor, x: x, y: y})
				}
			}
		}
		for range 20 {
			if e.floor == fishingVillage {
				break
			}
			now = now.Add(2 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(e)
		}
		if e.floor != fishingVillage || !now.Before(p.resident.nextGearSupply) || w.startResidentSupplyScript(e) {
			t.Errorf("blocked counter must trigger a temporary delay and native exit, got floor %d and retry %v", e.floor, p.resident.nextGearSupply)
		}
	})
}
