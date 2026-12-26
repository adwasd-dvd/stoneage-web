package world

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// #2703: executable, test-only prototype. None of these names are called by
// the scheduler, actor save, logout or login. Do not persist these bytes.
type recovery2703Payment uint8

const (
	recovery2703Unknown recovery2703Payment = iota
	recovery2703Free
	recovery2703Paid
)

type recovery2703Gate struct {
	deadline, proofUntil time.Time
	payment              recovery2703Payment // fixture evidence bound to this exact parent/step; never a spending authority
	attempted, stopped   bool
}

// Invoke in a single executor turn. The helper and the parent are never
// active together. Re-entrant and failed attempts cannot claim the slot again.
func (g *recovery2703Gate) once(now func() time.Time, current func() bool, payment func() recovery2703Payment, free func() int, mergeOne func(), crossOneReadOnly func() bool) bool {
	if g.attempted || g.stopped {
		return false
	}
	valid := func() bool {
		at := now()
		return at.Before(g.deadline) && at.Before(g.proofUntil) && current() && payment() == g.payment &&
			(g.payment == recovery2703Free || g.payment == recovery2703Paid)
	}
	if !valid() || free() != 0 {
		g.stopped = true
		return false
	}
	g.attempted = true
	mergeOne()
	if !valid() || free() != 1 || !crossOneReadOnly() {
		g.stopped = true
		return false
	}
	return true
}

// Opaque prototype payload. "Attempted" must be true: reloading does not
// grant a new helper. A discarded payload is not evidence of no payment.
type recovery2703Envelope struct {
	Parent    *scriptCheckpoint `json:"parent"`
	Deadline  time.Time         `json:"deadline"`
	Attempted bool              `json:"attempted"`
}

type recovery2703Wire struct {
	aiActorSave
	Recovery *recovery2703Envelope `json:"aiPrototypeRecovery2703,omitempty"`
}

// Model both write entry points after the old projection has selected the
// active child (snapshot) or the paused child (logout). Do not silently
// replace an unrelated ordinary checkpoint. This does not patch either entry.
func recovery2703Projection(old aiActorSave, child string, parked *recovery2703Envelope) (recovery2703Wire, error) {
	if parked == nil || parked.Parent == nil || !parked.Attempted || parked.Deadline.IsZero() || child == "" || child == parked.Parent.Program {
		return recovery2703Wire{}, errors.New("unbound parent or child")
	}
	if cp := old.ScriptCheckpoint; cp != nil && cp.Program != child && cp != parked.Parent {
		return recovery2703Wire{}, errors.New("different ordinary checkpoint")
	}
	old.ScriptCheckpoint = nil
	return recovery2703Wire{aiActorSave: old, Recovery: parked}, nil
}

// Format validity is not authority to resume. Return data for a later
// examiner only; no route to ordinary resume and no reconstructed receipt.
func (s recovery2703Wire) inspect(now time.Time) string {
	if r := s.Recovery; r != nil {
		if s.ScriptCheckpoint != nil || r.Parent == nil || r.Parent.Program == "" || r.Parent.Resident == nil || len(r.Parent.Resident.Frames) == 0 || !r.Attempted {
			return "invalid"
		}
		if !now.Before(r.Deadline) {
			return "expired"
		}
		return "parked-needs-fresh-evidence"
	}
	if s.ScriptCheckpoint != nil {
		return "legacy"
	}
	return "absent"
}

