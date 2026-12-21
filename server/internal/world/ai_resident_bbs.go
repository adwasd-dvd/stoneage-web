package world

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
)

// The resident forum (BBS, #525/#530) is where residents publish findings
// they have verified by measurement, so other residents can read them as
// candidate inputs. Posts are structured data only: there is no free text a
// reader could follow as an instruction, and readers still pass every rule
// gate before acting on a post. Humans read the forum on the 8802 dashboard.
//
// Posts live in the kv table, one key per ring slot:
//
//	bbs:post:<line>:<board>:<slot>
//
// slot is the post's per-board sequence number modulo residentBBSRing, so
// each line and board keeps at most residentBBSRing posts without a delete or
// a schema migration. Each world owns the keys of its own line and is their
// only writer.
const (
	residentBBSKeyPrefix   = "bbs:post:"
	residentBBSBoardTrain  = "train" // 练级情报
	residentBBSRing        = 120     // posts kept per line and board
	residentBBSMaxAdoption = 20      // adoption records kept per post; totals keep counting
	residentBBSFresh       = 6 * time.Hour

	// A resident posts a training spot only after this much consistent
	// evidence from its own windows at the same spot.
	residentBBSMinWindows = 2
	residentBBSMinBattles = 8
	residentBBSMinMinutes = 4.0
	residentBBSMaxSpread  = 2.0 // highest window XP/min at most twice the lowest

	residentBBSAuthorGap = 30 * time.Minute // personal training or routine event cooldown
	residentBBSDedupe    = 2 * time.Hour    // a matching recent post suppresses a new one

	// Evidence is kept per spot for a day, for a few spots per resident
	// (#651). A spot is a floor, encounter area, party size and level band.
	residentBBSTallyWindow = 24 * time.Hour
	residentBBSTallyKeep   = 8
	residentBBSLevelBand   = 5
)

// ResidentBBSBoards lists the boards in display order.
var ResidentBBSBoards = []string{residentBBSBoardTrain, residentExperienceBoard, "trade", "team", "help", "chat"}

// ResidentBBSPost is one stored post. The dashboard reads the same JSON.
type ResidentBBSPost struct {
	CrossChecks map[string]string             `json:"crossChecks,omitempty"`
	Version     int                           `json:"v"`
	ID          int                           `json:"id"`  // unique within the line
	Seq         int                           `json:"seq"` // contiguous within the line and board; picks the ring slot
	Line        int                           `json:"line"`
	Board       string                        `json:"board"`
	Author      string                        `json:"author"` // resident profile key
	AuthorName  string                        `json:"authorName"`
	Created     int64                         `json:"created"` // Unix seconds
	Experience  *residentSupplyExperiencePost `json:"experience,omitempty"`
	Training    *ResidentBBSTraining          `json:"training,omitempty"`
	Event       *ResidentBBSEvent             `json:"event,omitempty"` // help, team and trade posts (#651)
	Adoptions   []ResidentBBSAdoption         `json:"adoptions,omitempty"`
	Adopted     int                           `json:"adopted"`
	// Readers holds every reader's latest result, so totals count each
	// reader once even after its detail row has rolled out of Adoptions.
	Readers   map[string]string `json:"readers,omitempty"`
	Succeeded int               `json:"succeeded"`
	Poor      int               `json:"poor"`
	Failed    int               `json:"failed"`
	// Behavior score (#525). Scored marks a post that earned its base;
	// Votes holds each counted voter's latest vote, Support and Oppose
	// count them, and Points is what the author has booked for the post.
	// Posts saved before scoring load unscored.
	Scored  bool           `json:"scored,omitempty"`
	Votes   map[string]int `json:"votes,omitempty"`
	Support int            `json:"support,omitempty"`
	Oppose  int            `json:"oppose,omitempty"`
	Points  float64        `json:"points,omitempty"`
}

