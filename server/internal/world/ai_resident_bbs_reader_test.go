package world

import (
	"testing"
	"time"
)

// bbsTrainingPost publishes a 练级情报 by another resident for one area.
func bbsTrainingPost(w *World, floor, area, x, y, level int, score float64) *ResidentBBSPost {
	post := &ResidentBBSPost{Board: residentBBSBoardTrain, Author: "ai-player:v1:1:someone", AuthorName: "某居民",
		Created: w.now().Unix(), Training: &ResidentBBSTraining{Pace: 1, Floor: floor, Area: area, X: x, Y: y,
			LevelMin: level - 1, LevelMax: level + 1, Party: 1, BaseXPPerMinute: 200, XPPerMinute: 200, Score: score, Minutes: 6, Battles: 10, Windows: 2}}
	w.publishResidentBBS(post)
	return post
}

func TestResidentBBSRaisesUntriedRouteUtility(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, false)
		w.EnableAIResidentExpeditions()
		e := residents[0]
		e.char.Level = 54
		route := residentNativeRouteByID("giiru-danna-training")
		d := residentTrainingDestination{name: route.Title, level: route.Level, floor: route.Destination.Floor, script: route}
		prior, ok := w.residentNativeRouteUtility(e, d)
		if !ok {
			t.Fatal("the untried route should be eligible")
		}
		// Posts are ignored while the forum is off.
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		post := bbsTrainingPost(w, route.Destination.Floor, route.Destination.Encounter, 0, 0, 54, 5)
		got, ok := w.residentNativeRouteUtility(e, d)
		if !ok || got != (prior+5)/2 {
			t.Fatalf("a post should blend into the untried prior: prior %.2f, got %.2f", prior, got)
		}
		// The resident's own fresh measurement takes precedence.
		e.aiActor.resident.training.known = map[int]residentTrainingSample{route.Destination.Encounter: {
			Level: 54, Score: 2, Base: &residentPracticeBase{Score: 2, XPPerMinute: 300, Pace: 1}, Minutes: 3, MeasuredAt: *now, Until: now.Add(10 * time.Minute)}}
		if got, _ := w.residentNativeRouteUtility(e, d); got != 2 {
			t.Fatalf("own sample should win over a post, got %.2f", got)
		}
		// Personal boosts must not dominate the travel comparison.
		own := e.aiActor.resident.training.known[route.Destination.Encounter]
		own.Score, own.Base = 20, &residentPracticeBase{Score: 2, XPPerMinute: 300, Pace: 1}
		e.aiActor.resident.training.known[route.Destination.Encounter] = own
		if got, _ := w.residentNativeRouteUtility(e, d); got != 2 {
			t.Fatalf("personal bonus in travel utility %.2f", got)
		}
		own.Base.Score = -1
		if _, ok := w.residentNativeRouteUtility(e, d); ok {
			t.Fatal("paid route allowed on personal bonus alone")
		}
		for _, base := range []*residentPracticeBase{nil, {Pace: 4, Score: 20, XPPerMinute: 1000}} {
			own.Base = base
			e.aiActor.resident.training.known[route.Destination.Encounter] = own
			if got, ok := w.residentNativeRouteUtility(e, d); !ok || got != (prior+5)/2 {
				t.Errorf("incomparable sample blocked forum route: %v %v", got, ok)
			}
		}
		// A post most readers failed on is no longer an input.
		e.aiActor.resident.training.known = nil
		post.Failed = 2
		if got, _ := w.residentNativeRouteUtility(e, d); got != prior {
			t.Fatalf("a refuted post should not change utility, got %.2f want %.2f", got, prior)
		}
	})
}

