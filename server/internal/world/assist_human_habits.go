package world

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"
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

	// Supply pattern: recovery items carried at the start, used and restocked.
	CarriedSum       int `json:"carriedSum"`
	UsedSum          int `json:"usedSum"`
	RestockedSum     int `json:"restockedSum"`
	RestockSessions  int `json:"restockSessions"`
	RanOutSessions   int `json:"ranOutSessions"`
	CarriedNoneStart int `json:"carriedNoneStart"`
}

// humanHabitSession is one observation of a human with sparring company.
type humanHabitSession struct {
	band          int
	started       time.Time
	recovery      fieldRecovery
	hunt          string
	regular       bool
	commands      map[string]int
	battles       int
	room          *battleRoom
	carried, last int
	used, added   int
	ranOut        bool
}

const humanHabitBandWidth = 10

func humanHabitBandKey(band int) string {
	return fmt.Sprintf("Lv.%d-%d", band*humanHabitBandWidth+1, (band+1)*humanHabitBandWidth)
}

func (w *World) humanHabitKey() string {
	return fmt.Sprintf("assist-learned-human-habits:v1:%d", w.aiActors.line)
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

// observeHumanHabits runs every AI tick for each human with a sparring
// resident in their party, and closes sessions whose company has left.
func (w *World) observeHumanHabits() {
	roster := w.aiActors
	partied := map[*entity]bool{}
	for _, p := range roster.sparring {
		human := p.owner
		if human == nil || human.aiActor != nil || p.entity == nil || w.players[human.id] != human ||
			human.party == nil || p.entity.party != human.party {
			continue
		}
		partied[human] = true
		s := roster.habitSessions[human]
		if s == nil {
			if roster.habitSessions == nil {
				roster.habitSessions = make(map[*entity]*humanHabitSession)
			}
			n := w.countRecoveryItems(human)
			s = &humanHabitSession{band: max(0, human.char.Level-1) / humanHabitBandWidth, started: w.now(),
				commands: map[string]int{}, carried: n, last: n}
			roster.habitSessions[human] = s
		}
	}
	for human, s := range roster.habitSessions {
		if !partied[human] {
			w.finishHumanHabitSession(human, s)
			delete(roster.habitSessions, human)
			continue
		}
		s.recovery, s.hunt, s.regular = human.assist.fieldRecovery, human.assist.hunt, human.assist.regularEncounters
		if human.fight != nil && human.fight.room != s.room {
			s.room = human.fight.room
			s.battles++
		}
		s.observeSupply(w.countRecoveryItems(human))
	}
}

// observeSupply folds the current carried recovery quantity into the
// session: drops are use, rises are restock, and reaching zero from a
// positive count is running out, also after a mid-session restock.
func (s *humanHabitSession) observeSupply(n int) {
	if n < s.last {
		s.used += s.last - n
	} else {
		s.added += n - s.last
	}
	if n == 0 && s.last > 0 {
		s.ranOut = true
	}
	s.last = n
}

// observeHumanBattleCommand records the kind of command a human chose while a
// sparring resident is watching.
func (w *World) observeHumanBattleCommand(e *entity, kind string) {
	if e.aiActor != nil || w.aiActors == nil {
		return
	}
	if s := w.aiActors.habitSessions[e]; s != nil {
		s.commands[kind]++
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
	r := s.recovery
	band.HealHPSum += r.healHP
	band.PetHPSum += r.petHP
	band.KeepMPSum += r.mp
	if r.medicine {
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
	if s.hunt == "stationary" {
		band.Stationary++
	}
	if s.regular {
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
	band.RestockedSum += s.added
	if s.added > 0 {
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
