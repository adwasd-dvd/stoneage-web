package world

import (
	"strings"
	"testing"
	"time"
)

func TestAIHistorySkipsRecentIdenticalLine(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		w.RecordAIHistory = true
		now := time.Unix(1_800_000_000, 0)
		w.now = func() time.Time { return now }
		p := &aiActorProfile{}
		w.recordAIProfile(p, "补给", "先回村准备")
		now = now.Add(time.Second)
		w.recordAIProfile(p, "补给", "先回村准备")
		w.recordAIProfile(p, "换练级点", "去别处")
		w.recordAIProfile(p, "补给", "先回村准备")
		if len(p.history) != 2 {
			t.Fatalf("a repeated line within the window should be kept once, got %d entries", len(p.history))
		}
		w.recordAIProfile(p, "出售", "先回村准备")
		if len(p.history) != 3 {
			t.Fatal("the same text under another kind is a different line")
		}
		now = now.Add(aiHistoryRepeatWindow*time.Second + time.Second)
		w.recordAIProfile(p, "补给", "先回村准备")
		if len(p.history) != 4 {
			t.Fatal("the line should be recorded again after the window")
		}
		for i := range aiHistoryRepeatScan {
			w.recordAIProfile(p, "升级", strings.Repeat("·", i+1))
		}
		w.recordAIProfile(p, "补给", "先回村准备")
		if got := p.history[len(p.history)-1].Text; got != "先回村准备" {
			t.Fatalf("a line beyond the scanned tail is recorded again, last=%q", got)
		}
	})
}

// #647: a resident that bounced through the fishing-village gate waits
// inside instead of crossing back out on the next step.
func TestResidentGateBounceHoldsResidentInVillage(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm, e.noenemy = 52, -1, 120, 100, 1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.LimitLevel, pet.VariableAI = 25, 25, -100000
		now := w.now()
		w.now = func() time.Time { return now }
		r := p.resident
		trial := &r.training
		walkIn := func() {
			t.Helper()
			trial.nextAdvice = time.Time{}
			w.seekResidentTraining(e)
			for range 20 {
				if e.floor == fishingVillage {
					return
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepResidentGateLayover(e)
			}
			t.Fatalf("resident did not walk back in: map %d (%d,%d) %q", e.floor, e.x, e.y, p.goal)
		}
		prep := func() int {
			n := 0
			for _, h := range p.history {
				if strings.Contains(h.Text, "先回村准备") {
					n++
				}
			}
			return n
		}
		walkIn()
		if trial.gateBounces != 0 || w.residentGateHeld(e) {
			t.Fatal("a first return is not a bounce")
		}
		// Something sends the resident straight back out; the map still
		// has nothing for it.
		now = trial.gateRecheck
		w.placeOnFloor(e, fishingOutskirts, 114, 662, e.dir)
		trial.gateLayover = false
		walkIn()
		if trial.gateBounces != 1 || !trial.gateRecheck.Equal(now.Add(2*residentGateRecheck)) || !w.residentGateHeld(e) {
			t.Fatalf("second return should double the wait and hold: bounces=%d recheck in %s",
				trial.gateBounces, trial.gateRecheck.Sub(now))
		}
		if n := prep(); n != 1 {
			t.Fatalf("the repeated supply line should be on record once, got %d", n)
		}
		trial.gateLayover = false // a plan that would otherwise walk it out
		for range 60 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = time.Time{}, time.Time{}
			w.stepAIResident(e)
			if e.floor != fishingVillage {
				t.Fatalf("held resident left the village: map %d (%d,%d) %q", e.floor, e.x, e.y, p.goal)
			}
		}
		pet.Level++
		if w.residentGateHeld(e) || trial.gateBounces != 0 {
			t.Fatal("a change of the resident's own state should end the hold")
		}
	})
}
