package world

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestHeroFourStonesUsesNativeHandoff(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		resident      bool
		floor, x, y   int
		flights, fare int
	}{
		{name: "player-from-samugir", floor: 1000, x: 71, y: 49},
		{name: "resident-from-island", resident: true, floor: 500, x: 274, y: 369},
		{name: "resident-from-wind-stone", resident: true, floor: 5535, x: 4, y: 8},
		{name: "player-from-archaeologist", floor: 5541, x: 43, y: 7, flights: 2, fare: 2500},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			w, db, game := trainingCampaignTestWorld(t)
			const id = playerQuestPrefix + heroFourStonesPlan
			const startingGold = 30000
			stones := []int{18556, 18557, 18558, 18559}
			p, _ := playerAssistPlan(id)
			character := newChar(t, db, scenario.name, scenario.floor, scenario.x, scenario.y)
			client := &fakeClient{}
			w.Enter(character, client)
			var e *entity
			var profile *aiActorProfile
			catalog := filepath.Join(t.TempDir(), "scripts.json")
			if err := os.WriteFile(catalog, []byte(`{"version":1,"programs":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
			w.Do(func() {
				w.Rules.EncounterRate = 0
				e = w.players[int(character.ID)]
				if scenario.resident {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					if _, err := w.LoadAIResidentScripts(catalog); err != nil {
						t.Error(err)
						return
					}
					profile = w.aiActors.profiles[aiCompanionProfiles]
					e = w.placeAIActor(profile, scenario.floor, scenario.x, scenario.y)
				}
				if e.floor != scenario.floor {
					t.Errorf("fixture did not start on %d", scenario.floor)
					return
				}
				e.char.Level, e.char.Gold = 120, startingGold
				e.setEventDone(63)
				e.setEventNow(64)
				w.addItem(e.inv, w.newItem(game.Items[2414]))
				for _, item := range stones {
					w.addItem(e.inv, w.newItem(game.Items[item]))
				}
				w.addItem(e.inv, w.newItem(game.Items[18558]))

				pets := *e.pets
				for slot := range e.pets.Pets {
					e.pets.Pets[slot] = w.petFromEnemy(game.Battle.Enemies[9])
				}
				if step, ok := w.nativeActivityStep(e, p); !ok || !strings.Contains(step.Blocked, "宠物栏空位") {
					t.Errorf("expected a full pet bag to block handoff: %+v", step)
				}
				*e.pets = pets
				for slot, item := range e.inv {
					if item != nil && item.ID == 18557 {
						e.inv[slot] = nil
						if _, ok := w.nativeActivityStep(e, p); ok {
							t.Error("handoff was offered with one stone missing")
						}
						e.inv[slot] = item
						break
					}
				}
				for _, duplicate := range []int{18556, 18557, 18559} {
					slot := w.addItem(e.inv, w.newItem(game.Items[duplicate]))
					if step, ok := w.nativeActivityStep(e, p); !ok || !strings.Contains(step.Blocked, "各只携带一颗") {
						t.Errorf("expected spare material %d to block the native all-copies handoff: %+v", duplicate, step)
					}
					e.inv[slot] = nil
				}
				if scenario.flights != 0 {
					for _, def := range game.Items {
						if playerFeatherFits(e, def, 1000) {
							w.addItem(e.inv, w.newItem(def))
							return
						}
					}
					t.Error("no original feather to Samugir")
				}
			})
			if t.Failed() {
				return
			}
			if !scenario.resident {
				w.AssistCatalog(e.id)
				view, ok := find[*proto.AssistCatalog](client.take())
				if !ok || !slices.ContainsFunc(view.Scripts, func(entry proto.AssistScript) bool {
					return entry.ID == id && entry.Reason == "" && slices.Equal(entry.MaterialIDs, stones) && entry.GoldBudget == scenario.fare
				}) {
					t.Fatal("catalog did not show the four material types and remaining fare")
				}
				w.AssistTaskControl(e.id, proto.AssistTaskControl{ID: id, Action: "start"})
				w.Do(func() {
					if e.assistTask != nil || w.countItem(e, 18558) != 2 || e.eventDone(64) {
						t.Error("unconfirmed hand-off must stop before consuming any stone")
					}
				})
				w.AssistTaskControl(e.id, proto.AssistTaskControl{ID: id, Action: "start", ConfirmItems: stones,
					ConfirmTicket: true, ConfirmGold: scenario.fare != 0, GoldLimit: scenario.fare})
			}
			w.Do(func() {
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				if scenario.resident && !w.startResidentActivityScript(e, w.aiActors.activityScripts[heroFourStonesPlan], heroFourStonesPlan) {
					t.Error("resident did not start the shared activity")
					return
				}
				flights := make(map[*entity]bool)
				for range 4500 {
					now = now.Add(time.Second)
					if e.eventDone(64) {
						break
					}
					if scenario.flights != 0 {
						for _, bus := range w.buses {
							w.busLoop(bus)
						}
						if e.party != nil && e.party.leader().bus != nil {
							flights[e.party.leader()] = true
						}
					}
					if scenario.resident {
						if profile.resident.script == nil {
							break
						}
						if !now.Before(profile.nextStep) {
							w.stepResidentScript(e)
						}
					} else {
						w.tickPlayerAssistTasks()
						client.take()
						if e.assistTask == nil || e.assistTask.state == "paused" {
							break
						}
					}
				}
				petCount := 0
				for _, pet := range e.pets.Pets {
					if pet != nil && pet.EnemyID == 310 {
						petCount++
					}
				}
				if e.floor != 5530 || !e.eventDone(64) || e.eventNow(64) || petCount != 1 || w.countItem(e, 18558) != 1 ||
					w.hasItem(e, 18556) || w.hasItem(e, 18557) || w.hasItem(e, 18559) || !w.hasItem(e, 2414) ||
					len(flights) != scenario.flights || e.char.Gold != startingGold-scenario.fare {
					step, _ := w.nativeActivityStep(e, p)
					var detail string
					if scenario.resident {
						detail = profile.resident.review
					} else if e.assistTask != nil {
						detail = e.assistTask.detail
					}
					t.Errorf("handoff stopped at %d (%d,%d), step=%q detail=%q, pets=%d flights=%d gold=%d",
						e.floor, e.x, e.y, step.Task, detail, petCount, len(flights), e.char.Gold)
				}
				step := activities.Step{Target: activities.Route{Floor: 5530, Action: "exchange", NPC: "poru/mary01"}}
				if _, learnable := learnedActivityForStep(p, step); learnable {
					t.Error("the handoff must not be published as an exchange without material confirmation")
				}
				if !w.nativeActivityComplete(e, p) {
					t.Error("completed event must prevent another delivery")
				}
				if scenario.resident {
					w.saveAIActor(e)
				}
			})
			if w.Panics() != 0 {
				t.Errorf("world panics: %d", w.Panics())
			}
			if t.Failed() {
				return
			}
			var saved struct{ EndEvents, Items, Pets string }
			if scenario.resident {
				if !w.Flush(8 * time.Second) {
					t.Fatal("resident handoff save timed out")
				}
				raw, err := db.GetKV(t.Context(), profile.key)
				if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
					t.Fatal("could not read resident handoff save")
				}
			} else {
				select {
				case <-w.Leave(e.id, client):
				case <-time.After(8 * time.Second):
					t.Fatal("player logout save timed out")
				}
				reloaded, err := db.GetCharacter(t.Context(), character.AccountID, character.ID)
				if err != nil {
					t.Fatal(err)
				}
				saved.EndEvents, saved.Items, saved.Pets = reloaded.EndEvents, reloaded.Items, reloaded.Pets
			}
			bag := &entity{inv: parseInventory(saved.Items)}
			if !slices.Contains(strings.Split(saved.EndEvents, ","), "64") || w.countItem(bag, 18558) != 1 ||
				!slices.ContainsFunc(parsePets(saved.Pets).Pets[:], func(pet *Pet) bool { return pet != nil && pet.EnemyID == 310 }) {
				t.Error("the native reward, spare fire stone, or completion did not survive reloading")
			}
		})
	}
}
