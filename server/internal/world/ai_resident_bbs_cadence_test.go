package world

import (
	"math"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// #651: short windows do not reset the evidence, evidence accumulates per
// spot over a day, field battles outside windows count, and help, team and
// trade events post within the same limits.

func TestResidentBBSShortWindowDoesNotResetEvidence(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		e := residents[0]
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		short := bbsWindow(7, 20, 100)
		short.minutes, short.xp, short.battles = 0.5, 50, 1
		w.noteResidentBBSTraining(e, short)
		if tally := bbsTallyAt(e, 7, 20); tally == nil || tally.windows != 1 || tally.battles != 5 {
			t.Fatalf("a short window neither counts nor resets, got %+v", tally)
		}
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		if posts := bbsTrainingPosts(w); len(posts) != 1 || posts[0].Training.Windows != 2 {
			t.Fatalf("two counted windows around a short one should post, got %d", len(posts))
		}
	})
}

func TestResidentBBSEvidenceAccumulatesPerSpotWithinADay(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		*now = now.Add(2 * time.Hour)
		w.noteResidentBBSTraining(e, bbsWindow(9, 20, 100)) // elsewhere in between
		w.noteResidentBBSTraining(e, bbsWindow(9, 25, 100)) // another level band
		*now = now.Add(2 * time.Hour)
		w.noteResidentBBSTraining(e, bbsWindow(7, 21, 120))
		posts := bbsTrainingPosts(w)
		if len(posts) != 1 || posts[0].Training.Area != 7 || posts[0].Training.Windows != 2 {
			t.Fatalf("windows at one spot hours apart should post, got %d posts", len(posts))
		}
		if tally := bbsTallyAt(e, 9, 20); tally == nil || tally.windows != 1 {
			t.Fatalf("the other spot keeps its own evidence, got %+v", tally)
		}
		if tally := bbsTallyAt(e, 9, 25); tally == nil || tally.windows != 1 {
			t.Fatalf("another level band is another spot, got %+v", tally)
		}
		// Evidence older than a day expires.
		*now = now.Add(residentBBSTallyWindow)
		w.noteResidentBBSTraining(e, bbsWindow(9, 20, 100))
		if len(bbsTrainingPosts(w)) != 1 {
			t.Fatal("a window more than a day after the first is not consistent evidence")
		}
		if tally := bbsTallyAt(e, 9, 20); tally == nil || tally.windows != 1 {
			t.Fatalf("expired evidence starts over, got %+v", tally)
		}
		if tally := bbsTallyAt(e, 9, 25); tally != nil {
			t.Fatalf("expired evidence is dropped, got %+v", tally)
		}
	})
}

func TestResidentBBSKeepsBoundedTallies(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		for area := range residentBBSTallyKeep + 3 {
			*now = now.Add(time.Minute)
			w.noteResidentBBSTraining(e, bbsWindow(100+area, 20, 100))
		}
		if got := len(e.aiActor.resident.bbsTallies); got != residentBBSTallyKeep {
			t.Fatalf("tallies per resident should stay at %d, got %d", residentBBSTallyKeep, got)
		}
		if bbsTallyAt(e, 100, 20) != nil || bbsTallyAt(e, 100+residentBBSTallyKeep+2, 20) == nil {
			t.Fatal("the least recently updated spot should go first")
		}
	})
}

// fieldBattle simulates one finished field battle of e that began at start
// and lasted 20 seconds in area 7 of the fishing outskirts.
func fieldBattle(w *World, e *entity, now *time.Time, room int, exp int, result string) {
	e.aiActor.resident.bbsFieldStart = residentBBSFieldStart{speed: 1, room: room, floor: fishingOutskirts, area: 7, x: 150, y: 620,
		party: 1, monsters: []string{"乌力"}}
	started := *now
	*now = now.Add(20 * time.Second)
	w.noteResidentBBSFieldBattle(e, &battleRoom{no: room, started: started}, &proto.BattleEnd{Result: result, Exp: exp},
		exp, e.char.Level, false, 0)
}

