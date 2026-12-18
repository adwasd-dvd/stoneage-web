package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
)

func TestResidentHeroReturnBudget(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, _, _ := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		plan := activityPlanByID(t, "hero-island-entry")
		water := activityPlanByID(t, heroWaterStonePlan)
		w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: &residentHeroIslandEntryScript, water.ID: &residentHeroWaterStoneScript}
		w.aiActors.scripts[residentHeroIslandEntryScript.ID] = &residentHeroIslandEntryScript
		w.aiActors.scripts[residentHeroWaterStoneScript.ID] = &residentHeroWaterStoneScript
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
		e.setEventNow(2)
		e.setEventDone(4)
		e.char.Level = 85
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 85, 10000
		pet.HP = w.petMaxHP(pet)
		w.placeOnFloor(e, fishingVillage, 67, 64, 0)
		reserve := w.residentProtectedGold(e)
		next := w.heroWaterStoneGoldQuote(e, water)
		if next <= 500 {
			t.Errorf("missing onward quote %d", next)
			return
		}
		target := reserve + 7500 + next
		e.char.Gold = target - 1
		if _, ok := w.residentQuestTravelQuote(e, plan); !ok {
			t.Error("standalone entry restricted")
			return
		}
		r.scriptExperience = map[string]residentScriptExperience{residentHeroIslandEntryScript.ID: {Useful: true}}
		q, ok := w.residentQuestTravelQuote(e, plan)
		if ok || q.goldGap == nil || q.goldGap.Need != target || q.offer.shop != nil {
			t.Errorf("street quote ready=%t gap=%+v want=%d", ok, q.goldGap, target)
		}
		w.placeOnFloor(e, 2006, 20, 16, 0)
		step, ok := w.residentActivityStep(e, plan)
		if !ok {
			t.Error("missing house step")
			return
		}
		prep, gap := w.residentActivityStartCheck(e, plan, step)
		if gap == nil || gap.Need != target || len(prep) != 0 {
			t.Errorf("house quote gap=%+v lines=%d want=%d", gap, len(prep), target)
		}
		if e.char.Gold != target-1 || r.earnGoal != nil {
			t.Error("quote changed wallet or goal")
		}
		e.char.Gold = target
		prep, gap = w.residentActivityStartCheck(e, plan, step)
		if gap != nil || len(prep) != 1 || prep[0].gold != 7500 {
			t.Errorf("exact budget gap=%+v lines=%d", gap, len(prep))
		}
		e.setEventDone(56)
		w.placeOnFloor(e, fishingVillage, 67, 64, 0)
		e.char.Gold = reserve + 7500 + 500
		if _, ok := w.residentQuestTravelQuote(e, plan); !ok {
			t.Error("reserved completed quest")
		}
	})
}
