package world

import (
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

func TestResidentXPProofsScaleWithExpRate(t *testing.T) {
	sample := residentTrainingSample{Floor: 10006, Score: 1, MeasuredAt: time.Unix(1, 0), Minutes: 5,
		Spot: &residentPracticeSpot{PartySize: 1, XPPerMinute: 60}} // 300 XP in the window
	r := DefaultRules()
	if sample.abuSoloProof(r.scaledXP(residentAbuSoloProofXP)) == nil {
		t.Error("300 XP at expRate 1 proves the solo Abu session")
	}
	r.ExpRate = 3
	if sample.abuSoloProof(r.scaledXP(residentAbuSoloProofXP)) != nil {
		t.Error("300 XP at expRate 3 is only 100 raw XP and must not prove the session")
	}
	sample.Spot.XPPerMinute = 150
	if sample.abuSoloProof(r.scaledXP(residentAbuSoloProofXP)) == nil {
		t.Error("750 XP at expRate 3 matches the rate-1 proof")
	}
	if got := r.scaledXP(residentSoloRouteProofXP); got != 150 {
		t.Errorf("route proof at expRate 3 = %v, want 150", got)
	}
	r.ExpRate = 0
	if got := r.scaledXP(residentSoloRouteProofXP); got != residentSoloRouteProofXP {
		t.Errorf("expRate 0 must keep the rate-1 threshold, got %v", got)
	}
}
