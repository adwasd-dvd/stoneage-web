package world

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// bbsScoredPost has author post a training spot in area and returns it.
func bbsScoredPost(t *testing.T, w *World, author *entity, area int) *ResidentBBSPost {
	t.Helper()
	before := len(bbsTrainingPosts(w))
	w.noteResidentBBSTraining(author, bbsWindow(area, 20, 100))
	w.noteResidentBBSTraining(author, bbsWindow(area, 20, 100))
	posts := bbsTrainingPosts(w)
	if len(posts) != before+1 {
		t.Fatalf("expected a new post in area %d", area)
	}
	return posts[len(posts)-1]
}

func bbsVoter(i int) *entity {
	return &entity{name: "x", aiActor: &aiActorProfile{key: fmt.Sprint("voter-", i)}}
}

func bbsVote(w *World, voter *entity, post *ResidentBBSPost, result string) bool {
	window := bbsWindow(post.Training.Area, 20, 100)
	switch result {
	case ResidentBBSResultPoor:
		window = bbsWindow(post.Training.Area, 20, 10)
	case ResidentBBSResultFail:
		window.unsafe = true
	}
	return w.recordResidentBBSAdoption(voter, post.ID, window)
}

func TestResidentBBSOutcomeVotes(t *testing.T) {
	cases := []struct {
		board, outcome string
		want           int
	}{
		{residentBBSBoardTrain, ResidentBBSResultGood, residentBBSSupport},
		{residentBBSBoardTrain, ResidentBBSResultPoor, residentBBSOppose},
		{residentBBSBoardTrain, ResidentBBSResultFail, residentBBSOppose},
		{"help", ResidentBBSOutcomeHelped, residentBBSSupport},
		{"team", ResidentBBSOutcomeFormed, residentBBSSupport},
		{"team", ResidentBBSOutcomeNoShow, residentBBSOppose},
		{"trade", ResidentBBSOutcomeDeal, residentBBSSupport},
		{"trade", ResidentBBSOutcomeRenege, residentBBSOppose},
		{"chat", ResidentBBSOutcomeDeal, 0},
		{"help", ResidentBBSOutcomeNoShow, 0},
	}
	for _, c := range cases {
		if got := residentBBSOutcomeVote(c.board, c.outcome); got != c.want {
			t.Errorf("%s/%s: got %d, want %d", c.board, c.outcome, got, c.want)
		}
	}
	if residentBBSScoredBoard("chat") || !residentBBSScoredBoard(residentBBSBoardTrain) {
		t.Fatal("chat never scores; the training board does")
	}
}

func TestResidentBBSPostBaseIsCappedPerDay(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		w.EnableResidentScoreV2()
		author := residents[0]
		b := author.aiActor.resident.ledger.Score
		var posts []*ResidentBBSPost
		for i := range 4 {
			posts = append(posts, bbsScoredPost(t, w, author, 7+i))
			*now = now.Add(residentBBSAuthorGap + time.Minute)
		}
		for i, post := range posts[:3] {
			if !post.Scored || post.Points != residentBBSPostBase {
				t.Fatalf("post %d should earn the base: %+v", i, post)
			}
		}
		if posts[3].Scored || posts[3].Points != 0 {
			t.Fatalf("a fourth post the same day is published but unscored: %+v", posts[3])
		}
		if b.ByKind[scorePost] != 3*residentBBSPostBase || b.balance() != residentScoreStart+3*residentBBSPostBase {
			t.Fatalf("three bases booked, got %v", b.ByKind)
		}
		// Votes on an unscored post score nothing.
		if bbsVote(w, bbsVoter(0), posts[3], ResidentBBSResultGood); posts[3].Support != 0 || posts[3].Points != 0 {
			t.Fatalf("an unscored post takes no votes: %+v", posts[3])
		}
		history := author.aiActor.history
		if text := history[len(history)-1].Text; !strings.Contains(text, "本帖不计分") {
			t.Fatalf("history should say the post is unscored: %q", text)
		}
		// The next local day earns the base again.
		*now = now.Add(24 * time.Hour)
		if post := bbsScoredPost(t, w, author, 20); !post.Scored {
			t.Fatal("a new day restores the daily base")
		}
	})
}

