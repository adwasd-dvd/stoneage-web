package world

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Persist evidence only. Programs, author identities, purchases in progress
// and execution permissions never cross the restart boundary.
type flightLessonRecord struct {
	Spec       experienceScriptSpec
	Quote      TravelFact
	Verified   time.Time
	Rejections int
}

func (w *World) flightLessonKey() string {
	if !w.experienceLearningEnabled() || w.db == nil || w.aiActors.line <= 0 {
		return ""
	}
	return fmt.Sprintf("resident-flight-lessons:v1:%d:%t", w.aiActors.line, w.game.FishingMarket != nil)
}

// Write only after the world has stopped taking commands. The previous
// snapshot was consumed before use, so a crash or failed shutdown write
// loses optional advice without reviving an earlier withdrawn order.
func (w *World) saveFlightLessons() {
	key := w.flightLessonKey()
	if key == "" {
		return
	}
	records := make(map[string]flightLessonRecord, len(w.experienceScripts))
	for id, s := range w.experienceScripts {
		if s.quote.Source != "current-quote" || !w.now().Before(s.verified.Add(experienceScriptLifetime)) {
			continue
		}
		records[id] = flightLessonRecord{s.spec, s.quote, s.verified, min(2, s.residentFailures)}
	}
	w.enqueue(key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		data, err := json.Marshal(records)
		if err == nil {
			err = w.db.PutKV(ctx, key, string(data))
		}
		if err != nil {
			w.log.Warn("保存居民飞行经验失败", "error", err)
		}
	})
}

func (w *World) loadFlightLessons() {
	key := w.flightLessonKey()
	if key == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := w.db.GetKV(ctx, key)
	if err != nil {
		w.experienceScriptsEnabled = false
		w.log.Warn("读取居民飞行经验失败，停用本次经验学习", "error", err)
		return
	}
	if raw == "" {
		return
	}
	if err := w.db.PutKV(ctx, key, ""); err != nil {
		w.experienceScriptsEnabled = false
		w.log.Warn("无法清除上次补给经验，停用本次经验学习", "error", err)
		return
	}
	var records map[string]flightLessonRecord
	if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &records) != nil || len(records) > experienceScriptLimit {
		w.log.Warn("忽略无效的居民飞行经验")
		return
	}
	now := w.now()
	for id, r := range records {
		s := r.Spec
		if id != s.key() || r.Verified.After(now) || !now.Before(r.Verified.Add(experienceScriptLifetime)) || r.Rejections < 0 || r.Rejections > 2 {
			continue
		}
		source := w.aiActors.scripts[s.Source]
		if source == nil || source.ID != s.Source || source.Unavailable != "" || experienceSourceVersion(source) != s.SourceVersion {
			continue
		}
		line, ok := w.experienceScriptOrder(s)
		if !ok {
			continue
		}
		quote := line.travelQuote()
		if quote == nil || *quote != r.Quote {
			continue
		}
		lesson := w.flightLesson(s, line, source, r.Verified)
		lesson.residentFailures = r.Rejections
		if w.experienceScripts == nil {
			w.experienceScripts = make(map[string]*experienceScript)
		}
		w.experienceScripts[id] = lesson
	}
}