func TestResidentBBSPostBecomesCandidateSpotAndRecordsAdoption(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, false)
		w.EnableAIResidentExpeditions()
		e := residents[0]
		e.char.Level = 13
		here := game.Battle.AreaAt(e.floor, e.x, e.y)
		target := aiWaypoint{x: 156, y: 628}
		there := game.Battle.AreaAt(e.floor, target.x, target.y)
		if here == nil || there == nil || here.Index == there.Index || !w.residentTrainingSpotAllowed(e, there) {
			t.Fatal("expected two distinct usable encounter areas on the fishing outskirts")
		}
		trial := &e.aiActor.resident.training
		trial.area, trial.floor, trial.anchor = here.Index, e.floor, aiWaypoint{x: e.x, y: e.y}
		trial.latest = &residentTrainingScore{PerMinute: 1, Elapsed: 3}
		trial.latestLocation = trial.latest
		trial.locationPace = 1
		if _, _, found := w.betterResidentTrainingSpot(e, trial); found {
			t.Fatal("without a post the measured spot should stay")
		}
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		post := bbsTrainingPost(w, e.floor, there.Index, target.x, target.y, 13, 6)
		trial.latest = &residentTrainingScore{PerMinute: 10, Elapsed: 3}
		anchor, area, found := w.betterResidentTrainingSpot(e, trial)
		if !found || area != there.Index || anchor != target {
			t.Fatalf("a strong post should make its spot the candidate, got %v %d %+v", found, area, anchor)
		}
		candidate, marked := e.aiActor.resident.bbsCandidates[residentBBSCandidateKey{e.floor, there.Index, post.ID}]
		if !marked || candidate.post != post.ID {
			t.Fatal("choosing a posted spot should link the choice to the post")
		}
		// The rule layer's own avoid record still vetoes the post.
		trial.known = map[int]residentTrainingSample{there.Index: {Level: 13, Avoid: true, Until: now.Add(10 * time.Minute)}}
		if _, area, found := w.betterResidentTrainingSpot(e, trial); found && area == there.Index {
			t.Fatal("a post must not bypass the resident's own avoid record")
		}
		trial.known = nil

		// A mixed window at the spot does not settle the adoption yet.
		window := residentBBSWindow{pace: 1, started: w.now().Add(-3 * time.Minute), floor: e.floor, area: there.Index, level: 13, minutes: 3, baseXP: 450, xp: 450, battles: 6}
		w.adoptResidentBBSTraining(e, window)
		if post.Adopted != 0 {
			t.Fatal("a window without a measured spot is not an adoption")
		}
		window.party = 1
		w.adoptResidentBBSTraining(e, residentBBSWindow{pace: 1, started: w.now().Add(-3 * time.Minute), floor: e.floor, area: here.Index, level: 13, minutes: 3, baseXP: 450, xp: 450, battles: 6, party: 1})
		if post.Adopted != 0 {
			t.Fatal("training elsewhere is not an adoption")
		}
		w.adoptResidentBBSTraining(e, window)
		if post.Adopted != 1 || post.Succeeded != 1 || bbsOpenCandidates(e) != 0 {
			t.Fatalf("the first clean window should record one adoption: %+v", post)
		}
		w.adoptResidentBBSTraining(e, window)
		if post.Adopted != 1 {
			t.Fatal("an adoption is recorded once per choice")
		}
		// A settled choice stays closed, also once its window has passed.
		w.markResidentBBSCandidate(e, e.floor, there.Index, post.ID)
		*now = now.Add(residentBBSAdoptWindow)
		w.adoptResidentBBSTraining(e, window)
		if post.Adopted != 1 || bbsOpenCandidates(e) != 0 {
			t.Fatal("a settled choice must not be attributed again")
		}
	})
}

