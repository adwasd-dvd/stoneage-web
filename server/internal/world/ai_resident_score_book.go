package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Behavior score v2 (#552, approved for #531). Every resident life starts at
// 500 points. The book records points earned and lost under the v2 table;
// the balance is start + points - spent. The old components (training, help,
// trade merit, milestones) still accumulate as internal signals, but ranking,
// elimination and spending use the balance.

const (
	residentScoreVersion   = 2
	residentScoreStart     = 500.0
	residentStallAfter     = 2 * time.Hour
	residentStallPerHour   = 5.0
	residentStallDayCap    = 110.0
	residentPeerDailyCount = 3  // anti-farming rule 1
	residentKindFullCount  = 10 // anti-farming rule 2: full points
	residentKindHalfCount  = 30 // anti-farming rule 2: half points up to here
	residentFlipWindow     = 24 * time.Hour
	residentRenegePenalty  = -30.0
	residentDeathWindow    = time.Hour
	residentCompanionBlock = 30 * time.Minute
	residentExploreWarmup  = 24 * time.Hour // no server-first bonus while the known-map set fills
	residentExploreKV      = "resident-explore:v1:floors"
)

// Score kinds. Kinds in residentRepeatKinds follow anti-farming rule 2.
const (
	scoreLevel      = "升级"
	scoreRebirth    = "转生"
	scorePetRebirth = "宠物转生"
	scoreQuest      = "首次任务"
	scoreChallenge  = "首次挑战"
	scorePet        = "抓宠"
	scorePetLevel   = "宠物升级"
	scoreExplore    = "探索"
	scoreKnowledge  = "心得验证"
	scoreFreight    = "运货"
	scoreTrade      = "交易"
	scoreHelp       = "帮忙"
	scoreTeam       = "组队"
	scoreCompanion  = "陪玩"
	scoreLoan       = "借贷"
	scoreDeath      = "倒下"
	scorePetDown    = "宠物倒下"
	scoreDefeat     = "战败"
	scoreStall      = "卡住"
	scoreOverdue    = "欠款逾期"
	scoreRenege     = "交易反悔"
	scoreNoShow     = "失约"
	scorePost       = "发帖" // forum post base and votes (#525)
)

var residentRepeatKinds = map[string]bool{
	scoreFreight: true, scoreTrade: true, scoreTeam: true, scoreHelp: true, scorePet: true,
	scoreLoan: true, scoreExplore: true, scorePetLevel: true,
}

type residentLegacyScore struct {
	Earned float64   `json:"earned"`
	Spent  float64   `json:"spent"`
	Net    float64   `json:"net"`
	At     time.Time `json:"at"`
}

type residentFlip struct {
	At int64 `json:"at"`
	N  int   `json:"n"`
}

// residentScoreBook is the v2 behavior score of the current life.
type residentScoreBook struct {
	Version int     `json:"version"`
	Start   float64 `json:"start"`
	Points  float64 `json:"points"` // earned - lost
	Earned  float64 `json:"earned"`
	Lost    float64 `json:"lost"`
	// ByKind totals this life's booked points per score kind.
	ByKind map[string]float64   `json:"byKind,omitempty"`
	Since  time.Time            `json:"since"`
	Legacy *residentLegacyScore `json:"legacy,omitempty"`
	// Progress observed so far, for level, rebirth and exploration points.
	Level  int      `json:"level"`
	Trans  int      `json:"trans"`
	Peak   int      `json:"peak,omitempty"` // level before the last character rebirth
	Maps   []int    `json:"maps,omitempty"` // sorted
	Raised []string `json:"raised,omitempty"`
	// Pet levels already counted, per pet; a pet first seen counts from its
	// level then.
	PetLevels []residentPetLevel `json:"petLevels,omitempty"`
	// Stall: no points for two hours costs 5 per further hour.
	LastEarn   time.Time `json:"lastEarn"`
	StallHours int       `json:"stallHours,omitempty"`
	StallLost  float64   `json:"stallLost,omitempty"` // today
	Companion  float64   `json:"companionMinutes,omitempty"`
	Overdue    time.Time `json:"overdue,omitzero"`
	Deaths     []int64   `json:"deaths,omitempty"` // within the last hour
	// Anti-farming counters for the current local day.
	Day   string                  `json:"day,omitempty"`
	Kinds map[string]int          `json:"kinds,omitempty"`
	Peers map[string]int          `json:"peers,omitempty"`
	Flips map[string]residentFlip `json:"flips,omitempty"`
	// Hours splits the last 24 hours of booked points by clock hour, for
	// the spend decision's score trend (#608).
	Hours []residentScoreHour `json:"hours,omitempty"`
}

type residentPetLevel struct {
	Pet   string `json:"pet"`
	Level int    `json:"lv"`
}

const residentPetLevelMemory = 40

type residentScoreEvent struct {
	Kind   string
	Points float64
	Peer   string // counterparty for rule 1
	Item   string // traded thing for rule 3
}

func newResidentScoreBook(now time.Time, level, trans, floor int) *residentScoreBook {
	b := &residentScoreBook{Version: residentScoreVersion, Start: residentScoreStart, Since: now, LastEarn: now,
		Level: level, Trans: trans}
	if floor != 0 {
		b.Maps = []int{floor}
	}
	return b
}

func (b *residentScoreBook) clone() *residentScoreBook {
	if b == nil {
		return nil
	}
	c := *b
	if b.Legacy != nil {
		legacy := *b.Legacy
		c.Legacy = &legacy
	}
	c.Maps, c.Raised, c.Deaths = slices.Clone(b.Maps), slices.Clone(b.Raised), slices.Clone(b.Deaths)
	c.PetLevels = slices.Clone(b.PetLevels)
	c.Hours = slices.Clone(b.Hours)
	c.Kinds, c.Peers = cloneCounts(b.Kinds), cloneCounts(b.Peers)
	if b.ByKind != nil {
		c.ByKind = make(map[string]float64, len(b.ByKind))
		for k, v := range b.ByKind {
			c.ByKind[k] = v
		}
	}
	if b.Flips != nil {
		c.Flips = make(map[string]residentFlip, len(b.Flips))
		for k, v := range b.Flips {
			c.Flips[k] = v
		}
	}
	return &c
}

func (b *residentScoreBook) balance() float64 { return b.Start + b.Points }

func residentScoreDay(now time.Time) string {
	return now.In(residentEliminationZone).Format("2006-01-02")
}

func (b *residentScoreBook) roll(now time.Time) {
	if day := residentScoreDay(now); b.Day != day {
		b.Day, b.Kinds, b.Peers, b.StallLost = day, nil, nil, 0
	}
	for item, flip := range b.Flips {
		if now.Sub(time.Unix(flip.At, 0)) >= residentFlipWindow {
			delete(b.Flips, item)
		}
	}
}

// apply books one event under the anti-farming rules and returns the points
// actually booked.
func (b *residentScoreBook) apply(now time.Time, ev residentScoreEvent) float64 {
	b.roll(now)
	points := ev.Points
	if points > 0 && ev.Item != "" {
		// Rule 3: the same thing coming back within 24 hours earns nothing;
		// flipping it again counts as reneging.
		flip, seen := b.Flips[ev.Item]
		if b.Flips == nil {
			b.Flips = map[string]residentFlip{}
		}
		if seen {
			flip.N++
		}
		flip.At = now.Unix()
		b.Flips[ev.Item] = flip
		switch {
		case seen && flip.N >= 2:
			return b.book(now, scoreRenege, residentRenegePenalty)
		case seen:
			return 0
		}
	}
	if points > 0 && ev.Peer != "" {
		// Rule 1: only the first three interactions with one counterparty a day.
		if b.Peers == nil {
			b.Peers = map[string]int{}
		}
		b.Peers[ev.Peer]++
		if b.Peers[ev.Peer] > residentPeerDailyCount {
			return 0
		}
	}
	if points > 0 && residentRepeatKinds[ev.Kind] {
		// Rule 2: ten a day in full, the next twenty at half, then nothing.
		if b.Kinds == nil {
			b.Kinds = map[string]int{}
		}
		b.Kinds[ev.Kind]++
		switch n := b.Kinds[ev.Kind]; {
		case n > residentKindHalfCount:
			return 0
		case n > residentKindFullCount:
			points /= 2
		}
	}
	return b.book(now, ev.Kind, points)
}

func (b *residentScoreBook) book(now time.Time, kind string, points float64) float64 {
	if points != 0 {
		if b.ByKind == nil {
			b.ByKind = map[string]float64{}
		}
		b.ByKind[kind] += points
	}
	b.Points += points
	b.noteHour(now, kind, points)
	if points > 0 {
		b.Earned += points
		b.LastEarn, b.StallHours = now, 0
	} else {
		b.Lost -= points
	}
	return points
}

// residentPetLevelPoints is the v2 table for a carried pet's level-up.
func residentPetLevelPoints(level int) float64 {
	switch {
	case level < 30:
		return 1
	case level < 60:
		return 3
	}
	return 6
}

// residentPetKey identifies one pet across trades and saves: species,
// capture level, catcher and capture stats.
func residentPetKey(pet *Pet) string {
	key := fmt.Sprintf("%d/%d/%d", pet.TempNo, pet.GetLevel, pet.Owner)
	if pet.Born != nil {
		key += fmt.Sprintf("/%d-%d-%d-%d", pet.Born[0], pet.Born[1], pet.Born[2], pet.Born[3])
	}
	return key
}

// petLevel books a carried pet's new levels once per pet.
func (b *residentScoreBook) petLevel(now time.Time, pet *Pet) float64 {
	key := residentPetKey(pet)
	i := slices.IndexFunc(b.PetLevels, func(l residentPetLevel) bool { return l.Pet == key })
	if i < 0 {
		b.PetLevels = append(b.PetLevels, residentPetLevel{key, pet.Level})
		if extra := len(b.PetLevels) - residentPetLevelMemory; extra > 0 {
			b.PetLevels = slices.Delete(b.PetLevels, 0, extra)
		}
		return 0
	}
	counted := &b.PetLevels[i]
	if pet.Level <= counted.Level {
		if pet.Level < counted.Level && pet.Trans > 0 {
			counted.Level = pet.Level // a pet rebirth starts its levels again
		}
		return 0
	}
	total := 0.0
	for l := counted.Level + 1; l <= pet.Level; l++ {
		total += b.apply(now, residentScoreEvent{Kind: scorePetLevel, Points: residentPetLevelPoints(l)})
	}
	counted.Level = pet.Level
	return total
}

func residentLevelPoints(level int) float64 {
	switch {
	case level < 30:
		return 5
	case level < 60:
		return 20
	}
	return 40
}

// deathPoints charges -5 per fall, -10 from the fourth fall within an hour.
func (b *residentScoreBook) deathPoints(now time.Time) float64 {
	recent := b.Deaths[:0]
	for _, at := range b.Deaths {
		if now.Sub(time.Unix(at, 0)) < residentDeathWindow {
			recent = append(recent, at)
		}
	}
	b.Deaths = append(recent, now.Unix())
	if len(b.Deaths) >= 4 {
		return -10
	}
	return -5
}

// stall charges 5 points for every full hour after two hours without
// earning, at most 110 a day. Earning again stops it.
func (b *residentScoreBook) stall(now time.Time) float64 {
	b.roll(now)
	hours := int((now.Sub(b.LastEarn) - residentStallAfter) / time.Hour)
	if hours <= b.StallHours {
		return 0
	}
	charge := min(float64(hours-b.StallHours)*residentStallPerHour, max(0, residentStallDayCap-b.StallLost))
	b.StallHours = hours
	if charge <= 0 {
		return 0
	}
	b.StallLost += charge
	return b.book(now, scoreStall, -charge)
}

// residentMilestoneScore maps an old milestone key to its v2 points.
func residentMilestoneScore(key string, points int) (string, float64) {
	switch prefix, _, _ := strings.Cut(key, ":"); prefix {
	case "quest":
		return scoreQuest, 30
	case "challenge":
		return scoreChallenge, 30
	case "pet-rebirth":
		return scorePetRebirth, 50
	case "pet-acquired":
		return scorePet, 5
	case "knowledge":
		if points >= 8 { // the author's knowledge was verified by someone else
			return scoreKnowledge, 10
		}
	}
	return "", 0
}

// ---- World integration ----

// EnableResidentScoreV2 switches loaded residents to the v2 score. Each
// resident without a v2 book archives its old totals and starts at 500.
// Call after loading the roster, before starting World.Run.
func (w *World) EnableResidentScoreV2() {
	roster := w.aiActors
	if roster == nil {
		return
	}
	roster.scoreV2 = true
	w.loadResidentExplore()
	if roster.elimination.ScoreSince.IsZero() {
		roster.elimination.ScoreSince = w.now()
		w.saveResidentElimination()
	}
	for _, p := range roster.profiles {
		if p.resident != nil {
			w.startResidentScoreBook(p)
		}
	}
}

func (w *World) startResidentScoreBook(p *aiActorProfile) {
	r, now := p.resident, w.now()
	if r.ledger.Score != nil {
		return
	}
	legacy := &residentLegacyScore{Earned: r.earnedPoints(), Spent: r.ledger.Spent, At: now}
	legacy.Net = legacy.Earned - legacy.Spent
	r.ledger.Score = newResidentScoreBook(now, p.char.Level, p.char.Trans, p.char.Floor)
	r.ledger.Score.Legacy = legacy
	r.ledger.Spent, r.ledger.ItemSpent, r.ledger.Marks, r.ledger.NegativeSince = 0, 0, nil, time.Time{}
	if legacy.Earned != 0 || legacy.Spent != 0 {
		w.recordAIProfile(p, "行为分重置", fmt.Sprintf("行为分改用新规则：旧分 %.1f（已兑换 %.1f）存档，本生涯从 %.0f 分重新开始",
			legacy.Net, legacy.Spent, residentScoreStart))
	}
	if e := p.entity; e != nil {
		w.saveAIActor(e)
	}
}

// scoreResident books one event for a live resident.
func (w *World) scoreResident(e *entity, ev residentScoreEvent) float64 {
	if e == nil || e.aiActor == nil || e.aiActor.resident == nil {
		return 0
	}
	b := e.aiActor.resident.ledger.Score
	if b == nil {
		return 0
	}
	return b.apply(w.now(), ev)
}

// scoreSnapshot books an event on a transactional save. The caller installs
// the book after the commit with installScoreBook.
func (s *aiActorSave) scoreSnapshot(now time.Time, ev residentScoreEvent) float64 {
	if s.BehaviorLedger == nil || s.BehaviorLedger.Score == nil {
		return 0
	}
	return s.BehaviorLedger.Score.apply(now, ev)
}

func (r *aiResident) installScoreBook(s aiActorSave) {
	if r != nil && s.BehaviorLedger != nil && s.BehaviorLedger.Score != nil {
		r.ledger.Score = s.BehaviorLedger.Score.clone()
	}
}

func residentHumanPeer(e *entity) string {
	if e == nil {
		return ""
	}
	if e.aiActor != nil {
		return e.aiActor.key
	}
	return fmt.Sprintf("human:%d", e.char.ID)
}

// settleResidentScore books progress observed since the last step: levels,
// character rebirths, new maps, raised pets, companion time, overdue debt
// and stalls.
func (w *World) settleResidentScore(e *entity) {
	p := e.aiActor
	r := p.resident
	b := r.ledger.Score
	if b == nil {
		return
	}
	now := w.now()
	changed := false
	note := func(kind string, points float64, text string) {
		if points != 0 {
			changed = true
			w.recordAIProfile(p, kind, fmt.Sprintf("%s · 行为分 %+.0f", text, points))
		}
	}
	if c := e.char; c.Trans > b.Trans {
		b.Peak = max(b.Level, b.Peak)
		for range c.Trans - b.Trans {
			b.apply(now, residentScoreEvent{Kind: scoreRebirth, Points: 100})
		}
		note(scoreRebirth, 100*float64(c.Trans-b.Trans), fmt.Sprintf("人物第 %d 次转生", c.Trans))
		b.Trans, b.Level = c.Trans, 1 // a rebirth restarts at level 1
	}
	if level := e.char.Level; level > b.Level {
		total := 0.0
		for l := b.Level + 1; l <= level; l++ {
			points := residentLevelPoints(l)
			if b.Trans > 0 && l <= b.Peak {
				points = 2
			}
			total += b.apply(now, residentScoreEvent{Kind: scoreLevel, Points: points})
		}
		if total != 0 {
			changed = true // level-ups are frequent; the history already records them
		}
		b.Level = level
	} else if level < b.Level {
		b.Level = level
	}
	if floor := e.floor; floor != 0 {
		if i, found := slices.BinarySearch(b.Maps, floor); !found {
			b.Maps = slices.Insert(b.Maps, i, floor)
			points, text := 5.0, "第一次来到这张地图"
			if q := w.aiActors.exchangeQuota; q != nil && q.firstFloor(floor, now) {
				points, text = 30, "全服居民中第一个来到这张地图"
				w.saveResidentExplore()
			}
			note(scoreExplore, b.apply(now, residentScoreEvent{Kind: scoreExplore, Points: points}), text)
		}
	}
	for _, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.Guard {
			continue
		}
		if b.petLevel(now, pet) != 0 {
			changed = true
		}
		if pet.Level < 20 || pet.EventPet || !w.residentRaisedFromLevelOne(pet) {
			continue
		}
		key := fmt.Sprintf("%d/%v", pet.TempNo, pet.Born)
		if !slices.Contains(b.Raised, key) {
			b.Raised = append(b.Raised, key)
			note(scorePet, b.apply(now, residentScoreEvent{Kind: scorePet, Points: 5}), "把「"+pet.displayName()+"」从 Lv.1 养到 Lv.20")
		}
	}
	if p.owner != nil {
		// Playing alongside a human is never a stall.
		if !b.LastEarn.IsZero() {
			b.Companion += now.Sub(b.LastEarn).Minutes()
		}
		b.LastEarn, b.StallHours = now, 0
		for b.Companion >= residentCompanionBlock.Minutes() {
			b.Companion -= residentCompanionBlock.Minutes()
			note(scoreCompanion, b.apply(now, residentScoreEvent{Kind: scoreCompanion, Points: 20}), "陪真人玩满 30 分钟")
		}
	} else {
		b.Companion = 0
	}
	if debt := r.credit; debt.Principal > 0 && debt.Lender != p.key && !debt.Due.IsZero() && now.After(debt.Due) &&
		(b.Overdue.Before(debt.Due) || now.Sub(b.Overdue) >= 24*time.Hour) {
		b.Overdue = now
		note(scoreOverdue, b.apply(now, residentScoreEvent{Kind: scoreOverdue, Points: -20}), fmt.Sprintf("借款 %d 石币已逾期", debt.Principal))
	}
	if p.owner == nil {
		if lost := b.stall(now); lost != 0 {
			note(scoreStall, lost, fmt.Sprintf("已经 %d 小时没有加分", b.StallHours+2))
		}
	}
	if changed {
		w.saveAIActor(e)
	}
}

