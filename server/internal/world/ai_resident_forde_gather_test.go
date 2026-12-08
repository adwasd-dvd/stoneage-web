package world

import (
	"testing"
	"time"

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

func TestFordePracticeReturnChangesCooldownOnlyForSafeExperience(t *testing.T) {
	for _, tt := range []struct {
		name      string
		xp, petXP int
		unsafe    bool
		cooldown  time.Duration
	}{
		{"productive", 500, 400, false, 2 * time.Minute},
		{"no-pet-experience", 500, 0, false, 30 * time.Minute},
		{"unsafe", 500, 400, true, 30 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, _, game := trainingCampaignTestWorld(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.EncounterRate = 0
				profile := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(profile, 300, 264, 417)
				e.char.Level, e.char.HP, e.char.Charm = 60, -1, 100
				pet := w.petAt(e, e.pets.Battle)
				if pet == nil {
					t.Error("requires a resident battle pet")
					return
				}
				pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
				paper := w.newItem(game.Items[2507])
				e.inv[data.EquipSlots] = paper
				e.setEventNow(28)
				returnDoor, found := w.residentFordePracticeReturn(e, aiWaypoint{x: e.x, y: e.y})
				if !found {
					t.Error("requires the real Forde return gate")
					return
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				w.beginResidentFordePractice(e, &residentFordePractice{
					door: aiWaypoint{exitFloor: 300}, returnDoor: returnDoor, walkingBack: true,
					battles: 1, xp: tt.xp, petXP: tt.petXP, unsafe: tt.unsafe,
				})
				for i := 0; i < 10 && e.floor != 5000; i++ {
					e.stepTokens = 2
					w.stepResidentFordePractice(e)
				}
				if e.floor != 5000 || e.inv[data.EquipSlots] != paper || !e.eventNow(28) {
					t.Error("return changed the native trip or the protected quest state")
				}
				if got := profile.resident.training.nextFordePractice.Sub(now); got != tt.cooldown {
					t.Errorf("next practice check in %v, want %v", got, tt.cooldown)
				}
			})
			if w.Panics() != 0 {
				t.Error("native return regression panicked")
			}
		})
	}
}
