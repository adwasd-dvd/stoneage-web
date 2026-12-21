package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentDailyTrainingWalkPublishesPlayerJourney(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	start := assistRoutePoint{fishingOutskirts, 174, 383}
	var id string
	var end assistRoutePoint
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		resident := func(index int, at assistRoutePoint) *entity {
			p := w.aiActors.profiles[aiCompanionProfiles+index]
			e := w.placeAIActor(p, at.Floor, at.X, at.Y)
			p.resident.circuit, p.resident.resupplied, p.resident.intent.Goal = &fishingCircuit, true, "train"
			e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 22, -1, 3000, 1
			return e
		}
		step := func(e *entity) {
			now = now.Add(time.Second)
			e.stepTokens = 2
			e.aiActor.pacedStep, e.aiActor.nextStep = now, now
			w.travelAIResident(e)
		}
		walker := resident(0, start)
		for range 100 {
			if walker.floor != start.Floor {
				break
			}
			step(walker)
		}
		end = assistRoutePoint{walker.floor, walker.x, walker.y}
		if walker.aiActor.resident.script != nil || end.Floor != 10001 || len(w.learnedJourneys) != 1 {
			t.Errorf("routine travel did not publish on entering Abu: end=%+v journeys=%d", end, len(w.learnedJourneys))
			return
		}
		for routeID, route := range w.learnedJourneys {
			id = routeID
			last := route.Trace[len(route.Trace)-1]
			warp, ok := game.WarpAt(last.Through.Floor, last.Through.X, last.Through.Y)
			if route.Source != "training-dungeon-10001" || route.Trace[0].From != start || last.To != end || !ok || warp.Free != "" {
				t.Errorf("published journey lost its ordinary start or fixed entry: %+v", route)
			}
		}
		traveller := resident(1, assistRoutePoint{fishingVillage, 61, 56})
		for range 40 {
			if traveller.floor != fishingVillage {
				break
			}
			step(traveller)
		}
		if traveller.floor != 10001 || traveller.aiActor.goal != "搭乘练级传送前往阿布洞窟一楼" {
			t.Errorf("the resident did not take the training NPC: floor=%d goal=%s", traveller.floor, traveller.aiActor.goal)
		}
		if len(w.learnedJourneys) != 1 || len(traveller.aiActor.resident.assistTravel.trace) != 0 {
			t.Error("the training NPC published a walking trace for its teleport")
		}
		w.removeAIActor(walker.aiActor)
		w.removeAIActor(traveller.aiActor)
	})
	if t.Failed() {
		return
	}
	c := newChar(t, db, "daily-training-journey", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	playerID := int(c.ID)
	w.AssistCatalog(playerID)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(script proto.AssistScript) bool {
		return script.ID == id && script.Native && script.Reason == ""
	}) {
		t.Fatal("the ordinary resident trip is missing from the player catalogue")
	}
	w.AssistTaskControl(playerID, proto.AssistTaskControl{ID: id, Action: "start"})
	w.Do(func() {
		e := w.players[playerID]
		e.noenemy = 1
		tick, restore := assistReplayClock(w, e)
		defer restore()
		for range assistTraceLimit + 2 {
			if e.assistTask == nil {
				break
			}
			e.stepTokens = 2
			tick()
		}
		if e.assistTask != nil || (assistRoutePoint{e.floor, e.x, e.y}) != end {
			t.Errorf("player did not reach the same native landing: %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentJourneyAppearsInPlayerCatalogAndResumes(t *testing.T) {
	w, db, game := setup(t)
	start, end := assistRoutePoint{4000, 71, 98}, assistRoutePoint{200, 304, 578}
	var id string
	var recorded learnedAssistRoute
	var nearby assistRoutePoint
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		resident := w.placeAIActor(p, start.Floor, start.X, start.Y)
		program := &activities.Script{ID: "village-exit", Title: "走出卡鲁它那村", Category: "交通",
			Code: [][]string{{"chmap", "101", "96"}, {"waitmap", "200"}, {"walkpos", "304", "578"}, {"end"}}}
		w.startResidentScript(resident, program)
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 250 {
			if p.resident.script == nil {
				break
			}
			now = now.Add(time.Second)
			resident.stepTokens = 2
			p.nextStep, p.pacedStep = now, now
			w.stepResidentScript(resident)
		}
		if p.resident.script != nil || (assistRoutePoint{resident.floor, resident.x, resident.y}) != end {
			t.Errorf("resident did not reach the actual destination: %d (%d,%d)", resident.floor, resident.x, resident.y)
			return
		}
		if len(w.learnedJourneys) != 1 || len(w.learnedRoutes) < 2 {
			t.Errorf("wanted one continuous journey and at least two resident fragments, got %d and %d",
				len(w.learnedJourneys), len(w.learnedRoutes))
			return
		}
		for id, recorded = range w.learnedJourneys {
		}
		if recorded.Source != program.ID || recorded.Trace[0].From != start || recorded.Trace[len(recorded.Trace)-1].To != end {
			t.Errorf("recorded journey lost its actual source or endpoints: %+v", recorded)
			return
		}
		w.removeAIActor(p)
	})
	if t.Failed() {
		return
	}
	barrier := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(barrier) } })
	select {
	case <-barrier:
	case <-time.After(5 * time.Second):
		t.Fatal("the route was not written")
	}
	w.Do(func() {
		clear(w.learnedJourneys)
		w.loadLearnedAssistRoutes()
		// Public journeys load even if the line isn't running AI residents.
		w.aiActors = nil
		w.LoadAssistJourneys(1)
		if _, ok := w.learnedJourneys[id]; !ok {
			t.Error("the complete route did not survive reload")
		}
		nearby = learnedRouteTestNeighbor(w, start, recorded.Trace)
		if nearby.Floor == 0 {
			t.Error("the village fixture needs an open square outside the witnessed trace")
		}
		for _, move := range recorded.Trace {
			if move.Through.Floor != move.To.Floor {
				onTrace := &entity{floor: move.From.Floor, x: move.From.X, y: move.From.Y}
				if w.learnedJoinDirection(onTrace, move.Through) >= 0 || w.learnedJoinDirection(onTrace, move.To) >= 0 {
					t.Error("walking to a route start must never step on or across a portal")
				}
				break
			}
		}
	})
	if t.Failed() {
		return
	}
	c := newChar(t, db, "shared-resident-journey", nearby.Floor, nearby.X, nearby.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	playerID := int(c.ID)
	w.AssistCatalog(playerID)
	list, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("missing scripts catalogue")
	}
	available := 0
	for _, script := range list.Scripts {
		if strings.HasPrefix(script.ID, "learned-") {
			t.Error("the resident fragments should stay out of the player's catalogue")
		}
		if script.ID == id && script.Native && script.Reason == "" && len(script.Steps) >= 3 {
			available++
		}
	}
	if available != 1 {
		t.Fatal("the two fragments should appear as one startable trip")
	}
	w.AssistTaskControl(playerID, proto.AssistTaskControl{ID: id, Action: "start"})
	w.Do(func() {
		e := w.players[playerID]
		if e.assistTask == nil {
			t.Error("server did not start the catalogue journey")
			return
		}
		area := &data.EncountArea{Floor: e.floor}
		if flee, _ := w.playerAssistWildPolicy(e, area); !flee {
			t.Error("the journey should leave incidental wild fights where allowed")
		}
		w.Rules.NoEscapeFloors = []int{e.floor}
		if flee, _ := w.playerAssistWildPolicy(e, area); flee {
			t.Error("the journey must respect the original no-escape floor")
		}
		w.Rules.NoEscapeFloors = nil
		tick, restore := assistReplayClock(w, e)
		defer restore()
		e.stepTokens = 2
		tick()
		if recorded.playerPosition(e) != 0 {
			t.Error("the player did not join at the witnessed route start")
		}
		e.stepTokens = 2
		tick()
		w.pausePlayerAssistTask(e, "测试暂停")
		if recorded.playerPosition(e) != 1 || e.assistTask.state != "paused" {
			t.Error("the player did not stop after the first native step")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(playerID, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[playerID]
		tick, restore := assistReplayClock(w, e)
		defer restore()
		for range assistTraceLimit + 2 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			e.stepTokens = 2
			tick()
		}
		if e.assistTask != nil || (assistRoutePoint{e.floor, e.x, e.y}) != end {
			t.Errorf("player did not arrive at the verified endpoint: %d (%d,%d)", e.floor, e.x, e.y)
		}
		for _, move := range recorded.Trace {
			if _, ok := game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); ok {
				wrong := move
				wrong.To.X++
				if _, valid := w.assistMoveDirection(wrong); valid {
					t.Error("a forged landing must not validate")
				}
				break
			}
		}
	})
	finished := false
	for _, packet := range client.take() {
		if status, ok := packet.(*proto.AssistTaskStatus); ok && status.ID == id && status.State == "done" {
			finished = true
		}
	}
	if !finished {
		t.Error("the server did not report arrival")
	}
}

