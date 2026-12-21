package world

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// bbsResidents loads n residents on line 1 with the forum enabled (unless
// off) and a controllable clock. All stand on the fishing outskirts.
func bbsResidents(t *testing.T, w *World, n int, enable bool) ([]*entity, *time.Time) {
	t.Helper()
	ctx := t.Context()
	w.UseAIDialogue(ctx)
	if err := w.LoadAIActors(ctx, 1, n); err != nil {
		t.Fatal(err)
	}
	if enable {
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	w.aiActors.nextTick = now.Add(24 * time.Hour)
	var out []*entity
	for i := range n {
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], fishingOutskirts, 118+i, 663)
		e.char.Level = 20
		out = append(out, e)
	}
	return out, &now
}

func bbsWindow(area int, level int, xpPerMinute float64) residentBBSWindow {
	return residentBBSWindow{pace: 1, started: time.Date(2026, 12, 9, 11, 57, 0, 0, time.UTC), floor: fishingOutskirts, area: area, x: 150, y: 620, party: 1, level: level,
		baseXP: xpPerMinute * 3, xp: xpPerMinute * 3, minutes: 3, score: 1.5, battles: 5, monsters: []string{"乌力"}}
}

// bbsTallyAt is e's solo evidence for area on the fishing outskirts at level.
func bbsTallyAt(e *entity, area, level int) *residentBBSTally {
	return e.aiActor.resident.bbsTallies[residentBBSSpotKey{floor: fishingOutskirts, area: area, party: 1, band: level / residentBBSLevelBand}]
}

func bbsTrainingPosts(w *World) []*ResidentBBSPost {
	var out []*ResidentBBSPost
	for _, post := range w.aiActors.bbs.posts {
		if post.Board == residentBBSBoardTrain {
			out = append(out, post)
		}
	}
	return out
}

func TestResidentBBSIsOffByDefault(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, false)
		e := residents[0]
		for range 3 {
			w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		}
		if w.residentBBSEnabled() || len(e.aiActor.resident.bbsTallies) != 0 {
			t.Fatal("the forum must stay off without EnableResidentBBS")
		}
		if posts := w.residentBBSTrainingPosts(e, fishingOutskirts); posts != nil {
			t.Fatalf("readers must see nothing while off, got %d posts", len(posts))
		}
	})
}

func TestResidentBBSPostsAfterConsistentEvidence(t *testing.T) {
	w, db, _ := setup(t)
	var key string
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		e := residents[0]
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		if len(bbsTrainingPosts(w)) != 0 {
			t.Fatal("one window is not enough evidence")
		}
		w.noteResidentBBSTraining(e, bbsWindow(7, 21, 140))
		posts := bbsTrainingPosts(w)
		if len(posts) != 1 {
			t.Fatalf("two consistent windows with 10 battles should post once, got %d", len(posts))
		}
		post := posts[0]
		intel := post.Training
		if post.Author != e.aiActor.key || post.AuthorName != e.name || post.Line != 1 || post.ID != 1 ||
			intel.Floor != fishingOutskirts || intel.Area != 7 || intel.Battles != 10 || intel.Windows != 2 ||
			intel.XPPerMinute != 120 || intel.LevelMin != 20 || intel.LevelMax != 21 || intel.Party != 1 ||
			intel.FloorName == "" || len(intel.Monsters) != 1 {
			t.Fatalf("unexpected post %+v / %+v", post, intel)
		}
		if len(e.aiActor.resident.bbsTallies) != 0 {
			t.Fatal("a post consumes the tally")
		}
		key = residentBBSKey(1, residentBBSBoardTrain, post.Seq)
	})
	if !w.Flush(time.Minute) {
		t.Fatal("saves did not flush")
	}
	raw, err := db.GetKV(context.Background(), key)
	if err != nil || raw == "" {
		t.Fatalf("post not stored under %s: %v", key, err)
	}
	var stored ResidentBBSPost
	if err := json.Unmarshal([]byte(raw), &stored); err != nil || stored.Training == nil || stored.Training.XPPerMinute != 120 {
		t.Fatalf("stored post %q: %v", raw, err)
	}
	w.Do(func() {
		w.aiActors.bbs = nil
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		if posts := bbsTrainingPosts(w); len(posts) != 1 || w.aiActors.bbs.nextID != 2 || w.aiActors.bbs.nextSeq[residentBBSBoardTrain] != 1 {
			t.Fatalf("reload should restore the post and the next ID, got %d posts, next %d", len(posts), w.aiActors.bbs.nextID)
		}
	})
}

