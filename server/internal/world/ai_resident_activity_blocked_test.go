package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestBlockedOptionalHeroScriptReturnsControlToCampaign(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.RecordAIHistory = true

		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		profile.resident.circuit = w.fishingResidentCircuit()
		e := w.placeAIActor(profile, fishingVillage, 54, 92)
		e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 97, 3, -1, 0
		e.setEventNow(28)
		shell, paper := w.newItem(game.Items[2414]), w.newItem(game.Items[2507])
		e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = shell, paper
		// There is no legal item transport or public exit in this fixture.
		// Leave the hero gate unchanged so its own prerequisites still apply.
		for point, portal := range game.Warps[fishingVillage] {
			if portal.ToFloor == fishingOutskirts {
				delete(game.Warps[fishingVillage], point)
			}
		}
		w.startResidentScript(e, &residentHeroIslandEntryScript)
		profile.resident.script.expires = w.now().Add(30 * time.Minute)
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 6 {
			if profile.resident.script == nil {
				break
			}
			e.stepTokens = 2
			w.stepResidentScript(e)
			now = now.Add(time.Minute)
		}
		if profile.resident.script != nil {
			t.Error("unchanged optional transport restriction kept the campaign occupied for at least five minutes")
		}
		if e.inv[data.EquipSlots] != shell || e.inv[data.EquipSlots+1] != paper || !e.eventNow(28) ||
			e.char.Gold != 0 || e.floor != fishingVillage {
			t.Error("blocked script changed protected inventory, the quest state, location or balance")
		}
	})
	if w.Panics() != 0 {
		t.Error("blocked activity regression panicked")
	}
}