func TestResidentBBSSettledTrainingRecordsAdoption(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		w.EnableAIResidentExpeditions()
		e := residents[0]
		e.char.Level = 13
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		post := bbsTrainingPost(w, e.floor, area.Index, e.x, e.y, 13, 3)
		w.markResidentBBSCandidate(e, e.floor, area.Index, post.ID)
		trial := &e.aiActor.resident.training
		trial.area, trial.floor = area.Index, e.floor
		trial.begin(now.Add(-3 * time.Minute))
		trial.spot = &residentPracticeSpot{X: e.x, Y: e.y, PartySize: 1, Monsters: []string{"乌力"}}
		trial.spotXP, trial.exp = 600, 600
		trial.forumYield.xp = 600
		trial.forumYield.bounds.observe(e.char.Level, w.residentIdleSpeed(*now))
		trial.outcome = residentTrainingScore{Experience: 30, Wins: 6}
		w.settleResidentTraining(e, trial)
		if post.Adopted != 1 || post.Succeeded != 1 || post.Adoptions[0].Reader != e.aiActor.key ||
			post.Adoptions[0].XPPerMinute != 200 || post.Adoptions[0].Battles != 6 {
			t.Fatalf("a settled window at the posted spot should record a good adoption: %+v", post.Adoptions)
		}
	})
}

func TestResidentBBSAttributionKeepsSelectionContext(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		post := bbsTrainingPost(w, e.floor, 7, e.x, e.y, 20, 3)
		key := residentBBSCandidateKey{e.floor, 7, post.ID}
		good := residentBBSWindow{pace: 1, started: w.now().Add(-3 * time.Minute), floor: e.floor, area: 7, level: 20, minutes: 3, baseXP: 600, xp: 600, battles: 6, party: 1}

		// A failure without a single measured spot is not written back.
		w.markResidentBBSCandidate(e, e.floor, 7, post.ID)
		mixed := residentBBSWindow{pace: 1, started: w.now().Add(-3 * time.Minute), floor: e.floor, area: 7, level: 20, minutes: 3, unsafe: true}
		w.adoptResidentBBSTraining(e, mixed)
		if post.Adopted != 0 || e.aiActor.resident.bbsCandidates[key].post != post.ID {
			t.Fatalf("a mixed failed window should neither count nor drop the choice: %+v", post)
		}
		// A window from a different party size is dropped without a result.
		team := good
		team.party = 2
		w.adoptResidentBBSTraining(e, team)
		if post.Adopted != 0 || bbsOpenCandidates(e) != 0 {
			t.Fatalf("a party change must not write back to the post: %+v", post)
		}
		// So is one measured several levels later (another posted area).
		post8 := bbsTrainingPost(w, e.floor, 8, e.x, e.y, 20, 3)
		w.markResidentBBSCandidate(e, e.floor, 8, post8.ID)
		later := good
		later.area, later.level = 8, 23
		w.adoptResidentBBSTraining(e, later)
		if post8.Adopted != 0 || bbsOpenCandidates(e) != 0 {
			t.Fatalf("a level change must not write back to the post: %+v", post8)
		}
		// A dropped choice is not re-registered by the next schedule.
		w.markResidentBBSCandidate(e, e.floor, 7, post.ID)
		w.adoptResidentBBSTraining(e, good)
		if post.Adopted != 0 {
			t.Fatal("a closed choice for the same post must stay closed")
		}

		// Repeated scheduling keeps the first execution time, also after
		// the window ran out while the same route keeps running.
		post9 := bbsTrainingPost(w, e.floor, 9, e.x, e.y, 20, 3)
		key9 := residentBBSCandidateKey{e.floor, 9, post9.ID}
		w.markResidentBBSCandidate(e, e.floor, 9, post9.ID)
		first := e.aiActor.resident.bbsCandidates[key9].at
		*now = now.Add(time.Hour)
		w.markResidentBBSCandidate(e, e.floor, 9, post9.ID)
		if got := e.aiActor.resident.bbsCandidates[key9].at; !got.Equal(first) {
			t.Fatalf("a retry refreshed the attribution time from %v to %v", first, got)
		}
		*now = first.Add(residentBBSAdoptWindow)
		w.markResidentBBSCandidate(e, e.floor, 9, post9.ID) // still scheduled after expiry
		w.markResidentBBSCandidate(e, e.floor, 9, post9.ID)
		at9 := good
		at9.area = 9
		w.adoptResidentBBSTraining(e, at9)
		if post9.Adopted != 0 || bbsOpenCandidates(e) != 0 {
			t.Fatal("scheduling after expiry must not open a new window for the same post")
		}
		*now = now.Add(time.Minute)
		w.markResidentBBSCandidate(e, e.floor, 9, post9.ID)
		w.adoptResidentBBSTraining(e, at9)
		if post9.Adopted != 0 {
			t.Fatal("a normal window on the continuing route must not write back after expiry")
		}

		// A→B→A on one area: switching to another post closes the first,
		// and switching back cannot reopen it or start a new window.
		postA := bbsTrainingPost(w, e.floor, 11, e.x, e.y, 20, 3)
		postB := bbsTrainingPost(w, e.floor, 11, e.x, e.y, 20, 4)
		at11 := good
		at11.area = 11
		w.markResidentBBSCandidate(e, e.floor, 11, postA.ID)
		*now = now.Add(residentBBSAdoptWindow) // A runs out while the route keeps going
		w.adoptResidentBBSTraining(e, residentBBSWindow{pace: 1, started: w.now().Add(-3 * time.Minute), floor: e.floor, area: 11, level: 20, minutes: 3, baseXP: 600, xp: 600, battles: 6})
		w.markResidentBBSCandidate(e, e.floor, 11, postB.ID)
		w.markResidentBBSCandidate(e, e.floor, 11, postA.ID)
		if c := e.aiActor.resident.bbsCandidates[residentBBSCandidateKey{e.floor, 11, postA.ID}]; !c.closed {
			t.Fatal("returning to an earlier post must not reopen its entry")
		}
		w.adoptResidentBBSTraining(e, at11)
		if postA.Adopted != 0 || postB.Adopted != 1 {
			t.Fatalf("only the open post B may take the window: A %d, B %d", postA.Adopted, postB.Adopted)
		}
		w.markResidentBBSCandidate(e, e.floor, 11, postA.ID)
		w.markResidentBBSCandidate(e, e.floor, 11, postB.ID)
		w.adoptResidentBBSTraining(e, at11)
		if postA.Adopted != 0 || postB.Adopted != 1 || bbsOpenCandidates(e) != 0 {
			t.Fatal("after A→B→A neither post may be attributed again")
		}

		// In the same context the result is recorded.
		post10 := bbsTrainingPost(w, e.floor, 10, e.x, e.y, 20, 3)
		w.markResidentBBSCandidate(e, e.floor, 10, post10.ID)
		at10 := good
		at10.area = 10
		w.adoptResidentBBSTraining(e, at10)
		if post10.Adopted != 1 || post10.Succeeded != 1 {
			t.Fatalf("a matching window should be recorded: %+v", post10)
		}
	})
}

