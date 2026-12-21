package world

import (
	"math/rand/v2"
	"slices"

	"testing"
	"time"

	"sa/server/internal/data"
)

// Start at the village exit with the original supervised pet and an eligible
// low-level trial pet. Let the ordinary scheduler handle the whole outing.
func TestResidentAbuNormalLeg(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		*now = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		w.aiActors.nextTick = now.Add(24 * time.Hour)
		w.rnd = rand.New(rand.NewPCG(15, 937))
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		r := e.aiActor.resident
		r.training.gateLayover = false
		r.doorOffset = 0
		e.char.Charm = 100
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
		e.setEventNow(2)
		e.setEventDone(4)
		e.char.Hometown = 1
		e.pets.Ride = -1
		for i := range e.pets.Pets {
			if i != e.pets.Battle {
				e.pets.Pets[i] = nil
			}
		}
		growHeroHunter(w, e)
		v := w.petAt(e, e.pets.Battle)
		v.HP, v.VariableAI = w.petMaxHP(v), 10000
		add := func(level, stat int) *Pet {
			p := w.petFromEnemy(w.game.Battle.Enemies[983])
			p.Owner, p.Level, p.GetLevel = e.char.ID, level, 1
			p.Vital, p.Str, p.Tgh, p.Dex = stat, stat, stat, stat
			p.Born = &[4]int{1000, 1000, 1000, 1000}
			p.HP, p.VariableAI = w.petMaxHP(p), 10000
			e.pets.Pets[e.pets.free()] = p
			return p
		}
		slot := e.pets.free()
		p := add(16, 4000)
		baby := add(4, 1500)
		pets := e.pets.Pets
		e.inv = &inventory{}
		var protected []*Item
		for i := data.EquipSlots; i < data.ItemSlots-4; i++ {
			it := w.newItem(w.game.Items[1612])
			if i == data.EquipSlots+4 {
				it = w.newItem(w.game.Items[2414])
			} else if i > data.EquipSlots+4 {
				it.QuestReward = true
			}
			if i >= data.EquipSlots+4 {
				protected = append(protected, it)
			}
			e.inv[i] = it
		}
		e.char.Gold = 6500
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.noenemy = 0
		door := r.circuit.returnVillage[r.doorOffset]
		w.placeOnFloor(e, fishingOutskirts, door.x+1, door.y, 0)
		r.intent.Goal, r.intent.Until = "pet", now.Add(22*time.Second)
		w.beginResidentPractice(e, slot)
		plan, why := w.inspectResidentAbuPetPractice(e, false)
		if plan.floor != 10001 || plan.target != 25 || w.freeBagSlots(e) != 4 || w.petAt(e, w.residentTrainee(e, false)) != baby {
			t.Errorf("bad origin plan=%d detail=%s space=%d trial=%t", plan.target, why, w.freeBagSlots(e), w.residentTrainee(e, false) >= 0)
			return
		}
		w.rnd = rand.New(rand.NewPCG(15, 938))
		e.stepTokens = 2
		if !w.travelAIResident(e) || r.trainingRoute != &residentDungeons[1] {
			t.Error("no initial Abu route")
			return
		}

		var checked, home, earned, sold, healed bool
		for sec := 1; sec <= 3600; sec++ {
			floor, gold, lvl, xp := e.floor, e.char.Gold, p.Level, p.Exp
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIActors(*now, true, false, false)
			if e.aiActor == nil || e.aiActor.resident != r || e.char.Gold < w.residentProtectedGold(e) || r.defeats != 0 {
				t.Errorf("unsafe or interrupted trip at %d", sec)
				return
			}
			if ft := e.fight; !checked && ft != nil {
				if floor != fishingOutskirts || w.petAt(e, ft.pet) != p || ft.b.Turn != 0 {
					t.Error("missing first outdoor practice encounter")
					return
				}
				checkAbuTrialSelection(t, w, e, baby)
				checked = true
			}
			if !home {
				if w.petAt(e, e.pets.Battle) == baby || r.stall.ongoing(e, *now) {
					t.Errorf("lost original trainee or stalled at %d", sec)
					return
				}
				if residentDungeonAt(floor) == &residentDungeons[1] && (p.Level > lvl || p.Exp > xp) {
					earned = true
				}
				home = e.floor == fishingVillage || e.floor == r.circuit.homeFloor
			} else {
				if floor == r.circuit.marketFloor && e.char.Gold > gold {
					sold = true
				}
				if floor == r.circuit.clinicFloor && e.floor != floor && !w.petsHurt(e) && !w.residentReturnNeedsClinic(e) {
					healed = true
				}
				if e.floor == fishingOutskirts {
					break
				}
			}
		}
		if !checked || !earned || !home || !sold || !healed {
			t.Errorf("encounter=%t caveXP=%t home=%t sold=%t healed=%t", checked, earned, home, sold, healed)
		}
		for _, pet := range pets {
			if pet != nil && !slices.Contains(e.pets.Pets[:], pet) {
				t.Error("lost pet")
			}
		}
		for _, it := range protected {
			if !slices.Contains(e.inv[:], it) {
				t.Error("lost protected item")
			}
		}
	})
}

// Check only command selection on copies, without intervening in the replay.
func checkAbuTrialSelection(t *testing.T, w *World, e *entity, baby *Pet) {
	t.Helper()
	for _, mode := range []string{"practice", "goal", "route", "withdrawn", "hurt", "retry"} {
		a, actor, r, ft, bd, bag := *e, *e.aiActor, *e.aiActor.resident, *e.fight, *e.fight.b, *e.pets
		a.aiActor, a.fight, a.pets = &actor, &ft, &bag
		actor.entity, actor.resident = &a, &r
		ft.b = &bd
		ft.swapTo = -1
		active := *bd.F[ft.slot+5]
		bd.F[ft.slot+5] = &active
		slot := slices.Index(bag.Pets[:], baby)
		if slot < 0 {
			t.Error("missing trial pet")
			return
		}
		tmp := *baby
		bag.Pets[slot] = &tmp
		switch mode {
		case "goal":
			r.intent.Goal = "train"
		case "route":
			r.trainingRoute = nil
		case "withdrawn":
			r.practicePet = nil
		case "hurt":
			active.HP = 1
		case "retry":
			r.retryTrainingRoute = w.now().Add(time.Minute)
		}
		cmd := w.residentBabyTrialCommand(&a, bd.F[ft.slot])
		if mode == "practice" {
			if cmd != nil || ft.swapTo != -1 {
				t.Error("optional swap interrupted Abu practice")
			}
		} else if cmd == nil || ft.swapTo != slot {
			t.Errorf("trial blocked after %s", mode)
		}
	}
}
