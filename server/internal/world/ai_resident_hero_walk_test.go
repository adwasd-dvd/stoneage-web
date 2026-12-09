package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentHeroEntryAfterPublicWalk(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.RecordAIHistory = true
		w.Rules.EncounterRate = 0

		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		r := profile.resident
		r.circuit = w.fishingResidentCircuit()
		e := w.placeAIActor(profile, fishingVillage, 54, 92)
		e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 97, 3, -1, 2000
		e.setEventDone(4)
		e.setEventNow(28)
		shell, paper := w.newItem(game.Items[2414]), w.newItem(game.Items[2507])
		e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = shell, paper
		plan, found := playerAssistPlan("quest:hero-island-entry")
		if !found {
			t.Error("missing native Hero Island plan")
			return
		}

		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		t.Logf("start F%d (%d,%d); target F1000 (71,48)", e.floor, e.x, e.y)
		if step, ok := w.residentActivityStep(e, plan); ok {
			t.Logf("start action %s to F%d: %s", step.Target.Action, step.Target.To, step.Blocked)
		}

		// Exercise the ordinary public exit even if the quest planner prefers a feather.
		exit := r.circuit.leaveVillage[r.doorOffset]
		for range 600 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.walkAIResident(e, exit)
			if e.floor != fishingVillage {
				break
			}
		}
		t.Logf("after ordinary exit F%d (%d,%d)", e.floor, e.x, e.y)
		if e.floor != fishingOutskirts {
			t.Errorf("did not reach public outskirts; exit %+v", exit)
			return
		}
		if step, ok := w.residentActivityStep(e, plan); ok {
			t.Logf("outskirts action %s at F%d (%d,%d) to F%d: %s", step.Target.Action,
				step.Target.Floor, step.Target.At[0], step.Target.At[1], step.Target.To, step.Blocked)
		} else {
			t.Log("outskirts has no native Hero Island plan step")
		}
		for range 2000 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.walkResidentFreightRoad(e, &samugirFreight)
			if e.floor != fishingOutskirts {
				break
			}
		}
		t.Logf("after public road F%d (%d,%d)", e.floor, e.x, e.y)
		if e.floor != samugirCircuit.villageFloor {
			t.Errorf("public road did not reach Samugir; next waypoint %+v", r.destination)
			return
		}

		w.startResidentScript(e, &residentHeroIslandEntryScript)
		for range 600 {
			if r.script == nil || e.floor == 500 {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			before := e.floor
			w.stepResidentScript(e)
			if e.floor != before {
				t.Logf("script transition F%d -> F%d (%d,%d)", before, e.floor, e.x, e.y)
			}
		}
		t.Logf("end F%d (%d,%d), goal %q, script active %t", e.floor, e.x, e.y, profile.goal, r.script != nil)
		for _, event := range profile.history {
			if event.Kind == "任务卡关" || event.Kind == "脚本暂停" {
				t.Logf("%s: %s", event.Kind, event.Text)
			}
		}
		if e.floor != 500 {
			t.Error("native Hero Island gate did not admit the resident after the public walk")
		}
		if e.inv[data.EquipSlots] != shell || e.inv[data.EquipSlots+1] != paper ||
			!e.eventNow(28) || e.char.Gold != 2000 {
			t.Error("public walk changed protected quest state or balance")
		}
	})
	if w.Panics() != 0 {
		t.Error("public-walk probe panicked")
	}
}
