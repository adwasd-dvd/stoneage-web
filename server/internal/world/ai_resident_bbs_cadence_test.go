package world

import (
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
	e.aiActor.resident.bbsFieldStart = residentBBSFieldStart{room: room, floor: fishingOutskirts, area: 7, x: 150, y: 620,
		party: 1, monsters: []string{"乌力"}}
	started := *now
	*now = now.Add(20 * time.Second)
	w.noteResidentBBSFieldBattle(e, &battleRoom{no: room, started: started}, &proto.BattleEnd{Result: result, Exp: exp},
		e.char.Level, false, 0)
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
		w.noteResidentBBSFieldBattle(e, &battleRoom{no: 3, started: *now}, &proto.BattleEnd{Result: "win", Exp: 100}, 20, false, 0)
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
		// Event posts use at most half the line's hourly cap.
		for i := range residentBBSLineHourly / 2 {
			w.publishResidentBBS(&ResidentBBSPost{Board: residentBBSBoardTrade, Author: "other", Created: now.Unix(),
				Event: &ResidentBBSEvent{Kind: ResidentBBSEventStall, Floor: 100 + i}})
		}
		if w.postResidentBBSEvent(c, residentBBSBoardHelp, &ResidentBBSEvent{Kind: ResidentBBSEventBossHelp, Floor: c.floor}) {
			t.Fatal("event posts are capped at half the hourly line cap")
		}
		w.noteResidentBBSTraining(c, bbsWindow(9, 20, 100))
		w.noteResidentBBSTraining(c, bbsWindow(9, 20, 100))
		if len(bbsTrainingPosts(w)) != 2 {
			t.Fatal("training intel still has room under the line cap")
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
		w.noteResidentBBSFieldBattle(residents[0], &battleRoom{no: 1}, &proto.BattleEnd{Result: "win", Exp: 100}, 20, false, 0)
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