// firstFloor remembers which maps residents have reached, shared by every
// line like the exchange quota. A map counts as a server first only after
// the known-map set had a day to fill.
func (q *ResidentExchangeQuota) firstFloor(floor int, now time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.Floors == nil {
		q.Floors = map[int]bool{}
	}
	if q.Floors[floor] {
		return false
	}
	q.Floors[floor] = true
	if q.ExploreSince.IsZero() {
		q.ExploreSince = now
	}
	return now.Sub(q.ExploreSince) >= residentExploreWarmup
}

func (w *World) loadResidentExplore() {
	roster := w.aiActors
	if roster.exchangeQuota == nil {
		roster.exchangeQuota = NewResidentExchangeQuota()
	}
	q := roster.exchangeQuota
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := w.db.GetKV(ctx, residentExploreKV)
	var saved struct {
		Since  time.Time `json:"since"`
		Floors []int     `json:"floors"`
	}
	if err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &saved)
	}
	q.mu.Lock()
	if q.Floors == nil {
		q.Floors = map[int]bool{}
	}
	for _, f := range saved.Floors {
		q.Floors[f] = true
	}
	if q.ExploreSince.IsZero() {
		q.ExploreSince = saved.Since
	}
	if q.ExploreSince.IsZero() {
		q.ExploreSince = w.now()
	}
	q.mu.Unlock()
}

// saveResidentExplore snapshots the shared map set at commit time, like the
// exchange quota, so a stale snapshot from another line never drops a map.
func (w *World) saveResidentExplore() {
	q := w.aiActors.exchangeQuota
	w.enqueue(residentExploreKV, func() {
		q.saveMu.Lock()
		defer q.saveMu.Unlock()
		q.mu.Lock()
		floors := make([]int, 0, len(q.Floors))
		for f := range q.Floors {
			floors = append(floors, f)
		}
		since := q.ExploreSince
		q.mu.Unlock()
		slices.Sort(floors)
		raw, _ := json.Marshal(struct {
			Since  time.Time `json:"since"`
			Floors []int     `json:"floors"`
		}{since, floors})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.db.PutKV(ctx, residentExploreKV, string(raw)); err != nil {
			w.log.Warn("保存居民探索地图失败", "error", err)
		}
	})
}