func TestResidentBBSFieldBattlesCountTowardTheSpot(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		room := 1
		// Two five-minute runs of field battles, one a minute.
		for range 2 {
			for range 6 {
				fieldBattle(w, e, now, room, 100, "win")
				room++
				*now = now.Add(40 * time.Second)
			}
		}
		posts := bbsTrainingPosts(w)
		if len(posts) != 1 {
			t.Fatalf("two field runs at one spot should post, got %d posts", len(posts))
		}
		intel := posts[0].Training
		if intel.Area != 7 || intel.FieldRuns != 2 || intel.Windows != 0 || intel.Battles != 12 ||
			intel.XPPerMinute < 90 || intel.XPPerMinute > 120 || len(intel.Monsters) != 1 {
			t.Fatalf("unexpected field post %+v", intel)
		}
	})
}

func TestResidentBBSFieldRunsSplitAndReset(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		r := e.aiActor.resident
		// A lone battle, then a long gap: the run is under a minute and
		// does not count.
		fieldBattle(w, e, now, 1, 100, "win")
		*now = now.Add(residentBBSFieldGap + time.Minute)
		fieldBattle(w, e, now, 2, 100, "win")
		if len(r.bbsTallies) != 0 || r.bbsField == nil || r.bbsField.score.Wins != 1 {
			t.Fatalf("a run under a minute should not count, tallies %d run %+v", len(r.bbsTallies), r.bbsField)
		}
		// A battle whose start was not observed as a field battle (another
		// room) is ignored.
		r.bbsFieldStart = residentBBSFieldStart{room: 99, floor: fishingOutskirts, area: 7, party: 1}
		w.noteResidentBBSFieldBattle(e, &battleRoom{no: 3, started: *now}, &proto.BattleEnd{Result: "win", Exp: 100}, 100, 20, false, 0)
		if r.bbsField.score.Wins != 1 {
			t.Fatal("an unobserved battle must not join the run")
		}
		for i := range 4 {
			*now = now.Add(40 * time.Second)
			fieldBattle(w, e, now, 10+i, 100, "win")
		}
		*now = now.Add(residentBBSFieldGap + time.Minute)
		fieldBattle(w, e, now, 20, 100, "win") // folds the earlier run
		if tally := bbsTallyAt(e, 7, 20); tally == nil || tally.fieldRuns != 1 || tally.battles != 5 {
			t.Fatalf("a timed run should count once, got %+v", tally)
		}
		fieldBattle(w, e, now, 21, 0, "lose")
		if len(r.bbsTallies) != 0 || r.bbsField != nil || len(r.bbsFieldPool) != 0 {
			t.Fatal("a field defeat resets the evidence for the area")
		}
	})
}

func TestResidentBBSPoolsShortFieldRuns(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		r := e.aiActor.resident
		// Lone 20-second battles at one spot, too far apart to form a run.
		for i := range 3 {
			fieldBattle(w, e, now, 1+i, 100, "win")
			*now = now.Add(residentBBSFieldGap + time.Minute)
		}
		if len(r.bbsTallies) != 0 || r.bbsFieldPool[r.bbsField.key] == nil || r.bbsFieldPool[r.bbsField.key].extra != 40*time.Second {
			t.Fatalf("two short runs should wait in the pool, tallies %d pool %+v", len(r.bbsTallies), r.bbsFieldPool)
		}
		fieldBattle(w, e, now, 4, 100, "win") // folds the third short run: the pool covers a minute
		tally := bbsTallyAt(e, 7, 20)
		if tally == nil || tally.fieldRuns != 1 || tally.battles != 3 || tally.minutes != 1 || tally.xp != 300 {
			t.Fatalf("a pool of a minute should count once, got %+v", tally)
		}
		if len(r.bbsFieldPool) != 0 {
			t.Fatal("a counted pool is emptied")
		}
	})
}

