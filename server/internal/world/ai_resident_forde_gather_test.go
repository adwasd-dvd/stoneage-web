package world

import (
	"testing"

	"sa/server/internal/data"
)

func TestFordePracticeFollowerFinishesNativeReturnAfterLeaderCrosses(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		first := w.aiActors.profiles[aiCompanionProfiles]
		second := w.aiActors.profiles[aiCompanionProfiles+1]
		leader := w.placeAIActor(first, 5000, 57, 23)
		peer := w.placeAIActor(second, 300, 264, 417)
		if leader == nil || peer == nil {
			t.Error("requires the public Forde gate and its outdoor landing")
			return
		}
		w.attachCompanion(leader, second)
		first.resident.supportPeers[0] = peer
		questItem := w.game.Items[2517]
		if questItem == nil || !questItem.DropAtLogout {
			t.Error("requires the original protected crystal")
			return
		}
		peer.inv[data.EquipSlots] = w.newItem(questItem)
		peer.setEventNow(31)
		step := &residentFordePractice{door: aiWaypoint{exitFloor: 300}, peer: peer}
		var found bool
		step.returnDoor, found = w.residentFordePracticeReturn(peer, aiWaypoint{x: peer.x, y: peer.y})
		if !found {
			t.Error("native return door must be reachable")
			return
		}

		w.releaseFordePracticePeer(leader, step)
		returning := second.resident.training.fordePractice
		if returning == nil || !returning.walkingBack || returning.returnDoor != step.returnDoor ||
			first.resident.supportPeers[0] != nil || second.owner != nil {
			t.Error("the former follower should finish the same native walking return")
			return
		}
		for range 10 {
			if peer.floor == 5000 {
				break
			}
			peer.stepTokens = 2
			if !w.stepResidentFordePractice(peer) {
				t.Error("the follower's native movement stopped before reaching the door")
				return
			}
		}
		if peer.floor != 5000 || second.resident.training.fordePractice != nil ||
			!peer.eventNow(31) || !w.hasItem(peer, 2517) {
			t.Error("the follower should be back in Forde with its original active quest and item")
		}
	})
}
