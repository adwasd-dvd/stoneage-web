package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func checkPlayerLearnedFiveBrothers(t *testing.T, residentWorld *World, residentDB store.Store, route learnedAssistRoute) {
	t.Helper()
	if len(route.Workflow) != 10 || route.Workflow[7].Contact == nil || route.Workflow[8].GuardArrival == nil ||
		route.Approach[0].Feather == 0 {
		for _, leg := range route.Workflow {
			t.Logf("%s stationary=%v guard=%v", leg.Action.Task, leg.Contact != nil, leg.GuardArrival != nil)
		}
		t.Fatal("the route must include both original conversations at the same NPC and the guard")
	}

	saved := make(chan struct{})
	residentWorld.Do(func() { residentWorld.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("the learned route was not saved")
	}
	book, err := residentDB.GetKV(t.Context(), learnedJourneyKey(1))
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		name  string
		start assistRoutePoint
		item  int
	}{
		{"village-departure", assistRoutePoint{fishingVillage, 91, 90}, 0},
		{"after-first-answer", route.Workflow[1].end(), 2507},
		{"after-earning-crystal", *route.Workflow[7].Contact, 2517},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			resume := scenario.item != 0
			w, db, game := setup(t)
			if err := db.PutKV(t.Context(), learnedJourneyKey(1), book); err != nil {
				t.Fatal(err)
			}
			start := scenario.start
			c := newChar(t, db, scenario.name, start.Floor, start.X, start.Y)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			feather := route.Approach[0].Feather
			w.Do(func() {
				w.Rules.EncounterRate = 0
				w.LoadAssistJourneys(1)
				e := w.players[id]
				e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
				e.char.HP = -1
				switch scenario.item {
				case 2507:
					e.setEventNow(28)
				case 2517:
					e.setEventDone(28)
				}
				if resume {
					w.addItem(e.inv, w.newItem(game.Items[scenario.item]))
				}
				w.addItem(e.inv, w.newItem(game.Items[feather]))
				if !resume {
					pets := e.pets.Pets
					for slot := range e.pets.Pets {
						e.pets.Pets[slot] = &Pet{}
					}
					entry := w.playerLearnedWorkflowEntry(e, route)
					e.pets.Pets = pets
					if !strings.Contains(entry.Reason, "宠物栏空位") || !w.hasItem(e, feather) {
						t.Error("departure with a full pet roster should preserve the feather")
					}
				}
			})
			w.AssistCatalog(id)
			catalog, ok := find[*proto.AssistCatalog](client.take())
			if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
				return entry.ID == route.ID && entry.Reason == "" && entry.Ticket != ""
			}) {
				t.Fatal("learned quest is missing or unavailable in the assist catalogue")
			}
			if !resume {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: route.ID, Action: "start"})
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != fishingVillage || !w.hasItem(e, feather) {
						t.Error("departure without confirmation must leave the feather in the bag")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
			}

			w.AssistTaskControl(id, proto.AssistTaskControl{ID: route.ID, Action: "start", ConfirmTicket: !resume})
			w.Do(func() {
				e := w.players[id]
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				guards := make(map[*battleRoom]bool)
				for range route.walkSteps() + 650 {
					if e.window != nil && e.window.seq == fiveBrothersRewardSeq {
						w.npcWindowReply(e.id, 0, fiveBrothersRewardSeq, 0, "1")
						w.npcWindowReply(e.id, 0, fiveBrothersConfirmSeq, BtnYes, "")
					}
					if e.assistTask == nil || e.assistTask.state != "running" {
						break
					}
					now = now.Add(time.Second)
					if fight := e.fight; fight != nil {
						guards[fight.room] = true
						for _, foe := range fight.b.F[battle.SideOffset:] {
							if foe.Alive() {
								fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
								break
							}
						}
						w.tryResolve(fight.room)
						continue
					}
					e.stepTokens = 2
					w.tickPlayerAssistTasks()
				}
				if e.assistTask != nil || !e.eventDone(28) || !e.eventDone(31) || len(guards) != 1 || w.hasItem(e, 2507) ||
					w.hasItem(e, feather) != resume || w.hasItem(e, 2517) || w.exBagEntries(e, 2518) != 1 {
					detail := ""
					if e.assistTask != nil {
						detail = e.assistTask.detail
					}
					t.Errorf("playback stalled at %d (%d,%d), quiz=%v, trial=%v, guards=%d: %s",
						e.floor, e.x, e.y, e.eventDone(28), e.eventDone(31), len(guards), detail)
				}
				rewards := 0
				for _, pet := range e.pets.Pets {
					if pet != nil && pet.TempNo == 91 {
						rewards++
					}
				}
				if rewards != 1 {
					t.Errorf("selected native dragon rewards = %d, want 1", rewards)
				}
			})
		})
	}
}
