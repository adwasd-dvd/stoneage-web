package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentPaidTransportWaitsForObjective(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		const quest = "ruri-cave"
		r := e.aiActor.resident
		e.char.Level = 66
		e.setEventDone(4)
		program := w.aiActors.activityScripts[quest]
		var flight *activities.Script
		for _, p := range w.aiActors.scripts {
			if p.Title == "渔村-奇喀喀村" && p.StartFeather == 3400 {
				flight = p
				break
			}
		}
		if program == nil || flight == nil {
			t.Fatalf("missing campaign script %v/%v", program == nil, flight == nil)
		}
		objective := func() string {
			_, _, q := w.residentTransportOpportunity(e, flight, w.residentDecisionState(e))
			return q
		}
		if _, price := w.residentScriptFeatherQuote(e, 3400); price != 7500 || objective() != quest {
			t.Fatalf("invalid baseline: price=%d objective=%s", price, objective())
		}
		r.scriptExperience = map[string]residentScriptExperience{program.ID: {Deaths: 1, Until: w.now().Add(time.Minute)}}
		if objective() == quest {
			t.Error("paid flight offered while destination quest is cooling after death")
		}
		gold := e.char.Gold
		if w.runResidentScoredAction(e, residentBid{Goal: "script", Script: flight.ID}) || e.char.Gold != gold || r.script != nil {
			t.Fatal("stale flight started despite destination cooldown")
		}
		r.scriptExperience[program.ID] = residentScriptExperience{Deaths: 1, Until: w.now()}
		if objective() != quest {
			t.Error("flight still blocked after cooldown")
		}
		r.workLedger = &residentWorkLedger{Blocked: []residentWorkBlock{{
			Key: "quest:" + quest, Reason: residentBlockRoute, RetryAfter: w.now().Add(time.Minute),
		}}}
		if objective() == quest {
			t.Error("transport bypassed a blocked quest")
		}
		r.workLedger.Blocked[0].Released = w.now()
		if objective() != quest {
			t.Error("released quest did not recover its flight")
		}
	})
}