func TestResidentBBSRejectsUnstableOrUnsafeEvidence(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		e := residents[0]
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 40))
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 200))
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 40))
		if len(bbsTrainingPosts(w)) != 0 {
			t.Fatal("rates five times apart are not a stable measurement")
		}
		if tally := bbsTallyAt(e, 7, 20); tally == nil || tally.windows != 1 || tally.maxRate != 40 {
			t.Fatalf("a disagreeing window should start the evidence over, got %+v", tally)
		}
		unsafe := bbsWindow(7, 20, 100)
		unsafe.unsafe = true
		w.noteResidentBBSTraining(e, unsafe)
		if len(e.aiActor.resident.bbsTallies) != 0 {
			t.Fatal("a defeat must reset the evidence")
		}
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		mixed := bbsWindow(7, 20, 0)
		mixed.party = 0 // no single measured spot: neither counts nor resets
		w.noteResidentBBSTraining(e, mixed)
		if tally := bbsTallyAt(e, 7, 20); tally == nil || tally.windows != 1 {
			t.Fatalf("a mixed window should keep the tally, got %+v", tally)
		}
		w.noteResidentBBSTraining(e, bbsWindow(9, 20, 100))
		if tally := bbsTallyAt(e, 9, 20); tally == nil || tally.area != 9 || tally.windows != 1 {
			t.Fatalf("another spot starts its own tally, got %+v", tally)
		}
		if tally := bbsTallyAt(e, 7, 20); tally == nil || tally.windows != 1 {
			t.Fatalf("another spot keeps the first spot's evidence, got %+v", tally)
		}
	})
}

func TestResidentBBSOutlierDoesNotBlockLaterStableWindows(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		e := residents[0]
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 400)) // one outlier
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 100))
		if len(bbsTrainingPosts(w)) != 0 {
			t.Fatal("the window right after an outlier is not yet consistent evidence")
		}
		w.noteResidentBBSTraining(e, bbsWindow(7, 20, 110))
		posts := bbsTrainingPosts(w)
		if len(posts) != 1 || posts[0].Training.Windows != 2 || posts[0].Training.XPPerMinute != 105 {
			t.Fatalf("stable windows after an outlier should post without it, got %d posts", len(posts))
		}
	})
}

func TestResidentBBSRateLimitsAndDedupes(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		a, b := residents[0], residents[1]
		w.noteResidentBBSTraining(a, bbsWindow(7, 20, 100))
		w.noteResidentBBSTraining(a, bbsWindow(7, 20, 100))
		if len(bbsTrainingPosts(w)) != 1 {
			t.Fatal("the first post should go through")
		}
		// Another resident with the same finding: deduplicated.
		w.noteResidentBBSTraining(b, bbsWindow(7, 21, 110))
		w.noteResidentBBSTraining(b, bbsWindow(7, 21, 110))
		if len(bbsTrainingPosts(w)) != 1 {
			t.Fatal("a recent matching post suppresses a duplicate")
		}
		// The same author finds a second spot within its posting gap.
		w.noteResidentBBSTraining(a, bbsWindow(9, 20, 100))
		w.noteResidentBBSTraining(a, bbsWindow(9, 20, 100))
		if len(bbsTrainingPosts(w)) != 1 || bbsTallyAt(a, 9, 20) == nil {
			t.Fatal("the author gap holds the post but keeps the evidence")
		}
		*now = now.Add(residentBBSAuthorGap)
		w.noteResidentBBSTraining(a, bbsWindow(9, 20, 100))
		if len(bbsTrainingPosts(w)) != 2 {
			t.Fatal("after the gap the held evidence posts")
		}
		// Other residents no longer exhaust a shared hourly budget.
		const burst = 12
		for i := range burst {
			w.publishResidentBBS(&ResidentBBSPost{Board: residentBBSBoardTrain, Author: "other", Created: now.Unix(),
				Training: &ResidentBBSTraining{Floor: 100 + i}})
		}
		*now = now.Add(residentBBSAuthorGap)
		w.noteResidentBBSTraining(a, bbsWindow(11, 20, 100))
		w.noteResidentBBSTraining(a, bbsWindow(11, 20, 100))
		if got := len(bbsTrainingPosts(w)); got != 3+burst {
			t.Fatalf("another resident blocked verified training intel, got %d posts", got)
		}
		// The dedupe window expires.
		*now = now.Add(residentBBSDedupe + time.Hour)
		w.noteResidentBBSTraining(b, bbsWindow(7, 21, 110))
		w.noteResidentBBSTraining(b, bbsWindow(7, 21, 110))
		if got := len(bbsTrainingPosts(w)); got != 4+burst {
			t.Fatalf("an old post no longer suppresses a fresh measurement, got %d posts", got)
		}
	})
}

