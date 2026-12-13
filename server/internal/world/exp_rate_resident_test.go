package world

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
)

// At expRate 3 a raw 1-XP win pays 3 XP. The resident must still read it as a
// minimum award and leave the area after three of them in a row.
func TestResidentOneXPDetectorUsesRawAwardAtExpRate(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ExpRate = 3
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level = 13
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing village encounter")
			return
		}
		r := p.resident
		trial := &r.training
		trial.assigned, trial.area, trial.floor = true, area.Index, area.Floor
		trial.begin(w.now().Add(-time.Minute))
		for i := range 3 {
			en := enemyFighter(w, petEnemy(t, game, 1), 1, battle.EnemySlot(0))
			en.HP, en.MaxHP = 9999, 9999
			w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
			ft := e.fight
			if ft == nil {
				t.Errorf("battle %d did not start", i)
				return
			}
			ft.room.practiceArea = area
			ft.b.F[ft.slot].SharedExp = 1
			w.endBattle(ft.room, 0)
			if r.lastBattleXP != 3 {
				t.Errorf("battle %d: expRate 3 should pay 3 XP for a raw 1-XP win, got %d", i, r.lastBattleXP)
			}
		}
		if trial.assigned || !trial.known[area.Index].Avoid {
			t.Error("three raw 1-XP wins at expRate 3 should end the training attempt")
		}
	})
}

func TestResidentXPProofsUseTheSampleRate(t *testing.T) {
	sample := residentTrainingSample{Floor: 10006, Score: 1, MeasuredAt: time.Unix(1, 0), Minutes: 5,
		Spot: &residentPracticeSpot{PartySize: 1, XPPerMinute: 60}} // 300 XP in the window
	if sample.abuSoloProof() == nil {
		t.Error("300 XP from a sample without a rate (rate 1) proves the solo Abu session")
	}
	sample.ExpRate = 3
	if sample.abuSoloProof() != nil {
		t.Error("300 XP measured at expRate 3 is only 100 raw XP and must not prove the session")
	}
	sample.Spot.XPPerMinute = 150
	if sample.abuSoloProof() == nil {
		t.Error("750 XP measured at expRate 3 matches the rate-1 proof")
	}
	if got := sample.rateOneXP(150); got != 50 {
		t.Errorf("150 XP measured at expRate 3 = %v raw XP, want 50", got)
	}
	sample.ExpRate = 0
	if got := sample.rateOneXP(residentSoloRouteProofXP); got != residentSoloRouteProofXP {
		t.Errorf("a sample without a rate must read as rate 1, got %v", got)
	}
}

// A practice sample saved before #547 has no expRate field. After the world
// switches to expRate 3 it must keep the solo-route proof it earned at rate 1,
// and new windows record the rate they were measured at.
func TestResidentOldSaveSampleKeepsProofAtExpRate3(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ExpRate = 3
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.Level = 47 // past the plain Abu fallback: only a solo proof keeps the spot
		// Keep the sea passage closed, which now needs only an obedient pet
		// (#633): an open sea route would take precedence over Abu.
		w.petAt(e, e.pets.Battle).VariableAI = -9500
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || w.residentTrainingAreaFitsWithin(e, area, 18, 15) {
			t.Error("expected the real Abu spot to require a solo proof at this level")
			return
		}
		now := w.now()
		measured := now.Add(-time.Hour).Format(time.RFC3339Nano)
		load := func(extra string) residentTrainingSample {
			// 100 XP/min for 3 minutes: 300 XP, above the 250 XP rate-1 proof.
			saved := fmt.Sprintf(`{"level":45,"score":3,"until":%q,"floor":10006,`+
				`"spot":{"X":25,"Y":50,"PartySize":1,"XPPerMinute":100},"measuredAt":%q,"minutes":3%s}`,
				measured, measured, extra)
			var sample residentTrainingSample
			if err := json.Unmarshal([]byte(saved), &sample); err != nil {
				t.Fatal(err)
			}
			return sample
		}
		trial := &p.resident.training
		trial.known = map[int]residentTrainingSample{area.Index: load("")}
		if trial.known[area.Index].abuSoloProof() == nil || !w.residentTrainingSpotAllowed(e, area) {
			t.Error("an old 300 XP sample recorded at rate 1 must keep its solo Abu proof at expRate 3")
		}
		trial.known = map[int]residentTrainingSample{area.Index: load(`,"expRate":3`)}
		if trial.known[area.Index].abuSoloProof() != nil || w.residentTrainingSpotAllowed(e, area) {
			t.Error("the same 300 XP measured at expRate 3 is 100 raw XP and must not prove the route")
		}

		trial.known = nil
		trial.area, trial.floor = area.Index, e.floor
		trial.begin(now.Add(-3 * time.Minute))
		w.settleResidentTraining(e, trial)
		if got := trial.known[area.Index].ExpRate; got != 3 {
			t.Errorf("a new sample should record the rate it was measured at, got %v", got)
		}
		raw, err := json.Marshal(trial.known[area.Index])
		if err != nil || !strings.Contains(string(raw), `"expRate":3`) {
			t.Errorf("saved sample should carry expRate: %s %v", raw, err)
		}
	})
}
