package world

import (
	"testing"
	"time"
)

func TestResidentRuriRouteFromIsland(t *testing.T) {
	for _, tc := range []struct {
		name       string
		x, y, item int
	}{
		{"necklace", 307, 887, 2699}, {"diary", 308, 886, 2698},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.EncounterRate = 0
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, 200, tc.x, tc.y)
				e.char.Level, e.char.HP = 70, -1
				e.setEventDone(4)
				if tc.item == 2698 {
					e.setEventNow(39)
					w.addItem(e.inv, w.newItem(game.Items[2699]))
				}
				clock := w.now
				now := clock()
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				for i := 0; i < 600; i++ {
					now = now.Add(3 * time.Second)
					e.stepTokens = 2
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					w.pursueResidentActivity(e, "ruri-cave")
					if w.exBagEntries(e, tc.item) == 1 {
						t.Logf("received %d in %d decisions", tc.item, i+1)
						return
					}
					if !p.resident.nextPetQuest.IsZero() && now.Before(p.resident.nextPetQuest) {
						break
					}
				}
				t.Errorf("missing %d at floor %d (%d,%d), %s", tc.item, e.floor, e.x, e.y, p.goal)
			})
		})
	}
}