func bbsOpenCandidates(e *entity) int {
	n := 0
	for _, c := range e.aiActor.resident.bbsCandidates {
		if !c.closed {
			n++
		}
	}
	return n
}

func TestResidentBBSComparablePace(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		p := bbsTrainingPost(w, e.floor, 7, 150, 620, 20, 5)
		sample := bbsWindow(7, 20, 30)
		sample.started = now.Add(-3 * time.Minute)
		sample.pace = 1
		for _, speed := range []int{4, 0} {
			p.Training.Pace = speed
			if _, _, ok := w.residentBBSEstimate(e, e.floor, 7); ok {
				t.Errorf("used pace %d for normal training", speed)
			}
			if w.recordResidentBBSAdoption(e, p.ID, sample) {
				t.Errorf("judged pace %d against normal training", speed)
			}
		}
		p.Training.Pace = 1
		if _, _, ok := w.residentBBSEstimate(e, e.floor, 7); !ok {
			t.Fatal("lost comparable post")
		}
		sample.pace = 0
		if w.recordResidentBBSAdoption(e, p.ID, sample) {
			t.Error("judged mixed-speed reader")
		}
		sample.pace = 1
		if !w.recordResidentBBSAdoption(e, p.ID, sample) || p.Readers[e.aiActor.key] != ResidentBBSResultPoor {
			t.Error("lost comparable outcome")
		}
	})
}
