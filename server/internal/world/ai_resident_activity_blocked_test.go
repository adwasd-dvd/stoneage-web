package world

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentHeroEntryBuysNativeFeatherWithOneFreeSlot(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.Rules.EncounterRate = 0
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		profile.resident.circuit = w.fishingResidentCircuit()
		e := w.placeAIActor(profile, fishingVillage, 54, 92)
		e.char.Level, e.char.HP, e.char.Gold = 97, -1, 30000
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 95, 10000
		pet.HP = w.petMaxHP(pet)
		e.inv = &inventory{}
		shell := w.newItem(game.Items[2414])
		e.inv[data.EquipSlots] = shell
		for i := data.EquipSlots + 1; i < data.ItemSlots-1; i++ {
			e.inv[i] = w.newItem(game.Items[1568])
		}

		plan, found := playerAssistPlan("quest:hero-island-entry")
		if !found {
			t.Error("missing the native island entry plan")
			return
		}
		if step, ok := w.residentActivityStep(e, plan); !ok || step.Target.To != 1000 || step.Target.Action != "feather" {
			t.Errorf("expected the native Samugir flight, got %+v", step)
			return
		}
		quote, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || quote.cost != 7500 || quote.offer.shop == nil {
			t.Errorf("one free bag slot should admit a single native feather purchase, got cost %d, admitted %t", quote.cost, ok)
			return
		}
		gold := e.char.Gold
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.startResidentScript(e, &residentHeroIslandEntryScript)
		run := profile.resident.script
		const retryReason = "existing script retry"
		run.retryFrame, run.retryReason, run.retries = run.residentScriptFrame, retryReason, 2
		for _, reason := range []string{"first refusal", "first refusal", "different refusal"} {
			run.activityBlock = reason
			w.handleBlockedCampaignHeroEntry(e, run)
		}
		if profile.resident.script != run || run.heroEntryBlock.count != 1 ||
			run.retryFrame != run.residentScriptFrame || run.retryReason != retryReason || run.retries != 2 {
			t.Error("changed entry refusal did not start a new streak independently of script retries")
			return
		}
		for range 1200 {
			if profile.resident.script == nil || e.floor == 500 {
				break
			}
			now = now.Add(200 * time.Millisecond)
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepResidentScript(e)
		}
		if run.heroEntryBlock.count != 0 ||
			run.retryFrame != run.residentScriptFrame || run.retryReason != retryReason || run.retries != 2 {
			t.Error("resumed entry did not clear only the entry refusal streak")
		}
		if e.floor != 500 || e.char.Gold != gold-quote.cost || e.inv[data.EquipSlots] != shell ||
			w.freeBagSlots(e) != 1 || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
			t.Errorf("resident did not purchase, consume and enter through the native gate with one free slot: floor %d, cost %d, free bag %d, goal %q", e.floor, gold-e.char.Gold, w.freeBagSlots(e), profile.goal)
		}
	})
	if w.Panics() != 0 {
		t.Error("resident island entry regression panicked")
	}
}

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
		// Cover routine training supplies without funding the 7,500-stone feather.
		const startingGold = 2000
		e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 97, 3, -1, startingGold
		e.setEventDone(4) // This reborn resident has already completed adulthood.
		e.setEventNow(28)
		shell, paper := w.newItem(game.Items[2414]), w.newItem(game.Items[2507])
		e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = shell, paper
		// There is no legal item transport or public exit in this fixture.
		// Leave the hero gate unchanged so its own prerequisites still apply.
		villageWarps := maps.Clone(game.Warps[fishingVillage])
		for point, portal := range game.Warps[fishingVillage] {
			if portal.ToFloor == fishingOutskirts {
				delete(game.Warps[fishingVillage], point)
			}
		}
		w.startResidentScript(e, &residentHeroIslandEntryScript)
		r := profile.resident
		r.script.expires = w.now().Add(30 * time.Minute)
		r.intent = residentIntent{Goal: "quest", Until: r.script.expires}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for attempt := 1; attempt <= 3; attempt++ {
			e.stepTokens = 2
			w.stepResidentScript(e)
			if attempt < 3 && (r.script == nil || r.script.heroEntryBlock.count != attempt) {
				t.Errorf("expected refusal %d without releasing the campaign yet", attempt)
				return
			}
			now = now.Add(time.Minute)
		}
		if profile.resident.script != nil {
			t.Error("unchanged optional transport restriction kept the campaign occupied after three refusals")
			return
		}
		if e.inv[data.EquipSlots] != shell || e.inv[data.EquipSlots+1] != paper || !e.eventNow(28) ||
			e.char.Gold != startingGold || e.floor != fishingVillage {
			t.Error("blocked script changed protected inventory, the quest state, location or balance")
		}
		if !slices.ContainsFunc(profile.history, func(event aiActorMilestone) bool {
			return event.Kind == "脚本暂停" && strings.Contains(event.Text, "入岛任务连续受阻")
		}) {
			t.Error("expected the script to yield because of repeated transport blocks")
			return
		}

		// Reopen the ordinary village exit so the scheduler can execute a
		// training departure after the blocked-script assertions above.
		game.Warps[fishingVillage] = villageWarps
		trainingExit := r.circuit.leaveVillage[r.doorOffset]
		for range 180 {
			now = now.Add(time.Second)
			floor, x, y := e.floor, e.x, e.y
			e.stepTokens = 2
			w.tickAIActors()
			if r.script != nil && r.script.entryID == residentHeroIslandEntryScript.ID {
				t.Error("scheduler immediately restarted the blocked Hero Island script")
				return
			}
			if floor == fishingVillage && r.destination == trainingExit &&
				profile.goal == "explore" && r.intent.Goal == "explore" &&
				(e.floor != floor || e.x != x || e.y != y) {
				return
			}
		}
		t.Errorf("scheduler did not start the training departure: goal %q, intent %q, floor %d", profile.goal, r.intent.Goal, e.floor)
	})
	if w.Panics() != 0 {
		t.Error("blocked activity regression panicked")
	}
}
