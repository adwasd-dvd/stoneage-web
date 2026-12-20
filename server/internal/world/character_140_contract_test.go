package world

import (
	"fmt"
	"strings"
	"testing"

	"sa/server/internal/data"
)

// The gated stage and its automatic fallback must agree with both guide and picker.
func TestCharacterTrainingAdultGate(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	ch := newChar(t, db, "stage-gate", h.Floor, h.X, h.Y)
	ch.Hometown, ch.Elder, ch.Level = 1, -1, 70
	w.Enter(ch, &fakeClient{})
	w.Do(func() {
		e := w.players[int(ch.ID)]
		fixed, ok := w.playerTrainingDestination("fishing-training-zone-607")
		auto, found := w.playerTrainingDestination(trainingCampaignID)
		if !ok || !found {
			t.Error("missing fixed or automatic character route")
			return
		}
		entry := w.playerTrainingEntry(e, fixed)
		hint, known := publicGameGuide("70级去哪练级")
		if !known || hint.Text != entry.Purpose || !strings.Contains(entry.Reason, "成人礼") {
			t.Error("missing stage gate or inconsistent advice", entry, hint)
		}
		for _, level := range []int{70, 75, 76} {
			e.char.Level = level
			stop, why := w.trainingCampaignPlan(e, auto)
			want := 835
			if level == 76 {
				want = 847
			} else if !strings.Contains(hint.Text, stop.name) {
				t.Error("missing fallback in player guide", stop.name)
			}
			if why != "" || stop.encounter != want || e.eventDone(4) {
				t.Error("unexpected unqualified route", level, stop, why)
			}
		}
		e.char.Level = 70
		e.setEventDone(4)
		for _, route := range []residentTrainingDestination{fixed, auto} {
			if stop, why := w.trainingCampaignPlan(e, route); why != "" || stop.encounter != 607 {
				t.Error("adult route unavailable", stop, why)
			}
		}
	})
}

func TestTrainingPairRequirementsInGuide(t *testing.T) {
	for _, refs := range [][]TrainingFact{PetTrainingReferences(), TrioTrainingReferences()} {
		for _, r := range refs {
			for _, part := range []string{"经验共享", "忠诚度", "100", fmt.Sprint(residentSafeBattleLoyalty), fmt.Sprintf("覆盖 %d 级", r.Until)} {
				if !strings.Contains(r.Text, part) {
					t.Errorf("%s omits %q", r.ID, part)
				}
			}
		}
	}
}