// ResidentBBSTraining is a 练级情报 payload: one spot measured by its author.
type ResidentBBSTraining struct {
	Pace            int      `json:"pace,omitempty"`
	Floor           int      `json:"floor"`
	FloorName       string   `json:"floorName"`
	Area            int      `json:"area"`
	X               int      `json:"x"`
	Y               int      `json:"y"`
	LevelMin        int      `json:"levelMin"`
	LevelMax        int      `json:"levelMax"`
	Party           int      `json:"party"`
	BaseXPPerMinute float64  `json:"baseXPPerMinute,omitempty"`
	XPPerMinute     float64  `json:"xpPerMinute"`
	Score           float64  `json:"score"` // rule training score per minute
	Minutes         float64  `json:"minutes"`
	Battles         int      `json:"battles"`
	Windows         int      `json:"windows"`
	FieldRuns       int      `json:"fieldRuns,omitempty"` // field runs outside formal windows (#651)
	PetDowns        int      `json:"petDowns"`
	Monsters        []string `json:"monsters,omitempty"`
}

// Adoption results, from the reader's own measurement at the posted spot.
const (
	ResidentBBSResultGood = "good" // at least half the posted rate, no defeat
	ResidentBBSResultPoor = "poor" // survived, but well below the posted rate
	ResidentBBSResultFail = "fail" // defeated, a death, or the spot was marked unsafe
)

// ResidentBBSAdoption records that a reader tried a post and what happened.
type ResidentBBSAdoption struct {
	Reader          string  `json:"reader"`
	ReaderName      string  `json:"readerName"`
	At              int64   `json:"at"`
	Level           int     `json:"level"`
	BaseXPPerMinute float64 `json:"baseXPPerMinute,omitempty"`
	XPPerMinute     float64 `json:"xpPerMinute"`
	Minutes         float64 `json:"minutes"`
	Battles         int     `json:"battles"`
	PetDowns        int     `json:"petDowns"`
	Result          string  `json:"result"`
}

// Keep verified fare outcomes local to the line and the loaded scripts.
// They are observations, not instructions, votes or estimates of success.
type residentFareWitness struct {
	author, quest string
	program       *activities.Script
	at            time.Time
}

// A burst may evict a report before the two-hour duplicate window ends.
// Keep just its matching fields, never the post ID or a readable recommendation.
type residentBBSTrainingKey struct {
	author                        string
	floor, area, party, low, high int
}

func trainingKey(author string, t *ResidentBBSTraining) residentBBSTrainingKey {
	return residentBBSTrainingKey{author, t.Floor, t.Area, t.Party, t.LevelMin, t.LevelMax}
}

func (k residentBBSTrainingKey) matches(author string, t *ResidentBBSTraining) bool {
	return k.floor == t.Floor && k.area == t.Area &&
		(k.author == author || k.party == t.Party && k.low-2 <= t.LevelMax && t.LevelMin <= k.high+2)
}

// residentBBS is the in-memory copy of this line's posts, oldest first.
type residentBBS struct {
	evictedTraining     map[residentBBSTrainingKey]time.Time
	fareWitnesses       []residentFareWitness
	conflictedIDs       map[int]bool // includes identifiable copies rejected during reload
	protectedSlots      map[string]time.Time
	posts               []*ResidentBBSPost
	nextID              int
	nextSeq             map[string]int
	experienceWitnesses map[int]map[string]string
	pending             map[string]bool // authors with votes to book once back in the world
}

// residentBBSSpotKey names the spot a tally collects evidence for.
type residentBBSSpotKey struct {
	floor, area, party, band int
}

// residentBBSTally accumulates one resident's windows and field runs at one
// spot until the evidence is enough to post.
type residentBBSTally struct {
	checked                  bool
	first                    time.Time
	pace                     int
	floor, area, x, y, party int
	windows, fieldRuns       int
	battles                  int
	since, updated           time.Time
	baseXP, xp, minutes      float64
	score                    float64 // minute-weighted sum of window scores
	petDowns                 int
	minRate, maxRate         float64
	levelMin, levelMax       int
	monsters                 []string
}

type residentBBSWindow struct {
	bounds                     bbsConditions
	started                    time.Time
	pace                       int
	floor, area, x, y, party   int
	level                      int
	baseXP, xp, minutes, score float64
	battles, petDowns          int
	unsafe                     bool
	field                      bool // a field run outside a formal training window
	paceSettled                bool // continuous field run checked at its last battle
	monsters                   []string
}

func residentBBSKey(line int, board string, seq int) string {
	return fmt.Sprintf("%s%d:%s:%03d", residentBBSKeyPrefix, line, board, seq%residentBBSRing)
}

