package world

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// spotTrial puts one resident in training at its current encounter area on
// the fishing outskirts, with a controllable clock.
func spotTrial(t *testing.T, w *World) (*entity, *residentTrainingTrial, *time.Time) {
	t.Helper()
	return spotTrialAt(t, w, fishingOutskirts, 118, 663)
}

func spotTrialAt(t *testing.T, w *World, floor, x, y int) (*entity, *residentTrainingTrial, *time.Time) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	now := w.now()
	w.now = func() time.Time { return now }
	w.aiActors.nextTick = now.Add(24 * time.Hour)
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
	e.char.Level = 13
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil {
		t.Fatal("expected an encounter area at the fishing outskirts")
	}
	trial := &e.aiActor.resident.training
	trial.area, trial.floor, trial.assigned = area.Index, e.floor, true
	trial.begin(now)
	return e, trial, &now
}

func spotBattle(w *World, e *entity, trial *residentTrainingTrial, xp int) {
	e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
	w.observeResidentPracticeBattle(e, trial.area, []*battle.Fighter{{Name: "乌力"}})
	e.fight = nil
	trial.spotXP += xp
	trial.forumYield.add(xp, xp, w.game.Battle.NextLevelExp(e.char.Level))
	trial.exp += xp
	trial.outcome.Experience += float64(xp)
	trial.outcome.Wins++
}

// A resident who walks home (or is carried there after a defeat) before the
// window settles still measured the spot it fought at (#525).
func TestResidentWindowSettledOffFloorKeepsItsMeasuredSpot(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrial(t, w)
		floor, area := trial.floor, trial.area
		spotBattle(w, e, trial, 300)
		*now = now.Add(2 * time.Minute)
		spotBattle(w, e, trial, 300)
		e.floor = e.aiActor.resident.circuit.villageFloor // walked home to heal
		if e.floor == floor {
			t.Fatal("test needs a different settle floor")
		}
		w.pauseResidentTraining(e)
		diag := w.aiActors.spotDiag
		if diag[spotMeasured] != 1 || diag[spotFloorMoved] != 1 {
			t.Fatalf("expected a measured window that moved floors, got %v", diag)
		}
		known := trial.known[area]
		if known.Spot == nil || known.Floor != floor || known.Spot.XPPerMinute != 300 {
			t.Fatalf("expected the spot measured on floor %d at 300 XP/min, got %+v", floor, known)
		}
	})
}

// Judging on the window's floor does not relax safety: a defeat still marks
// the window unsafe for the forum, which resets the evidence.
func TestResidentWindowSettledAfterDefeatStaysUnsafe(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrial(t, w)
		floor := trial.floor
		spotBattle(w, e, trial, 300)
		*now = now.Add(2 * time.Minute)
		trial.losses, trial.outcome.Defeats = 1, 1
		e.floor = e.aiActor.resident.circuit.villageFloor
		elapsed := now.Sub(trial.start)
		score := trial.outcome.settle(elapsed)
		sample := residentTrainingSample{Spot: trial.spot}
		window := residentBBSTrainingWindow(e, trial, score, sample, elapsed)
		if window.floor != floor || !window.unsafe {
			t.Fatalf("forum window should keep floor %d and be unsafe, got floor %d unsafe %v", floor, window.floor, window.unsafe)
		}
	})
}

