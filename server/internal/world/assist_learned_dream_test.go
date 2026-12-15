package world

import (
	"sa/server/internal/activities"
	"testing"
)

func TestLearnedDreamExchangeNeedsNativeConfirmation(t *testing.T) {
	for i := 1; i <= 3; i++ {
		p, ok := playerAssistPlan("quest:dream-deliver-" + itoa(i))
		if !ok {
			t.Fatal("missing plan")
		}
		found := false
		for _, s := range p.Stage {
			if s.Target.Action != "exchange" {
				continue
			}
			found = true
			step := activities.Step{Task: s.Title, Phase: s.Phase, Target: s.Target}
			if _, ok := learnedActivityForStep(p, step); ok {
				t.Errorf("published exchange %s", p.ID)
			}
			old := learnedAssistActivity{p.ID, s.Title, s.Phase, s.Target.NPC, s.Target.Floor, s.Target.At}
			if _, ok := old.reviewedAction(false); ok {
				t.Errorf("accepted old exchange %s", p.ID)
			}
		}
		if !found {
			t.Error("missing exchange")
		}
	}
}
