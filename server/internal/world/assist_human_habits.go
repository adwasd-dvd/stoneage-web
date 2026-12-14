package world

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"sa/server/internal/data"
)

// Sparring residents learn how humans play while partied with them (#495).
// Routes already go through the shared assist route book; this book keeps
// the rest as aggregate samples per 10-level band: the human's assist battle
// and recovery settings, the battle commands they choose, and how they carry,
// use and restock recovery items. Only counts and sums are kept, never names.

// humanHabitBand aggregates finished observation sessions for one level band.
type humanHabitBand struct {
	Sessions int     `json:"sessions"`
	Minutes  float64 `json:"minutes"`
	Battles  int     `json:"battles"`

	// Assist settings at the end of each session (fieldRecovery).
	HealHPSum    int `json:"healHPSum"`
	PetHPSum     int `json:"petHPSum"`
	KeepMPSum    int `json:"keepMPSum"`
	MedicineOn   int `json:"medicineOn"`
	SpiritsOn    int `json:"spiritsOn"`
	PauseSamples int `json:"pauseSamples"`
	PauseHPSum   int `json:"pauseHPSum"`
	ResumeHPSum  int `json:"resumeHPSum"`
	Stationary   int `json:"stationary"`
	Regular      int `json:"regular"`

	// Battle commands the human chose, by native command kind.
	Commands map[string]int `json:"commands,omitempty"`

	// Supply pattern: recovery items carried at the start, used up and
	// bought at shops (events, not bag differences).
	CarriedSum       int `json:"carriedSum"`
	UsedSum          int `json:"usedSum"`
	BoughtSum        int `json:"boughtSum"`
	RestockSessions  int `json:"restockSessions"` // sessions with a shop purchase
	RanOutSessions   int `json:"ranOutSessions"`
	CarriedNoneStart int `json:"carriedNoneStart"`
}

// humanHabitSession is one observation of a human with sparring company.
// Everything in it is recorded when it happens: battles when the human's
// battle starts, commands when issued, supplies when used or bought, each
// checked against the party at that moment.
type humanHabitSession struct {
	band    int
	started time.Time
	// Battles the human started with company; commands count only in one.
	battles  int
	room     *battleRoom
	commands map[string]int
	// Recovery items: carried at the start (quantity), used up (field or
	// battle), bought from shops. Selling, dropping, trading and loot change
	// the bag but are neither use nor restock.
	carried, used, bought int
	ranOut                bool
}

const humanHabitBandWidth = 10

func humanHabitBandKey(band int) string {
	return fmt.Sprintf("Lv.%d-%d", band*humanHabitBandWidth+1, (band+1)*humanHabitBandWidth)
}

func (w *World) humanHabitKey() string {
	return fmt.Sprintf("assist-learned-human-habits:v2:%d", w.aiActors.line)
}

// humanHabitBook returns the line's saved book, loading it once. When the
// store cannot be read it returns false and keeps nothing cached, so a later
// call retries instead of an empty book overwriting the saved samples.
func (w *World) humanHabitBook() (map[string]*humanHabitBand, bool) {
	roster := w.aiActors
	if roster.humanHabits != nil {
		return roster.humanHabits, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := w.db.GetKV(ctx, w.humanHabitKey())
	if err != nil {
		w.log.Warn("读取真人玩法样本失败", "error", err)
		return nil, false
	}
	book := make(map[string]*humanHabitBand)
	if raw != "" {
		var saved map[string]*humanHabitBand
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			w.log.Warn("真人玩法样本无法解析，重新累计", "error", err)
		}
		for key, band := range saved {
			if band != nil {
				book[key] = band
			}
		}
	}
	roster.humanHabits = book
	return book, true
}

// countRecoveryItems counts carried battle recovery items by quantity, so a
// stack of five potions is five, not one slot.
func (w *World) countRecoveryItems(e *entity) int {
	n := 0
	for i := range e.inv {
		if e.inv[i] != nil && isBattleRecovery(w.itemDef(e.inv[i])) {
			n += e.inv[i].count()
		}
	}
	return n
}

// hasSparringCompany reports whether a sparring resident created for this
// human is in their party right now.
func (w *World) hasSparringCompany(human *entity) bool {
	if human == nil || human.aiActor != nil || w.players[human.id] != human || human.party == nil {
		return false
	}
	for _, p := range w.aiActors.sparring {
		if p.owner == human && p.entity != nil && p.entity.party == human.party {
			return true
		}
	}
	return false
}

// humanHabitSessionNow is the human's observation session at this moment:
// started when sparring company is in the party, closed as soon as any
// event or tick finds it gone, so nothing after the company left counts.
func (w *World) humanHabitSessionNow(human *entity) *humanHabitSession {
	return w.humanHabitSessionAfter(human, 0)
}

// humanHabitSessionAfter is humanHabitSessionNow for an event that already
// changed the bag by changed recovery items (bought +n, used −n). A session
// the event opens counts what was carried before it.
func (w *World) humanHabitSessionAfter(human *entity, changed int) *humanHabitSession {
	roster := w.aiActors
	if roster == nil || human == nil || human.aiActor != nil {
		return nil
	}
	s := roster.habitSessions[human]
	if !w.hasSparringCompany(human) {
		if s != nil {
			w.finishHumanHabitSession(human, s)
			delete(roster.habitSessions, human)
		}
		return nil
	}
	if s == nil {
		if roster.habitSessions == nil {
			roster.habitSessions = make(map[*entity]*humanHabitSession)
		}
		s = &humanHabitSession{band: max(0, human.char.Level-1) / humanHabitBandWidth, started: w.now(),
			commands: map[string]int{}, carried: max(0, w.countRecoveryItems(human)-changed)}
		roster.habitSessions[human] = s
	}
	return s
}

