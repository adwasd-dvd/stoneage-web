package world

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

const shutdownContract2749Seed = 2749

// Minimal setup from the frozen standalone baseline fixture. The candidate
// deliberately does not depend on (or run alongside) its old verdicts.
// Do serializes state with Run; fatal checks belong outside its callback.
func openShutdownContract2749(t *testing.T, g *data.Game, path string, now *time.Time) (*World, store.Store, func()) {
	t.Helper()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), shutdownContract2749Seed)
	w.now = func() time.Time { return *now }
	w.RecordAIHistory = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	closed := false
	stop := func() {
		if closed {
			return
		}
		closed = true
		started := time.Now()
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("World.Run did not return; do not close a live writer or reuse this database")
			return
		}
		// Do not let the cleanup Flush conceal Run's 10s fallback.
		if time.Since(started) >= 10*time.Second {
			t.Error("World.Run may have used its timeout fallback")
		}
		// These barriers only protect cleanup; success is checked on disk.
		if !w.Flush(time.Second) {
			t.Error("World save worker did not quiesce")
			return
		}
		familyDone := make(chan struct{})
		select {
		case w.fam.saves <- func() { close(familyDone) }:
		case <-time.After(time.Second):
			t.Error("could not enqueue family cleanup sentinel")
			return
		}
		select {
		case <-familyDone:
		case <-time.After(time.Second):
			t.Error("family save worker did not quiesce")
			return
		}
		close(w.saves)
		close(w.fam.saves)
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(stop)
	return w, db, stop
}

func shutdownContract2749Do(t *testing.T, w *World, f func()) {
	t.Helper()
	w.Do(f)
	if w.Panics() != 0 {
		t.Fatalf("World recovered %d panics", w.Panics())
	}
	if t.Failed() {
		t.FailNow()
	}
}

func shutdownContract2749Load(t *testing.T, w *World) *aiActorProfile {
	t.Helper()
	if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return nil
	}
	w.aiActors.nextTick = w.now().Add(24 * time.Hour)
	return w.aiActors.profiles[aiCompanionProfiles]
}

func shutdownContract2749Read(t *testing.T, db store.Store, key string) aiActorSave {
	t.Helper()
	raw, err := db.GetKV(t.Context(), key)
	if err != nil || raw == "" {
		t.Fatalf("resident row: present=%t error=%v", raw != "", err)
	}
	var saved aiActorSave
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	return saved
}

func registerShutdownContract2749Script(w *World, script *activities.Script) {
	if w.aiActors.scripts == nil {
		w.aiActors.scripts = make(map[string]*activities.Script)
	}
	w.aiActors.scripts[script.ID] = script
}

// Snapshots cross the World.Do boundary by value. Pointers are identity
// tokens only; frames and the mutable run are never read after collection.
type shutdownRetryTick2749 struct {
	pending                                   *scriptCheckpoint
	run                                       *residentScriptRun
	pc                                        int
	frameExact, fromOriginal, originalProgram bool
	resume                                    residentScriptResumeStats
	steps                                     uint64
	slots, hp, mp, gold, doses                int
	id                                        int64
	bag, pets                                 string
	pos                                       assistRoutePoint
	intent                                    residentIntent
	otherAction                               bool
	gateBounces                               int
	gateRecheck                               time.Time
	gateHasScript                             bool
}

func snapshotShutdownRetryTick2749(w *World, e *entity, r *aiResident, original *scriptCheckpoint, program string, frozen []byte, medicine int) shutdownRetryTick2749 {
	s := shutdownRetryTick2749{
		pending: r.scriptCheckpoint, run: r.script, pc: -1,
		resume: w.aiActors.scriptResume, steps: w.aiActors.nativeSteps, slots: w.aiActors.activeScriptTrials,
		hp: e.char.HP, mp: e.char.MP, gold: e.char.Gold, doses: w.countItem(e, medicine), id: e.char.ID,
		bag: e.inv.String(), pets: e.pets.String(), pos: assistRoutePoint{e.floor, e.x, e.y}, intent: r.intent,
		gateBounces: r.training.gateBounces, gateRecheck: r.training.gateRecheck, gateHasScript: r.training.gateScriptID != "",
		otherAction: r.training.gateLayover || r.trainingRoute != nil || r.nativeRouteID != "" || e.assistTask != nil || e.fight != nil || e.window != nil,
	}
	if s.pending != nil {
		b, err := json.Marshal(s.pending)
		s.frameExact = err == nil && bytes.Equal(b, frozen)
	}
	if s.run != nil {
		s.pc, s.fromOriginal = s.run.pc, s.run.resumed == original
		s.originalProgram = s.run.entryID == program
	}
	return s
}

