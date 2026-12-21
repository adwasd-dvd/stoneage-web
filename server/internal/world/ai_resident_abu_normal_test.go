package world

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

// Start from an accepted practice outing at the village exit. No scheduling,
// healing, resupply, or inventory changes are injected once the walk begins.
func TestResidentAbuNormalLeg(t *testing.T) {
	for _, space := range []int{4, 12} {
		for _, backup := range []bool{true, false} {
			for seed := 1; seed <= 8; seed++ {
				t.Run(fmt.Sprintf("free%d/trial%t/%d", space, backup, seed), func(t *testing.T) {
					w, _, _ := setup(t)
					w.Do(func() { runAbuNormalLeg(t, w, space, backup, seed) })
				})
			}
		}
	}
}

func runAbuNormalLeg(t *testing.T, w *World, space int, backup bool, seed int) {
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
	var baby *Pet
	if backup {
		baby = add(4, 1500)
	}
	pets := e.pets.Pets
	e.inv = &inventory{}
	var protected []*Item
	for i := data.EquipSlots; i < data.ItemSlots-space; i++ {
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
	if plan.floor != 10001 || plan.target != 25 || w.freeBagSlots(e) != space || w.petAt(e, w.residentTrainee(e, false)) != baby {
		t.Errorf("bad origin plan=%d detail=%s space=%d trial=%t", plan.target, why, w.freeBagSlots(e), w.residentTrainee(e, false) >= 0)
		return
	}
	w.rnd = rand.New(rand.NewPCG(15, uint64(seed+936)))
	e.stepTokens = 2
	if !w.travelAIResident(e) || r.trainingRoute != &residentDungeons[1] {
		t.Error("no initial Abu route")
		return
	}
	initial := e.char.Gold
	var entered, home, back, depart, tries, still, longest, firstFight, swap, firstXP, caveXP, outsideXP, caveBattles, outsideBattles, losses, seq, sales, fees, gear, other, travel, care, unload, full int
	minMeat, minReserve := 4, initial-w.residentProtectedGold(e)
	if h := e.aiActor.history; len(h) > 0 {
		seq = h[len(h)-1].Seq
	}
	for sec := 1; sec <= 3600; sec++ {
		floor, x, y, prev, oldPet := e.floor, e.x, e.y, e.fight, w.petAt(e, e.pets.Battle)
		gold, lvl, xp, stall := e.char.Gold, p.Level, p.Exp, r.stall.lastAttempt
		*now = now.Add(time.Second)
		e.stepTokens = 2
		w.stepAIActors(*now, true, false, false)
		if e.aiActor == nil || e.aiActor.resident != r || e.aiActor.entity != e {
			t.Error("detached")
			return
		}
		for _, pet := range pets {
			if pet != nil && !slices.Contains(e.pets.Pets[:], pet) {
				t.Error("lost pet")
				return
			}
		}
		for _, it := range protected {
			if !slices.Contains(e.inv[:], it) {
				t.Errorf("protected item changed at %d", sec)
				return
			}
		}
		meat := 0
		for _, it := range e.inv[data.EquipSlots:] {
			if it != nil && !it.QuestReward && residentMeat(w.itemDef(it)) {
				meat += it.count()
			}
		}
		minMeat = min(minMeat, meat)
		minReserve = min(minReserve, e.char.Gold-w.residentProtectedGold(e))
		delta := 0
		for _, m := range e.aiActor.history {
			if m.Seq <= seq {
				continue
			}
			seq = m.Seq
			if m.Kind != "石币流水" {
				continue
			}
			delta += m.GoldDelta
			switch {
			case strings.Contains(m.Text, "出售"):
				if meat < 4 || m.GoldDelta <= 0 || strings.Contains(m.Text, "出售宠物") {
					t.Error("unsafe sale")
					return
				}
				sales += m.GoldDelta
			case strings.Contains(m.Text, "治疗"):
				fees -= m.GoldDelta
			case floor == r.circuit.gearShopFloor && strings.Contains(m.Text, "购买"):
				gear -= m.GoldDelta
			case strings.Contains(m.Text, "羽毛"):
				travel -= m.GoldDelta
			default:
				other += m.GoldDelta
			}
		}
		if gold+delta != e.char.Gold {
			t.Errorf("cash mismatch at %d", sec)
			return
		}
		if home == 0 {
			if stall != r.stall.lastAttempt && !r.stall.lastAttempt.IsZero() {
				tries++
			}
			if e.fight == nil && floor == e.floor && x == e.x && y == e.y {
				still++
				longest = max(longest, still)
			} else {
				still = 0
			}
			if prev != nil && oldPet == p && w.petAt(e, e.pets.Battle) == baby && baby != nil && swap == 0 {
				swap = sec
			}
			if prev == nil && e.fight != nil && w.petAt(e, e.fight.pet) == p {
				if firstFight == 0 {
					firstFight = sec
				}
				if residentDungeonAt(e.floor) == &residentDungeons[1] {
					caveBattles++
				} else {
					outsideBattles++
				}
			}
			if entered == 0 && residentDungeonAt(e.floor) == &residentDungeons[1] {
				entered = sec
			}
			gain := p.Exp - xp
			for level := lvl; level < p.Level; level++ {
				gain += w.game.Battle.NextLevelExp(level)
			}
			if gain > 0 {
				if firstXP == 0 {
					firstXP = sec
				}
				if residentDungeonAt(floor) == &residentDungeons[1] {
					caveXP += gain
				} else {
					outsideXP += gain
				}
			}
			if r.defeats > 0 || p.HP <= 0 || v.HP <= 0 || e.char.HP == 0 {
				losses++
			}
			if full == 0 && residentFullBag(e) {
				full = sec
			}
			if back == 0 && r.returning {
				back = sec
			}
			if e.floor == fishingVillage || e.floor == r.circuit.homeFloor {
				home = sec
			}
		} else {
			if floor == r.circuit.clinicFloor && e.floor != floor && !w.petsHurt(e) && !w.residentReturnNeedsClinic(e) {
				care = sec
			}
			if floor == r.circuit.marketFloor && e.floor != floor && sales > 0 {
				unload = sec
			}
			if floor == fishingVillage && e.floor == fishingOutskirts {
				depart = sec
				break
			}
		}
	}
	t.Logf("LEG space=%d trial=%t seed=%d fight=%d swap=%d first=%d entered=%d outer=%d inner=%d outerBattles=%d innerBattles=%d retry=%d still=%d full=%d back=%d home=%d saleAt=%d careAt=%d depart=%d lost=%d sales=%d fees=%d gear=%d other=%d tickets=%d net=%d meat=%d margin=%d", space, backup, seed, firstFight, swap, firstXP, entered, outsideXP, caveXP, outsideBattles, caveBattles, tries, longest, full, back, home, unload, care, depart, losses, sales, fees, gear, other, travel, e.char.Gold-initial, minMeat, minReserve)
	if swap != 0 || losses != 0 || tries != 0 || entered == 0 || caveBattles == 0 || caveXP <= 0 || home <= entered || unload <= home || care <= home || sales <= 0 {
		t.Error("did not complete original practice and settlement")
	}
	if initial+sales-fees-gear+other-travel != e.char.Gold || minReserve < 0 || travel != 0 {
		t.Error("funds not protected")
	}
}
