package world

import (
	"testing"
	"time"
)

func TestResidentBehaviorScoreTracksSignedSettlements(t *testing.T) {
	now := time.Unix(1000, 0)
	save := aiActorSave{Disposition: &residentDisposition{}, TrainingPoints: 15, HelpPoints: 8}
	save.settleBehaviorScore(now)
	if score := save.BehaviorScore; score.Total != 23 || len(score.Recent) != 0 {
		t.Fatalf("existing points were counted as new behavior: %+v", score)
	}
	save.TradeMerit = &residentTradeMerit{Points: 3}
	save.settleBehaviorScore(now.Add(time.Second))
	previous := save.BehaviorScore
	save.TrainingPoints -= 20
	save.settleBehaviorScore(now.Add(time.Second))
	if score := save.BehaviorScore; score.Total != 6 || score.Latest.Delta != -20 ||
		len(score.Recent) != 1 || score.Recent[0].Delta != -17 {
		t.Fatalf("settlements lost their newest delta or net per-second change: %+v", score)
	}
	if previous.Latest.Delta != 3 || previous.Recent[0].Delta != 3 {
		t.Fatal("updating a ledger mutated an already queued save")
	}
	save.settleBehaviorScore(now.Add(time.Minute))
	if save.BehaviorScore.Latest.Delta != -20 {
		t.Fatal("a save without a score change replaced the latest settlement")
	}
	save.HelpPoints += 2
	save.settleBehaviorScore(now.Add(6 * time.Minute))
	if score := save.BehaviorScore; len(score.Recent) != 1 || score.Recent[0].Delta != 2 {
		t.Fatalf("expired changes remained in the rate window: %+v", score)
	}
}