func TestResidentBBSVotesMoveTheAuthorWithinTheClamp(t *testing.T) {
	w, db, _ := setup(t)
	var seq int
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		w.EnableResidentScoreV2()
		author, teammate := residents[0], residents[1]
		b := author.aiActor.resident.ledger.Score
		post := bbsScoredPost(t, w, author, 7)
		seq = post.Seq
		check := func(support, oppose int, points float64) {
			t.Helper()
			if post.Support != support || post.Oppose != oppose || post.Points != points || b.ByKind[scorePost] != points {
				t.Fatalf("want support %d oppose %d points %v; post %+v, booked %v",
					support, oppose, points, post, b.ByKind[scorePost])
			}
		}
		check(0, 0, 10)
		bbsVote(w, bbsVoter(0), post, ResidentBBSResultGood)
		check(1, 0, 11)
		// One vote per resident: a later outcome replaces the earlier vote.
		bbsVote(w, bbsVoter(0), post, ResidentBBSResultFail)
		check(0, 1, 8)
		bbsVote(w, bbsVoter(1), post, ResidentBBSResultPoor)
		check(0, 2, 6)
		for i := range 5 {
			bbsVote(w, bbsVoter(10+i), post, ResidentBBSResultFail)
		}
		check(0, 7, residentBBSPostMin)
		for i := range 30 {
			bbsVote(w, bbsVoter(20+i), post, ResidentBBSResultGood)
		}
		check(30, 7, residentBBSPostMax)
		history := author.aiActor.history
		if text := history[len(history)-1].Text; !strings.Contains(text, "支持 30，反对 7，本帖 18 分") {
			t.Fatalf("history should show the post's votes and points: %q", text)
		}
		// Self-votes and teammates do not count.
		if w.voteResidentBBSPost(author, post, residentBBSOppose) {
			t.Fatal("an author cannot vote on its own post")
		}
		team := &party{}
		team.slots[0], team.slots[1] = author, teammate
		author.party, teammate.party = team, team
		if w.voteResidentBBSPost(teammate, post, residentBBSOppose) {
			t.Fatal("a teammate's vote does not count")
		}
		author.party, teammate.party = nil, nil
		// Votes stop counting six hours after the post.
		*now = now.Add(residentBBSVoteWindow)
		for i := range 10 {
			bbsVote(w, bbsVoter(60+i), post, ResidentBBSResultFail)
		}
		check(30, 7, residentBBSPostMax)
	})
	if !w.Flush(time.Minute) {
		t.Fatal("saves did not flush")
	}
	raw, _ := db.GetKV(context.Background(), residentBBSKey(1, residentBBSBoardTrain, seq))
	var stored ResidentBBSPost
	if json.Unmarshal([]byte(raw), &stored) != nil || !stored.Scored || stored.Support != 30 || stored.Oppose != 7 ||
		stored.Points != residentBBSPostMax || len(stored.Votes) != 37 {
		t.Fatalf("the score should be stored with the post, got %q", raw)
	}
}

func TestResidentBBSVotesWaitForAnAbsentAuthor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		w.EnableResidentScoreV2()
		author := residents[0]
		b := author.aiActor.resident.ledger.Score
		post := bbsScoredPost(t, w, author, 7)
		author.aiActor.entity = nil
		bbsVote(w, bbsVoter(0), post, ResidentBBSResultGood)
		bbsVote(w, bbsVoter(1), post, ResidentBBSResultGood)
		if post.Support != 2 || post.Points != 10 || b.ByKind[scorePost] != 10 {
			t.Fatalf("votes wait while the author is away: %+v", post)
		}
		author.aiActor.entity = author
		w.settleResidentBBSScore(author)
		if post.Points != 12 || b.ByKind[scorePost] != 12 || w.aiActors.bbs.pending[author.aiActor.key] {
			t.Fatalf("the author books the votes once back: %+v, booked %v", post, b.ByKind[scorePost])
		}
		// A new life does not inherit points from an earlier life's post.
		b.Since = b.Since.Add(time.Second)
		bbsVote(w, bbsVoter(2), post, ResidentBBSResultGood)
		if post.Support != 3 || post.Points != 12 {
			t.Fatalf("an earlier life's post books nothing: %+v", post)
		}
	})
}

func TestResidentBBSLoadsPostsSavedBeforeScoring(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, false)
		w.EnableResidentScoreV2()
		old := map[string]any{"v": 1, "id": 4, "seq": 0, "line": 1, "board": residentBBSBoardTrain,
			"author": residents[0].aiActor.key, "authorName": residents[0].name, "created": now.Unix(),
			"training": map[string]any{"floor": fishingOutskirts, "area": 7, "levelMin": 20, "levelMax": 20, "party": 1,
				"xpPerMinute": 100}, "adopted": 0, "succeeded": 0, "poor": 0, "failed": 0}
		raw, _ := json.Marshal(old)
		if err := db.PutKV(context.Background(), residentBBSKey(1, residentBBSBoardTrain, 0), string(raw)); err != nil {
			t.Fatal(err)
		}
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		post := w.residentBBSPost(4)
		if post == nil || post.Scored || post.Points != 0 {
			t.Fatalf("an old post loads unscored: %+v", post)
		}
		bbsVote(w, bbsVoter(0), post, ResidentBBSResultGood)
		if post.Support != 0 || residents[0].aiActor.resident.ledger.Score.ByKind[scorePost] != 0 {
			t.Fatalf("an old post never books points: %+v", post)
		}
	})
}