func TestResidentBBSWindowDefeatResetsFieldEvidence(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		r := e.aiActor.resident
		// Evidence at another area of the same floor must survive.
		w.noteResidentBBSTraining(e, bbsWindow(8, 20, 100))
		other := residentBBSSpotKey{floor: fishingOutskirts, area: 8, party: 1, band: 20 / residentBBSLevelBand}
		r.bbsFieldPool = map[residentBBSSpotKey]*residentBBSFieldRun{}
		r.bbsFieldPool[other] = &residentBBSFieldRun{key: other, start: *now, last: *now, extra: 30 * time.Second}
		// Pool 40 seconds of lone field battles in area 7; a third run is open.
		for i := range 3 {
			fieldBattle(w, e, now, 1+i, 100, "win")
			*now = now.Add(residentBBSFieldGap + time.Minute)
		}
		key := residentBBSSpotKey{floor: fishingOutskirts, area: 7, party: 1, band: e.char.Level / residentBBSLevelBand}
		if p := r.bbsFieldPool[key]; p == nil || p.extra != 40*time.Second || r.bbsField == nil {
			t.Fatalf("setup: expected a 40s pool and an open run, pool %+v run %+v", p, r.bbsField)
		}
		// A formal training window in area 7 ends in defeat.
		w.noteResidentBBSTraining(e, residentBBSWindow{floor: fishingOutskirts, area: 7, unsafe: true})
		if r.bbsFieldPool[key] != nil || r.bbsField != nil {
			t.Fatalf("a window defeat clears the area's pool and open run, pool %+v run %+v", r.bbsFieldPool[key], r.bbsField)
		}
		if bbsTallyAt(e, 8, 20) == nil || r.bbsFieldPool[other] == nil {
			t.Fatal("another area keeps its tally and pool")
		}
		// A later 20-second field run cannot join pre-defeat evidence.
		fieldBattle(w, e, now, 10, 100, "win")
		*now = now.Add(residentBBSFieldGap + time.Minute)
		fieldBattle(w, e, now, 11, 100, "win")
		if tally := bbsTallyAt(e, 7, e.char.Level); tally != nil {
			t.Fatalf("a short run after a defeat must not count, got %+v", tally)
		}
		if p := r.bbsFieldPool[key]; p == nil || p.extra != 20*time.Second {
			t.Fatalf("the pool starts over after the defeat, got %+v", p)
		}
	})
}

func TestResidentBBSStaleFieldRunIsDropped(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		r := e.aiActor.resident
		// A short run folded more than a day after it began is not pooled.
		fieldBattle(w, e, now, 1, 100, "win")
		*now = now.Add(residentBBSTallyWindow + time.Hour)
		w.foldResidentBBSFieldRun(e)
		if len(r.bbsFieldPool) != 0 || len(r.bbsTallies) != 0 {
			t.Fatalf("a stale short run must not be pooled, pool %+v", r.bbsFieldPool)
		}
		// Nor does a timed run folded more than a day late count.
		for i := range 5 {
			fieldBattle(w, e, now, 10+i, 100, "win")
			*now = now.Add(40 * time.Second)
		}
		*now = now.Add(residentBBSTallyWindow)
		w.foldResidentBBSFieldRun(e)
		if len(r.bbsFieldPool) != 0 || len(r.bbsTallies) != 0 || r.bbsField != nil {
			t.Fatalf("a stale timed run must not count, tallies %d", len(r.bbsTallies))
		}
	})
}

func stallEvent(e *entity) *ResidentBBSEvent {
	return &ResidentBBSEvent{Kind: ResidentBBSEventStall, Floor: e.floor, X: e.x, Y: e.y,
		Items: []ResidentBBSItem{{Name: "石斧", Price: 120}}}
}

