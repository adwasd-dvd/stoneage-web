package world

import (
	"context"
	"encoding/json"
	"sa/server/internal/activities"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"strings"
	"testing"
	"time"
)

func TestExperienceFlightLessonReload(t *testing.T) {
	w, db, game := setup(t)
	player := newChar(t, db, "lesson-check", fishingVillage, 91, 90)
	player.Gold = 100000
	w.Enter(player, &fakeClient{})
	var source *activities.Script
	var actor *entity
	var spec experienceScriptSpec
	var verified time.Time
	var key string
	w.Do(func() {
		e, clock, p := ledgerResident(t, w, "on")
		lesson := publishLedgerFlightUsing(t, w, e, clock, p, "feather:5000")
		actor, source, spec, verified, key = e, p, lesson.spec, lesson.verified, w.flightLessonKey()
		w.saveFlightLessons()
	})
	if !w.Flush(time.Minute) {
		t.Fatal("save timeout")
	}
	raw, err := db.GetKV(t.Context(), key)
	if err != nil || raw == "" || strings.Contains(raw, "village_supply") || strings.Contains(raw, player.Name) || strings.Contains(raw, "useitem") {
		t.Fatal("expected only an anonymous proof")
	}
	// A fresh world before Run, matching the server startup sequence.
	fresh := New(game, db, w.log, 1)
	defer close(fresh.saves)
	fresh.now = func() time.Time { return verified.Add(time.Hour) }
	fresh.aiActors = &aiActorRoster{line: 1, workLedger: residentLedgerOn, scripts: map[string]*activities.Script{source.ID: source}}
	for _, failRead := range []bool{true, false} {
		fresh.db = failedLessonStore{db, failRead}
		fresh.EnableExperienceScripts()
		if fresh.experienceLearningEnabled() || len(fresh.experienceScripts) != 0 {
			t.Fatal("learning enabled before successful snapshot consumption")
		}
	}
	fresh.db = db
	fresh.EnableExperienceScripts()
	restored := fresh.experienceScriptByID(spec.version())
	if restored == nil || !fresh.experienceScriptUsable(restored) || !restored.verified.Equal(verified) || fresh.experienceUsage != (experienceScriptUsage{}) || len(restored.program.Code) != 1 || restored.program.Code[0][0] != "village_supply" {
		t.Fatal("did not restore a fixed order with original lifetime")
	}
	if old, err := db.GetKV(t.Context(), key); err != nil || old != "" {
		t.Fatal("stale proof could survive a failed shutdown write")
	}
	if err := db.PutKV(t.Context(), key, raw); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		w.experienceScripts = nil
		w.experienceScriptsEnabled = false
		w.EnableExperienceScripts()
		lesson := w.experienceScriptByID(spec.version())
		if lesson == nil {
			t.Fatal("missing restored lesson")
		}
		line, ok := w.experienceScriptOrder(spec)
		if !ok || !w.warpForAny(actor, spec.Floor, line.shop.x, line.shop.y+1, false) {
			t.Fatal("resident not at counter")
		}
		if w.featherHistoryFor(actor, line).PriorFeatherFlight == "" {
			t.Fatal("resident cannot retrieve restored proof")
		}
		human := w.players[int(player.ID)]
		human.inv = &inventory{}
		if !w.warpForAny(human, spec.Floor, line.shop.x, line.shop.y+1, false) {
			t.Fatal("player not at counter")
		}
		gold := human.char.Gold
		if _, reply := w.startAssistTask(human, proto.AssistTaskControl{ID: lesson.program.ID}); reply.Reason != assistReasonConfirmation || human.char.Gold != gold {
			t.Fatal("missing player confirmation")
		}
		w.noteExperienceCheckout(lesson, actor, false)
		w.noteExperienceCheckout(lesson, actor, false)
		w.saveFlightLessons()
	})
	if !w.Flush(time.Minute) {
		t.Fatal("rejection save timeout")
	}
	fresh.experienceScripts = nil
	fresh.loadFlightLessons()
	if s := fresh.experienceScriptByID(spec.version()); s == nil || fresh.experienceScriptUsable(s) || s.residentFailures != 2 {
		t.Fatal("restart cleared withdrawal")
	}
	var original map[string]flightLessonRecord
	if err := json.Unmarshal([]byte(raw), &original); err != nil {
		t.Fatal(err)
	}
	check := func(label, fixture string) {
		if err := db.PutKV(t.Context(), key, fixture); err != nil {
			t.Fatal(err)
		}
		t.Helper()
		fresh.experienceScripts = nil
		fresh.loadFlightLessons()
		if len(fresh.experienceScripts) != 0 {
			t.Fatalf("%s restored invalid proof", label)
		}
	}
	fresh.aiActors.line = 2
	check("different line", raw)
	fresh.aiActors.line = 1
	fresh.experienceScriptsEnabled = false
	check("disabled", raw)
	fresh.experienceScriptsEnabled = true
	fresh.now = func() time.Time { return verified.Add(experienceScriptLifetime) }
	check("expired", raw)
	fresh.now = func() time.Time { return verified.Add(time.Hour) }
	changed := *source
	changed.Code = [][]string{{"end"}}
	fresh.aiActors.scripts[source.ID] = &changed
	check("source changed", raw)
	changed = *source
	changed.SourceLines = []int{123, 125}
	check("source line mapping changed", raw)
	fresh.aiActors.scripts[source.ID] = source
	for label, mutate := range map[string]func(*flightLessonRecord){
		"new price":       func(r *flightLessonRecord) { r.Spec.Price++; r.Quote.UnitGold++ },
		"different shop":  func(r *flightLessonRecord) { r.Spec.X++; r.Quote.ShopX++ },
		"new landing":     func(r *flightLessonRecord) { r.Quote.LandingX++ },
		"different party": func(r *flightLessonRecord) { r.Quote.Group = !r.Quote.Group },
		"future":          func(r *flightLessonRecord) { r.Verified = verified.Add(2 * time.Hour) },
	} {
		row := original[spec.key()]
		mutate(&row)
		body, err := json.Marshal(map[string]flightLessonRecord{spec.key(): row})
		if err != nil {
			t.Fatal("fixture write")
		}
		check(label, string(body))
	}
}

type failedLessonStore struct {
	store.Store
	failRead bool
}

func (s failedLessonStore) GetKV(ctx context.Context, key string) (string, error) {
	if s.failRead {
		return "", context.DeadlineExceeded
	}
	return s.Store.GetKV(ctx, key)
}
func (s failedLessonStore) PutKV(context.Context, string, string) error {
	return context.DeadlineExceeded
}
