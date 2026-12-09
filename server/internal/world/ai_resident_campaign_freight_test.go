package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// The Lv103 campaign-profile resident exercises the freight handoff above
// the fixed-leveling window.
func TestFixedCampaignFreightHandoff(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableResidentPacing()
		w.RecordAIHistory = true

		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:shell"
		r := p.resident
		r.circuit = w.fishingResidentCircuit()
		clerk := w.freightClerk(&samugirFreight)
		if clerk == nil {
			t.Error("expected the native Samugir freight counter")
			return
		}
		e := w.placeAIActor(p, clerk.floor, clerk.x-1, clerk.y)
		// Start at the return counter after the outbound delivery. The return
		// load, payment and handoff run through the scheduler.
		r.freightAccount.ReturnClerk = clerk.floor
		e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 103, 0, -1, 1800
		e.noenemy = 1
		e.setEventDone(4)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 103, 10000
		pet.HP = w.petMaxHP(pet)
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }

		w.startResidentScript(e, &residentFreightScript)
		step := func() {
			now = now.Add(2 * time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		step()
		if r.script == nil || !residentHasFreight(e) {
			t.Error("expected an actual return load from the native counter")
			return
		}
		destination := w.freightClerk(&fishingFreight)
		if destination == nil {
			t.Error("expected the native fishing freight counter")
			return
		}
		// Position at the delivery counter to isolate the handoff from road travel.
		w.placeOnFloor(e, destination.floor, destination.x-1, destination.y, 0)
		r.script.expectedActivityArrival = destination.floor
		step()
		if r.script != nil || e.floor != fishingFreight.floor || residentHasFreight(e) || e.char.Gold <= 1800 {
			t.Errorf("native freight did not settle at the fishing counter: map=%d gold=%d account=%+v", e.floor, e.char.Gold, r.freightAccount)
			return
		}

		t.Logf("native freight settled for %+d stone coins", e.char.Gold-1800)
		firstIntent := ""
		stationaryOutskirts := 0
		var previousScript string
		inspectedOutskirts := false
		for i := range 300 {
			floor, x, y := e.floor, e.x, e.y
			step()
			script := ""
			if r.script != nil {
				script = r.script.entryID
				if residentFreightProgram(script) || script == residentHeroIslandEntryScript.ID ||
					r.script.activityID == "hero-island-entry" {
					t.Errorf("unexpected script after freight handoff at tick %d: entry=%q activity=%q", i+1, script, r.script.activityID)
					return
				}
			}
			if script != previousScript {
				t.Logf("script at tick %d: %q → %q", i+1, previousScript, script)
				previousScript = script
			}
			if !inspectedOutskirts && e.floor == fishingOutskirts {
				inspectedOutskirts = true
				logFreightTrainingCandidate(t, w, e)
			}
			if firstIntent == "" && r.intent.Goal != "" {
				firstIntent = r.intent.Goal
				t.Logf("first decision at tick %d: %s (%s)", i+1, firstIntent, r.intent.Reason)
			}
			if e.floor == fishingOutskirts && e.floor == floor && e.x == x && e.y == y {
				stationaryOutskirts++
			}
		}
		if firstIntent == "" || e.floor == fishingFreight.floor || residentHasFreight(e) {
			t.Errorf("freight did not return control to resident scheduling: first choice=%q map=%d", firstIntent, e.floor)
		}

		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		var checks []residentStallAttempt
		route, available := w.inspectResidentNativeTraining(e, &checks)
		t.Logf("after 300 ticks: map=%d (%d,%d), intent=%q, action=%q, stationary outskirts ticks=%d, local area suitable=%t, training active=%t, native route=%q available=%t",
			e.floor, e.x, e.y, r.intent.Goal, p.goal, stationaryOutskirts, w.residentTrainingSpotAllowed(e, area), !r.training.start.IsZero(), route.name, available)
		for _, check := range checks {
			t.Logf("native route %s: %s (%s)", check.Direction, check.Result, check.Detail)
		}
		for _, event := range p.history {
			switch event.Kind {
			case "货运结算", "交货", "脚本结束", "打算":
				t.Logf("%s %s", event.Kind, event.Text)
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("resident freight handoff panicked")
	}
}

// Report the first native candidate inspected after reaching the outskirts.
// Record the production verdict alongside the underlying encounter inputs.
func logFreightTrainingCandidate(t *testing.T, w *World, e *entity) {
	t.Helper()
	var checks []residentStallAttempt
	route, available := w.inspectResidentNativeTraining(e, &checks)
	t.Logf("first outskirts route choice: %q available=%t, checks=%+v", route.name, available, checks)
	if len(checks) == 0 {
		return
	}
	for _, destination := range residentTrainingDestinations {
		if destination.script == nil || destination.script.Title != checks[0].Direction {
			continue
		}
		area := w.game.Battle.AreaAt(destination.floor, destination.anchor.x, destination.anchor.y)
		if area == nil || area.Index != destination.script.Destination.Encounter {
			t.Logf("first route %q has no matching encounter at F%d (%d,%d)", destination.script.ID, destination.floor, destination.anchor.x, destination.anchor.y)
			return
		}
		sample := e.aiActor.resident.training.known[area.Index]
		t.Logf("first route %q to F%d (%d,%d), encounter=%d: recent danger=%t, standard experience=%t, final spot allowed=%t",
			destination.script.ID, destination.floor, destination.anchor.x, destination.anchor.y, area.Index,
			w.residentRecentTrainingDanger(e, sample), w.residentTrainingAreaFitsStandard(e, area), w.residentTrainingSpotAllowed(e, area))
		level := e.char.Level
		t.Logf("experience checks at Lv%d: newcomer=%t, level capped=%t, fixed leveling=%t, area experience accepted=%t",
			level, residentIsNewcomer(e), level >= MaxLevel, w.fixedResidentLeveling(e), w.residentTrainingAreaFits(e, area))
		bd := w.game.Battle
		for i, groupID := range area.Groups {
			group := bd.Groups[groupID]
			if group == nil || area.GroupProbs[i] <= 0 ||
				group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
				group.HideItem > 0 && w.hasItem(e, group.HideItem) {
				continue
			}
			for j, enemyID := range group.Enemies {
				enemy := bd.Enemies[enemyID]
				if enemy == nil || group.Probs[j] <= 0 {
					continue
				}
				if template := bd.Temps[enemy.TempNo]; template != nil {
					usualLevel := (enemy.LvMin + enemy.LvMax) / 2
					raw := data.EnemyExp(enemy, template, usualLevel)
					earned := battle.KillExp(raw, level, usualLevel)
					t.Logf("group=%d weight=%d enemy=%d weight=%d usual Lv%d raw XP=%d adjusted XP=%d",
						groupID, area.GroupProbs[i], enemyID, group.Probs[j], usualLevel, raw, earned)
				}
			}
		}
		return
	}
	t.Logf("first check %q does not match a specific native training destination", checks[0].Direction)
}
