package world

import (
	"testing"

	"sa/server/internal/proto"
)

func TestNearbyPlayerHoverShowsCharactersAndResidentLevels(t *testing.T) {
	w, db, _ := setup(t)
	viewer := newChar(t, db, "hoverviewer", 1000, 47, 82)
	player := newChar(t, db, "hoverplayer", 1000, 47, 82)
	player.Level = 12
	client := &fakeClient{}
	w.Enter(viewer, client)
	w.Enter(player, &fakeClient{})
	checkLevel := func(id, level int) {
		t.Helper()
		for _, msg := range client.take() {
			if event, ok := msg.(*proto.ObjAppear); ok {
				for _, info := range event.Objs {
					if info.ID == id {
						if info.Level != level {
							t.Errorf("entity %d level = %d, want %d", id, info.Level, level)
						}
						return
					}
				}
			}
		}
		t.Errorf("entity %d was not sent to the viewer", id)
	}
	checkLevel(int(player.ID), 12)
	// A level-up must refresh the displayed level even without leaving the map.
	w.Do(func() { w.gainExp(w.players[int(player.ID)], w.game.Battle.NextLevelExp(12)) })
	checkLevel(int(player.ID), 13)

	var residentID int
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level = 38
		e := w.placeAIActor(profile, 1000, 47, 82)
		residentID = e.id
	})
	checkLevel(residentID, 38)

	pet := entity{kind: "pet", level: 22}
	if level := pet.info().Level; level != 22 {
		t.Errorf("pet level = %d, want 22", level)
	}
}