func TestResidentBBSRingKeepsBoundedPosts(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() {
		_, now := bbsResidents(t, w, 1, true)
		for i := range residentBBSRing + 5 {
			w.publishResidentBBS(&ResidentBBSPost{Board: residentBBSBoardTrain, Author: fmt.Sprint(i), Created: now.Unix(),
				Training: &ResidentBBSTraining{Floor: i}})
			if i%10 == 0 {
				// Another board's posts take line IDs but not training slots.
				w.publishResidentBBS(&ResidentBBSPost{Board: "chat", Author: fmt.Sprint(i), Created: now.Unix()})
			}
		}
		posts := bbsTrainingPosts(w)
		if len(posts) != residentBBSRing || posts[0].Seq != 5 || posts[len(posts)-1].Seq != residentBBSRing+4 {
			t.Fatalf("ring should keep the newest %d posts, got %d from seq %d", residentBBSRing, len(posts), posts[0].Seq)
		}
	})
	if !w.Flush(time.Minute) {
		t.Fatal("saves did not flush")
	}
	raw, err := db.KVWithPrefix(context.Background(), residentBBSKeyPrefix+"1:"+residentBBSBoardTrain+":")
	if err != nil || len(raw) != residentBBSRing {
		t.Fatalf("storage should hold %d training keys, got %d (%v)", residentBBSRing, len(raw), err)
	}
	for _, value := range raw {
		var post ResidentBBSPost
		if json.Unmarshal([]byte(value), &post) != nil || post.Seq < 5 {
			t.Fatalf("an evicted post is still stored: %s", value)
		}
	}
}

func TestResidentBBSReadersSeeComparableFreshPosts(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		author, reader := residents[0], residents[1]
		w.noteResidentBBSTraining(author, bbsWindow(7, 20, 100))
		w.noteResidentBBSTraining(author, bbsWindow(7, 20, 100))
		if posts := w.residentBBSTrainingPosts(author, fishingOutskirts); len(posts) != 0 {
			t.Fatal("an author does not read its own post as outside evidence")
		}
		post, ok := w.residentBBSTrainingIntel(reader, fishingOutskirts, 7)
		if !ok || post.Author != author.aiActor.key {
			t.Fatal("a reader at a similar level should see the post")
		}
		if _, ok := w.residentBBSTrainingIntel(reader, fishingOutskirts, 9); ok {
			t.Fatal("no post for another area")
		}
		reader.char.Level = 30
		if _, ok := w.residentBBSTrainingIntel(reader, fishingOutskirts, 7); ok {
			t.Fatal("a reader far outside the level band should not use the post")
		}
		reader.char.Level = 22
		*now = now.Add(residentBBSFresh)
		if _, ok := w.residentBBSTrainingIntel(reader, fishingOutskirts, 7); ok {
			t.Fatal("stale posts are not candidates")
		}
	})
}