func TestResidentBBSVotesForAnAbsentAuthorSurviveARestart(t *testing.T) {
	w, _, _ := setup(t)
	var id int
	var author *entity
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		w.EnableResidentScoreV2()
		author = residents[0]
		post := bbsScoredPost(t, w, author, 7)
		id = post.ID
		author.aiActor.entity = nil
		bbsVote(w, bbsVoter(0), post, ResidentBBSResultGood)
		if post.Support != 1 || post.Points != 10 {
			t.Fatalf("the vote waits while the author is away: %+v", post)
		}
	})
	if !w.Flush(time.Minute) {
		t.Fatal("saves did not flush")
	}
	w.Do(func() {
		// A restart loses the in-memory marker; loading the forum finds
		// the unbooked vote again.
		w.aiActors.bbs = nil
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		p := author.aiActor
		p.entity = author
		w.settleResidentBBSScore(author)
		post, b := w.residentBBSPost(id), p.resident.ledger.Score
		if post.Points != 11 || b.ByKind[scorePost] != 11 {
			t.Fatalf("the restart catch-up books the waiting vote: %+v, booked %v", post, b.ByKind[scorePost])
		}
		w.settleResidentBBSScore(author)
		if b.ByKind[scorePost] != 11 {
			t.Fatal("a settled post books nothing more")
		}
	})
}

func TestResidentBBSPostWithoutScoreBookSaysNothingAboutTheCap(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		residents, _ := bbsResidents(t, w, 1, true)
		author := residents[0]
		if author.aiActor.resident.ledger.Score != nil {
			t.Skip("fixture starts with a v2 score book")
		}
		post := bbsScoredPost(t, w, author, 7)
		history := author.aiActor.history
		text := history[len(history)-1].Text
		if post.Scored || strings.Contains(text, "不计分") || strings.Contains(text, "行为分") {
			t.Fatalf("with score v2 off the post is unscored and the history says nothing about points: %q", text)
		}
	})
}

func TestResidentBBSConflictingVotesAfterReload(t *testing.T) {
	w, _, _ := setup(t)
	var author, peer *entity
	w.Do(func() {
		actors, _ := bbsResidents(t, w, 2, true)
		author, peer = actors[0], actors[1]
		w.EnableResidentScoreV2()
		post := bbsScoredPost(t, w, author, 7)
		post.Support = 1
		w.saveResidentBBSPost(post)
		other := *post
		other.Seq++
		other.Author = peer.aiActor.key
		w.saveResidentBBSPost(&other)
		// One valid pending vote for the same author as the first duplicate.
		valid := *post
		valid.ID++
		valid.Seq += 2
		w.saveResidentBBSPost(&valid)
	})
	if !w.Flush(time.Minute) {
		t.Fatal("flush")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		bbs := w.aiActors.bbs
		if len(bbs.posts) != 3 || !bbs.pending[author.aiActor.key] || bbs.pending[peer.aiActor.key] {
			t.Fatal("unexpected pending authors")
		}
		w.settleResidentBBSScore(author)
		if bbs.posts[0].Points != 10 || bbs.posts[1].Points != 10 || bbs.posts[2].Points != 11 || author.aiActor.resident.ledger.Score.ByKind[scorePost] != 11 {
			t.Error("only the unambiguous vote should settle")
		}
	})
}

func TestResidentBBSHiddenConflictAfterReload(t *testing.T) {
	w, db, _ := setup(t)
	var author, reader *entity
	var copy ResidentBBSPost
	w.Do(func() {
		actors, _ := bbsResidents(t, w, 2, true)
		author, reader = actors[0], actors[1]
		w.EnableResidentScoreV2()
		post := bbsScoredPost(t, w, author, 7)
		post.Support = 1
		w.saveResidentBBSPost(post)
		copy = *post
	})
	if !w.Flush(time.Minute) {
		t.Fatal("flush")
	}
	raw, err := json.Marshal(copy)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{string(raw), fmt.Sprintf(`{"line":%d,"id":%d,"training":false}`, copy.Line, copy.ID)} {
		if err := db.PutKV(context.Background(), residentBBSKey(copy.Line, copy.Board, copy.Seq+1), value); err != nil {
			t.Fatal(err)
		}
		w.Do(func() {
			if err := w.EnableResidentBBS(); err != nil {
				t.Fatal(err)
			}
			bbs := w.aiActors.bbs
			if len(bbs.posts) != 1 || bbs.pending[author.aiActor.key] || !bbs.conflictedIDs[copy.ID] {
				t.Fatal("missing raw-slot conflict")
			}
			if _, ok := w.residentBBSTrainingIntel(reader, fishingOutskirts, 7); ok || w.recordResidentBBSAdoption(reader, copy.ID, bbsWindow(7, 20, 100)) {
				t.Error("credited a conflicted post")
			}
			bbs.markPending(author.aiActor.key)
			w.settleResidentBBSScore(author)
			if bbs.posts[0].Points != 10 {
				t.Error("conflict settled")
			}
		})
	}
}

