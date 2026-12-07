package world

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestHeroIslandRescueUsesNativeMountainAndGuard(t *testing.T) {
	for _, name := range []string{"player", "resident"} {
		t.Run(name, func(t *testing.T) {
			w, db, game := setup(t)
			plan, ok := playerAssistPlan("quest:hero-island-rescue")
			if !ok {
				t.Fatal("missing the shared rescue activity")
			}
			for _, route := range plan.Travel {
				if route.Action != "walk" {
					continue
				}
				warp, ok := game.WarpAt(route.Floor, route.At[0], route.At[1])
				if !ok || warp.ToFloor != route.To {
					t.Fatalf("route does not use the live data's warp: %+v", route)
				}
			}
			var e *entity
			var client *fakeClient
			const startX, startY = 274, 369
			if name == "player" {
				c := newChar(t, db, "hero-island-rescue", 500, startX, startY)
				client = &fakeClient{}
				w.Enter(c, client)
				w.Do(func() { e = w.players[int(c.ID)] })
			}
			w.Do(func() {
				if name == "resident" {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					catalog := filepath.Join(t.TempDir(), "scripts.json")
					if err := os.WriteFile(catalog, []byte(`{"version":1,"programs":[]}`), 0600); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(catalog); err != nil {
						t.Error(err)
						return
					}
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 500, startX, startY)
				}
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 110, 500, 950, 500, 400
				e.char.HP, _ = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(game.Items[2414]))
			})
			if t.Failed() {
				return
			}
			if client != nil {
				w.AssistCatalog(e.id)
				catalog, ok := find[*proto.AssistCatalog](client.take())
				if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
					return entry.ID == "quest:hero-island-rescue" && entry.Native && entry.Reason == ""
				}) {
					t.Fatal("the prepared player's catalogue did not offer the rescue")
				}
				w.AssistTaskControl(e.id, proto.AssistTaskControl{ID: "quest:hero-island-rescue", Action: "start"})
			}

			w.Do(func() {
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				if name == "resident" {
					program := w.aiActors.activityScripts[plan.ID]
					if program == nil || !w.startResidentActivityScript(e, program, plan.ID) {
						t.Error("resident could not start the registered rescue")
						return
					}
				}
				var path []int
				guardWon := false
				for range 6500 {
					if len(path) == 0 || path[len(path)-1] != e.floor {
						path = append(path, e.floor)
					}
					if e.eventDone(63) {
						break
					}
					now = now.Add(time.Second)
					if fight := e.fight; fight != nil {
						if fight.room.npc == nil || !slices.Contains(fight.room.npc.npc.Args, "file:poru/boss.arg") {
							t.Error("unexpected battle on the rescue route")
							return
						}
						if e.floor != 5510 || e.eventDone(63) {
							t.Error("the guardian must be defeated before entering the dragon throne room")
							return
						}
						if name == "resident" {
							w.aiBattleCommands(e)
						} else {
							for _, enemy := range fight.b.F[battle.SideOffset:] {
								if enemy.Alive() {
									fight.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
									break
								}
							}
						}
						w.tryResolve(fight.room)
						guardWon = guardWon || e.floor == 5511
						continue
					}
					if name == "resident" {
						if e.aiActor.resident.script == nil {
							break
						}
						if !now.Before(e.aiActor.nextStep) {
							w.stepResidentScript(e)
						}
					} else {
						if e.assistTask == nil || e.assistTask.state != "running" {
							break
						}
						w.tickPlayerAssistTasks()
					}
				}
				want := []int{500, 5500, 500, 5501, 5502, 5503, 5504, 5505, 5506, 5507, 5508, 5509, 5510, 5511}
				if !guardWon || !slices.Equal(path, want) || !e.eventDone(63) || e.eventNow(63) ||
					!w.hasItem(e, 2414) || !slices.ContainsFunc(e.pets.Pets[:], func(pet *Pet) bool {
					return pet != nil && pet.EnemyID == 352
				}) {
					step, _ := w.nativeActivityStep(e, plan)
					var detail string
					if e.aiActor != nil {
						detail = e.aiActor.goal
					} else if e.assistTask != nil {
						detail = e.assistTask.detail
					}
					t.Errorf("rescue failed at %d (%d,%d), path=%v, guardian won=%t, events=%s/%s, next=%+v, detail=%s",
						e.floor, e.x, e.y, path, guardWon, e.char.NowEvents, e.char.EndEvents, step, detail)
				}
			})
			if w.Panics() != 0 {
				t.Fatalf("rescue triggered %d world panics", w.Panics())
			}
		})
	}
}
