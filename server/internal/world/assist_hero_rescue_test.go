package world

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestHeroRescuePartyCanContinueAfterSoloGate(t *testing.T) {
	for _, scriptID := range []string{"quest:hero-island-rescue", "quest:hero-water-stone"} {
		t.Run(scriptID, func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "hero-party-leader", 5509, 36, 35)
			member := newChar(t, db, "hero-party-member", 5509, 36, 35)
			w.Enter(c, &fakeClient{})
			w.Enter(member, &fakeClient{})
			id := int(c.ID)
			exChar(w, id, func(e *entity) {
				w.Rules.EncounterRate = 0
				e.char.Level = 80
				e.setEventNow(63)
				w.addItem(e.inv, w.newItem(game.Items[2414]))
				w.joinPartyMain(w.players[int(member.ID)], e)
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{
				ID: scriptID, Action: "start", ConfirmPet: true, ConfirmItems: []int{2471, 2474},
			})
			clock, now := w.now, w.now()
			advance := func(e *entity, stopFloor int) {
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				for range 750 {
					if e.floor == stopFloor || e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
						break
					}
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
				}
			}
			exChar(w, id, func(e *entity) {
				advance(e, 5510)
				if e.floor != 5509 || e.assistTask == nil || e.assistTask.state != "paused" ||
					!strings.Contains(e.assistTask.detail, "守门人要求先离开队伍") {
					t.Errorf("expected a solo-gate pause, got floor %d task %+v", e.floor, e.assistTask)
					return
				}
				w.leaveParty(e, false)
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: scriptID, Action: "resume"})
			exChar(w, id, func(e *entity) {
				advance(e, 5510)
				if e.floor != 5510 || e.assistTask == nil || e.assistTask.state != "running" {
					t.Errorf("the same script did not cross the native gate after disbanding, floor %d task %+v", e.floor, e.assistTask)
					return
				}
				// The follower has already entered through their own solo gate.
				follower := w.players[int(member.ID)]
				w.placeOnFloor(follower, e.floor, e.x, e.y, e.dir)
				w.joinPartyMain(follower, e)
				advance(e, 5511)
				if e.fight == nil || follower.fight == nil || e.fight.room != follower.fight.room ||
					e.fight.room.npc == nil || !slices.Contains(e.fight.room.npc.npc.Args, "file:poru/boss.arg") {
					t.Errorf("the script did not admit both group members to the native guardian, floor %d task %+v", e.floor, e.assistTask)
				}
			})
		})
	}
}

func TestResidentHeroRescueCanLeadOwnPartyPastSoloGate(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		leader := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5509, 36, 35)
		follower := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 5509, 36, 35)
		leader.char.Level = 80
		leader.setEventNow(63)
		w.addItem(leader.inv, w.newItem(game.Items[2414]))
		follower.aiActor.owner = leader
		leader.aiActor.resident.residentTeamUntil = w.now().Add(15 * time.Minute)
		w.joinPartyMain(follower, leader)

		if w.startResidentActivityScript(leader, &residentHeroIslandRescueScript, heroIslandRescuePlan) {
			t.Error("a resident party must still pass the native solo gate separately")
			return
		}
		// Both residents have separately entered the summit and regrouped.
		w.placeOnFloor(leader, 5510, 52, 17, 0)
		if w.startResidentActivityScript(follower, &residentHeroIslandRescueScript, heroIslandRescuePlan) {
			t.Error("a follower must not start a competing script")
			return
		}
		if !w.startResidentActivityScript(leader, &residentHeroIslandRescueScript, heroIslandRescuePlan) {
			t.Error("the resident leader failed to start the native rescue at the summit")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 150 {
			if leader.fight != nil || leader.aiActor.resident.script == nil {
				break
			}
			now = now.Add(time.Second)
			w.stepResidentScript(leader)
		}
		if leader.fight == nil || follower.fight == nil || leader.fight.room != follower.fight.room ||
			leader.fight.room.npc == nil || !slices.Contains(leader.fight.room.npc.npc.Args, "file:poru/boss.arg") {
			t.Error("the resident script did not start the native fight with its own party")
		}
	})
}

func TestHeroIslandRescueUsesNativeMountainAndGuard(t *testing.T) {
	for _, scenario := range []struct {
		name               string
		resident, composed bool
	}{
		{name: "player"},
		{name: "resident", resident: true},
		{name: "player-continues-to-water-stone", composed: true},
		{name: "resident-continues-to-water-stone", resident: true, composed: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			w, db, game := setup(t)
			scriptID := "quest:hero-island-rescue"
			if scenario.composed {
				scriptID = "quest:hero-water-stone"
			}
			plan, ok := playerAssistPlan(scriptID)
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
			if !scenario.resident {
				c := newChar(t, db, "hero-island-rescue", 500, startX, startY)
				client = &fakeClient{}
				w.Enter(c, client)
				w.Do(func() { e = w.players[int(c.ID)] })
			}
			w.Do(func() {
				if scenario.resident {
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
				if scenario.resident {
					e.char.Gold = 50000 // the start check counts the quest's native purchases (#660)
				}
				w.addItem(e.inv, w.newItem(game.Items[2414]))
			})
			if t.Failed() {
				return
			}
			if client != nil {
				w.AssistCatalog(e.id)
				catalog, ok := find[*proto.AssistCatalog](client.take())
				if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
					return entry.ID == scriptID && entry.Native && entry.Reason == ""
				}) {
					t.Fatal("the prepared player's catalogue did not offer the rescue")
				}
				command := proto.AssistTaskControl{ID: scriptID, Action: "start"}
				if scenario.composed {
					command.ConfirmPet = true
					command.ConfirmItems = []int{2471, 2474}
				}
				w.AssistTaskControl(e.id, command)
			}

			w.Do(func() {
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				if scenario.resident {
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
					if (!scenario.composed && e.eventDone(63)) || (scenario.composed && e.eventNow(64)) {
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
						if scenario.resident {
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
					if scenario.resident {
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
				if scenario.composed {
					want = append(want, 500, 5530)
				}
				if !guardWon || !slices.Equal(path, want) || (scenario.composed && !e.eventNow(64)) || !e.eventDone(63) || e.eventNow(63) ||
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
