package world

import (
	"strings"
	"testing"
)

func TestRebirthMilestoneRouteChoice(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "king-choice")
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points, e.char.Trans = 140, 0, 0
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.setEventDone(4)
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		if entry := w.playerCaveCampaignEntry(e); !strings.Contains(entry.Progress, darkChainTitle) || entry.Reason == "" {
			t.Errorf("finished caves should suggest the next script without restarting: %+v", entry)
		}
		w.placeOnFloor(e, 32008, 10, 10, 0)
		if !strings.Contains(guardianStop(e), "地守护兽") {
			t.Error("missing first guardian capture stop")
		}
		e.pets.Pets[0] = &Pet{TempNo: 693, Level: 1, Owner: e.char.ID}
		if guardianStop(e) != "" || residentMissingRebirthGuardian(e) != 0 {
			t.Error("player and resident must recognize the same guardian")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete rebirth checks")
	}
}
