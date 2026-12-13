package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

// usualMonsterLevel is the weighted usual monster level of an area, for tests.
func usualMonsterLevel(w *World, area *data.EncountArea) int {
	bd := w.game.Battle
	sum, weight := 0, 0
	for i, gid := range area.Groups {
		group := bd.Groups[gid]
		if group == nil || area.GroupProbs[i] <= 0 || group.AppearItem > 0 || group.HideItem > 0 {
			continue
		}
		for j, id := range group.Enemies {
			if enemy := bd.Enemies[id]; enemy != nil && group.Probs[j] > 0 {
				sum += (enemy.LvMin + enemy.LvMax) / 2 * group.Probs[j] * area.GroupProbs[i]
				weight += group.Probs[j] * area.GroupProbs[i]
			}
		}
	}
	if weight == 0 {
		return -1
	}
	return sum / weight
}

// areaNear finds an encounter area whose monsters are all near a level.
func areaNear(t *testing.T, w *World, low, high int) *data.EncountArea {
	t.Helper()
	bd := w.game.Battle
	for i := range bd.Areas {
		area := &bd.Areas[i]
		if area.ProbMax <= 0 {
			continue
		}
		ok, any := true, false
		for k, gid := range area.Groups {
			group := bd.Groups[gid]
			if group == nil || area.GroupProbs[k] <= 0 || group.AppearItem > 0 || group.HideItem > 0 {
				continue
			}
			for j, id := range group.Enemies {
				if enemy := bd.Enemies[id]; enemy != nil && group.Probs[j] > 0 {
					any = true
					if level := (enemy.LvMin + enemy.LvMax) / 2; level < low || level > high {
						ok = false
					}
				}
			}
		}
		if ok && any {
			return area
		}
	}
	t.Skipf("no encounter area with monsters between Lv%d and Lv%d in the test data", low, high)
	return nil
}

// The battle pet is judged against the monsters it will fight, not against the
// character's level (#523, owner decision): Lv70 character + Lv5 pet is
// refused against ~Lv70 monsters but fine against ~Lv8 ones.
func TestResidentPetFitnessFollowsTheAreaMonsters(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level = 70
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 5, 10000
		pet.HP = w.petMaxHP(pet)
		strong := areaNear(t, w, 62, 78)
		weak := areaNear(t, w, 4, 12)
		if w.residentPetFitsArea(e, pet, strong) {
			t.Errorf("a Lv5 pet must be unfit for ~Lv%d monsters", usualMonsterLevel(w, strong))
		}
		if !w.residentPetFitsArea(e, pet, weak) {
			t.Errorf("a Lv5 pet should be fit for ~Lv%d monsters even with a Lv70 character", usualMonsterLevel(w, weak))
		}
		if !w.residentBattlePetFitsArea(e, weak) || w.residentBattlePetFitsArea(e, strong) {
			t.Error("the battle pet check should follow the same rule")
		}
	})
}

// Rule: an area fits a pet when, weighted by encounter groups, most usual
// monster levels are at most residentPetMonsterGap (18) above the pet. A Lv20
// pet therefore fits ~Lv38 monsters and not ~Lv40+ ones.
func TestResidentLv20PetAtLv40AreaFollowsTheGapRule(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level = 45
		pet := w.petAt(e, e.pets.Battle)
		pet.Level = 20
		within := areaNear(t, w, 30, 20+residentPetMonsterGap)
		beyond := areaNear(t, w, 20+residentPetMonsterGap+2, 46)
		if !w.residentPetFitsArea(e, pet, within) {
			t.Errorf("a Lv20 pet should fit ~Lv%d monsters", usualMonsterLevel(w, within))
		}
		if w.residentPetFitsArea(e, pet, beyond) {
			t.Errorf("a Lv20 pet should not fit ~Lv%d monsters", usualMonsterLevel(w, beyond))
		}
		pet.Level = usualMonsterLevel(w, beyond) - residentPetMonsterGap + 2
		if !w.residentPetFitsArea(e, pet, beyond) {
			t.Errorf("a Lv%d pet should fit ~Lv%d monsters", pet.Level, usualMonsterLevel(w, beyond))
		}
	})
}

// With the pet-training purpose the resident picks an area matched to the
// pet, even when the character earns little there: the Abu practice plan is
// judged with the pet's level (#523).
func TestResidentPetTrainingPurposeChoosesPetMatchedArea(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Gold = 60, -1, 100, 3000
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 20, 10000
		pet.HP = w.petMaxHP(pet)
		// The sea passage no longer checks the pet's level (#633), so close
		// it with a fresh loss to keep the resident without a regular route.
		p.resident.training.known = map[int]residentTrainingSample{
			-31401: {UnsafeUntil: w.now().Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
		plan := w.residentAbuPetPractice(e)
		if plan.target == 0 {
			_, why := w.inspectResidentAbuPetPractice(e, false)
			t.Fatalf("a low pet should get a pet-matched practice plan: %s", why)
		}
		area := w.game.Battle.AreaAt(plan.floor, plan.anchor.x, plan.anchor.y)
		if !w.residentPetFitsArea(e, pet, area) {
			t.Errorf("the practice area (~Lv%d monsters) should match the Lv%d pet", usualMonsterLevel(w, area), pet.Level)
		}
		probe := *e
		probe.char.Level = 60
		if w.residentTrainingAreaFitsStandard(&probe, area) {
			t.Log("note: the practice area also suits the character")
		}
	})
}

