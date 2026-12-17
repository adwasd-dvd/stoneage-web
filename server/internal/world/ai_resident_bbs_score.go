package world

import (
	"fmt"
	"strings"
	"time"
)

// Forum post scoring (#525, owner decision 12-11). A scored post books a
// base of 10 behavior points for its author. Readers' outcomes then vote on
// it: +1 per support, -2 per oppose, and the post's total stays within
// 2..18 (base ±80%). The author's book moves by the difference whenever a
// vote changes the post's total, so a post never nets outside the clamp.
//
// Anti-farming: one vote per resident per post (a later outcome replaces
// that resident's earlier vote), no self-votes, no votes between members of
// the same party, votes count only within 6 hours of the post, and at most
// 3 posts per resident and day earn the base. A post past that cap is still
// published but scores nothing. Duplicate posts never publish (see
// residentBBSDuplicate).
const (
	residentBBSPostBase     = 10.0
	residentBBSPostMin      = 2.0
	residentBBSPostMax      = 18.0
	residentBBSSupportValue = 1.0
	residentBBSOpposeValue  = -2.0
	residentBBSVoteWindow   = 6 * time.Hour
	residentBBSPostDaily    = 3

	residentBBSSupport = 1
	residentBBSOppose  = -1
)

// Board outcomes that vote on a post. Only the training board posts today;
// help, team and trade call voteResidentBBSPost with their outcome once
// residents post there. chat never scores.
const (
	ResidentBBSOutcomeHelped = "helped" // help: the helper succeeded
	ResidentBBSOutcomeFormed = "formed" // team: the party formed
	ResidentBBSOutcomeNoShow = "noshow" // team: the other side did not come
	ResidentBBSOutcomeDeal   = "deal"   // trade: the deal closed
	ResidentBBSOutcomeRenege = "renege" // trade: the other side reneged
)

// residentBBSOutcomeVote maps a board outcome to a vote: support, oppose,
// or 0 for anything that does not score.
func residentBBSOutcomeVote(board, outcome string) int {
	switch board + ":" + outcome {
	case residentBBSBoardTrain + ":" + ResidentBBSResultGood,
		"help:" + ResidentBBSOutcomeHelped,
		"team:" + ResidentBBSOutcomeFormed,
		"trade:" + ResidentBBSOutcomeDeal:
		return residentBBSSupport
	case residentBBSBoardTrain + ":" + ResidentBBSResultPoor,
		residentBBSBoardTrain + ":" + ResidentBBSResultFail,
		"team:" + ResidentBBSOutcomeNoShow,
		"trade:" + ResidentBBSOutcomeRenege:
		return residentBBSOppose
	}
	return 0
}

func residentBBSScoredBoard(board string) bool {
	switch board {
	case residentBBSBoardTrain, "help", "team", "trade":
		return true
	}
	return false
}

// target is the post's clamped total under its current votes.
func (post *ResidentBBSPost) target() float64 {
	if !post.Scored {
		return 0
	}
	total := residentBBSPostBase + float64(post.Support)*residentBBSSupportValue + float64(post.Oppose)*residentBBSOpposeValue
	return min(residentBBSPostMax, max(residentBBSPostMin, total))
}

func (post *ResidentBBSPost) scoreText() string {
	what := post.Board
	if t := post.Training; t != nil {
		what = "练级情报（" + strings.TrimSpace(t.FloorName) + "）"
	}
	return fmt.Sprintf("%s：支持 %d，反对 %d，本帖 %.0f 分", what, post.Support, post.Oppose, post.Points)
}

// scoreResidentBBSPost books a new post's base points for its author, if
// the board scores and the author has not used its three posts today. Call
// before publishing so the stored post carries the result. It reports
// whether the daily cap kept the post from scoring.
func (w *World) scoreResidentBBSPost(e *entity, post *ResidentBBSPost) (capped bool) {
	if !residentBBSScoredBoard(post.Board) || e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	b := e.aiActor.resident.ledger.Score
	if b == nil {
		return false // behavior score v2 is off
	}
	now := w.now()
	b.roll(now)
	if b.Kinds[scorePost] >= residentBBSPostDaily {
		return true
	}
	if b.Kinds == nil {
		b.Kinds = map[string]int{}
	}
	b.Kinds[scorePost]++
	post.Scored = true
	post.Points = b.book(now, scorePost, residentBBSPostBase)
	return false
}