// Diagnostic keys are a closed set of activity categories. Goal labels can
// carry a pet's custom name, so the same activity under different names must
// bump one counter and no name may reach the status (#525 review).
func TestResidentSpotDiagKeysIgnoreDisplayNames(t *testing.T) {
	w, _, _ := setup(t)
	names := []string{"小白龙", "Mochi", "阿布之王"}
	w.Do(func() {
		e, trial, _ := spotTrial(t, w)
		area := trial.area
		trial.start = time.Time{} // no window open
		trial.assigned = false
		w.EnableResidentPacing()
		for _, name := range names {
			e.aiActor.resident.activity = ""
			e.aiActor.goal = "村外带练" + name
			markResidentActivity(e, activityPetPractice)
			e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
			w.observeResidentPracticeBattle(e, area, []*battle.Fighter{{Name: "乌力"}})
			e.fight = nil
		}
		// A label without a tag falls back to state, never to its text.
		e.aiActor.resident.activity = ""
		e.aiActor.goal = "培养" + names[0] + "到 Lv.20"
		e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
		w.observeResidentPracticeBattle(e, area, nil)
		e.fight = nil
	})
	status := w.ResidentStatus(1)
	spots := status.MeasuredSpots
	if spots["no_window:pet_practice"] != 3 || spots["no_window:other"] != 1 || spots["battles_no_window"] != 4 {
		t.Fatalf("expected one pet_practice counter for every name, got %v", spots)
	}
	allowed := map[residentActivity]bool{}
	for _, a := range []residentActivity{activityAssistTraining, activityAssistCapture, activityAssistOther,
		activityScript, activityNativeRoute, activityDelivery, activityForage, activityPetPractice, activityExplore,
		activityTraining, activityTrainingTravel, activityResupply, activitySocial, activityQuest, activityEconomy, activityOther} {
		allowed[a] = true
	}
	for key := range spots {
		for _, prefix := range []string{"no_window:", "left_for:"} {
			if rest, ok := strings.CutPrefix(key, prefix); ok && !allowed[residentActivity(rest)] {
				t.Errorf("key %q is not an activity category", key)
			}
		}
	}
	// The aggregate block, as published in the status JSON.
	raw, err := json.Marshal(map[string]any{"measured_spots": status.MeasuredSpots})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range append(names, "村外带练", "培养") {
		if strings.Contains(string(raw), name) {
			t.Errorf("measured_spots leaks display text %q", name)
		}
	}
}

func TestResidentActivityOfUsesStateNotLabels(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, _ := spotTrial(t, w)
		trial.start, trial.assigned = time.Time{}, false
		r := e.aiActor.resident
		e.aiActor.goal = "前往练级点 (1,2)"
		if got := residentActivityOf(e); got != activityOther {
			t.Fatalf("an untagged label should be other, got %q", got)
		}
		r.intent.Goal = "forage"
		if got := residentActivityOf(e); got != activityForage {
			t.Fatalf("the planner intent should map to forage, got %q", got)
		}
		r.intent.Goal = "某个新名字"
		if got := residentActivityOf(e); got != activityOther {
			t.Fatalf("an unknown intent should be other, got %q", got)
		}
		r.nativeRouteID = "route"
		if got := residentActivityOf(e); got != activityNativeRoute {
			t.Fatalf("a native route should win, got %q", got)
		}
	})
}

// A capture task carries a training destination to approach its target, so
// encounters on the way must count by the task's declared kind (capture),
// while a plain training task still counts as training (#525 review).
func TestResidentAssistBattlesCountByDeclaredTaskKind(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.Rules.EncounterRate = 1
		w.EnableResidentPacing()
		start := func(floor, x, y int, id string) *entity {
			t.Helper()
			for _, offset := range MOVE {
				if _, warp := game.WarpAt(floor, x+offset[0], y+offset[1]); !warp &&
					game.Tiles.Walkable(game.Floors[floor], x+offset[0], y+offset[1]) {
					x, y = x+offset[0], y+offset[1]
					break
				}
			}
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
			e.char.Level, e.char.HP = 120, -1
			e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex, e.char.Charm = 350, 100, 200, 100, 100
			if handle, result := w.startAssistTask(e, proto.AssistTaskControl{ID: id}); handle == nil || e.assistTask != handle {
				t.Fatalf("%s did not start: %+v", id, result)
			}
			return e
		}
		battleOnTheWay := func(e *entity) {
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			index := -1
			if area != nil {
				index = area.Index
			}
			e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
			w.observeResidentPracticeBattle(e, index, []*battle.Fighter{{Name: "乌力"}})
			e.fight = nil
		}

		capture := start(3300, 43, 67, "capture:191")
		// The gold-cave capture approaches its target with a training
		// destination (assist_capture.go stepPlayerAssistCapture). That needs
		// the imported route catalogue, so attach the same approach here.
		capture.assistTask.training = &playerAssistTraining{destination: residentTrainingDestination{floor: 3300}, step: -1}
		if task := capture.assistTask; task.capture == nil || task.training == nil || task.kind != assistKindCapture {
			t.Fatalf("expected a capture task that approaches with a training destination, got kind %q capture %v training %v",
				task.kind, task.capture != nil, task.training != nil)
		}
		battleOnTheWay(capture)
		// A task built without a declared kind still puts capture first.
		kind := capture.assistTask.kind
		capture.assistTask.kind = ""
		if got := assistTaskActivity(capture.assistTask); got != activityAssistCapture {
			t.Errorf("both fields set without a kind should be capture, got %q", got)
		}
		capture.assistTask.kind = kind
		w.cancelAssistTask(capture, capture.assistTask)
		w.removeAIActor(capture.aiActor)

		training := start(10006, 25, 50, "abu-sixth-floor-training")
		if task := training.assistTask; task.capture != nil || task.training == nil || task.kind != assistKindTraining {
			t.Fatalf("expected a plain training task, got kind %q", task.kind)
		}
		battleOnTheWay(training)
	})
	spots := w.ResidentStatus(1).MeasuredSpots
	if spots["no_window:assist_capture"] != 1 || spots["no_window:assist_training"] != 1 {
		t.Fatalf("expected one capture and one training encounter, got %v", spots)
	}
}