func TestResidentRecoveryGatePrototype2703(t *testing.T) {
	for _, mode := range []string{"free", "paid", "unresolved", "deadline_at_start", "deadline_after_helper", "proof_expires_first", "changed_goal", "changed_fare", "no_actual_space", "space_was_already_free", "wrong_delta", "line_not_crossed"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Unix(2703, 0)
			deadline := now.Add(17 * time.Millisecond)
			proof := recovery2703Free
			if mode == "paid" {
				proof = recovery2703Paid
			}
			if mode == "unresolved" {
				proof = recovery2703Unknown
			}
			if mode == "deadline_at_start" {
				now = deadline
			}
			proofUntil := deadline
			if mode == "proof_expires_first" {
				proofUntil = now.Add(8 * time.Millisecond)
			}
			g := recovery2703Gate{deadline: deadline, proofUntil: proofUntil, payment: proof}
			pc, slots, merges, crossings := 2, 0, 0, 0
			if mode == "space_was_already_free" {
				slots = 1
			}
			same := true
			clock := func() time.Time { return now }
			current := func() bool { return same && pc == 2 }
			paid := func() recovery2703Payment { return proof }
			free := func() int { return slots }
			var step func() bool
			step = func() bool {
				return g.once(clock, current, paid, free, func() {
					merges++
					if merges == 1 && step() {
						t.Fatal("reentrant helper accepted")
					}
					slots++
					switch mode {
					case "deadline_after_helper":
						now = deadline
					case "proof_expires_first":
						now = proofUntil
					case "changed_goal":
						same = false
					case "changed_fare":
						proof = recovery2703Paid
					case "no_actual_space":
						slots = 0
					case "wrong_delta":
						slots++
					}
				}, func() bool {
					crossings++
					if mode == "line_not_crossed" {
						return false
					}
					pc++
					return true
				})
			}
			wantPass := mode == "free" || mode == "paid"
			wantMerge, wantCross := 1, 0
			if wantPass || mode == "line_not_crossed" {
				wantCross = 1
			}
			if mode == "unresolved" || mode == "deadline_at_start" || mode == "space_was_already_free" {
				wantMerge = 0
			}
			wantPC := 2
			if wantPass {
				wantPC = 3
			}
			if got := step(); got != wantPass || step() || pc != wantPC || merges != wantMerge || crossings != wantCross || !g.deadline.Equal(deadline) || !g.proofUntil.Equal(proofUntil) {
				t.Fatalf("result=%v pc=%d merges=%d crossings=%d stopped=%v", got, pc, merges, crossings, g.stopped)
			}
		})
	}
}

