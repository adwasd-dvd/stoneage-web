package world

import (
	"testing"

	"sa/server/internal/data"
)

func TestResidentWiderSearchFindsReachableSideOfTrainingArea(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 10006, 25, 50)
		e.char.Level = 30

		// Use the native turtle group and original collision map. Occupy the
		// first edge of the encounter and leave a different edge accessible.
		area := *game.Battle.AreaAt(e.floor, e.x, e.y)
		area.X1, area.X2, area.Y1, area.Y2 = 25, 31, 54, 61
		battleData, localGame := *game.Battle, *game
		battleData.Areas = []data.EncountArea{area}
		localGame.Battle, w.aiActors.training[e.floor] = &battleData, battleData.Areas
		w.game = &localGame
		nextID := 700_000_000
		for x := 25; x <= 27; x++ {
			for y := 54; y <= 56; y++ {
				nextID++
				w.floors[e.floor][nextID] = &entity{id: nextID, floor: e.floor, x: x, y: y, kind: "npc"}
			}
		}
		if _, found := w.residentNearbyTrainingAnchorWithin(e, 20); found {
			t.Error("occupied nearest edge should make the ordinary anchor miss")
			return
		}
		at, found := w.residentWiderTrainingAnchor(e, 20)
		if !found || battleData.AreaAt(e.floor, at.x, at.y) == nil ||
			len(w.searchAIResidentPath(e, e.x, e.y, at, 20)) == 0 {
			t.Errorf("expected a reachable tile beyond the occupied edge, got %+v", at)
			return
		}
		loadout := w.residentTrainingLoadout(e)
		w.markResidentTrainingRisk(e, &area, 1, &loadout, residentTrainingWithdrawal)
		if _, found := w.residentWiderTrainingAnchor(e, 20); found {
			t.Error("an alternate tile must not bypass danger recorded for the encounter")
		}
	})
}
