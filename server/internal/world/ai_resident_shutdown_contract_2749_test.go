package world

import (
	"bytes"
	"context"
	"encoding/json"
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

// A snapshot owns its scalar values. The two pointers are identity tokens
// only: no later observation dereferences them to recover an old PC or frame.
type shutdownRetryTick2749 struct {
	pending                                                                     *scriptCheckpoint
	run                                                                         *residentScriptRun
	pendingPC, pc                                                               int
	frameExact, fromOriginal, originalProgram                                   bool
	delayArmed, retryArmed                                                      bool
	resume                                                                      residentScriptResumeStats
	slots, hp, mp, gold, doses, bounces                                         int
	id                                                                          int64
	bag, pets                                                                   string
	pos                                                                         assistRoutePoint
	gateRecheck                                                                 time.Time
	gateHasScript                                                               bool
	intent                                                                      residentIntent
	layover, route, nativeRoute, assist, sharedAssist, fight, window, returning bool
}

func snapshotShutdownRetryTick2749(w *World, e *entity, original *scriptCheckpoint, frozen []byte, medicine int) shutdownRetryTick2749 {
	r := e.aiActor.resident
	s := shutdownRetryTick2749{
		pending: r.scriptCheckpoint, run: r.script, pendingPC: -1, pc: -1,
		resume: w.aiActors.scriptResume, slots: w.aiActors.activeScriptTrials,
		hp: e.char.HP, mp: e.char.MP, gold: e.char.Gold, doses: w.countItem(e, medicine), id: e.char.ID,
		bag: e.inv.String(), pets: e.pets.String(), pos: assistRoutePoint{e.floor, e.x, e.y},
		bounces: r.training.gateBounces, gateRecheck: r.training.gateRecheck, gateHasScript: r.training.gateScriptID != "",
		intent: r.intent, layover: r.training.gateLayover, route: r.trainingRoute != nil, nativeRoute: r.nativeRouteID != "",
		assist: e.assistTask != nil, sharedAssist: r.sharedAssist != nil, fight: e.fight != nil, window: e.window != nil, returning: r.returning,
	}
	if s.pending != nil {
		if f := s.pending.Resident; f != nil && len(f.Frames) != 0 {
			s.pendingPC = f.Frames[0].PC
		}
		b, err := json.Marshal(s.pending)
		s.frameExact = err == nil && bytes.Equal(b, frozen)
	}
	if s.run != nil {
		s.pc, s.fromOriginal = s.run.pc, s.run.resumed == original
		s.originalProgram = s.run.entryID == original.Program
		s.delayArmed, s.retryArmed = !s.run.waitUntil.IsZero(), !s.run.retry.IsZero()
	}
	return s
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
			shutdownContract2749Do(t, v, func() {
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
				stats := v.aiActors.scriptResume
				lastHistorySeq := 0
				if len(p.history) != 0 {
					lastHistorySeq = p.history[len(p.history)-1].Seq
				}
				offsets := []time.Duration{-2 * time.Second, -time.Second, 0, time.Millisecond}
				if tc.full && !tc.stale {
					offsets = append(offsets, 2*time.Millisecond, 3*time.Millisecond)
				}
				var onceHP int
				var resumed *residentScriptRun
				observe := func() shutdownRetryTick2749 { return snapshotShutdownRetryTick2749(v, e, cp, frozen, medicine) }
				previous := observe()
				for tick, offset := range offsets {
					now = deadline.Add(offset)
					if tc.stale && tick == 2 {
						changed := *script
						changed.Code = slices.Clone(script.Code)
						changed.Code[1] = []string{"delay", "120001"}
						registerShutdownContract2749Script(v, &changed)
						why, wait := v.residentCheckpointProblem(e, cp)
						t.Logf("offset %v qualification after version fault: problem=%q wait=%t", offset, why, wait)
						if why != "脚本已更新或不再可用" || wait {
							t.Errorf("version fault was not eligible for the stale branch: %q", why)
						}
					}
					if tc.full && !tc.stale && tick == 4 {
						v.aiActors.activeScriptTrials = scriptCap - 1
					}
					inWindow := offset < 0
					waiting := inWindow || tc.full && !tc.stale && tick < 4
					beforeGate := observe()
					gateHeld := false
					if tc.heldGate {
						gateHeld = v.residentGateHeld(e) // Original, stateful fixture probe; observe around it, never repeat it.
						if gateHeld != inWindow {
							t.Errorf("offset %v did not isolate the intended training-gate entrance", offset)
						}
					}
					before := beforeGate
					if tc.heldGate {
						before = observe()
					}
					beforeSteps, beforeSlots := v.aiActors.nativeSteps, v.aiActors.activeScriptTrials
					beforeIntent := r.intent
					// One real resident decision, not resume/stepResidentScript calls.
					// The +1ms observation deliberately bypasses outer roster cadence.
					v.stepAIResident(e)
					after := observe()
					got := v.aiActors.scriptResume
					if v.aiActors.nativeSteps != beforeSteps+1 {
						t.Errorf("offset %v: not one resident decision", offset)
					}
					if waiting {
						seen, err := json.Marshal(r.scriptCheckpoint)
						if err != nil || r.scriptCheckpoint != cp || !bytes.Equal(seen, frozen) || r.script != nil || got != stats || v.aiActors.activeScriptTrials != beforeSlots {
							t.Errorf("offset %v: wait took/changed original PC0, launched a script or changed resume/drop/slot counters (before=%+v after=%+v)", offset, stats, got)
						}
						if r.intent != beforeIntent || r.training.gateLayover || r.trainingRoute != nil || r.nativeRouteID != "" || e.assistTask != nil || e.fight != nil || e.window != nil {
							t.Errorf("offset %v: waiting fell through to a different resident action", offset)
						}
					} else if tc.stale {
						if r.scriptCheckpoint != nil || r.script != nil && r.script.entryID == script.ID || got.Dropped != stats.Dropped+1 || got.Resumed != stats.Resumed || got.HandedBack != stats.HandedBack {
							t.Errorf("offset %v: changed script must drop once, not resume even when slots are full: %+v", offset, got)
						}
						reasons := 0
						for _, event := range p.history {
							if event.Seq > lastHistorySeq && event.Kind == "断点失效" && strings.Contains(event.Text, "脚本已更新或不再可用") {
								reasons++
							}
						}
						t.Logf("offset %v invalidation: matching_new_reason_count=%d want=1", offset, reasons)
						if reasons != 1 {
							t.Errorf("offset %v: changed-script drop reason emitted %d times, want 1", offset, reasons)
						}
					} else {
						run := r.script
						first := tick == 2 || tc.full && tick == 4
						if first {
							resumed, onceHP = run, e.char.HP
						}
						if r.scriptCheckpoint != nil || run == nil || run != resumed || run.resumed != cp || run.pc != 1 ||
							got.Resumed != stats.Resumed+1 || got.Dropped != stats.Dropped || got.HandedBack != stats.HandedBack {
							t.Errorf("offset %v: eligible release must take the same breakpoint and advance PC0→1 exactly once: %+v", offset, got)
						}
						if first && (onceHP < hp+9 || onceHP > hp+11 || v.aiActors.activeScriptTrials != beforeSlots+1) {
							t.Errorf("offset %v: one native recovery and one slot expected; HP %d→%d, slots %d→%d", offset, hp, onceHP, beforeSlots, v.aiActors.activeScriptTrials)
						}
					}
					wantHP, wantDoses, wantItems := hp, 2, items
					if !waiting && !tc.stale {
						wantHP, wantDoses, wantItems = onceHP, 1, wantBag.String()
					}
					if e.char.HP != wantHP || v.countItem(e, medicine) != wantDoses || e.inv.String() != wantItems {
						t.Errorf("offset %v: dose=%d HP=%d, want dose=%d HP=%d and matching bag", offset, v.countItem(e, medicine), e.char.HP, wantDoses, wantHP)
					}
					if e.char.Gold != gold || e.char.MP != mp || e.pets.String() != pets || e.char.ID != id ||
						((!tc.stale || waiting) && (assistRoutePoint{e.floor, e.x, e.y}) != start) {
						t.Errorf("offset %v: unexpected money, pet, resident or waiting/resumed position change", offset)
					}
					// Keep the nine original leaves and their verdicts. Log every
					// observed tick here, inside the callback, before Do can FailNow.
					if tc.heldGate {
						t.Logf("offset %v gate_probe: held=%t want=%t bounces=%d→%d recheck_changed=%t script_marker=%t→%t checkpoint_changed=%t run_changed=%t PC=%d→%d slots=%d→%d dose_delta=%d HP_delta=%d",
							offset, gateHeld, inWindow, beforeGate.bounces, before.bounces, beforeGate.gateRecheck != before.gateRecheck,
							beforeGate.gateHasScript, before.gateHasScript, beforeGate.pending != before.pending, beforeGate.run != before.run,
							beforeGate.pc, before.pc, beforeGate.slots, before.slots, before.doses-beforeGate.doses, before.hp-beforeGate.hp)
						t.Logf("offset %v gate_probe_changes: frame_exact=%t→%t stats_changed=%t bag=%t gold=%t MP=%t pets=%t resident=%t position=%t intent=%t",
							offset, beforeGate.frameExact, before.frameExact, beforeGate.resume != before.resume, beforeGate.bag != before.bag,
							beforeGate.gold != before.gold, beforeGate.mp != before.mp, beforeGate.pets != before.pets,
							beforeGate.id != before.id, beforeGate.pos != before.pos, beforeGate.intent != before.intent)
					}
					t.Logf("offset %v claim: waiting_expected=%t stale_case=%t pending=%t→%t original=%t→%t PC=%d→%d exact=%t→%t run=%t→%t original_program=%t from_original=%t run_changed=%t",
						offset, waiting, tc.stale, before.pending != nil, after.pending != nil, before.pending == cp, after.pending == cp,
						before.pendingPC, after.pendingPC, before.frameExact, after.frameExact, before.run != nil, after.run != nil,
						after.originalProgram, after.fromOriginal, before.run != after.run)
					t.Logf("offset %v progress: run_PC(previous/pre/post)=%d/%d/%d same_run_as_previous=%t delay_armed=%t retry_armed=%t native_steps=%d; resume(pre/post)=%+v/%+v slots(previous/pre/post)=%d/%d/%d decision_slot_delta=%d",
						offset, previous.pc, before.pc, after.pc, after.run != nil && after.run == previous.run, after.delayArmed, after.retryArmed,
						v.aiActors.nativeSteps-beforeSteps, before.resume, after.resume, previous.slots, before.slots, after.slots, after.slots-before.slots)
					t.Logf("offset %v medicine: dose(previous/pre/post/want)=%d/%d/%d/%d HP(previous/pre/post/want)=%d/%d/%d/%d heal_from_reopen=%d bag_matches=%t bag_changed_by_step=%t bag_changed_since_previous=%t",
						offset, previous.doses, before.doses, after.doses, wantDoses, previous.hp, before.hp, after.hp, wantHP, after.hp-hp,
						after.bag == wantItems, before.bag != after.bag, previous.bag != after.bag)
					t.Logf("offset %v assets: gold_delta(pre/previous)=%d/%d gold_matches=%t MP_delta(pre/previous)=%d/%d MP_matches=%t pets_match=%t pets_changed_by_step=%t pets_changed_since_previous=%t same_resident=%t resident_changed_by_step=%t resident_changed_since_previous=%t position_required=%t at_start=%t moved_by_step=%t moved_since_previous=%t",
						offset, after.gold-before.gold, after.gold-previous.gold, after.gold == gold, after.mp-before.mp, after.mp-previous.mp, after.mp == mp,
						after.pets == pets, before.pets != after.pets, previous.pets != after.pets, after.id == id, before.id != after.id, previous.id != after.id,
						!tc.stale || waiting, after.pos == start, before.pos != after.pos, previous.pos != after.pos)
					t.Logf("offset %v action: intent_changed_by_step=%t intent_changed_since_previous=%t layover=%t route=%t native_route=%t assist=%t shared_assist=%t fight=%t window=%t returning=%t (state evidence, not branch trace)",
						offset, before.intent != after.intent, previous.intent != after.intent, after.layover, after.route, after.nativeRoute,
						after.assist, after.sharedAssist, after.fight, after.window, after.returning)
					previous = after
				}
			})
		})
	}
}