func (w *World) residentBBSProfile(key string) *aiActorProfile {
	for _, p := range w.aiActors.profiles {
		if p.key == key {
			return p
		}
	}
	return nil
}

// voteResidentBBSPost records voter's vote (residentBBSSupport or
// residentBBSOppose) on post and books the change in the post's total to
// its author. It reports whether the vote counted.
func (w *World) voteResidentBBSPost(voter *entity, post *ResidentBBSPost, vote int) bool {
	if post == nil || !post.Scored || voter == nil || voter.aiActor == nil || vote == 0 ||
		voter.aiActor.key == post.Author || w.now().Sub(time.Unix(post.Created, 0)) >= residentBBSVoteWindow {
		return false
	}
	author := w.residentBBSProfile(post.Author)
	if author != nil && author.entity != nil && voter.party != nil && voter.party == author.entity.party {
		return false // teammates do not vote on each other's posts
	}
	previous := post.Votes[voter.aiActor.key]
	if previous == vote {
		return true
	}
	if post.Votes == nil {
		post.Votes = map[string]int{}
	}
	post.countVote(previous, -1)
	post.Votes[voter.aiActor.key] = vote
	post.countVote(vote, 1)
	w.settleResidentBBSPostScore(author, post)
	return true
}

func (post *ResidentBBSPost) countVote(vote, delta int) {
	switch vote {
	case residentBBSSupport:
		post.Support += delta
	case residentBBSOppose:
		post.Oppose += delta
	}
}

// settleResidentBBSPostScore moves the author's book to the post's current
// total. An author away from the world settles when it is back
// (settleResidentBBSScore); a post from an earlier life never books into
// the current one.
func (w *World) settleResidentBBSPostScore(author *aiActorProfile, post *ResidentBBSPost) {
	delta := post.target() - post.Points
	if delta == 0 || author == nil || author.resident == nil {
		return
	}
	b := author.resident.ledger.Score
	if b == nil || b.Since.Unix() > post.Created {
		return
	}
	if author.entity == nil {
		w.aiActors.bbs.markPending(author.key)
		return
	}
	post.Points += b.book(w.now(), scorePost, delta)
	w.recordAIProfile(author, "论坛得分", fmt.Sprintf("%s · 行为分 %+.0f", post.scoreText(), delta))
	w.saveAIActor(author.entity)
}

func (bbs *residentBBS) markPending(author string) {
	if bbs.pending == nil {
		bbs.pending = map[string]bool{}
	}
	bbs.pending[author] = true
}

func (bbs *residentBBS) unsettled(i int, now time.Time) bool {
	p := bbs.posts[i]
	if !p.Scored || p.target() == p.Points {
		return false
	}
	if p.Board == residentBBSBoardTrain || p.Training != nil {
		return bbs.validTrainingPost(i, now)
	}
	return bbs.uniquePostID(i)
}

// markUnsettledResidentBBS marks every author with a scored post whose
// booked points lag its votes, so a restart that happened while votes
// waited still books them (settleResidentBBSScore).
func (bbs *residentBBS) markUnsettled(now time.Time) {
	for i, post := range bbs.posts {
		if bbs.unsettled(i, now) {
			bbs.markPending(post.Author)
		}
	}
}

// settleResidentBBSScore books votes that arrived while e was away or
// before a restart. A post from an earlier life stays unbooked.
func (w *World) settleResidentBBSScore(e *entity) {
	if !w.residentBBSEnabled() || e.aiActor == nil || !w.aiActors.bbs.pending[e.aiActor.key] {
		return
	}
	delete(w.aiActors.bbs.pending, e.aiActor.key)
	bbs := w.aiActors.bbs
	now := w.now()
	for i, post := range bbs.posts {
		if post.Author == e.aiActor.key && bbs.unsettled(i, now) {
			w.settleResidentBBSPostScore(e.aiActor, post)
			w.saveResidentBBSPost(post)
		}
	}
}
