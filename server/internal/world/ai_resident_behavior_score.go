package world

import (
	"math"
	"slices"
	"time"
)

const residentBehaviorWindow = 5 * time.Minute

type residentBehaviorChange struct {
	At    int64   `json:"at"`
	Delta float64 `json:"delta"`
}

type residentBehaviorScore struct {
	Total  float64                  `json:"total"`
	Latest residentBehaviorChange   `json:"latest,omitzero"`
	Recent []residentBehaviorChange `json:"recent,omitempty"`
}

func (s aiActorSave) behaviorTotal() float64 {
	total := s.HelpPoints
	if s.TradeMerit != nil {
		total += s.TradeMerit.Points
	}
	for _, points := range s.Milestones {
		total += points
	}
	spent := 0.0
	if s.BehaviorLedger != nil {
		spent = s.BehaviorLedger.Spent
		if b := s.BehaviorLedger.Score; b != nil {
			return b.balance() - spent // v2 balance (#552)
		}
	}
	// Ranking and reincarnation use the net score after spending (#531).
	return s.TrainingPoints + float64(total) - spent
}

// Snapshots are immutable once queued for saving. Transactional callers only
// install the resulting tracker after their whole game action commits.
func (s *aiActorSave) settleBehaviorScore(now time.Time) {
	if s.Disposition == nil {
		return
	}
	total := s.behaviorTotal()
	if s.BehaviorScore == nil {
		s.BehaviorScore = &residentBehaviorScore{Total: total}
		return
	}
	previous := s.BehaviorScore
	delta := total - previous.Total
	if math.Abs(delta) < 1e-8 {
		return
	}
	at, cutoff := now.Unix(), now.Add(-residentBehaviorWindow).Unix()
	recent := previous.Recent
	for len(recent) > 0 && recent[0].At <= cutoff {
		recent = recent[1:]
	}
	latest := residentBehaviorChange{At: at, Delta: delta}
	recent = slices.Clone(recent)
	if last := len(recent) - 1; last >= 0 && recent[last].At == at {
		recent[last].Delta += delta
	} else {
		recent = append(recent, latest)
	}
	s.BehaviorScore = &residentBehaviorScore{Total: total, Latest: latest, Recent: recent}
}