func TestResidentRecoveryWirePrototype2703(t *testing.T) {
	now := time.Unix(2703, 0).UTC()
	original := &scriptCheckpoint{Program: "parent", Step: 3, Floor: 100, X: 5, Y: 8, SavedAt: now,
		Resident: &residentScriptResume{Frames: []scriptCheckpointFrame{{"parent", 2, 4, "v1"}, {"frame", 1, 3, "v2"}}, RemainingSeconds: 8}}
	child := &scriptCheckpoint{Program: "helper", Step: 1, Resident: &residentScriptResume{Frames: []scriptCheckpointFrame{{"helper", 0, 2, "v1"}}}}
	parked := &recovery2703Envelope{Parent: original, Deadline: now.Add(8 * time.Second), Attempted: true}
	base := aiActorSave{ScriptCheckpoint: original}
	base.Gold = 900 // model an already deducted fare; never use the balance as proof of payment
	base.Items = "synthetic-bag-marker"
	decode := func(t *testing.T, src, dst any) {
		t.Helper()
		raw, err := json.Marshal(src)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("new_reads_ordinary_old", func(t *testing.T) {
		var next recovery2703Wire
		decode(t, base, &next)
		if next.inspect(now) != "legacy" || !slices.Equal(next.ScriptCheckpoint.Resident.Frames, original.Resident.Frames) || next.Gold != base.Gold {
			t.Fatal("ordinary save changed")
		}
	})
	t.Run("marker_in_ordinary_slot_still_visible_to_old", func(t *testing.T) {
		unsafe := struct {
			aiActorSave
			Marked struct {
				*scriptCheckpoint
				Attempted bool      `json:"prototypeAttempted"`
				Deadline  time.Time `json:"prototypeDeadline"`
			} `json:"aiScriptCheckpoint"`
		}{aiActorSave: base}
		unsafe.Marked.scriptCheckpoint = original
		unsafe.Marked.Attempted, unsafe.Marked.Deadline = true, parked.Deadline
		var old aiActorSave
		decode(t, unsafe, &old)
		if old.ScriptCheckpoint == nil || old.ScriptCheckpoint.Resident.RemainingSeconds != 8 {
			t.Fatal("failed to reproduce the old executable slot")
		}
	})
	for _, mode := range []string{"snapshot_child_live", "logout_child_paused", "repeat_snapshot"} {
		t.Run(mode, func(t *testing.T) {
			selected := base
			selected.ScriptCheckpoint = child
			if mode == "repeat_snapshot" {
				selected.ScriptCheckpoint = nil
			}
			next, err := recovery2703Projection(selected, "helper", parked)
			if err != nil {
				t.Fatal(err)
			}
			var reloaded recovery2703Wire
			decode(t, next, &reloaded)
			if reloaded.inspect(now) != "parked-needs-fresh-evidence" || reloaded.inspect(parked.Deadline) != "expired" || !reloaded.Recovery.Deadline.Equal(parked.Deadline) || reloaded.ScriptCheckpoint != nil {
				t.Fatal("reload promoted the parent, lost the attempt, or renewed the deadline")
			}
			got := reloaded.Recovery.Parent
			if got.Program != original.Program || got.Floor != original.Floor || got.X != original.X || got.Y != original.Y || got.Step != original.Step || !got.SavedAt.Equal(original.SavedAt) || !slices.Equal(got.Resident.Frames, original.Resident.Frames) || reloaded.Gold != base.Gold || reloaded.Items != base.Items {
				t.Fatal("new reader lost parent or changed assets")
			}
			if mode == "repeat_snapshot" {
				again, err := recovery2703Projection(reloaded.aiActorSave, "helper", reloaded.Recovery)
				if err != nil {
					t.Fatal(err)
				}
				before, firstErr := json.Marshal(next)
				after, secondErr := json.Marshal(again)
				if firstErr != nil || secondErr != nil || !slices.Equal(before, after) {
					t.Fatal("repeat write changed the parent or attempt")
				}
			}
			var old aiActorSave
			decode(t, next, &old)
			if old.ScriptCheckpoint != nil || old.Gold != base.Gold || old.Items != base.Items {
				t.Fatal("old reader saw executable recovery or changed assets")
			}
			// This loss is the expected compatibility counterexample, NOT
			// acceptance of downgrade. The old scheduler can also plan afresh.
			var afterOldWrite recovery2703Wire
			decode(t, old, &afterOldWrite)
			if afterOldWrite.inspect(now) != "absent" || afterOldWrite.Recovery != nil || afterOldWrite.Gold != base.Gold || afterOldWrite.Items != base.Items {
				t.Fatal("expected typed old re-save to discard the envelope but keep ordinary assets")
			}
		})
	}
	t.Run("conflict_and_missing_attempt_fail_closed", func(t *testing.T) {
		base.ScriptCheckpoint = &scriptCheckpoint{Program: "different"}
		if _, err := recovery2703Projection(base, "helper", parked); err == nil {
			t.Fatal("overwrote an unrelated slot")
		}
		conflict := recovery2703Wire{aiActorSave: base, Recovery: parked}
		if conflict.inspect(now) != "invalid" {
			t.Fatal("accepted both recovery slots")
		}
		copy := *parked
		copy.Attempted = false
		base.ScriptCheckpoint = nil
		if _, err := recovery2703Projection(base, "helper", &copy); err == nil {
			t.Fatal("unmarked attempt was serialized")
		}
		conflict.aiActorSave, conflict.Recovery = base, &copy
		if conflict.inspect(now) != "invalid" {
			t.Fatal("unmarked attempt would allow another helper")
		}
	})
}

// Synthetic permission matrix only. Not a release runner, writer lock, or
// evidence that a real write/readback barrier exists on either server.
func TestResidentLegacyTakeoverGate2703(t *testing.T) {
	checklist := []string{"admissions_closed", "same_version_drained", "transactions_settled", "writes_committed", "active_and_offline_readback_clear", "exclusive_until_handover"}
	allow := func(evidence map[string]bool) bool {
		for _, name := range checklist {
			if !evidence[name] {
				return false
			}
		}
		return true
	}
	evidence := make(map[string]bool, len(checklist))
	for _, name := range checklist {
		evidence[name] = true
	}
	t.Run("all_accounted_for", func(t *testing.T) {
		if !allow(evidence) {
			t.Fatal("synthetic complete drain proof was rejected")
		}
	})
	for _, name := range checklist {
		t.Run("missing_"+name, func(t *testing.T) {
			delete(evidence, name)
			defer func() { evidence[name] = true }()
			if allow(evidence) {
				t.Fatal("unknown release evidence accepted")
			}
			evidence[name] = false
			if allow(evidence) {
				t.Fatal("negative release evidence accepted")
			}
		})
	}
}

// Integration fixture, not run in the lightweight source slice. It uses the
// real inventory and interpreter but runs neither the scheduler nor save.
func TestResidentRecoveryInventoryPrototype2703(t *testing.T) {
	for _, mode := range []string{"paid_free_continuation", "different_item", "changed_program", "invalid_lineup", "same_slot_pet_swap", "inexact_deadline"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, clock, _ := decisionResident(t, w, "")
				r := e.aiActor.resident
				root := checkpointScript(w)
				frame := &activities.Script{ID: "fixture-2703-bag-frame", Code: [][]string{{"delay", "1"}, {"ifitem", "空位", "=", "0", "+2"}, {"delay", "30000"}, {"end"}}}
				w.aiActors.scripts[frame.ID] = frame
				w.startResidentScript(e, root)
				run := r.script
				run.pc = 2
				if !run.call(frame, 1) {
					t.Fatal("parent did not enter its nested frame")
				}
				run.expires = clock.Add(17 * time.Millisecond)
				parent := w.residentScriptCheckpoint(e, run, false)
				if parent == nil || len(parent.Resident.Frames) != 2 || r.scriptCheckpoint != nil {
					t.Fatal("invalid parent fixture")
				}
				bagCondition := []string{"ifitem", "空位", "=", "0", "+2"}
				e.inv = &inventory{}
				const to, from = data.EquipSlots, data.ItemSlots - 1
				for i := to + 1; i < from; i++ {
					e.inv[i] = &Item{ID: 2418, QuestReward: true}
				}
				e.inv[to], e.inv[from] = &Item{ID: 1568, Pile: 2}, &Item{ID: 1568}
				if w.freeBagSlots(e) != 0 || w.inventoryPileLimit(e) < 3 {
					t.Fatal("fixture requires a full bag with one legal merge")
				}
				blocked, target, valid := w.residentScriptCondition(e, run, bagCondition[0], bagCondition[1:])
				if to, ok := frame.Jump(run.pc, target); !valid || !blocked || !ok || to != 3 {
					t.Fatal("the actual original condition did not select the full-bag exit")
				}
				gold, items, nstarts := e.char.Gold, e.inv.String(), len(historyKinds(e, "脚本开始"))
				battle, ride, originalPets := e.pets.Battle, e.pets.Ride, e.pets.Pets
				life, trans := e.char.ID, e.char.Trans
				g := recovery2703Gate{deadline: run.expires, proofUntil: clock.Add(9 * time.Millisecond), payment: recovery2703Paid}
				// The isolated driver owns the parked pointer. Do not use the
				// single ordinary checkpoint slot or wake the default scheduler.
				r.script = nil
				if mode == "different_item" {
					e.inv[from].ID = 2418
					items = e.inv.String()
				}
				if mode == "changed_program" {
					frame.Code[0] = []string{"end"}
				}
				if mode == "invalid_lineup" {
					e.pets.Battle = battle + 1
				}
				if mode == "same_slot_pet_swap" {
					e.pets.Pets[0] = &Pet{}
				}
				if mode == "inexact_deadline" {
					*clock = run.expires
				}
				ok := g.once(w.now, func() bool {
					if r.script != nil || r.scriptCheckpoint != nil || e.busy() || e.window != nil || e.follow != nil || e.bus != nil || e.party != nil || e.pets.Battle != battle || e.pets.Ride != ride || e.pets.Pets != originalPets || e.char.ID != life || e.char.Trans != trans || e.floor != parent.Floor || e.x != parent.X || e.y != parent.Y || run.pc != 1 || run.script != frame || !slices.Equal(frame.Code[1], bagCondition) {
						return false
					}
					problem, wait := w.residentCheckpointProblem(e, parent)
					return problem == "" && !wait
				}, func() recovery2703Payment { return recovery2703Paid }, func() int { return w.freeBagSlots(e) }, func() {
					// Use the native merge primitive on the two synthetic plain
					// piles only. The live cleanup helper also saves the actor.
					if *e.inv[to] == (Item{ID: 1568, Pile: 2}) && *e.inv[from] == (Item{ID: 1568}) {
						e.inv.mergePile(from, to, w.inventoryPileLimit(e))
					}
				}, func() bool {
					return !w.executeResidentScriptLine(e, run, "ifitem", bagCondition[1:]) && run.pc == 2
				})
				if !g.deadline.Equal(run.expires) || e.char.Gold != gold || len(historyKinds(e, "脚本开始")) != nstarts || r.script != nil || r.scriptCheckpoint != nil || run.entryID != root.ID || len(run.stack) != 1 || run.stack[0].script != root || run.stack[0].pc != 3 || run.script != frame {
					t.Fatal("deadline, assets, executor ownership or parent stack changed")
				}
				if mode == "paid_free_continuation" {
					if !ok || run.pc != 2 || w.freeBagSlots(e) != 1 || e.inv[to].count() != 3 || e.inv[from] != nil || !e.inv[to+1].QuestReward {
						t.Fatal("did not merge and cross the actual parent line")
					}
				} else if ok || run.pc != 1 || e.inv.String() != items {
					t.Fatal("rejected input moved the parent or inventory")
				}
			})
		})
	}
}