func TestResidentBBSEventPostsAreLimited(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 3, true)
		a, b, c := residents[0], residents[1], residents[2]
		if !w.postResidentBBSEvent(a, residentBBSBoardTrade, stallEvent(a)) {
			t.Fatal("a stall should post")
		}
		post := w.aiActors.bbs.posts[0]
		if post.Board != residentBBSBoardTrade || post.Event == nil || post.Event.FloorName == "" || post.Event.Level != 20 ||
			post.Training != nil || post.Scored {
			t.Fatalf("unexpected event post %+v / %+v", post, post.Event)
		}
		if w.postResidentBBSEvent(a, residentBBSBoardTeam, residentBBSPartyEvent(ResidentBBSEventPair, a, b)) {
			t.Fatal("the author gap holds a second event post")
		}
		// An event post does not hold the author's training intel.
		w.noteResidentBBSTraining(a, bbsWindow(7, 20, 100))
		w.noteResidentBBSTraining(a, bbsWindow(7, 20, 100))
		if len(bbsTrainingPosts(w)) != 1 {
			t.Fatal("training intel keeps its own author gap")
		}
		*now = now.Add(residentBBSAuthorGap)
		if w.postResidentBBSEvent(a, residentBBSBoardTrade, stallEvent(a)) {
			t.Fatal("the same author's recent stall post suppresses another")
		}
		team := residentBBSPartyEvent(ResidentBBSEventPair, a, b)
		if !w.postResidentBBSEvent(a, residentBBSBoardTeam, team) || team.Party != 2 || team.LevelMin != 20 {
			t.Fatalf("another kind posts after the gap, got %+v", team)
		}
		*now = now.Add(residentBBSDedupe)
		// A burst of offers cannot block fresh requests for help.
		for i := range 12 {
			w.publishResidentBBS(&ResidentBBSPost{Board: residentBBSBoardTrade, Author: "other", Created: now.Unix(),
				Event: &ResidentBBSEvent{Kind: ResidentBBSEventStall, Floor: 100 + i}})
		}
		if !w.postResidentBBSEvent(c, residentBBSBoardHelp, &ResidentBBSEvent{Kind: ResidentBBSEventBossHelp, Floor: c.floor}) {
			t.Fatal("trade posts suppressed unrelated help")
		}
		w.noteResidentBBSTraining(c, bbsWindow(9, 20, 100))
		w.noteResidentBBSTraining(c, bbsWindow(9, 20, 100))
		if len(bbsTrainingPosts(w)) != 2 {
			t.Fatal("other events blocked training intel")
		}
	})
}

func TestResidentBBSEventsOffWithoutForum(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, false)
		if w.postResidentBBSEvent(residents[0], residentBBSBoardTrade, stallEvent(residents[0])) {
			t.Fatal("no event posts while the forum is off")
		}
		w.noteResidentBBSFieldBattle(residents[0], &battleRoom{no: 1}, &proto.BattleEnd{Result: "win", Exp: 100}, 100, 20, false, 0)
		if residents[0].aiActor.resident.bbsField != nil {
			t.Fatal("no field runs while the forum is off")
		}
	})
}

func TestResidentBBSStallEventListsStallEntries(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		e := residents[0]
		if w.residentBBSStallEvent(e) != nil {
			t.Fatal("no stall, no post")
		}
		var id int
		for itemID, def := range w.game.Items {
			if def != nil && def.Name != "" {
				id = itemID
				break
			}
		}
		e.stall = &vendorStall{entries: []vendorEntry{{kind: 0, slot: 9, price: 88, itemID: id},
			{kind: 1, price: 300, pet: &Pet{Name: "乌力"}}}}
		event := w.residentBBSStallEvent(e)
		if event == nil || len(event.Items) != 2 || event.Items[0].Name != w.game.Items[id].Name || event.Items[0].Price != 88 ||
			!event.Items[1].Pet || event.Items[1].Name != "乌力" {
			t.Fatalf("unexpected stall event %+v", event)
		}
	})
}

