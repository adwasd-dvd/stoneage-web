package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
)

// The same per-battle range is accumulated for both formal and field
// samples. A change of speed cannot be undone by another matching battle.
type bbsConditions struct{ low, high, speed int }

func (c *bbsConditions) include(v bbsConditions) {
	if c.low == 0 {
		*c = v
		return
	}
	c.low = min(c.low, v.low)
	c.high = max(c.high, v.high)
	if c.speed != v.speed {
		c.speed = 0
	}
}

func (c *bbsConditions) observe(level, speed int) {
	c.include(bbsConditions{low: level, high: level, speed: speed})
}

// At the existing publication threshold, compare one mature tally against
// at most one earlier independent report. No detour, vote or score award.
func (w *World) crossCheckTraining(e *entity, t *residentBBSTally, now time.Time) {
	if t.checked || t.pace <= 0 || t.first.IsZero() || t.first.After(now) {
		return
	}
	actor := e.aiActor
	for k, c := range actor.resident.bbsCandidates {
		if k.floor == t.floor && k.area == t.area && now.Sub(c.at) < residentBBSFresh {
			return
		}
	}
	posts := w.aiActors.bbs.posts
	for i := len(posts) - 1; i >= 0; i-- {
		p := posts[i]
		x := p.Training
		if p.Board != residentBBSBoardTrain || x == nil || x.Floor != t.floor || x.Area != t.area || x.Party != t.party || x.Pace != t.pace ||
			x.BaseXPPerMinute <= 0 || t.levelMin < x.LevelMin-2 || t.levelMax > x.LevelMax+2 || p.Created >= t.first.Unix() || now.Sub(time.Unix(p.Created, 0)) >= residentBBSFresh {
			continue
		}
		if p.Author == actor.key || p.Readers[actor.key] != "" || p.CrossChecks[actor.key] != "" || len(p.CrossChecks) >= residentBBSRing {
			return
		}
		if p.CrossChecks == nil {
			p.CrossChecks = make(map[string]string)
		}
		rate := t.baseXP / t.minutes
		verdict := "close"
		if rate*2 < x.BaseXPPerMinute {
			verdict = "lower"
		} else if rate > 2*x.BaseXPPerMinute {
			verdict = "higher"
		}
		t.checked = true
		p.CrossChecks[actor.key] = verdict
		w.saveResidentBBSPost(p)
		return
	}
}

// Include only aggregate evidence about a destination already admitted by
// the native planner. A differing rate is not a failed attempt.
func (w *World) trainingCrossChecks(e *entity, q *residentTrainingQuote, route *activities.NativeRoute) {
	dest := route.Destination
	post, ok := w.residentBBSTrainingIntel(e, dest.Floor, dest.Encounter)
	if !ok || post.Board != residentBBSBoardTrain || post.Training.Pace <= 0 || post.Training.Pace != w.residentIdleSpeed(w.now()) || post.Created > w.now().Unix() {
		return
	}
	var close, lower, higher int
	for key, result := range post.CrossChecks {
		if key == e.aiActor.key || key == post.Author || post.Readers[key] != "" {
			continue
		}
		switch result {
		case "close":
			close++
		case "lower":
			lower++
		case "higher":
			higher++
		}
	}
	// A formal trial replaces a passing measurement. Readers keeps one
	// latest verdict per resident even when the detailed row rolls off.
	// Its "good" threshold has no upper bound, so do not pool it with close.
	var good, poor, unsafe int
	for key, result := range post.Readers {
		if key == "" || key == e.aiActor.key || key == post.Author {
			continue
		}
		switch result {
		case ResidentBBSResultGood:
			good++
		case ResidentBBSResultPoor:
			poor++
		case ResidentBBSResultFail:
			unsafe++
		}
	}
	if close+lower+higher+good+poor+unsafe == 0 {
		return
	}
	q.forumPost = post.ID
	summary := fmt.Sprintf("目的地同区、相近等级、同人数和节奏的基础经验参考（不含倍率）：原帖每分钟 %.1f。", post.Training.BaseXPPerMinute)
	if close+lower+higher > 0 {
		summary += fmt.Sprintf("顺路实测在原帖一半到两倍之间 %d 人，低于一半 %d 人，高于两倍 %d 人。", close, lower, higher)
	}
	if good+poor+unsafe > 0 {
		summary += fmt.Sprintf("采信实测：达到原帖一半以上 %d 人，不足一半 %d 人，遇险 %d 人。", good, poor, unsafe)
	}
	q.fact.Forum = summary + "仅供参考，不代表个人收益或路线可达。"
}

// A battle can span two opposite speed changes. Endpoint samples alone
// cannot detect that case. Also check the automatic end of the idle grace.
func (w *World) stableBBSPace(start, now time.Time, speed int) int {
	if speed <= 0 || start.IsZero() || w.residentIdleSpeed(now) != speed {
		return 0
	}
	if p := w.residentPace; p != nil && (p.forumChanged.After(start) || speed > 1 && p.resumeAt.After(start)) {
		return 0
	}
	return speed
}