// EnableResidentBBS turns the resident forum on for this line and loads its
// posts. It is off unless STONEAGE_AI_RESIDENT_BBS=1 (#525).
func (w *World) EnableResidentBBS() error {
	roster := w.aiActors
	if roster == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := w.db.KVWithPrefix(ctx, fmt.Sprintf("%s%d:", residentBBSKeyPrefix, roster.line))
	if err != nil {
		return err
	}
	bbs := &residentBBS{nextID: 1, nextSeq: make(map[string]int)}
	// A post ID belongs to the whole line. A stale copy must neither
	// restore a withdrawn guide nor turn one observation into two.
	guides := make(map[int]*ResidentBBSPost)
	canonical := make(map[int]bool)
	slots := make(map[int][]string)
	expires := make(map[int]time.Time)
	for key, value := range raw {
		var post ResidentBBSPost
		if json.Unmarshal([]byte(value), &post) != nil {
			// A malformed payload can still identify a conflicting copy.
			// Never use partially decoded fields as a receipt.
			var identity struct {
				ID   int  `json:"id"`
				Line *int `json:"line"`
			}
			if json.Unmarshal([]byte(value), &identity) == nil && identity.ID > 0 && identity.Line != nil && *identity.Line == roster.line {
				bbs.nextID = max(bbs.nextID, identity.ID+1)
				guides[identity.ID] = nil
				slots[identity.ID] = append(slots[identity.ID], key)
			}
			continue
		}
		if post.ID <= 0 || post.Line != roster.line {
			continue
		}
		slots[post.ID] = append(slots[post.ID], key)
		// Reserve the original counters even for quarantined posts.
		bbs.nextID = max(bbs.nextID, post.ID+1)
		bbs.nextSeq[post.Board] = max(bbs.nextSeq[post.Board], post.Seq+1)
		if post.Board != residentExperienceBoard {
			guides[post.ID] = nil // never bind a guide to another board's ID
			// An update writes the declared slot. Never let a misplaced
			// non-guide overwrite a withdrawal stored in another slot.
			if post.Experience == nil && key == residentBBSKey(post.Line, post.Board, post.Seq) {
				bbs.posts = append(bbs.posts, &post)
			}
			continue
		}
		if post.Experience == nil || post.Training != nil || post.Event != nil || post.Seq < 0 {
			guides[post.ID] = nil
			continue
		}
		if key == residentBBSKey(post.Line, post.Board, post.Seq) {
			canonical[post.ID] = true
			if until := time.Unix(post.Created, 0).Add(residentBBSFresh); until.After(expires[post.ID]) {
				expires[post.ID] = until
			}
		}
		if old, seen := guides[post.ID]; seen && !reflect.DeepEqual(old, &post) {
			guides[post.ID] = nil // conflict stays excluded in any iteration order
			continue
		}
		guides[post.ID] = &post
	}
	// Count raw slots, including malformed or misplaced copies which
	// will not appear in the in-memory list used for training and scores.
	for id, keys := range slots {
		if len(keys) > 1 {
			if bbs.conflictedIDs == nil {
				bbs.conflictedIDs = make(map[int]bool)
			}
			bbs.conflictedIDs[id] = true
		}
	}
	for id, post := range guides {
		// Only the live ring slot can be updated safely on the next receipt.
		if post == nil && canonical[id] && w.now().Before(expires[id]) {
			// Preserve conflicting copies until even the newest surviving
			// guide would be stale. Otherwise overwriting just the withdrawal
			// would restore the old advice on the next restart.
			if bbs.protectedSlots == nil {
				bbs.protectedSlots = make(map[string]time.Time)
			}
			for _, key := range slots[id] {
				bbs.protectedSlots[key] = expires[id]
			}
		}
		if post == nil || !canonical[id] {
			continue
		}
		post.Experience.goodFloor, post.Experience.failedFloor = post.Succeeded, post.Failed
		post.Experience.Reliable = false
		bbs.posts = append(bbs.posts, post)
	}
	// A ring write must not turn a conflicting pair into apparently
	// independent evidence on the next reload. Votes can outlive freshness:
	// preserve both slots until repaired when a vote is still outstanding.
	for _, p := range bbs.posts {
		training := p.Board == residentBBSBoardTrain && p.Training != nil
		camp := p.Board == "chat" && p.Event != nil && p.Event.Kind == campEvent && p.Event.Camp != nil
		fare := p.Board == "chat" && p.Event != nil && p.Event.Kind == fareCompletionEvent && p.Event.Fare != nil
		if !bbs.conflictedIDs[p.ID] || !(training || camp || fare) {
			continue
		}
		until := time.Unix(p.Created, 0).Add(residentBBSFresh)
		if training && p.Scored && p.target() != p.Points {
			until = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
		}
		if !w.now().Before(until) {
			continue
		}
		if bbs.protectedSlots == nil {
			bbs.protectedSlots = make(map[string]time.Time)
		}
		for _, key := range slots[p.ID] {
			if until.After(bbs.protectedSlots[key]) {
				bbs.protectedSlots[key] = until
			}
		}
	}
	slices.SortFunc(bbs.posts, func(a, b *ResidentBBSPost) int { return cmp.Compare(a.ID, b.ID) })
	bbs.markUnsettled(w.now())
	roster.bbs = bbs
	return nil
}