// Use the native payout function, not a guessed multiplier from the post.
func TestResidentBBSComparableXP(t *testing.T) {
	for _, path := range []string{"formal", "field"} {
		t.Run(path, func(t *testing.T) {
			var reference float64
			for _, power := range []int{0, 400} {
				w, _, _ := setup(t)
				w.Do(func() {
					residents, now := bbsResidents(t, w, 2, true)
					e, reader := residents[0], residents[1]
					e.char.Level, reader.char.Level = 20, 20
					w.Rules.ExpRate = 1
					w.Rules.EquipmentExpRate = 0
					e.addExp = addExp{power: power, secs: 3600}
					paid := w.battleExperience(e, 100, 20, MaxLevel, expCharacter)
					if paid != 100+power {
						t.Errorf("native payout %d", paid)
						return
					}
					for i := 0; i < 2; i++ {
						trial := residentTrainingTrial{area: 7, floor: e.floor, start: now.Add(-6 * time.Minute)}
						for j := 1; j <= 6; j++ {
							if path == "field" {
								id := 6*i + j
								e.aiActor.resident.bbsFieldStart = residentBBSFieldStart{speed: w.residentIdleSpeed(*now), room: id, floor: e.floor, area: 7, party: 1, x: e.x, y: e.y}
								start := *now
								*now = now.Add(20 * time.Second)
								w.noteResidentBBSFieldBattle(e, &battleRoom{no: id, started: start}, &proto.BattleEnd{Result: "win", Exp: paid}, 100, 20, false, 0)
								*now = now.Add(40 * time.Second)
							} else {
								trial.spotXP += paid
								trial.forumYield.bounds.observe(e.char.Level, w.residentIdleSpeed(*now))
								trial.forumYield.add(100, paid, w.game.Battle.NextLevelExp(20))
								trial.outcome.battle(paid, w.game.Battle.NextLevelExp(20), 0, "win", false)
							}
						}
						if path == "formal" {
							span := 6 * time.Minute
							sample := residentTrainingSample{Spot: &residentPracticeSpot{PartySize: 1}}
							w.noteResidentBBSTraining(e, residentBBSTrainingWindow(e, &trial, trial.outcome.settle(span), sample, span))
							*now = now.Add(span)
						}
					}
					posts := bbsTrainingPosts(w)
					if len(posts) != 1 {
						t.Errorf("posts %d", len(posts))
						return
					}
					post := posts[0]
					info := post.Training
					if power == 0 {
						reference = info.Score
					}
					if info.BaseXPPerMinute < 99 || math.Abs(info.XPPerMinute-info.BaseXPPerMinute*float64(paid)/100) > 0.3 || info.Score != reference {
						t.Errorf("incomparable %+v", info)
					}
					window := bbsWindow(7, 20, 100)
					if !w.recordResidentBBSAdoption(reader, post.ID, window) || post.Succeeded != 1 || post.Poor != 0 {
						t.Error("unboosted reader penalized")
					}
					t.Logf("per battle raw=100 paid=%d per minute base=%.1f paid=%.1f score=%.1f good=%d", paid, info.BaseXPPerMinute, info.XPPerMinute, info.Score, post.Succeeded)
					window.baseXP = 0
					if w.recordResidentBBSAdoption(reader, post.ID, window) || post.Succeeded != 1 {
						t.Error("missing evidence replaced success")
					}
					info.BaseXPPerMinute = 0
					if _, ok := w.residentBBSTrainingIntel(reader, e.floor, 7); ok || w.recordResidentBBSAdoption(reader, post.ID, bbsWindow(7, 20, 10)) {
						t.Error("legacy post compared")
					}
				})
			}
		})
	}
}