type shutdownRetryBeat2749 struct {
	beforeGate, before, after                  shutdownRetryTick2749
	gateHeld, qualificationWrong, versionProbe bool
	why                                        string
	reasons                                    int
}

type shutdownRetryCheck2749 struct {
	name string
	ok   bool
}

// Phase layouts keep common bits stable. The final bits depend on which
// original joint assertion applies; they are not a global pass bitmap.
const shutdownRetryCommon2749 = "one_decision dose hp bag gold mp pets resident position "

func shutdownRetryMask2749(fields, bad []string) (uint32, error) {
	if len(fields) == 0 || len(fields) > 19 {
		return 0, fmt.Errorf("invalid retry field layout width: %d", len(fields))
	}
	var mask uint32
	for _, name := range bad {
		index := slices.Index(fields, name)
		if index < 0 {
			return 0, fmt.Errorf("retry failure field not in layout: %q", name)
		}
		bit := uint32(1) << index
		if mask&bit != 0 {
			return 0, fmt.Errorf("duplicate retry failure field: %q", name)
		}
		mask |= bit
	}
	return mask, nil
}

// Emit exactly one evidence leaf for the first red beat (or all-match).
// x reports a fixture entrance/version fault, not a recovery judgment.
// An n suffix marks a guarded predicate that cannot be evaluated: the
// original pending frame (w), or the active run's identity and PC (r/p).
func reportShutdownRetryFirst2749(t *testing.T, beat, phase string, unavailable bool, bad []string) {
	if beat == "" && phase == "" && len(bad) == 0 && !unavailable {
		t.Run("first/all_ticks_match", func(*testing.T) {})
		return
	}
	var layout string
	var guarded uint32
	switch phase {
	case "w":
		layout = shutdownRetryCommon2749 + "pending frame active suspended resumed dropped handed_back slots action"
		guarded = 1 << 10
	case "d":
		layout = shutdownRetryCommon2749 + "pending active dropped resumed handed_back drop_reason"
	case "r", "p":
		layout = shutdownRetryCommon2749 + "pending active same_run from_original pc resumed dropped handed_back"
		guarded = 7 << 11
		if phase == "r" {
			layout += " heal slots"
		}
	case "x":
		layout = "gate_entrance version_fault"
	}
	mask, err := shutdownRetryMask2749(strings.Fields(layout), bad)
	if err == nil && (mask == 0 || !slices.Contains([]string{"m2s", "m1s", "zero", "p1ms", "p2ms", "p3ms"}, beat) ||
		unavailable && (guarded == 0 || mask&guarded != 0) || phase == "d" && mask&(1<<8) != 0) {
		err = fmt.Errorf("inconsistent retry diagnostic encoding")
	}
	if err != nil {
		t.Run("first/encoding_error", func(t *testing.T) { t.Error(err) })
		return
	}
	suffix := ""
	if unavailable {
		suffix = "n"
	}
	name := fmt.Sprintf("first/%s_%s%05x%s", beat, phase, mask, suffix)
	if phase == "x" {
		name = fmt.Sprintf("first/%s_x%02x", beat, mask)
	}
	t.Run(name, func(t *testing.T) { t.Error("first retry assertion component failed") })
}

