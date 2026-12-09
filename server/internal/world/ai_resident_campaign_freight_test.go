package world

import (
	"testing"
	"time"
)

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
		for i := range 300 {
			floor, x, y := e.floor, e.x, e.y
			step()
			if firstIntent == "" && r.intent.Goal != "" {
				firstIntent = r.intent.Goal
				t.Logf("first decision at tick %d: %s (%s)", i+1, firstIntent, r.intent.Reason)
			}
			if e.floor == fishingOutskirts && e.floor == floor && e.x == x && e.y == y {
				stationaryOutskirts++
			}
		}
		if firstIntent == "" || e.floor == fishingFreight.floor || residentHasFreight(e) ||
			r.script != nil && residentFreightProgram(r.script.entryID) {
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