func TestResidentBBSIncompleteAndPersonalYield(t *testing.T) {
	var y residentBBSYield
	y.add(100, 500, 1000)
	trial := residentTrainingTrial{floor: 100, spotXP: 500, forumYield: y}
	sample := residentTrainingSample{Spot: &residentPracticeSpot{PartySize: 1}, Avoid: true}
	score := residentTrainingScore{Experience: 50, Levels: 1, PetLevels: 2, Wins: 1, LowYieldCost: residentLowYieldScoreCost}
	window := residentBBSTrainingWindow(&entity{}, &trial, score, sample, time.Minute)
	plain := residentTrainingScore{Experience: 10, Wins: 1}.settle(time.Minute)
	if window.unsafe || window.score != plain.PerMinute {
		t.Errorf("personal score leaked: %+v", window)
	}
	trial.losses = 1
	if !residentBBSTrainingWindow(&entity{}, &trial, score, sample, time.Minute).unsafe {
		t.Error("actual defeat lost")
	}
	y.add(0, 100, 1000)
	if y.base() != 0 {
		t.Error("partial raw data must not produce a rate")
	}
	window.battles = 0
	if residentBBSResult(&ResidentBBSTraining{BaseXPPerMinute: 100}, window) != "" {
		t.Error("unattempted trial classified")
	}
}

func TestResidentBBSDelayedFieldPace(t *testing.T) {
	for _, mode := range []string{"after", "during", "between", "pooled"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				residents, now := bbsResidents(t, w, 2, true)
				e, reader := residents[0], residents[1]
				e.char.Level, reader.char.Level = 20, 20
				w.EnableResidentPacing()
				w.residentPace.resumeAt = now.Add(time.Hour)
				// Six 40s fragments make three pooled windows. The other
				// cases use two continuous windows of six battles each.
				for i := 1; i <= 12; i++ {
					if mode == "during" && i == 4 {
						w.residentPace.forumChanged = now.Add(10 * time.Second)
					}
					fieldBattle(w, e, now, i, 100, "win")
					if mode == "between" && i == 4 {
						*now = now.Add(time.Second)
						w.residentPace.forumChanged = *now
					}
					if mode == "pooled" && i%2 == 0 {
						w.foldResidentBBSFieldRun(e)
						if i == 2 {
							*now = now.Add(time.Second)
							w.residentPace.forumChanged = *now
						}
					} else if i%6 == 0 {
						*now = now.Add(time.Second)
						if mode == "after" {
							w.residentPace.forumChanged = *now
						}
						w.foldResidentBBSFieldRun(e)
					}
					*now = now.Add(time.Second)
				}
				posts := bbsTrainingPosts(w)
				if len(posts) != 1 {
					t.Errorf("expected one publication, got %d", len(posts))
					return
				}
				_, _, ok := w.residentBBSEstimate(reader, fishingOutskirts, 7)
				if ok != (mode == "after") {
					t.Errorf("mode %s published pace %d, ranked %t", mode, posts[0].Training.Pace, ok)
				}
			})
		})
	}
}

func TestResidentBBSHelpSurvivesRingPressure(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		e := residents[0]
		ask := func() bool {
			return w.postResidentBBSEvent(e, residentBBSBoardHelp, &ResidentBBSEvent{Kind: ResidentBBSEventBossHelp, Floor: e.floor})
		}
		if !ask() {
			t.Error("first appeal blocked")
			return
		}
		old := w.aiActors.bbs.posts[0]
		for range residentBBSRing {
			w.publishResidentBBS(&ResidentBBSPost{Author: "other", Board: residentBBSBoardHelp, Created: now.Unix(), Event: &ResidentBBSEvent{Kind: ResidentBBSEventBossHelp}})
		}
		if w.residentBBSPost(old.ID) != nil || len(w.aiActors.bbs.posts) != residentBBSRing {
			t.Error("old ID survived ring replacement")
		}
		if ask() {
			t.Error("a burst allowed a repeated request")
		}
		if !w.postResidentBBSEvent(e, residentBBSBoardHelp, &ResidentBBSEvent{Kind: ResidentBBSEventSupplies, Floor: e.floor}) {
			t.Error("unrelated shortage blocked")
		}
		*now = now.Add(residentBBSDedupe)
		if !ask() {
			t.Error("suppression persisted after the dedupe window")
		}
	})
}
