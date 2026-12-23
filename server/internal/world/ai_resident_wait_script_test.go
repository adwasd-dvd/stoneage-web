package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentWaitScriptOwnership(t *testing.T) {
	for _, mode := range []string{"ruri", "water", "other", "idle", "full"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 7); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.RecordAIHistory = true
				w.Rules.EncounterRate = 0
				now := w.now()
				w.now = func() time.Time { return now }
				w.aiActors.nextTick = now.Add(time.Hour)
				const id = "ruri-cave"
				plan := activityPlanByID(t, id)
				quest := &activities.Script{ID: "assa-07330a6304a9", Title: plan.Title, Category: "任务", Code: [][]string{{"activity", id}}}
				w.aiActors.scripts = map[string]*activities.Script{quest.ID: quest}
				w.aiActors.activityScripts = map[string]*activities.Script{id: quest}
				profiles := w.aiActors.profiles[aiCompanionProfiles : aiCompanionProfiles+7]
				e := w.placeAIActor(profiles[0], 200, 228, 988)
				r := e.aiActor.resident
				e.setEventDone(4)
				e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 70, 250, 250, 250, 80
				e.char.HP, e.char.MP, e.char.Gold = -1, 100, 5000
				pet := w.petAt(e, e.pets.Battle)
				if pet == nil {
					t.Error("missing battle pet")
					return
				}
				pet.Level, pet.VariableAI = 65, 10000
				pet.HP = w.petMaxHP(pet)
				e.inv = &inventory{}
				reward := w.newItem(game.Items[1612])
				reward.QuestReward = true
				e.inv[data.EquipSlots] = reward
				defer func() {
					if w.petAt(e, e.pets.Battle) != pet || e.inv[data.EquipSlots] != reward || !reward.QuestReward || e.char.Gold != 5000 {
						t.Error("pet, reward or cash changed")
					}
				}()
				// An old gate wait remains observable during the cave approach.
				r.training.gateLayover = true
				if _, ok := w.observeResidentWait(e, now); !ok {
					t.Error("missing training wait")
					return
				}
				now = now.Add(residentWaitAlternativeAfter)
				delay := &activities.Script{ID: "test-wait-owner", RunMinutes: 15, Code: [][]string{{"delay", "0"}, {"delay", "120000"}, {"delay", "120000"}, {"delay", "120000"}, {"delay", "120000"}}}
				if mode == "full" {
					for _, p := range profiles[1:] {
						actor := w.placeAIActor(p, fishingVillage, 91, 90)
						w.startResidentScript(actor, delay)
						w.stepResidentScript(actor)
						if p.resident.script == nil || p.resident.script.pc != 1 {
							t.Error("missing active holder")
							return
						}
					}
				}
				e.stepTokens = 2
				switch mode {
				case "ruri":
					// Use the activity's deadline, not the generic five-minute trial.
					if !w.startResidentActivityScript(e, quest, id) || r.script == nil || !r.script.expires.After(now.Add(4*residentWaitAlternativeGap)) {
						t.Error("Ruri did not start with its normal activity budget")
						return
					}
				case "water":
					water := &activities.Script{ID: "quest:hero-water-stone", Title: "涛之圣石", Category: "任务", Code: [][]string{{"activity", heroWaterStonePlan}}}
					w.startResidentScript(e, water)
					before := r.script
					r.waitCap.since = now.Add(-residentWaitRemedyAfter)
					if w.stepResidentWaitCap(e) || r.waitCap.stage != residentWaitRetry || r.script != before {
						t.Error("gate remedy preempted the running quest")
					}
					r.waitCap.since = now.Add(-residentWaitAlternativeAfter)
					x, y := e.x, e.y
					before.waitUntil = now.Add(10 * time.Minute)
					before.expires = now.Add(15 * time.Minute)
					deadline, until := before.expires, before.waitUntil
					for turn := 0; turn < 4; turn++ {
						now = now.Add(121 * time.Second)
						e.stepTokens = 2
						if w.stepResidentWaitCap(e) || w.tryResidentActivityScript(e, quest, id, turn%2 == 0) ||
							w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: id, Script: quest.ID}) || e.x != x || e.y != y ||
							r.script != before || before.pc != 0 || before.expires != deadline || before.waitUntil != until || w.aiActors.activeScriptTrials != 1 {
							t.Errorf("stone quest lost ownership on retry %d, count=%d", turn+1, w.aiActors.activeScriptTrials)
							return
						}
					}
					w.finishResidentScript(e, "explicit pause", false)
					if r.script != nil || w.aiActors.activeScriptTrials != 0 {
						t.Error("pause did not release the stone quest slot")
						return
					}
					if !w.startResidentActivityScript(e, quest, id) || r.script == nil || r.script.entryID != quest.ID || w.aiActors.activeScriptTrials != 1 {
						t.Error("next quest did not take the released slot")
					}
					return
				case "other":
					w.startResidentScript(e, delay)
					w.stepResidentScript(e)
					if r.script == nil || r.script.pc != 1 {
						t.Error("delay script did not reach the first wait")
						return
					}
				}
				bids := w.residentWaitAlternatives(e)
				if len(bids) == 0 || bids[0].Quest != id {
					t.Error("expected Ruri as the first alternative")
					return
				}
				before := r.script
				if before == nil {
					e.stepTokens = 2
					w.stepResidentWaitCap(e)
					if mode == "idle" {
						if r.script == nil || r.script.entryID != quest.ID || w.aiActors.activeScriptTrials != 1 {
							t.Error("idle resident did not start Ruri exactly once")
						}
						return
					}
					if r.script != nil || w.aiActors.activeScriptTrials != 6 {
						t.Error("seventh script admitted")
					}
					for _, p := range profiles[1:] {
						if p.resident.script == nil || p.resident.script.pc != 1 {
							t.Error("holder displaced")
						}
					}
					return
				}
				x, y := e.x, e.y
				expiry := before.expires
				if mode == "ruri" {
					for _, stale := range []residentBid{
						{Goal: "quest", Quest: id, Script: quest.ID},
						{Goal: "quest", Quest: id, fundedDispatch: &residentWorkResume{}},
						{Goal: "quest", Quest: id, freightProof: &residentWorkResume{}},
						{Goal: "quest", Quest: heroWaterStonePlan},
					} {
						e.stepTokens = 2
						if w.runResidentScoredAction(e, stale) || r.script != before || e.x != x || e.y != y ||
							before.expires != expiry || w.aiActors.activeScriptTrials != 1 {
							t.Fatal("stale dispatch advanced or replaced the interpreter")
						}
					}
				}
				for turn := 0; turn < 4; turn++ {
					pc, until := before.pc, before.waitUntil
					e.stepTokens = 2
					if w.stepResidentWaitCap(e) || r.script != before || before.pc != pc || before.waitUntil != until ||
						before.expires != expiry || w.aiActors.activeScriptTrials != 1 {
						t.Errorf("wait displaced active run on attempt %d, count=%d", turn+1, w.aiActors.activeScriptTrials)
						return
					}
					now = now.Add(residentWaitAlternativeGap)
					w.stepResidentScript(e)
				}
				if mode == "other" {
					ends := 0
					for _, event := range e.aiActor.history {
						if event.Kind == "脚本结束" {
							ends++
						}
					}
					if r.script != nil || w.aiActors.activeScriptTrials != 0 || ends != 1 {
						t.Error("finished script did not release its slot")
					}
				} else if r.script != before || (e.x == x && e.y == y) {
					t.Error("Ruri made no further movement")
				}
			})
		})
	}
}
