package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentFieldAidShinzoReturn(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		w.Rules.EncounterRate = 0
		helper := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 30607, 8, 11)
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 30607, 7, 11)
		prepareSharedAssistResident(w, helper)
		prepareSharedAssistResident(w, peer)
		peer.char.Vital, peer.char.Str, peer.char.Tgh, peer.char.Dex, peer.char.HP = 24, 8, 8, 8, 1
		gold, otherGold := peer.char.Gold, helper.char.Gold
		if !w.startResidentSharedAssist(peer, shinzoJade, "帮打返程") {
			t.Error("start")
			return
		}
		run := peer.aiActor.resident.sharedAssist
		w.tickPlayerAssistTasks()
		if !w.stepResidentSharedAssist(peer) || run.task.resume.helperUntil.IsZero() {
			t.Error("no recovery hold")
			return
		}
		const first = data.EquipSlots
		helper.inv[first] = w.newItem(game.Items[1612])
		helper.inv[first].Pile = 2
		if w.helpNearbyResident(helper) || helper.inv[first].count() != 2 || helper.aiActor.resident.helpPoints != 0 {
			t.Error("weak ration alone should not qualify")
			return
		}
		now = now.Add(16 * time.Second)
		// Both cover the nominal deficit. Prefer 125 over 165 even
		// when the larger ration is earlier in the bag.
		helper.inv[first+1] = w.newItem(game.Items[1239])
		helper.inv[first+2] = w.newItem(game.Items[1238])
		if who, maxHP, slot, points := w.residentAidOffer(helper); who != peer || maxHP != 120 || slot != first+2 || points <= 0 {
			t.Errorf("offer max=%d slot=%d points=%d", maxHP, slot, points)
			return
		}
		// Retain the 165 ration for a deterministic full heal even on
		// the lowest native recovery roll.
		helper.inv[first+2] = nil
		w.chooseResidentIntent(helper)
		if helper.aiActor.resident.intent.Goal != "help" || !w.stepResidentSelectedSkill(helper) {
			t.Errorf("aid not selected: %s", helper.aiActor.resident.intent.Goal)
			return
		}
		if helper.inv[first].count() != 2 || helper.inv[first+1] != nil || helper.party != nil || peer.party != nil || peer.char.HP != -1 || peer.aiActor.resident.sharedAssist != run || helper.aiActor.resident.helpPoints <= 0 {
			t.Error("native aid did not settle")
			return
		}
		if !helper.aiActor.resident.nextHelpGive.Equal(now.Add(residentHelpCooldown)) || !peer.aiActor.resident.nextHelpReceive.Equal(now.Add(residentHelpCooldown)) {
			t.Error("missing aid cooldown")
		}
		for i := 0; i < 4000 && peer.aiActor.resident.sharedAssist != nil; i++ {
			now = now.Add(200 * time.Millisecond)
			peer.stepTokens = StepBurst
			w.tickConfiguredFieldRecovery()
			w.tickPlayerAssistTasks()
			w.stepResidentSharedAssist(peer)
		}
		if run.task.result().State != assistTaskCompleted || peer.floor != 30602 || peer.x != 47 || peer.y != 24 || peer.char.Gold != gold || helper.char.Gold != otherGold || peer.eventNow(69) || peer.eventDone(69) {
			t.Errorf("return %+v at %d", run.task.result(), peer.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestResidentFieldAidReservedRations(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		donor := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingElderHouse, 20, 16)
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingElderHouse, 21, 16)
		prepareSharedAssistResident(w, donor)
		prepareSharedAssistResident(w, peer)
		peer.char.Vital, peer.char.Str, peer.char.Tgh, peer.char.Dex, peer.char.HP = 24, 8, 8, 8, 1
		const first = data.EquipSlots
		donor.inv[first] = w.newItem(game.Items[1237])
		donor.inv[first+1] = w.newItem(game.Items[1238])
		donor.inv[first+1].QuestReward = true
		donor.inv[first+2] = w.newItem(game.Items[1239])
		donor.inv[first+2].Merged = true
		if who, _, _, _ := w.residentAidOffer(donor); who != nil {
			t.Error("reserved stock made the last ration available")
		}
		donor.inv[first+3] = w.newItem(game.Items[1612])
		if who, _, slot, points := w.residentAidOffer(donor); who != peer || slot != first || points <= 0 {
			t.Errorf("wrong offer slot=%d points=%d", slot, points)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
