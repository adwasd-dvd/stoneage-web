package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestResidentLearnsCompleteNativeHekisei(t *testing.T) {
	w, db, game := setup(t)
	start := assistRoutePoint{3400, 47, 80}
	plan, ok := playerAssistPlan(playerQuestPrefix + "hekisei-cave")
	if !ok {
		t.Fatal("native Hekisei quest is unavailable")
	}
	prepare := func(e *entity) {
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP, e.char.Gold = -1, 100, 15000
		e.setEventDone(4)
		e.setEventDone(39)
		for _, floor := range []int{5000, 3400} {
			best := 0
			for id, item := range game.Items {
				if playerFeatherFits(e, item, floor) && (best == 0 || id < best) {
					best = id
				}
			}
			if best == 0 {
				t.Errorf("missing native feather to map %d", floor)
				continue
			}
			w.addItem(e.inv, w.newItem(game.Items[best]))
		}
	}
	advance := func(e *entity) {
		fight := e.fight
		for _, foe := range fight.b.F[battle.SideOffset:] {
			if foe.Alive() {
				fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
				break
			}
		}
		fight.petCmd = &battle.Command{Kind: battle.Guard}
		w.tryResolve(fight.room)
	}
	var learned learnedAssistRoute
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, start.Floor, start.X, start.Y)
		defer w.removeAIActor(profile)
		prepare(e)
		// Use a solo, combat-ready fixture so unrelated starter pet injuries
		// don't interrupt the route verification and drop assertions.
		e.pets.Pets = [PetSlots]*Pet{}
		e.pets.Battle, e.pets.Ride = -1, -1
		w.rnd = rand.New(rand.NewPCG(61, 13))
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		e.stepTokens = 2
		if !w.startResidentActivityScript(e, &residentHekiseiScript, plan.ID) {
			t.Error("resident could not start the installed native activity")
			return
		}
		guards := make(map[int]bool)
		for range 11000 {
			if e.eventDone(plan.Event) {
				break
			}
			now = now.Add(800 * time.Millisecond)
			if e.fight != nil {
				if npc := e.fight.room.npc; npc != nil {
					guards[npc.floor] = true
				}
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				continue
			}
			e.stepTokens = 2
			w.Rules.EncounterRate = 0
			if e.floor == 30305 && !w.hasItem(e, 2767) {
				w.Rules.EncounterRate = 0.000001
			}
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if profile.resident.script == nil {
				break
			}
			w.stepResidentScript(e)
		}
		if !e.eventDone(plan.Event) || w.exBagEntries(e, 2770) != 1 || !guards[21208] || !guards[21214] {
			t.Errorf("native Hekisei run stopped at %d (%d,%d), guards=%v: %s", e.floor, e.x, e.y, guards, profile.goal)
			for _, line := range profile.history {
				t.Log(line.Kind, line.Text)
			}
		}
		for _, route := range w.learnedJourneys {
			if len(route.Workflow) != 0 && route.Workflow[0].Action.Plan == plan.ID && route.Workflow[0].Action.Phase == "accept" {
				learned = route
				t.Logf("published %d actions and %d steps", len(route.Workflow), route.walkSteps())
				return
			}
		}
		t.Error("missing complete learned Hekisei route")
		for _, route := range w.learnedJourneys {
			t.Logf("%s (%d actions, %d moves)", route.Title, len(route.Workflow), route.walkSteps())
		}
	})
	if t.Failed() {
		return
	}
	stone, exit := false, false
	for _, leg := range learned.Workflow {
		for _, travel := range leg.Travel {
			stone = stone || travel.EncounterItem == 2767 && travel.Contact == (assistRoutePoint{30305, 54, 52})
			exit = exit || travel.Entrance.Floor == 21308 && travel.Entrance.At == [2]int{20, 8} &&
				travel.Landing == (assistRoutePoint{21308, 20, 11})
		}
	}
	if !stone || !exit {
		t.Fatalf("missing witnessed area drop or fixed same-floor portal: %v %v", stone, exit)
	}
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("the Hekisei workflow was not saved")
	}
	// Find a reversible step before login. Once the player is on
	// the start tile, the AI occupancy check would reject the player
	// itself as an obstacle on every possible return step.
	var nearby assistRoutePoint
	w.Do(func() {
		nearby = learnedRouteTestNeighbor(w, learned.Workflow[0].start(), learned.Workflow[0].Trace)
	})
	if nearby.Floor == 0 {
		t.Fatal("the cave fixture needs an open square outside the first leg")
	}
	c := newChar(t, db, "learned-hekisei", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.learnedJourneys = nil
		w.LoadAssistJourneys(1)
		if _, ok := w.learnedJourneys[learned.ID]; !ok {
			t.Error("complete Hekisei workflow was dropped on reload")
		}
		prepare(w.players[id])
	})
	if t.Failed() {
		return
	}
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("player did not receive the script catalog")
	}
	selectedID := ""
	for _, entry := range catalog.Scripts {
		if entry.ID == learned.ID && entry.Native && entry.Reason == "" && len(entry.Steps) > 0 {
			selectedID = entry.ID
			break
		}
	}
	if selectedID == "" {
		t.Fatal("the learned Hekisei workflow is missing or unavailable in the player catalog")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: selectedID, Action: "start", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.rnd = rand.New(rand.NewPCG(61, 13))
		w.Rules.DropRate = 0.000001
		guards := make(map[int]bool)
		var emptyWin, gotStone, usedExit, rejoined bool
		for range learned.walkSteps() + 4000 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			if fight := e.fight; fight != nil {
				if npc := fight.room.npc; npc != nil {
					guards[npc.floor] = true
				}
				questBattle := fight.room.practiceArea != nil && fight.room.practiceArea.Index == 570 && e.floor == 30305
				if questBattle {
					flee, _ := w.playerAssistWildPolicy(e, fight.room.practiceArea)
					if flee {
						t.Error("learned workflow chose to flee its required encounter")
						break
					}
				}
				client.take()
				advance(e)
				if questBattle && e.fight == nil {
					if !emptyWin {
						result, ok := find[*proto.BattleEnd](client.take())
						if !ok || result.Result != "win" || w.hasItem(e, 2767) || e.floor != 30305 {
							t.Error("the stone-free encounter advanced the task")
						}
						emptyWin = true
						w.Rules.DropRate = 1
					}
					gotStone = gotStone || w.hasItem(e, 2767)
				}
				continue
			}
			e.stepTokens = 2
			w.Rules.EncounterRate = 0
			if e.floor == 30305 && !w.hasItem(e, 2767) {
				w.Rules.EncounterRate = 0.000001
			}
			if !rejoined && (assistRoutePoint{e.floor, e.x, e.y}) == learned.Workflow[0].start() {
				at := learned.Workflow[0].start()
				if !w.aiCanStep(at.Floor, at.X, at.Y, nearby.X, nearby.Y) {
					t.Error("cannot leave the witnessed start for the alternate square")
					break
				}
				for dir, offset := range MOVE {
					if e.x+offset[0] == nearby.X && e.y+offset[1] == nearby.Y {
						w.movePlayer(e, e.x, e.y, dir)
						break
					}
				}
				if (assistRoutePoint{e.floor, e.x, e.y}) != nearby {
					t.Error("could not move aside from the witnessed start")
					break
				}
				if !w.aiCanStep(at.Floor, nearby.X, nearby.Y, at.X, at.Y) {
					t.Error("cannot walk back after vacating the start")
					break
				}
				_, position, _, reason := w.currentLearnedWorkflowLeg(e, plan, learned.Workflow)
				if position >= 0 || reason != "" {
					t.Errorf("the correct native phase did not allow rejoining (%d, %q)", position, reason)
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.tickPlayerAssistTasks()
				rejoined = (assistRoutePoint{e.floor, e.x, e.y}) == at
				if !rejoined {
					t.Error("the task did not walk back to the witnessed start")
					break
				}
				continue
			}
			w.tickPlayerAssistTasks()
			usedExit = usedExit || (assistRoutePoint{e.floor, e.x, e.y}) == (assistRoutePoint{21308, 20, 11})
		}
		if e.assistTask != nil || !rejoined || !emptyWin || !gotStone || !usedExit || !guards[21208] || !guards[21214] ||
			!e.eventDone(plan.Event) || w.exBagEntries(e, 2770) != 1 || w.hasItem(e, 2767) || w.hasItem(e, 2768) || w.hasItem(e, 2769) {
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("Hekisei playback at %d (%d,%d), empty win=%t stone=%t exit=%t guards=%v task=%q",
				e.floor, e.x, e.y, emptyWin, gotStone, usedExit, guards, detail)
		}
	})
}
