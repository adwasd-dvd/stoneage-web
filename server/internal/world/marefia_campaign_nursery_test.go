package world

import "testing"

func youngMMCamp(t *testing.T, level, limit, x, y int, exercise func(*World, *entity, *Pet)) {
	t.Helper()
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, x, y)
		prepareSharedAssistResident(w, e)
		w.Rules.EncounterRate, w.Rules.ShareExp = 1, true
		e.char.Level, e.char.Charm, e.char.Trans = MaxLevel, 100, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, id := range transNeedEvents {
			e.setEventDone(id)
		}
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventDone(70)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		e.pets = parsePets("")
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = e.char.ID, level, limit
		m.HP = w.petMaxHP(m)
		v := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
		v.HP, v.VariableAI = w.petMaxHP(v), 10000
		e.pets.Pets[4], e.pets.Pets[1], e.pets.Battle = m, v, 1
		p.goal, p.resident.nativeRouteID = "explore", "giiru-forde-training"
		w.EnableFixedResidentLevelingCampaign()
		e.aiActor.mmCareOnly = true
		exercise(w, e, m)
	})
}

func TestYoungMMResumeNursery(t *testing.T) {
	youngMMCamp(t, 5, 10, 118, 663, func(w *World, e *entity, m *Pet) {
		r := e.aiActor.resident
		if w.resumeYoungMM(e) || r.nativeRouteID == "" {
			t.Error("ordinary leveling was displaced")
		}
		w.EnableMMTrainingCampaign()
		r.returning = true
		if w.resumeYoungMM(e) || r.nativeRouteID == "" {
			t.Error("retreat was interrupted")
		}
		r.returning = false
		m.Owner++
		if w.resumeYoungMM(e) || r.nativeRouteID == "" {
			t.Error("wrong owner took over")
		}
		m.Owner--
		if !w.resumeYoungMM(e) || r.nativeRouteID != "" || r.practicePet != m || e.pets.Battle != 4 ||
			r.intent.Goal != "pet" || residentSelectedBid(r.intent).trainee != m {
			t.Error("missing live MM nursery bid", e.pets.Battle, r.nativeRouteID, r.intent.Goal)
		}
	})
}

func TestYoungMMResumeKatan(t *testing.T) {
	youngMMCamp(t, 15, 15, 371, 452, func(w *World, e *entity, m *Pet) {
		w.EnableMMTrainingCampaign()
		r := e.aiActor.resident
		v := e.pets.Pets[1]
		before := w.petMaxHP(v) * 4 / 5
		v.HP = before
		w.addItem(e.inv, w.newItem(w.game.Items[1506]))
		if !w.resumeYoungMM(e) || v.HP <= before || e.assistTask != nil || w.hasItem(e, 1506) {
			t.Error("did not use ordinary recovery before the bridge", before, v.HP)
			return
		}
		for range 40 {
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if r.sharedAssist != nil {
				break
			}
		}
		if r.nativeRouteID != "" || r.sharedAssist == nil || r.sharedAssist.id != mmKatanFromCamp || m.LimitLevel != 15 || e.pets.Battle != 1 {
			t.Error("expected original Katan walk, without a cap grant", e.x, e.y, e.aiActor.goal, r.nativeRouteID)
		}
	})
}