func TestResidentBBSDeferredTrainingVoteAge(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		actors, now := bbsResidents(t, w, 1, true)
		w.EnableResidentScoreV2()
		author := actors[0]
		p := bbsScoredPost(t, w, author, 7)
		bbs := w.aiActors.bbs
		p.Support = 1
		for _, mode := range []string{"future", "mixed", "wrong-board"} {
			bad := *p
			switch mode {
			case "future":
				bad.Created = now.Unix() + 1
			case "mixed":
				bad.Event = &ResidentBBSEvent{}
			case "wrong-board":
				bad.Board = "help"
			}
			bbs.posts = []*ResidentBBSPost{&bad}
			bbs.markUnsettled(*now)
			if bbs.pending[p.Author] {
				t.Errorf("%s pending", mode)
			}
			bbs.markPending(p.Author)
			w.settleResidentBBSScore(author)
			if bad.Points != 10 {
				t.Errorf("%s settled", mode)
			}
		}
		bbs.posts = []*ResidentBBSPost{p}
		*now = now.Add(residentBBSFresh + time.Minute)
		bbs.markUnsettled(*now)
		w.settleResidentBBSScore(author)
		if p.Points != 11 {
			t.Error("valid old votes lost")
		}
	})
}

func TestResidentBBSUnsettledConflictSurvivesRingWrite(t *testing.T) {
	w, db, _ := setup(t)
	var author *entity
	var now *time.Time
	var id int
	w.Do(func() {
		actors, clock := bbsResidents(t, w, 1, true)
		author, now = actors[0], clock
		w.EnableResidentScoreV2()
		p := bbsScoredPost(t, w, author, 7)
		id = p.ID
		p.Support = 1
		w.saveResidentBBSPost(p)
	})
	if !w.Flush(time.Minute) {
		t.Fatal("flush")
	}
	if err := db.PutKV(t.Context(), residentBBSKey(1, residentBBSBoardTrain, 1), fmt.Sprintf(`{"line":1,"id":%d,"training":false}`, id)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		w.Do(func() {
			if err := w.EnableResidentBBS(); err != nil {
				t.Fatal(err)
			}
			bbs := w.aiActors.bbs
			if !bbs.conflictedIDs[id] || bbs.pending[author.aiActor.key] {
				t.Fatal("conflict lost on reload")
			}
			*now = now.Add(residentBBSFresh + time.Minute)
			bbs.nextSeq[residentBBSBoardTrain] = residentBBSRing
			p := bbsTrainingPost(w, fishingOutskirts, 8, 0, 0, 20, 2)
			if p.Seq != residentBBSRing+2 {
				t.Fatal("expected first free slot", p.Seq)
			}
		})
		if !w.Flush(time.Minute) {
			t.Fatal("flush")
		}
	}
}

func TestResidentBBSCampConflictUntilStale(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		actors, _ := bbsResidents(t, w, 2, true)
		for i, a := range actors {
			post := &ResidentBBSPost{Version: 1, ID: 71, Seq: i, Line: w.aiActors.line, Board: "chat", Author: a.aiActor.key, Created: w.now().Unix(), Event: &ResidentBBSEvent{Kind: campEvent, Camp: &residentCampEvidence{Area: 478}}}
			w.saveResidentBBSPost(post)
		}
		if !w.Flush(5 * time.Second) {
			t.Fatal("flush")
		}
		for range 2 {
			if err := w.EnableResidentBBS(); err != nil {
				t.Fatal(err)
			}
			b := w.aiActors.bbs
			b.nextSeq["chat"] = residentBBSRing
			if seq, ok := w.residentBBSSlot("chat"); !ok || seq != residentBBSRing+2 || !b.conflictedIDs[71] {
				t.Fatal("conflicting camp posts exposed to ring replacement")
			}
		}
	})
}