func learnedRouteTestNeighbor(w *World, start assistRoutePoint, trace []assistRouteMove) assistRoutePoint {
	for _, offset := range MOVE {
		x, y := start.X+offset[0], start.Y+offset[1]
		e := &entity{floor: start.Floor, x: x, y: y}
		if w.aiWalkable(start.Floor, x, y) && w.aiCanStep(start.Floor, x, y, start.X, start.Y) && assistTracePosition(e, trace) < 0 {
			return assistRoutePoint{start.Floor, x, y}
		}
	}
	return assistRoutePoint{}
}

func TestResidentJourneyKeepsShorterWalkedRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		start := assistRoutePoint{100, 509, 592}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, start.Floor, start.X, start.Y)
		plain := w.aiResidentPath(e, aiWaypoint{x: 534, y: 604})
		through := make([]assistRoutePoint, 1, len(plain)+1)
		through[0] = start
		for _, dir := range plain {
			last := through[len(through)-1]
			through = append(through, assistRoutePoint{start.Floor, last.X + MOVE[dir][0], last.Y + MOVE[dir][1]})
		}
		var detour []int
		for index := range plain {
			from, to := through[index], through[index+1]
			for first, offset := range MOVE {
				mid := assistRoutePoint{start.Floor, from.X + offset[0], from.Y + offset[1]}
				second := slices.Index(MOVE[:], [2]int{to.X - mid.X, to.Y - mid.Y})
				if second < 0 || slices.Contains(through, mid) || !w.aiWalkable(mid.Floor, mid.X, mid.Y) {
					continue
				}
				detour = slices.Concat(plain[:index], []int{first, second}, plain[index+1:])
				break
			}
			if len(detour) > 0 {
				break
			}
		}
		if len(detour) == 0 || len(plain) < 4 {
			t.Error("could not find a valid longer route to the same destination")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		program := &activities.Script{ID: "trial-learned-walk", Title: "练习步行", Code: [][]string{{"end"}}}
		for _, path := range [][]int{detour, plain, detour} {
			w.placeOnFloor(e, start.Floor, start.X, start.Y, 0)
			w.startResidentScript(e, program)
			p.resident.script.earnedXP = 1
			for _, dir := range path {
				now = now.Add(time.Second)
				w.movePlayer(e, e.x, e.y, dir)
			}
			w.finishResidentScript(e, "成功抵达", true)
		}
		if len(w.learnedJourneys) != 1 {
			t.Errorf("repeated trips to the same destination published %d entries", len(w.learnedJourneys))
		}
		for _, journey := range w.learnedJourneys {
			if len(journey.Trace) != len(plain) || journey.Observations != 3 {
				t.Errorf("expected the shorter observed path after three trips, got %d steps and %d observations",
					len(journey.Trace), journey.Observations)
			}
		}
	})
}