// A share-eligible window settled after walking home is indexed under the
// floor it was measured on, so residents there can use it (#525 review).
func TestResidentCrossFloorShareUsesTheSampleFloor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrial(t, w)
		floor, area := trial.floor, trial.area
		e.aiActor.resident.disposition.Sociability = 2
		spotBattle(w, e, trial, 300)
		*now = now.Add(2 * time.Minute)
		spotBattle(w, e, trial, 300)
		home := e.aiActor.resident.circuit.villageFloor
		e.floor = home
		w.pauseResidentTraining(e)
		if sample := trial.known[area]; !sample.Shared || sample.Floor != floor {
			t.Fatalf("expected a shared sample on floor %d, got %+v", floor, sample)
		}
		if len(w.aiActors.practiceReports[[2]int{floor, area}]) != 1 || len(w.aiActors.practiceReports[[2]int{home, area}]) != 0 {
			t.Fatalf("share should be indexed under the sample floor only: %v", w.aiActors.practiceReports)
		}
		reader := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], floor, 118, 663)
		reader.char.Level = e.char.Level
		if _, ok := w.residentPracticeAdvice(reader, area); !ok {
			t.Fatal("a resident on the original floor should find the share")
		}
		// A comparable re-test by the reader earns the receipt keyed by the
		// sample floor.
		retest := trial.known[area]
		retest.MaxHP, _ = w.maxHPMP(reader)
		w.shareResidentPractice(reader, area, retest)
		for receipt := range w.aiActors.verifiedPractice {
			if !strings.HasPrefix(receipt, fmt.Sprintf("练级:%d:%d:", floor, area)) {
				t.Fatalf("receipt %q is not keyed by the sample floor", receipt)
			}
		}
		if len(w.aiActors.verifiedPractice) != 1 {
			t.Fatalf("expected one re-test receipt, got %v", w.aiActors.verifiedPractice)
		}
	})
}

// One defeat that carries the resident home ends the window as a
// diagnostic measurement only: no practice share and no Abu solo credential.
func TestResidentDefeatCarriedHomeIsNotSharedOrCredited(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrialAt(t, w, 10006, 25, 50)
		area := trial.area
		e.aiActor.resident.disposition.Sociability = 2
		for range 4 {
			spotBattle(w, e, trial, 400)
			*now = now.Add(time.Minute)
		}
		trial.losses, trial.outcome.Defeats = 1, 1
		e.floor = e.aiActor.resident.circuit.villageFloor
		w.pauseResidentTraining(e)
		sample := trial.known[area]
		if sample.Shared || sample.Spot != nil || sample.AbuSolo != nil {
			t.Fatalf("a defeat carried home must not be shared or credited: %+v", sample)
		}
		if len(w.aiActors.practiceReports[[2]int{10006, area}]) != 0 {
			t.Fatal("no practice report expected")
		}
		if w.aiActors.spotDiag[spotMeasured] != 1 || w.aiActors.spotDiag[spotFloorMoved] != 1 {
			t.Fatalf("the measurement diagnostics should remain, got %v", w.aiActors.spotDiag)
		}
	})
}