func TestResidentRecoveryProjectionAgainstCurrentWrites2703(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, clock, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		root := checkpointScript(w)
		child := &activities.Script{ID: "fixture-2703-save-child", Code: [][]string{{"delay", "1"}, {"end"}}}
		w.aiActors.scripts[child.ID] = child
		w.startResidentScript(e, root)
		r.script.pc, r.script.expires = 2, clock.Add(8*time.Second)
		parent := w.residentScriptCheckpoint(e, r.script, false)
		if parent == nil {
			t.Fatal("fixture parent is not checkpointable")
		}
		state := &recovery2703Envelope{Parent: parent, Deadline: r.script.expires, Attempted: true}
		r.script = nil
		w.startResidentScript(e, child)
		for _, phase := range []string{"active_child_snapshot", "child_paused_for_logout"} {
			if phase == "child_paused_for_logout" {
				if why := w.trySuspendResidentScript(e, "合成下线入口"); why != "" {
					t.Fatal(why)
				}
				if r.script != nil || r.scriptCheckpoint == nil {
					t.Fatal("normal logout pause did not choose the child")
				}
			}
			old := w.aiActorSnapshot(e, e.char)
			if old.ScriptCheckpoint == nil || old.ScriptCheckpoint.Program != child.ID {
				t.Fatalf("%s: old snapshot did not select child", phase)
			}
			proposed, err := recovery2703Projection(old, child.ID, state)
			if err != nil || proposed.ScriptCheckpoint != nil || proposed.Recovery.Parent != parent || proposed.Recovery.Parent.Resident.Frames[0].PC != 2 || !proposed.Recovery.Deadline.Equal(state.Deadline) {
				t.Fatalf("%s: parent overwritten or duplicated: %v", phase, err)
			}
		}
	})
}