func TestResidentBBSAdoptionRecordsOutcomes(t *testing.T) {
	w, db, _ := setup(t)
	var id, seq int
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 3, true)
		author, reader, other := residents[0], residents[1], residents[2]
		w.noteResidentBBSTraining(author, bbsWindow(7, 20, 100))
		w.noteResidentBBSTraining(author, bbsWindow(7, 20, 100))
		id, seq = bbsTrainingPosts(w)[0].ID, bbsTrainingPosts(w)[0].Seq
		if w.recordResidentBBSAdoption(author, id, bbsWindow(7, 20, 100)) {
			t.Fatal("an author cannot adopt its own post")
		}
		if w.recordResidentBBSAdoption(reader, 999, bbsWindow(7, 20, 100)) {
			t.Fatal("an unknown post cannot be adopted")
		}
		if !w.recordResidentBBSAdoption(reader, id, bbsWindow(7, 20, 30)) {
			t.Fatal("a reader should be able to adopt")
		}
		post := w.residentBBSPost(id)
		if post.Adopted != 1 || post.Poor != 1 || post.Adoptions[0].Result != ResidentBBSResultPoor {
			t.Fatalf("a low rate counts as poor: %+v", post)
		}
		// The same reader again replaces its earlier record.
		w.recordResidentBBSAdoption(reader, id, bbsWindow(7, 20, 90))
		if post.Adopted != 1 || post.Poor != 0 || post.Succeeded != 1 || len(post.Adoptions) != 1 {
			t.Fatalf("a repeated adoption should replace the record: %+v", post)
		}
		failed := bbsWindow(7, 20, 90)
		failed.unsafe = true
		w.recordResidentBBSAdoption(other, id, failed)
		if post.Adopted != 2 || post.Failed != 1 {
			t.Fatalf("a defeat counts as failed: %+v", post)
		}
		// Refuted posts drop out of the candidates.
		post.Failed, post.Succeeded = 3, 1
		if _, ok := w.residentBBSTrainingIntel(reader, fishingOutskirts, 7); ok {
			t.Fatal("a post most readers failed on is not a candidate")
		}
		post.Failed, post.Succeeded = 1, 1
		for i := range residentBBSMaxAdoption + 5 {
			window := bbsWindow(7, 20, 100)
			w.recordResidentBBSAdoption(&entity{name: "x", aiActor: &aiActorProfile{key: fmt.Sprint("reader-", i)}}, id, window)
		}
		if len(post.Adoptions) != residentBBSMaxAdoption || post.Adopted != 2+residentBBSMaxAdoption+5 {
			t.Fatalf("records are bounded but totals keep counting: %d records, %d adopted", len(post.Adoptions), post.Adopted)
		}
		// The first reader's row has rolled off; a retry still counts once
		// and replaces its earlier result in the totals.
		if post.Succeeded != 1+residentBBSMaxAdoption+5 || post.Failed != 1 {
			t.Fatalf("unexpected totals before the retry: %+v", post)
		}
		w.recordResidentBBSAdoption(other, id, bbsWindow(7, 20, 100))
		if post.Adopted != 2+residentBBSMaxAdoption+5 || post.Failed != 0 || post.Succeeded != 2+residentBBSMaxAdoption+5 {
			t.Fatalf("a retry after its row rolled off must not count a new reader: %+v", post)
		}
	})
	if !w.Flush(time.Minute) {
		t.Fatal("saves did not flush")
	}
	raw, _ := db.GetKV(context.Background(), residentBBSKey(1, residentBBSBoardTrain, seq))
	var stored ResidentBBSPost
	if json.Unmarshal([]byte(raw), &stored) != nil || stored.Adopted != 2+residentBBSMaxAdoption+5 {
		t.Fatalf("adoptions should be stored, got %q", raw)
	}
	w.Do(func() {
		// After a reload the earliest reader still counts once.
		w.aiActors.bbs = nil
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		reader := w.aiActors.profiles[aiCompanionProfiles+1].entity
		post := w.residentBBSPost(id)
		failed := bbsWindow(7, 20, 90)
		failed.unsafe = true
		w.recordResidentBBSAdoption(reader, id, failed)
		if post.Adopted != 2+residentBBSMaxAdoption+5 || post.Failed != 1 {
			t.Fatalf("a reload must keep readers deduplicated: %+v", post)
		}
	})
}

func TestResidentBBSRotationKeepsOnlyDuplicateGuard(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		a, b := residents[0], residents[1]
		for range 2 {
			w.noteResidentBBSTraining(a, bbsWindow(9, 20, 100))
		}
		old := bbsTrainingPosts(w)[0]
		for i := range residentBBSRing {
			bbsTrainingPost(w, fishingOutskirts, 100+i, 150, 620, 20, 1)
		}
		if w.residentBBSPost(old.ID) != nil || w.recordResidentBBSAdoption(b, old.ID, bbsWindow(9, 20, 100)) {
			t.Error("evicted training report still accepts feedback")
		}
		if !w.residentBBSDuplicate(b.aiActor.key, old.Training, *now) || w.residentBBSDuplicate(b.aiActor.key, old.Training, now.Add(residentBBSDedupe)) {
			t.Error("slot replacement altered the duplicate window")
		}
	})
}