// One resident's loss in an area warns residents of no better strength for an
// hour; a clearly stronger resident may still go (#523 replay 8: equally
// strong residents kept losing at the Namida undersea one after another).
func TestResidentsLearnFromAnotherResidentsTrainingLoss(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 2, 2); err != nil {
			t.Fatal(err)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		loser := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 114, 662)
		other := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingOutskirts, 116, 662)
		for _, e := range []*entity{loser, other} {
			e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 56, 300, 300, 300, 100
			e.char.HP = -1
		}
		reef := residentNativeRouteByID("jaruga-namida-reef-training")
		area := w.residentRouteArea(reef)
		if area == nil {
			t.Fatal("missing the reef encounter area")
		}
		if w.residentSharedTrainingDanger(other, area.Index) {
			t.Fatal("no loss has been shared yet")
		}
		// The loser fought with the same strength the other resident has now.
		loadout := w.residentTrainingLoadout(other)
		w.markResidentTrainingDanger(loser, area, 1, &loadout)
		if !w.residentSharedTrainingDanger(other, area.Index) {
			t.Error("an equally strong resident should learn from the other resident's loss")
		}
		if _, why := w.inspectResidentTrainingAnchor(other, residentTrainingDestination{floor: area.Floor,
			anchor: aiWaypoint{x: reef.Destination.At[0], y: reef.Destination.At[1]}, script: reef}); why == "" {
			t.Error("the reef should not be chosen right after an equally strong resident lost there")
		}
		other.char.Str += 200
		if w.residentSharedTrainingDanger(other, area.Index) {
			t.Error("a clearly stronger resident may still try")
		}
		other.char.Str -= 200
		now = now.Add(residentSharedLossWindow + time.Minute)
		if w.residentSharedTrainingDanger(other, area.Index) {
			t.Error("the warning should expire after the shared window")
		}
	})
}

// "Clearly stronger" for a shared loss is overall weighted strength at least
// 12% above the loser's; one stat 1/8 higher is not enough (#523 replay 9).
func TestSharedLossNeedsClearlyHigherOverallStrength(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 114, 662)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 56, 300, 300, 300, 100
		area := w.residentRouteArea(residentNativeRouteByID("jaruga-namida-reef-training"))
		current := w.residentTrainingLoadout(e)
		// The loser had less attack (so one stat of ours is 1/8+ higher) but
		// as much of everything else: overall we are not 12% stronger.
		loser := current
		loser.Attack = current.Attack * 4 / 5
		loser.Defense = current.Defense + current.Attack/10
		if !current.improvesOn(loser) || current.clearlyStrongerThan(loser) {
			t.Fatalf("scenario: improvesOn=%v strength %d vs %d", current.improvesOn(loser), current.strength(), loser.strength())
		}
		w.shareResidentAreaLoss(area.Index, residentAreaLoss{at: w.now(), loadout: loser, party: 1})
		if !w.residentSharedTrainingDanger(e, area.Index) {
			t.Error("one higher stat must not override another resident's recent loss")
		}
		weaker := current
		weaker.Attack, weaker.Defense, weaker.Health = current.Attack*3/4, current.Defense*3/4, current.Health*3/4
		w.residentAreaLosses = nil
		w.shareResidentAreaLoss(area.Index, residentAreaLoss{at: w.now(), loadout: weaker, party: 1})
		if w.residentSharedTrainingDanger(e, area.Index) {
			t.Errorf("a resident clearly stronger overall (%d vs %d) may still try", current.strength(), weaker.strength())
		}
	})
}

// After withdrawing on a native expedition's destination floor, the resident
// resupplies instead of trying a neighbouring spot on the same floor (#523).
func TestResidentWithdrawalOnExpeditionFloorReturnsToResupply(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		reef := residentNativeRouteByID("jaruga-namida-reef-training")
		at := reef.Destination.At
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, reef.Destination.Floor, at[0], at[1])
		e.char.Level, e.char.HP = 56, -1
		area := w.residentRouteArea(reef)
		if _, ok := w.residentNearbyTrainingAnchor(e); !ok {
			t.Skip("no nearby anchor on this floor in the test data; nothing to guard")
		}
		loadout := w.residentTrainingLoadout(e)
		w.markResidentTrainingRisk(e, area, 1, &loadout, residentTrainingWithdrawal)
		if !p.resident.returning || p.resident.training.replacementFloor == e.floor {
			t.Error("a withdrawal on an expedition destination floor should go back to resupply")
		}
	})
}