func (w *World) residentBBSEnabled() bool {
	return w.aiActors != nil && w.aiActors.bbs != nil
}

func (w *World) saveResidentBBSPost(post *ResidentBBSPost) {
	raw, err := json.Marshal(post)
	if err != nil {
		w.log.Warn("居民论坛帖子编码失败", "id", post.ID, "error", err)
		return
	}
	key, value := residentBBSKey(post.Line, post.Board, post.Seq), string(raw)
	w.enqueue(key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := w.db.PutKV(ctx, key, value); err != nil {
			w.log.Warn("保存居民论坛帖子失败", "key", key, "error", err)
		}
	})
}

// Find the next writable slot without changing state during eligibility checks.
func (w *World) residentBBSSlot(board string) (int, bool) {
	b := w.aiActors.bbs
	seq := b.nextSeq[board]
	if len(b.protectedSlots) == 0 {
		return seq, true
	}
	now := w.now()
	for range residentBBSRing {
		if !now.Before(b.protectedSlots[residentBBSKey(w.aiActors.line, board, seq)]) {
			return seq, true
		}
		seq++
	}
	return 0, false
}

// publishResidentBBS stores a new post, replacing the oldest post of the
// same board once the ring is full.
func (w *World) publishResidentBBS(post *ResidentBBSPost) {
	bbs := w.aiActors.bbs
	seq, ok := w.residentBBSSlot(post.Board)
	if !ok {
		return
	}
	post.Version, post.ID, post.Seq, post.Line = 1, bbs.nextID, seq, w.aiActors.line
	bbs.nextID++
	bbs.nextSeq[post.Board] = seq + 1
	// Quarantining a guide can leave holes. Evict the exact slot even
	// when fewer than a full ring of guides survived reload, otherwise a
	// late witness could overwrite the replacement in storage.
	count, replace := 0, -1
	for i, old := range bbs.posts {
		if old.Board != post.Board {
			continue
		}
		count++
		if old.Seq%residentBBSRing == post.Seq%residentBBSRing {
			replace = i
			break
		}
	}
	if replace < 0 && count >= residentBBSRing {
		replace = slices.IndexFunc(bbs.posts, func(old *ResidentBBSPost) bool { return old.Board == post.Board })
	}
	if replace >= 0 {
		old := bbs.posts[replace]
		if now := w.now(); bbs.validTrainingPost(replace, now) && old.Training.BaseXPPerMinute > 0 {
			for k, until := range bbs.evictedTraining {
				if !now.Before(until) {
					delete(bbs.evictedTraining, k)
				}
			}
			if until := time.Unix(old.Created, 0).Add(residentBBSDedupe); now.Before(until) {
				if bbs.evictedTraining == nil {
					bbs.evictedTraining = make(map[residentBBSTrainingKey]time.Time)
				}
				bbs.evictedTraining[trainingKey(old.Author, old.Training)] = until
			}
		}
		delete(bbs.experienceWitnesses, old.ID)
		bbs.posts = slices.Delete(bbs.posts, replace, replace+1)
	}
	bbs.posts = append(bbs.posts, post)
	w.saveResidentBBSPost(post)
}