// Leaving the world closes the open window at that moment; a return opens a
// new one, so offline time and later battles never join the old window.
func TestResidentRemovalClosesTheWindowBeforeOfflineTime(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrial(t, w)
		p, area := e.aiActor, trial.area
		spotBattle(w, e, trial, 300)
		*now = now.Add(2 * time.Minute)
		spotBattle(w, e, trial, 300)
		w.removeAIActor(p)
		if !trial.start.IsZero() || w.aiActors.spotDiag[spotWindowsTotal] != 1 || w.aiActors.spotDiag[spotDespawned] != 1 {
			t.Fatalf("leaving should settle the window once, got start %v diag %v", trial.start, w.aiActors.spotDiag)
		}
		if minutes := trial.known[area].Minutes; minutes != 2 {
			t.Fatalf("the old window should cover only the 2 minutes before leaving, got %v", minutes)
		}
		*now = now.Add(30 * time.Minute)
		e = w.placeAIActor(p, fishingOutskirts, 118, 663)
		if !trial.start.IsZero() {
			t.Fatal("the return must not resume the old window")
		}
		w.residentTrainingGoal(e, aiWaypoint{x: 118, y: 663, radius: 1})
		if trial.start != *now || trial.spotXP != 0 || trial.spot != nil {
			t.Fatalf("the return should open a fresh window: start %v xp %d", trial.start, trial.spotXP)
		}
		if w.aiActors.spotDiag[spotWindowsTotal] != 1 {
			t.Fatalf("the leave summary should be recorded once, got %v", w.aiActors.spotDiag)
		}
	})
}

// A credential earned earlier survives a single defeat that carries the
// resident home, without being refreshed, and the failed window stays
// unpublished (#525 review).
func TestResidentDefeatCarriedHomeKeepsTheEarlierAbuCredential(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrialAt(t, w, 10006, 25, 50)
		area := trial.area
		e.aiActor.resident.disposition.Sociability = 2
		for range 4 {
			spotBattle(w, e, trial, 400)
			*now = now.Add(time.Minute)
		}
		w.pauseResidentTraining(e)
		earned := trial.known[area].AbuSolo
		if earned == nil {
			t.Fatalf("the productive solo window should earn the credential: %+v", trial.known[area])
		}
		reports := len(w.aiActors.practiceReports[[2]int{10006, area}])

		*now = now.Add(5 * time.Minute)
		trial.begin(*now)
		for range 3 {
			spotBattle(w, e, trial, 400)
			*now = now.Add(time.Minute)
		}
		trial.losses, trial.outcome.Defeats = 1, 1
		e.floor = e.aiActor.resident.circuit.villageFloor
		w.pauseResidentTraining(e)
		sample := trial.known[area]
		if sample.AbuSolo == nil || *sample.AbuSolo != *earned {
			t.Fatalf("the earlier credential should be kept unchanged, got %+v want %+v", sample.AbuSolo, earned)
		}
		if sample.Shared || sample.Spot != nil || len(w.aiActors.practiceReports[[2]int{10006, area}]) != reports {
			t.Fatalf("the failed window must not be published: %+v", sample)
		}
	})
}

func TestResidentPracticeSeparatesPersonalMultiplier(t *testing.T) {
	w, _, g := setup(t)
	checked := false
	w.Do(func() {
		author, trial, now := spotTrial(t, w)
		area := g.Battle.AreaAt(author.floor, author.x, author.y)
		reader := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], author.floor, author.x, author.y)
		reader.char.Level, reader.char.Vital = author.char.Level, author.char.Vital
		measure := func(e *entity, multiplier int) residentTrainingSample {
			e.aiActor.resident.disposition.Sociability = 4
			tr := &e.aiActor.resident.training
			tr.area, tr.floor, tr.assigned = area.Index, e.floor, true
			tr.begin(*now)
			for range 2 {
				spotBattle(w, e, tr, 300)
				// Raw battle awards stay identical. Only the personal
				// payout and progress differ after the multiplier.
				extra := 300 * (multiplier - 1)
				tr.exp += extra
				tr.spotXP += extra
				tr.outcome.Experience += float64(extra)
				*now = now.Add(time.Minute)
			}
			w.settleResidentTraining(e, tr)
			return tr.known[area.Index]
		}
		boosted := measure(author, 10)
		if !boosted.shareablePractice() || boosted.Spot.XPPerMinute != 3000 || boosted.Base.XPPerMinute != 300 || boosted.Score == boosted.Base.Score {
			t.Fatalf("bad boosted sample: %+v", boosted)
		}
		if text := w.residentPracticeMessage(boosted); !strings.Contains(text, "基础 300.0、本人实得 3000 经验/分") {
			t.Fatalf("ambiguous practice message: %s", text)
		}
		rate, xph, source := w.residentAreaGain(reader, area)
		advice, ok := w.residentPracticeAdvice(reader, area.Index)
		if !ok || source != "shared" || rate != boosted.Base.Score || advice != rate || xph != 300*60 {
			t.Fatalf("peer gain %v %v %s advice %v", rate, xph, source, advice)
		}
		if own, xp, src := w.residentAreaGain(author, area); xp != xph || own != rate || boosted.locationScore(w.residentIdleSpeed(w.now())) != rate || src != "measured" {
			t.Fatalf("owner ranking is not comparable %v %v %s", own, xp, src)
		}
		trial.begin(*now)
		if trial.latestLocation == nil || trial.latestLocation.PerMinute != rate || trial.latestLocation.Experience == trial.latest.Experience {
			t.Fatal("personal multiplier leaked into next decision")
		}
		if boosted.locationScore(boosted.Base.Pace+1) > 0 || trial.locationComparison(boosted.Base.Pace+1).PerMinute > 0 {
			t.Fatal("prior speed boosted new ranking")
		}
		*now = now.Add(10 * time.Second)
		w.settleResidentTraining(author, trial)
		if trial.locationComparison(boosted.Base.Pace).PerMinute > 0 || trial.known[area.Index].Base != boosted.Base {
			t.Fatal("short window inherited previous score or erased established sample")
		}
		ordinary := measure(reader, 1)
		if !ordinary.shareablePractice() || *ordinary.Base != *boosted.Base || len(w.aiActors.verifiedPractice) != 1 {
			t.Fatalf("independent verification failed: %+v", ordinary)
		}
		raw, err := json.Marshal(trial.known[area.Index])
		var loaded residentTrainingSample
		if err != nil || json.Unmarshal(raw, &loaded) != nil || !loaded.shareablePractice() || *loaded.Base != *ordinary.Base {
			t.Fatal("reload lost base evidence")
		}
		loaded.Base.Pace++
		if comparableResidentPractice(ordinary, loaded) {
			t.Fatal("different speeds compared")
		}
		loaded.Base = nil
		if loaded.shareablePractice() || comparableResidentPractice(ordinary, loaded) || w.residentPracticeMessage(loaded) != "" {
			t.Fatal("legacy payout reused as base")
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("incomplete practice check")
	}
}

