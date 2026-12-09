package world

import (
	"strings"
	"testing"
)

// The Five Brothers stage covers every resident from Lv.30 to Lv.79 who has
// not finished event 31. Its native trial is a single Lv.67–68 guardian, and
// the quest is not offered until a healthy resident could win that fight. The
// career plan must then name the training gap instead of a quest step the
// resident cannot start (#553).
func TestResidentCareerDefersFiveBrothersUntilTrialIsWinnable(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.EndEvents, p.char.NowEvents = 55, "4", ""
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		if got := playerResidentCareer(e).Name; got != "解五兄弟之谜" {
			t.Errorf("the level-and-event plan changed: %s", got)
			return
		}
		weak := w.residentCareer(e)
		if weak.Name == "解五兄弟之谜" || !strings.Contains(weak.Next, "布鲁德") {
			t.Errorf("a resident who cannot win the trial was still told to start the quest: %+v", weak)
		}
		plan, _ := playerAssistPlan(playerQuestPrefix + "five-brothers")
		if w.residentQuestTrialBlock(e, plan) == "" {
			t.Error("the fixture should fail the native trial forecast")
		}

		e.setEventNow(28)
		if got := w.residentCareer(e).Name; got != "解五兄弟之谜" {
			t.Errorf("a started puzzle must keep its quest stage: %s", got)
		}
		e.char.NowEvents = ""

		e.char.Str, e.char.Tgh, e.char.Vital = 200, 200, 200
		if w.residentQuestTrialBlock(e, plan) != "" {
			t.Error("the strong fixture should pass the native trial forecast")
			return
		}
		if got := w.residentCareer(e).Name; got != "解五兄弟之谜" {
			t.Errorf("a resident ready for the trial should be sent to the quest: %s", got)
		}
		// A recent defeat changes the departure check, not the stage.
		e.char.HP = 1
		if got := w.residentCareer(e).Name; got != "解五兄弟之谜" {
			t.Errorf("the stage flipped on current HP: %s", got)
		}
		e.setEventDone(31)
		if got := w.residentCareer(e).Name; got != "完成中期任务" {
			t.Errorf("finishing the quest should advance the stage: %s", got)
		}
	})
}

// Saves, decisions and training scores all report the same stage.
func TestResidentCareerIsReportedConsistently(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.EndEvents, p.char.NowEvents = 55, "4", ""
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		want := w.residentCareer(e).Name
		if want == "解五兄弟之谜" {
			t.Error("fixture should be deferred")
			return
		}
		if got := w.residentDecisionState(e).Career; got != want {
			t.Errorf("decision state reports %q, want %q", got, want)
		}
		if got := w.actorObservation(e).Career; got == nil || got.Name != want {
			t.Errorf("model observation reports %+v, want %q", got, want)
		}
	})
}