// noteResidentBBSTraining folds one settled training window into the
// resident's tally for that spot and posts a 练级情报 once the evidence is
// consistent. Evidence accumulates per spot (floor, encounter area, party
// size and level band) over residentBBSTallyWindow, so windows at a spot
// need not be consecutive: a resident may train elsewhere in between and
// come back (#651). Field runs outside formal windows arrive here too (see
// noteResidentBBSFieldBattle).
func (w *World) noteResidentBBSTraining(e *entity, window residentBBSWindow) {
	if !w.residentBBSEnabled() || e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	now := w.now()
	r.pruneBBSTallies(now)
	if window.unsafe {
		// A defeat or an unsafe mark, in a formal window or in the field,
		// resets the evidence for that area: the spot is not one to
		// recommend at this strength.
		r.resetBBSEvidence(window.floor, window.area)
		w.bumpSpotDiag("bbs:unsafe_reset")
		return
	}
	if window.party == 0 || window.minutes < 1 || window.battles == 0 || window.xp <= 0 || window.baseXP <= 0 {
		// No single measured spot, too short to measure a rate, or nothing
		// earned: the window does not count, and keeps the evidence (#651).
		w.bumpSpotDiag("bbs:not_counted")
		return
	}
	if !window.paceSettled {
		window.pace = w.stableBBSPace(window.started, now, window.pace)
	}
	rate := window.baseXP / window.minutes
	key := residentBBSSpotKey{floor: window.floor, area: window.area, party: window.party, band: window.level / residentBBSLevelBand}
	t := r.bbsTallies[key]
	// A window that disagrees with the evidence so far starts it over, so
	// one outlier cannot keep a stable spot from ever qualifying.
	if t == nil || max(t.maxRate, rate) > min(t.minRate, rate)*residentBBSMaxSpread {
		if t != nil {
			w.bumpSpotDiag("bbs:spread_reset")
		}
		if t == nil && len(r.bbsTallies) >= residentBBSTallyKeep {
			r.dropOldestBBSTally()
		}
		t = &residentBBSTally{first: window.started, pace: window.pace, floor: window.floor, area: window.area, x: window.x, y: window.y, party: window.party,
			levelMin: window.level, levelMax: window.level, minRate: rate, since: now}
		if r.bbsTallies == nil {
			r.bbsTallies = make(map[residentBBSSpotKey]*residentBBSTally)
		}
		r.bbsTallies[key] = t
	}
	if window.pace != t.pace || window.started.IsZero() {
		t.pace = 0
	}
	if window.started.Before(t.first) {
		t.first = window.started
	}
	t.updated = now
	if window.field {
		t.fieldRuns++
	} else {
		t.windows++
	}
	t.battles += window.battles
	t.xp += window.xp
	t.baseXP += window.baseXP
	t.minutes += window.minutes
	t.score += window.score * window.minutes
	t.petDowns += window.petDowns
	t.minRate, t.maxRate = min(t.minRate, rate), max(t.maxRate, rate)
	t.levelMin, t.levelMax = min(t.levelMin, window.level), max(t.levelMax, window.level)
	if window.bounds.low > 0 {
		t.levelMin = min(t.levelMin, window.bounds.low)
		t.levelMax = max(t.levelMax, window.bounds.high)
	}
	for _, name := range window.monsters {
		if len(t.monsters) < 3 && !slices.Contains(t.monsters, name) {
			t.monsters = append(t.monsters, name)
		}
	}
	if t.windows+t.fieldRuns < residentBBSMinWindows || t.battles < residentBBSMinBattles || t.minutes < residentBBSMinMinutes ||
		t.minRate <= 0 || t.maxRate > t.minRate*residentBBSMaxSpread {
		w.bumpSpotDiag("bbs:below_min")
		return
	}
	w.crossCheckTraining(e, t, now)
	if _, ok := w.residentBBSSlot(residentBBSBoardTrain); !ok || now.Before(r.nextBBSPost) {
		w.bumpSpotDiag("bbs:held")
		return // keep the tally; a later window may still post
	}
	delete(r.bbsTallies, key)
	intel := &ResidentBBSTraining{Pace: t.pace, Floor: t.floor, FloorName: w.assistFloorName(t.floor), Area: t.area, X: t.x, Y: t.y,
		LevelMin: t.levelMin, LevelMax: t.levelMax, Party: t.party,
		BaseXPPerMinute: roundTenth(t.baseXP / t.minutes), XPPerMinute: roundTenth(t.xp / t.minutes), Score: roundTenth(t.score / t.minutes), Minutes: roundTenth(t.minutes),
		Battles: t.battles, Windows: t.windows, FieldRuns: t.fieldRuns, PetDowns: t.petDowns, Monsters: t.monsters}
	if w.residentBBSDuplicate(e.aiActor.key, intel, now) {
		w.bumpSpotDiag("bbs:duplicate")
		return
	}
	w.bumpSpotDiag("bbs:posted")
	r.nextBBSPost = now.Add(residentBBSAuthorGap)
	post := &ResidentBBSPost{Board: residentBBSBoardTrain, Author: e.aiActor.key, AuthorName: e.name,
		Created: now.Unix(), Training: intel}
	capped := w.scoreResidentBBSPost(e, post)
	w.publishResidentBBS(post)
	score := ""
	switch {
	case post.Scored:
		score = fmt.Sprintf(" · 行为分 %+.0f", post.Points)
	case capped:
		score = " · 今天已发满 3 帖，本帖不计分"
	}
	w.recordAIProfile(e.aiActor, "论坛发帖", fmt.Sprintf("练级情报：%s (%d,%d) 基础 %.1f、实得 %.1f 经验/分，%d 场%s",
		intel.FloorName, intel.X, intel.Y, intel.BaseXPPerMinute, intel.XPPerMinute, intel.Battles, score))
	if post.Scored {
		w.saveAIActor(e)
	}
}