// Each leaf starts a separate, same-seed resident, then closes and reopens
// SQLite and the World against that leaf's file. No retry metadata is put
// into the reopened state by the test: the production path must carry it.
func TestResidentShutdownRetryContract2749(t *testing.T) {
	const medicine, gold, scriptCap, fixtureVital = 60003, 27249, 6, 20
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	loaded, err := data.Load(dir)
	if err != nil {
		t.Fatalf("required isolated World game data: %v", err)
	}
	game := *loaded
	game.Items = maps.Clone(loaded.Items)
	game.Items[medicine] = &data.ItemDef{ID: medicine, Name: "fixture recovery", UseFunc: "ITEM_useRecovery", Argument: "体10"}
	script := &activities.Script{ID: "resident-shutdown-2749-retry", Title: "近期受阻原步", RunMinutes: 10, Code: [][]string{
		{"useitem", "1"}, {"delay", "120000"},
	}}
	for _, tc := range []struct {
		name                  string
		heldGate, stale, full bool
	}{
		{name: "main_decision_four_ticks"},
		{name: "training_gate_wait_then_main_decision", heldGate: true},
		{name: "changed_script_drops_once_even_at_capacity", stale: true, full: true},
		{name: "valid_capacity_wait_then_one_release", full: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
			path := filepath.Join(t.TempDir(), "retry.db")
			start := assistRoutePoint{fishingVillage, 67, 62}
			w, _, stop := openShutdownContract2749(t, &game, path, &now)
			var key, pets, items string
			var id int64
			var hp, mp, sourceMaxHP, sourceMaxMP int
			var deadline time.Time
			shutdownContract2749Do(t, w, func() {
				p := shutdownContract2749Load(t, w)
				if p == nil {
					return
				}
				e := w.placeAIActor(p, start.Floor, start.X, start.Y)
				if e == nil {
					t.Error("source resident not placed")
					return
				}
				// Seed the source character only. Native stats derive max HP from
				// Vital; the reopened World must derive it from the saved character.
				e.char.Vital = fixtureVital
				maxHP, maxMP := w.maxHPMP(e)
				sourceMaxHP, sourceMaxMP = maxHP, maxMP
				hp, mp = maxHP-12, maxMP
				// Native useitem can heal, but normal low-HP field care must not
				// consume the dose before either recovery entrance is reached.
				if maxHP < 60 || hp*5 < maxHP*4 || hp <= 0 {
					t.Errorf("fixture needs HP room above the auto-care threshold: maxHP=%d HP=%d", maxHP, hp)
					return
				}
				e.char.HP, e.char.MP, e.char.Gold = hp, mp, gold
				e.inv[data.EquipSlots] = &Item{ID: medicine, Pile: 2}
				key, id, pets, items = p.key, e.char.ID, e.pets.String(), e.inv.String()
				registerShutdownContract2749Script(w, script)
				w.startResidentScript(e, script)
				run := p.resident.script
				if run == nil {
					t.Error("fixture script did not start")
					return
				}
				w.residentActivityBlocked(e, activities.Step{Plan: "测试断点", Task: "近期受阻"}, "夹具阻塞")
				if run.blockedAt != now {
					t.Error("fixture did not stamp the original blocked step")
					return
				}
				deadline = run.blockedAt.Add(residentScriptBlockedWindow)
				now = deadline.Add(-2 * time.Second)
				if w.residentScriptCheckpoint(e, run, false) == nil || run.pc != 0 || w.residentPauseExclusion(run) != "近期遇阻，暂缓重试" {
					t.Error("fixture must permit saving the original step but reject rotation retry")
				}
			})
			stop() // Existing direct cancellation is the only leave path under test.
			if t.Failed() {
				return
			}

			v, db, _ := openShutdownContract2749(t, &game, path, &now)
			saved := shutdownContract2749Read(t, db, key)
			if cp := saved.ScriptCheckpoint; cp == nil || cp.Resident == nil || cp.Program != script.ID || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != 0 ||
				saved.ID != id || saved.HP != hp || saved.Gold != gold || saved.Pets != pets || saved.Items != items {
				t.Fatal("disk must retain the original PC0 and asset baseline before recovery")
			}
			if saved.Vital != fixtureVital || saved.MP != mp {
				t.Errorf("source stats not retained on disk: Vital=%d MP=%d, want %d/%d", saved.Vital, saved.MP, fixtureVital, mp)
			}
			if t.Failed() {
				return
			}
			offsets := []time.Duration{-2 * time.Second, -time.Second, 0, time.Millisecond}
			labels := []string{"m2s", "m1s", "zero", "p1ms"}
			if tc.full && !tc.stale {
				offsets = append(offsets, 2*time.Millisecond, 3*time.Millisecond)
				labels = append(labels, "p2ms", "p3ms")
			}
			beats := make([]shutdownRetryBeat2749, 0, len(offsets))
			var original *scriptCheckpoint
			var stats residentScriptResumeStats
			var oneDoseBag string
			// Freeze all original beats inside one Do; judge them only after
			// it returns. Unlike shutdownContract2749Do, a business FailNow
			// cannot prevent the structured subtests from running here.
			v.Do(func() {
				p := shutdownContract2749Load(t, v)
				if p == nil {
					return
				}
				v.EnableAIResidentExpeditions()
				v.Rules.EncounterRate = 0
				registerShutdownContract2749Script(v, script)
				e := v.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
				r := p.resident
				cp := r.scriptCheckpoint
				if e == nil || r.script != nil || cp == nil || cp.Resident == nil || cp.Program != script.ID ||
					len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != 0 || e.char.HP != hp || e.char.MP != mp || !now.Before(deadline) ||
					(assistRoutePoint{e.floor, e.x, e.y}) != start {
					t.Error("reopen must present a pending original breakpoint at its saved position, before cutoff")
					return
				}
				if maxHP, maxMP := v.maxHPMP(e); maxHP != sourceMaxHP || maxMP != sourceMaxMP ||
					e.char.ID != id || e.char.Vital != fixtureVital || maxHP-e.char.HP != 12 || e.char.HP*5 < maxHP*4 {
					t.Errorf("reopened same character must retain native caps and HP room: maxHP/MP=%d/%d want %d/%d, HP=%d Vital=%d sameID=%t",
						maxHP, maxMP, sourceMaxHP, sourceMaxMP, e.char.HP, e.char.Vital, e.char.ID == id)
					return
				}
				t.Logf("source and reopen native caps match: maxHP=%d maxMP=%d initialHP=%d", sourceMaxHP, sourceMaxMP, hp)
				why, wait := v.residentCheckpointProblem(e, cp)
				t.Logf("cold qualification: problem=%q wait=%t", why, wait)
				if why != "" {
					t.Errorf("initial qualification must not already be invalid: %q", why)
					return
				}
				frozen, err := json.Marshal(cp)
				if err != nil {
					t.Error(err)
					return
				}
				// Remove unrelated supply schedules; leave both actual resume and
				// subsequent decision paths enabled. Capacity is a counter seam only.
				r.nextGearSupply, r.nextEnergySupply = deadline.Add(time.Hour), deadline.Add(time.Hour)
				if tc.full {
					v.aiActors.activeScriptTrials = scriptCap
				}
				if tc.heldGate {
					r.training.gateBounces, r.training.gateRecheck = 1, deadline
					r.training.gateHoldState = residentGateStateOf(e)
				}
				wantBag := parseInventory(items)
				wantBag[data.EquipSlots].Pile = 1
				oneDoseBag, original, stats = wantBag.String(), cp, v.aiActors.scriptResume
				lastHistorySeq := 0
				if len(p.history) != 0 {
					lastHistorySeq = p.history[len(p.history)-1].Seq
				}
				observe := func() shutdownRetryTick2749 {
					return snapshotShutdownRetryTick2749(v, e, r, cp, script.ID, frozen, medicine)
				}
				for tick, offset := range offsets {
					now = deadline.Add(offset)
					var b shutdownRetryBeat2749
					if tc.stale && tick == 2 {
						changed := *script
						changed.Code = slices.Clone(script.Code)
						changed.Code[1] = []string{"delay", "120001"}
						registerShutdownContract2749Script(v, &changed)
						why, wait := v.residentCheckpointProblem(e, cp)
						b.versionProbe, b.why = true, why
						b.qualificationWrong = why != "脚本已更新或不再可用" || wait
					}
					if tc.full && !tc.stale && tick == 4 {
						v.aiActors.activeScriptTrials = scriptCap - 1
					}
					b.beforeGate = observe()
					b.before = b.beforeGate
					if tc.heldGate {
						b.gateHeld = v.residentGateHeld(e) // Stateful: original probe only.
						b.before = observe()
					}
					// One original decision, not an added resume/interpreter call.
					v.stepAIResident(e)
					b.after = observe()
					if tc.stale && offset >= 0 {
						for _, event := range p.history {
							if event.Seq > lastHistorySeq && event.Kind == "断点失效" && strings.Contains(event.Text, "脚本已更新或不再可用") {
								b.reasons++
							}
						}
					}
					beats = append(beats, b)
				}
			})
			if v.Panics() != 0 {
				t.Errorf("World recovered %d panics", v.Panics())
			}
			if t.Failed() || len(beats) != len(offsets) {
				t.Run("first/evidence_missing", func(t *testing.T) { t.Error("World fixture did not freeze all original beats") })
				return
			}
			var onceHP int
			var resumed *residentScriptRun
			var firstBad []string
			firstBeat, firstPhase := "", ""
			var firstUnavailable bool
			for tick, b := range beats {
				offset := offsets[tick]
				inWindow := offset < 0
				waiting := inWindow || tc.full && !tc.stale && tick < 4
				before, after, got := b.before, b.after, b.after.resume
				var bad, invalid []string
				// Each group keeps its original joint error: true on the
				// old union, not on a tightened or added expectation.
				joint := func(message string, checks ...shutdownRetryCheck2749) {
					n := len(bad)
					for _, c := range checks {
						if !c.ok {
							bad = append(bad, c.name)
						}
					}
					if len(bad) != n {
						t.Error(message)
					}
				}
				if b.versionProbe && b.qualificationWrong {
					t.Errorf("version fault was not eligible for the stale branch: %q", b.why)
					invalid = append(invalid, "version_fault")
				}
				if tc.heldGate && b.gateHeld != inWindow {
					t.Errorf("offset %v did not isolate the intended training-gate entrance", offset)
					invalid = append(invalid, "gate_entrance")
				}
				joint(fmt.Sprintf("offset %v: not one resident decision", offset), shutdownRetryCheck2749{"one_decision", after.steps == before.steps+1})
				if waiting {
					joint(fmt.Sprintf("offset %v: wait took/changed original PC0, launched a script or changed resume/drop/slot counters (before=%+v after=%+v)", offset, stats, got),
						shutdownRetryCheck2749{"pending", after.pending == original}, shutdownRetryCheck2749{"frame", after.pending != original || after.frameExact},
						shutdownRetryCheck2749{"active", after.run == nil}, shutdownRetryCheck2749{"suspended", got.Suspended == stats.Suspended}, shutdownRetryCheck2749{"resumed", got.Resumed == stats.Resumed},
						shutdownRetryCheck2749{"dropped", got.Dropped == stats.Dropped}, shutdownRetryCheck2749{"handed_back", got.HandedBack == stats.HandedBack}, shutdownRetryCheck2749{"slots", after.slots == before.slots})
					joint(fmt.Sprintf("offset %v: waiting fell through to a different resident action", offset),
						shutdownRetryCheck2749{"action", after.intent == before.intent && !after.otherAction})
				} else if tc.stale {
					joint(fmt.Sprintf("offset %v: changed script must drop once, not resume even when slots are full: %+v", offset, got),
						shutdownRetryCheck2749{"pending", after.pending == nil}, shutdownRetryCheck2749{"active", !after.originalProgram},
						shutdownRetryCheck2749{"dropped", got.Dropped == stats.Dropped+1}, shutdownRetryCheck2749{"resumed", got.Resumed == stats.Resumed}, shutdownRetryCheck2749{"handed_back", got.HandedBack == stats.HandedBack})
					joint(fmt.Sprintf("offset %v: changed-script drop reason emitted %d times, want 1", offset, b.reasons), shutdownRetryCheck2749{"drop_reason", b.reasons == 1})
				} else {
					first := tick == 2 || tc.full && tick == 4
					if first {
						resumed, onceHP = after.run, after.hp
					}
					joint(fmt.Sprintf("offset %v: eligible release must take the same breakpoint and advance PC0→1 exactly once: %+v", offset, got),
						shutdownRetryCheck2749{"pending", after.pending == nil}, shutdownRetryCheck2749{"active", after.run != nil},
						shutdownRetryCheck2749{"same_run", after.run == nil || after.run == resumed}, shutdownRetryCheck2749{"from_original", after.run == nil || after.fromOriginal},
						shutdownRetryCheck2749{"pc", after.run == nil || after.pc == 1}, shutdownRetryCheck2749{"resumed", got.Resumed == stats.Resumed+1},
						shutdownRetryCheck2749{"dropped", got.Dropped == stats.Dropped}, shutdownRetryCheck2749{"handed_back", got.HandedBack == stats.HandedBack})
					if first {
						joint(fmt.Sprintf("offset %v: one native recovery and one slot expected; HP %d→%d, slots %d→%d", offset, hp, onceHP, before.slots, after.slots),
							shutdownRetryCheck2749{"heal", onceHP >= hp+9 && onceHP <= hp+11}, shutdownRetryCheck2749{"slots", after.slots == before.slots+1})
					}
				}
				wantHP, wantDoses, wantItems := hp, 2, items
				if !waiting && !tc.stale {
					wantHP, wantDoses, wantItems = onceHP, 1, oneDoseBag
				}
				joint(fmt.Sprintf("offset %v: dose=%d HP=%d, want dose=%d HP=%d and matching bag", offset, after.doses, after.hp, wantDoses, wantHP),
					shutdownRetryCheck2749{"dose", after.doses == wantDoses}, shutdownRetryCheck2749{"hp", after.hp == wantHP}, shutdownRetryCheck2749{"bag", after.bag == wantItems})
				joint(fmt.Sprintf("offset %v: unexpected money, pet, resident or waiting/resumed position change", offset),
					shutdownRetryCheck2749{"gold", after.gold == gold}, shutdownRetryCheck2749{"mp", after.mp == mp}, shutdownRetryCheck2749{"pets", after.pets == pets},
					shutdownRetryCheck2749{"resident", after.id == id}, shutdownRetryCheck2749{"position", (tc.stale && !waiting) || after.pos == start})
				if firstBeat == "" && (len(invalid) != 0 || len(bad) != 0) {
					firstBeat, firstBad = labels[tick], bad
					switch {
					case len(invalid) != 0:
						// Do not attribute an unisolated beat to recovery.
						firstPhase, firstBad = "x", invalid
					case waiting:
						firstPhase, firstUnavailable = "w", after.pending != original
					case tc.stale:
						firstPhase = "d"
					case tick == 2 || tc.full && tick == 4:
						firstPhase, firstUnavailable = "r", after.run == nil
					default:
						firstPhase, firstUnavailable = "p", after.run == nil
					}
				}
				t.Logf("%v: pending/active/PC decision %t/%t/%d→%t/%t/%d; gate changes pending=%t run=%t HP=%d; dose/HP %d/%d→%d/%d",
					offset, before.pending != nil, before.run != nil, before.pc, after.pending != nil, after.run != nil, after.pc,
					b.beforeGate.pending != before.pending, b.beforeGate.run != before.run, before.hp-b.beforeGate.hp, before.doses, before.hp, after.doses, after.hp)
				if tc.heldGate {
					t.Logf("%v: gate bounces %d→%d, recheck changed=%t, script marker %t→%t", offset, b.beforeGate.gateBounces, before.gateBounces, b.beforeGate.gateRecheck != before.gateRecheck, b.beforeGate.gateHasScript, before.gateHasScript)
				}
			}
			reportShutdownRetryFirst2749(t, firstBeat, firstPhase, firstUnavailable, firstBad)
		})
	}
}