// observeHumanHabits runs every AI tick: it starts sessions for humans who
// gained sparring company and closes those whose company has left. It only
// opens and closes sessions; what happens in them is recorded by event.
func (w *World) observeHumanHabits() {
	roster := w.aiActors
	for _, p := range roster.sparring {
		if p.owner != nil {
			w.humanHabitSessionNow(p.owner)
		}
	}
	for human := range roster.habitSessions {
		w.humanHabitSessionNow(human)
	}
}

// observeHumanBattleStart counts a battle the human starts or joins while
// sparring company is in their party.
func (w *World) observeHumanBattleStart(e *entity) {
	if e == nil || e.fight == nil || e.aiActor != nil {
		return
	}
	if s := w.humanHabitSessionNow(e); s != nil && s.room != e.fight.room {
		s.room = e.fight.room
		s.battles++
	}
}

// observeHumanBattleCommand records the kind of command a human chose, in a
// battle counted for the session, with sparring company in the party now.
func (w *World) observeHumanBattleCommand(e *entity, kind string) {
	if e == nil || e.fight == nil || e.aiActor != nil {
		return
	}
	if s := w.humanHabitSessionNow(e); s != nil && s.room == e.fight.room {
		s.commands[kind]++
	}
}

// observeHumanSupplyUsed records recovery items a human used up, after they
// left the bag.
func (w *World) observeHumanSupplyUsed(e *entity, def *data.ItemDef, count int) {
	if e == nil || e.aiActor != nil || count <= 0 || !isBattleRecovery(def) {
		return
	}
	if s := w.humanHabitSessionAfter(e, -count); s != nil {
		s.used += count
		if w.countRecoveryItems(e) == 0 {
			s.ranOut = true
		}
	}
}

// observeHumanSupplyBought records recovery items a human bought at a shop.
func (w *World) observeHumanSupplyBought(e *entity, def *data.ItemDef, count int) {
	if e == nil || e.aiActor != nil || count <= 0 || !isBattleRecovery(def) {
		return
	}
	if s := w.humanHabitSessionAfter(e, count); s != nil {
		s.bought += count
	}
}

func (w *World) finishHumanHabitSession(human *entity, s *humanHabitSession) {
	book, ok := w.humanHabitBook()
	if !ok {
		return // the saved book is unreadable; drop this sample rather than overwrite it
	}
	key := humanHabitBandKey(s.band)
	band := book[key]
	if band == nil {
		band = &humanHabitBand{}
		book[key] = band
	}
	band.Sessions++
	band.Minutes += w.now().Sub(s.started).Minutes()
	band.Battles += s.battles
	// The human's assist settings as they stand when the session closes.
	r, hunt, regular := human.assist.fieldRecovery, human.assist.hunt, human.assist.regularEncounters
	band.HealHPSum += r.healHP
	band.PetHPSum += r.petHP
	band.KeepMPSum += r.mp
	// A capped policy is not evidence for unrestricted medicine use.
	if r.medicine && !r.limitMedicineHP {
		band.MedicineOn++
	}
	if r.spirits {
		band.SpiritsOn++
	}
	if r.pauseBelow > 0 {
		band.PauseSamples++
		band.PauseHPSum += r.pauseBelow
		band.ResumeHPSum += r.resumeAt
	}
	if hunt == "stationary" {
		band.Stationary++
	}
	if regular {
		band.Regular++
	}
	if len(s.commands) > 0 && band.Commands == nil {
		band.Commands = map[string]int{}
	}
	for kind, n := range s.commands {
		band.Commands[kind] += n
	}
	band.CarriedSum += s.carried
	band.UsedSum += s.used
	band.BoughtSum += s.bought
	if s.bought > 0 {
		band.RestockSessions++
	}
	if s.ranOut {
		band.RanOutSessions++
	}
	if s.carried == 0 {
		band.CarriedNoneStart++
	}
	w.aiActors.summons.HabitSessions++
	snapshot := make(map[string]humanHabitBand, len(book))
	for k, v := range book {
		c := *v
		c.Commands = maps.Clone(v.Commands)
		snapshot[k] = c
	}
	key = w.humanHabitKey()
	w.enqueue(key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if raw, err := json.Marshal(snapshot); err == nil {
			if err = w.db.PutKV(ctx, key, string(raw)); err != nil {
				w.log.Warn("保存真人玩法样本失败", "error", err)
			}
		}
	})
}

// learnedHumanRecovery returns the mean recovery settings humans of this
// level band used, for residents planning their own settings. It needs at
// least three sessions.
func (w *World) learnedHumanRecovery(level int) (fieldRecovery, bool) {
	book, ok := w.humanHabitBook()
	if !ok {
		return fieldRecovery{}, false
	}
	band := book[humanHabitBandKey(max(0, level-1)/humanHabitBandWidth)]
	if band == nil || band.Sessions < 3 {
		return fieldRecovery{}, false
	}
	n := band.Sessions
	r := fieldRecovery{healHP: band.HealHPSum / n, petHP: band.PetHPSum / n, mp: band.KeepMPSum / n,
		medicine: band.MedicineOn*2 > n, spirits: band.SpiritsOn*2 > n}
	if band.PauseSamples*2 > n {
		r.pauseBelow, r.resumeAt = band.PauseHPSum/band.PauseSamples, band.ResumeHPSum/band.PauseSamples
	}
	return r, true
}