func TestResidentPracticePaceChangesBetweenBattles(t *testing.T) {
	w, _, _ := setup(t)
	checked := false
	w.Do(func() {
		e, tr, now := spotTrial(t, w)
		e.aiActor.resident.disposition.Sociability = 4
		spotBattle(w, e, tr, 300)
		*now = now.Add(time.Minute)
		// Back at speed 1 before the next encounter.
		w.residentPace = &residentPacing{hostLimit: 1, forumChanged: *now}
		*now = now.Add(time.Minute)
		spotBattle(w, e, tr, 300)
		w.settleResidentTraining(e, tr)
		sample := tr.known[tr.area]
		if sample.Base == nil || sample.Base.Pace != 0 || sample.Shared || tr.latestShare != nil || len(w.aiActors.practiceReports) != 0 {
			t.Fatalf("shared a mixed window %+v", sample)
		}
		if sample.locationScore(w.residentIdleSpeed(w.now())) > 0 || tr.latestLocation.PerMinute > 0 {
			t.Fatal("pace transition increased location utility")
		}
		if _, _, src := w.residentAreaGain(e, w.game.Battle.AreaAt(e.floor, e.x, e.y)); src == "measured" {
			t.Fatal("mixed pace in area ranking")
		}
		sample.Spot, sample.Base = nil, nil
		if sample.locationScore(w.residentIdleSpeed(w.now())) > 0 {
			t.Fatal("mixed party retained personal bonus")
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("missing pace check")
	}
}

func TestResidentPracticeNoPositiveFallback(t *testing.T) {
	w, _, _ := setup(t)
	checked := false
	w.Do(func() {
		e, tr, now := spotTrial(t, w)
		e.char.Level = MaxLevel
		tr.outcome.PetLevels = 1
		*now = now.Add(3 * time.Minute)
		w.settleResidentTraining(e, tr)
		if tr.latest.PerMinute <= 0 || tr.latestLocation == nil || tr.locationComparison(w.residentIdleSpeed(w.now())).PerMinute > 0 {
			t.Fatal("pet-only progress was lost or used to rank a location")
		}
		// A restart restores the personal score but not the transient window.
		restored := residentTrainingTrial{latest: &residentTrainingScore{Experience: 100, PerMinute: 30, Levels: 2, PetLevels: 1}}
		if score := restored.locationComparison(w.residentIdleSpeed(w.now())); score.PerMinute != 0 || score.Experience != 0 || score.PetLevels != 0 {
			t.Fatal("restored personal gain reused")
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("practice fallback not checked")
	}
}