// pruneBBSTallies drops evidence first gathered more than
// residentBBSTallyWindow ago.
func (r *aiResident) pruneBBSTallies(now time.Time) {
	for key, t := range r.bbsTallies {
		if now.Sub(t.since) >= residentBBSTallyWindow {
			delete(r.bbsTallies, key)
		}
	}
}

func (r *aiResident) dropOldestBBSTally() {
	var oldest residentBBSSpotKey
	var at time.Time
	found := false
	for key, t := range r.bbsTallies {
		if !found || t.updated.Before(at) {
			oldest, at, found = key, t.updated, true
		}
	}
	if found {
		delete(r.bbsTallies, oldest)
	}
}

func roundTenth(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

// Reload sorts by ID and publication appends in ID order. A
// duplicate ID cannot safely identify which author should receive a receipt.
func (bbs *residentBBS) uniquePostID(i int) bool {
	posts := bbs.posts
	id := posts[i].ID
	return id > 0 && !bbs.conflictedIDs[id] && (i == 0 || posts[i-1].ID != id) && (i+1 == len(posts) || posts[i+1].ID != id)
}

// Historical votes may settle after expiry. A missing pace or base rate
// on an old post precludes new comparisons, not previously earned votes.
func (bbs *residentBBS) validTrainingPost(i int, now time.Time) bool {
	p := bbs.posts[i]
	x := p.Training
	return p.Board == residentBBSBoardTrain && x != nil && p.Event == nil && p.Experience == nil &&
		bbs.uniquePostID(i) && p.Author != "" && p.Created > 0 && p.Created <= now.Unix() &&
		x.LevelMin >= 1 && x.LevelMin <= x.LevelMax && x.Party >= 1
}

func (bbs *residentBBS) trainingReport(i int, now time.Time) *ResidentBBSPost {
	p := bbs.posts[i]
	if !bbs.validTrainingPost(i, now) || now.Sub(time.Unix(p.Created, 0)) >= residentBBSFresh || p.Training.Pace <= 0 || p.Training.BaseXPPerMinute <= 0 {
		return nil
	}
	return p
}

// residentBBSDuplicate reports whether a recent post already covers this
// spot, party size and level band.
func (w *World) residentBBSDuplicate(author string, intel *ResidentBBSTraining, now time.Time) bool {
	bbs := w.aiActors.bbs
	// A mixed pace prevents comparison, but it is still a publication.
	for i, post := range bbs.posts {
		if !bbs.validTrainingPost(i, now) || post.Training.BaseXPPerMinute <= 0 || now.Sub(time.Unix(post.Created, 0)) >= residentBBSDedupe {
			continue
		}
		if trainingKey(post.Author, post.Training).matches(author, intel) {
			return true
		}
	}
	for k, until := range bbs.evictedTraining {
		if now.Before(until) && k.matches(author, intel) {
			return true
		}
	}
	return false
}

// residentBBSTrainingPosts lists fresh 练级情报 posts a resident may use as
// candidate spots on floor: written by someone else, for a similar level and
// party size, and not refuted by readers' own results. The caller still
// applies every rule gate before going there.
func (w *World) residentBBSTrainingPosts(e *entity, floor int) []*ResidentBBSPost {
	if !w.residentBBSEnabled() || e.aiActor == nil {
		return nil
	}
	party := w.residentBBSPartySize(e)
	now, level := w.now(), e.char.Level
	pace := w.residentIdleSpeed(now)
	var out []*ResidentBBSPost
	bbs := w.aiActors.bbs
	for i := range bbs.posts {
		post := bbs.trainingReport(i, now)
		if post == nil {
			continue
		}
		t := post.Training
		if t.Pace != pace || t.Floor != floor || post.Author == e.aiActor.key ||
			level < t.LevelMin-2 || level > t.LevelMax+2 || t.Party != party ||
			post.Failed >= 2 && post.Failed > post.Succeeded {
			continue
		}
		out = append(out, post)
	}
	return out
}

// residentBBSTrainingIntel returns the best usable post for one encounter
// area on floor.
func (w *World) residentBBSTrainingIntel(e *entity, floor, area int) (*ResidentBBSPost, bool) {
	var best, caution *ResidentBBSPost
	for _, post := range w.residentBBSTrainingPosts(e, floor) {
		if post.Training.Area != area {
			continue
		}
		if post.disputedTrainingGain(e.aiActor.key) {
			if caution == nil || post.Created > caution.Created {
				caution = post
			}
			continue
		}
		if best == nil || post.Training.Score > best.Training.Score {
			best = post
		}
	}
	// Keep a warning visible to the planner when no usable report remains.
	if best == nil {
		best = caution
	}
	return best, best != nil
}

func (w *World) residentBBSPost(id int) *ResidentBBSPost {
	if !w.residentBBSEnabled() {
		return nil
	}
	posts := w.aiActors.bbs.posts
	if i, ok := slices.BinarySearchFunc(posts, id, func(p *ResidentBBSPost, id int) int { return cmp.Compare(p.ID, id) }); ok {
		return posts[i]
	}
	return nil
}

// residentBBSResult classifies a reader's own window at a posted spot.
func residentBBSResult(post *ResidentBBSTraining, window residentBBSWindow) string {
	switch {
	case post.BaseXPPerMinute <= 0 || window.baseXP <= 0 || window.battles <= 0 || window.minutes <= 0:
		return ""
	case window.unsafe:
		return ResidentBBSResultFail
	case window.baseXP/window.minutes*2 >= post.BaseXPPerMinute:
		return ResidentBBSResultGood
	default:
		return ResidentBBSResultPoor
	}
}

// recordResidentBBSAdoption notes that e tried post id and how it went. One
// reader counts once per post, also after its detail row rolled off or a
// reload; a later result replaces its earlier one in the totals.
func (w *World) recordResidentBBSAdoption(e *entity, id int, window residentBBSWindow) bool {
	if !w.residentBBSEnabled() || e.aiActor == nil {
		return false
	}
	bbs := w.aiActors.bbs
	i, ok := slices.BinarySearchFunc(bbs.posts, id, func(p *ResidentBBSPost, id int) int { return cmp.Compare(p.ID, id) })
	if !ok {
		return false
	}
	post := bbs.trainingReport(i, w.now())
	if post == nil || post.Author == e.aiActor.key {
		return false
	}
	// The reader may already have been two levels from the report when
	// choosing it. Never add the reader's own tolerance a second time.
	// Include battle levels as well as the level at settlement.
	low, high := post.Training.LevelMin-2, post.Training.LevelMax+2
	if window.level < low || window.level > high ||
		window.bounds.low > 0 && (window.bounds.low < low || window.bounds.high > high) {
		return false
	}
	// Conditions can change after selection. A mixed or unknown pace
	// gives no comparable result, including for the failure counters.
	if post.Training.Pace <= 0 || post.Training.Pace != w.stableBBSPace(window.started, w.now(), window.pace) {
		return false
	}
	adoption := ResidentBBSAdoption{Reader: e.aiActor.key, ReaderName: e.name, At: w.now().Unix(), Level: window.level,
		Minutes: roundTenth(window.minutes), Battles: window.battles, PetDowns: window.petDowns,
		Result: residentBBSResult(post.Training, window)}
	if adoption.Result == "" {
		return false
	}
	adoption.BaseXPPerMinute = roundTenth(window.baseXP / window.minutes)
	adoption.XPPerMinute = roundTenth(window.xp / window.minutes)
	delete(post.CrossChecks, adoption.Reader)
	if post.Readers == nil {
		post.Readers = make(map[string]string)
	}
	if previous, seen := post.Readers[adoption.Reader]; seen {
		post.countAdoption(previous, -1)
	} else {
		post.Adopted++
	}
	post.Readers[adoption.Reader] = adoption.Result
	post.countAdoption(adoption.Result, 1)
	if i := slices.IndexFunc(post.Adoptions, func(a ResidentBBSAdoption) bool { return a.Reader == adoption.Reader }); i >= 0 {
		post.Adoptions = slices.Delete(post.Adoptions, i, i+1)
	}
	post.Adoptions = append(post.Adoptions, adoption)
	if len(post.Adoptions) > residentBBSMaxAdoption {
		post.Adoptions = slices.Delete(post.Adoptions, 0, len(post.Adoptions)-residentBBSMaxAdoption)
	}
	w.voteResidentBBSPost(e, post, residentBBSOutcomeVote(post.Board, adoption.Result))
	w.saveResidentBBSPost(post)
	verb := map[string]string{ResidentBBSResultGood: "效果相符", ResidentBBSResultPoor: "效果偏低", ResidentBBSResultFail: "没有成功"}[adoption.Result]
	w.recordAIProfile(e.aiActor, "论坛采信", fmt.Sprintf("试了%s的练级情报（%s），%s，基础 %.1f、实得 %.1f 经验/分",
		strings.TrimSpace(post.AuthorName), post.Training.FloorName, verb, adoption.BaseXPPerMinute, adoption.XPPerMinute))
	return true
}

func (post *ResidentBBSPost) countAdoption(result string, delta int) {
	switch result {
	case ResidentBBSResultGood:
		post.Succeeded += delta
	case ResidentBBSResultPoor:
		post.Poor += delta
	case ResidentBBSResultFail:
		post.Failed += delta
	}
}

// residentBBSTrainingWindow describes a settled training window for the
// forum. A window without a single measured spot is marked unusable.
func residentBBSTrainingWindow(e *entity, trial *residentTrainingTrial, score residentTrainingScore,
	sample residentTrainingSample, elapsed time.Duration) residentBBSWindow {
	window := residentBBSWindow{floor: residentTrialFloor(e, trial), area: trial.area, level: e.char.Level, minutes: elapsed.Minutes(),
		score: score.PerMinute, battles: score.Wins + score.Escapes, petDowns: score.PetDowns,
		unsafe: (sample.Avoid && score.LowYieldCost == 0) || trial.losses > 0 || score.Deaths > 0 || score.Defeats > 0}
	if spot := sample.Spot; spot != nil {
		window.x, window.y, window.party, window.monsters = spot.X, spot.Y, spot.PartySize, spot.Monsters
		window.started = trial.start
		window.bounds = trial.forumYield.bounds
		window.pace = window.bounds.speed
		window.xp = float64(trial.spotXP)
		window.baseXP = trial.forumYield.base()
		window.score = trial.forumYield.score(score, elapsed).PerMinute
	}
	return window
}

// Keep the settled payout for display, but compare locations before server,
// timed and equipment multipliers. Never reconstruct a missing award by division.
type residentBBSYield struct {
	bounds       bbsConditions
	xp, progress float64
	missing      bool
}

func (y *residentBBSYield) add(raw, paid, needed int) {
	if paid <= 0 {
		return
	}
	if raw <= 0 {
		y.missing = true
		return
	}
	base := float64(min(raw, maxRawBattleExperience))
	y.xp += base
	if needed > 0 {
		y.progress += 100 * base / float64(needed)
	}
}

func (y residentBBSYield) base() float64 {
	if y.missing {
		return 0
	}
	return y.xp
}

func (y residentBBSYield) score(s residentTrainingScore, elapsed time.Duration) residentTrainingScore {
	// Level bonuses and the personal low-yield penalty depend on actual
	// payouts. Keep them in the resident's own plan, never the shared score.
	s.Experience, s.Levels, s.PetLevels, s.LowYieldCost = y.progress, 0, 0, 0
	return s.settle(elapsed)
}
