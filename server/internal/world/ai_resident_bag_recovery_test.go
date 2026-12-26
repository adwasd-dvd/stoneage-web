package world

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentBagRecoveryWorld2703(t *testing.T) {
	for _, tc := range []struct{ name, result string }{
		{"free", "crossed_original_step"}, {"paid_free_step", "crossed_original_step"},
		{"repeat_block", "crossed_original_step"}, {"no_opt_in", ""},
		{"no_actual_space", "no_actual_space"}, {"partial_would_not_free_slot", "no_actual_space"},
		{"changed_goal", "changed_parent"}, {"changed_script_version", "changed_parent"},
		{"changed_pet_in_same_slot", "changed_parent"}, {"expired_parent", "expired"},
		{"expired_proof", "expired"}, {"expired_intent", "expired"},
		{"unknown_payment", "unresolved_payment"}, {"changed_payment_evidence", "unresolved_payment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := *testWorldGame(t)
			g.Items = maps.Clone(g.Items) // never modify a shared data package
			const material = 2703000
			g.Items[material] = &data.ItemDef{ID: material, Name: "fixture-2703-plain-stack", Type: data.ItemOther, CanPile: true}
			w, _, _ := setupWithGame(t, &g)
			w.Do(func() {
				e, clock, _ := decisionResident(t, w, "")
				r := e.aiActor.resident
				r.intent = residentIntent{Goal: "fixture-parent-goal", Until: clock.Add(50 * time.Second)}
				root := checkpointScript(w)
				frame := &activities.Script{ID: "fixture-2703-world-frame", Title: "原空位检查", Code: [][]string{
					{"delay", "1"}, {"waititem", "空位", "1", "1"}, {"delay", "1000"}, {"goto", "-2"},
				}}
				w.aiActors.scripts[frame.ID] = frame
				e.inv = &inventory{}
				const to, from = data.EquipSlots, data.ItemSlots - 1
				for i := to + 1; i < from; i++ {
					e.inv[i] = &Item{ID: 2418, QuestReward: true}
				}
				e.inv[to+1] = &Item{ID: 13062, Uses: 1} // retain this specific ticket, including use count
				e.inv[to], e.inv[from] = &Item{ID: material, Pile: 2}, &Item{ID: material}
				limit := w.inventoryPileLimit(e)
				if w.freeBagSlots(e) != 0 || limit < 3 {
					t.Fatal("fixture requires a full bag and a legal native pile limit")
				}
				switch tc.name {
				case "no_actual_space":
					e.inv[from].QuestReward = true
				case "partial_would_not_free_slot":
					e.inv[to].Pile, e.inv[from].Pile = limit-1, 2
				}
				w.startResidentScript(e, root)
				run := r.script
				run.pc = 2
				if !run.call(frame, 1) {
					t.Fatal("fixture must have a nested original frame")
				}
				deadline := clock.Add(45 * time.Second)
				if tc.name == "expired_intent" {
					r.intent.Until = clock.Add(37 * time.Second)
				}
				run.expires = deadline
				proof := residentBagProof{known: tc.name != "unknown_payment", paid: tc.name == "paid_free_step", until: clock.Add(55 * time.Second), revision: 1}
				if tc.name == "expired_proof" {
					proof.until = clock.Add(39 * time.Second)
				}
				var gate *residentBagRecovery
				if tc.name != "no_opt_in" {
					var ticket *Item
					if proof.paid {
						ticket = e.inv[to+1]
					}
					gate = armResidentBagTestRecovery2703(w, e, &proof, ticket, from, to)
					if gate == nil || len(gate.parent.Resident.Frames) != 2 {
						t.Fatal("armed fixture must bind both frames")
					}
				}
				gold, bag := e.char.Gold, e.inv.String()
				starts, trials := len(historyKinds(e, "脚本开始")), w.aiActors.activeScriptTrials
				stack := slices.Clone(run.stack)
				floor, x, y := e.floor, e.x, e.y
				driveBlocked := func() {
					t.Helper()
					for want := 1; want <= residentScriptRetries; want++ {
						for ticks := 0; ticks < 10 && r.script == run && run.retries < want; ticks++ {
							w.stepResidentScript(e)
							*clock = clock.Add(time.Second)
						}
						if run.retries != want || run.pc != 1 || run.retryReason != residentBagWaitTimeout || run.retryFrame != run.residentScriptFrame ||
							e.char.Gold != gold || e.inv.String() != bag || (want < residentScriptRetries && (r.script != run || gate != nil && gate.parked)) {
							t.Fatalf("native wait #%d: retries=%d pc=%d active=%t reason=%q", want, run.retries, run.pc, r.script == run, run.retryReason)
						}
					}
				}
				driveBlocked()
				if gate == nil {
					if r.script != nil || r.scriptCheckpoint != nil {
						t.Fatal("unarmed native fifth failure changed behavior")
					}
					return
				}
				if !gate.parked || gate.used || r.script != run || r.scriptCheckpoint != nil || w.aiActors.activeScriptTrials != trials {
					t.Fatal("fifth native timeout did not park exactly the original active trial")
				}
				switch tc.name {
				case "changed_goal":
					r.intent.Goal = "fixture-new-goal"
				case "changed_script_version":
					frame.Code[0] = []string{"delay", "2"}
				case "changed_pet_in_same_slot":
					e.pets.Pets[0] = &Pet{}
				case "expired_parent":
					*clock = deadline
					// The other clocks are still live at this boundary.
				case "expired_proof":
					*clock = proof.until
				case "expired_intent":
					*clock = r.intent.Until
				case "changed_payment_evidence":
					proof.paid, proof.revision = true, proof.revision+1
				}
				ok := w.stepResidentScript(e)
				if gate.result != tc.result || gate.parked || !gate.used || run.entryID != root.ID || run.script != frame ||
					!slices.Equal(run.stack, stack) || !run.expires.Equal(deadline) || r.scriptCheckpoint != nil ||
					e.char.Gold != gold || e.floor != floor || e.x != x || e.y != y || len(historyKinds(e, "脚本开始")) != starts ||
					*e.inv[to+1] != (Item{ID: 13062, Uses: 1}) {
					t.Fatalf("wrong result or changed parent/assets: got=%q want=%q pc=%d", gate.result, tc.result, run.pc)
				}
				t.Logf("native_timeouts=%d result=%s pc=1→%d free=0→%d coin_delta=%d", residentScriptRetries, gate.result, run.pc, w.freeBagSlots(e), e.char.Gold-gold)
				if tc.result != "crossed_original_step" {
					if ok || r.script != nil || run.pc != 1 || e.inv.String() != bag || w.stepResidentScript(e) || w.aiActors.activeScriptTrials != trials-1 {
						t.Fatal("stopped recovery progressed, spent, or started again")
					}
					return
				}
				if !ok || r.script != run || run.pc != 2 || run.waitPC != -1 || w.freeBagSlots(e) != 1 ||
					e.inv[from] != nil || *e.inv[to] != (Item{ID: material, Pile: 3}) || w.aiActors.activeScriptTrials != trials {
					t.Fatal("one native merge must cross only the original read-only line")
				}
				for i := to + 2; i < from; i++ {
					if e.inv[i] == nil || *e.inv[i] != (Item{ID: 2418, QuestReward: true}) {
						t.Fatal("protected inventory changed")
					}
				}
				if tc.name == "repeat_block" {
					// Model new full-bag input after recovery. The retained stack
					// walks its own goto back to the same native wait; two more
					// legal piles exist, so a second remedy would be observable.
					e.inv[to], e.inv[from] = &Item{ID: material, Pile: 2}, &Item{ID: material}
					bag = e.inv.String()
					driveBlocked()
					if r.script != nil || gate.parked || w.freeBagSlots(e) != 0 || e.inv.String() != bag ||
						gate.result != "crossed_original_step" || w.aiActors.activeScriptTrials != trials-1 {
						t.Fatal("second blockage reused the remedy")
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("World recovered a panic during the fixture")
			}
		})
	}
}

// These regressions use the same already-running two-frame script and the
// native fifth timeout. A natural hole is made only after parking; for a
// late expiry, the clock changes only after the native write to the bag.
func TestResidentBagRecoveryFollowup2703(t *testing.T) {
	for _, tc := range []struct {
		name, mode, result, late string
		material, natural        int
		merged, changedProof     bool
	}{
		{name: "egg_1572_on", mode: "on", material: 1572, result: "no_actual_space"},
		{name: "egg_1583_on", mode: "on", material: 1583, result: "no_actual_space"},
		{name: "egg_1572_off", mode: "off", material: 1572, merged: true, result: "crossed_original_step"},
		{name: "egg_1583_off", mode: "off", material: 1583, merged: true, result: "crossed_original_step"},
		{name: "zero_legal_pair", mode: "on", merged: true, result: "crossed_original_step"},
		{name: "zero_no_pair", mode: "on", result: "no_actual_space"},
		{name: "natural_one", mode: "on", natural: 1, result: "crossed_original_step"},
		{name: "natural_two", mode: "on", natural: 2, result: "no_actual_space"},
		{name: "natural_one_changed_payment", mode: "on", natural: 1, changedProof: true, result: "unresolved_payment"},
		{name: "merge_then_parent_expires", mode: "on", late: "parent", merged: true, result: "expired"},
		{name: "merge_then_proof_expires", mode: "on", late: "proof", merged: true, result: "expired"},
		{name: "merge_then_intent_expires", mode: "on", late: "intent", merged: true, result: "expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := *testWorldGame(t)
			g.Items = maps.Clone(g.Items)
			material := tc.material
			if material == 0 {
				material = 2703000
				g.Items[material] = &data.ItemDef{ID: material, Name: "fixture-2703-plain-stack", Type: data.ItemOther, CanPile: true}
			} else if eggIngredientUse(g.Items[material]) == "" || !g.Items[material].CanPile {
				t.Fatal("expected the real stackable egg material")
			}
			w, _, _ := setupWithGame(t, &g)
			w.Do(func() {
				e, clock, _ := decisionResident(t, w, "")
				if err := w.EnableResidentWorkLedger(tc.mode); err != nil || w.residentLedgerMode().String() != tc.mode {
					t.Fatalf("fixture did not activate ledger mode %s: %v", tc.mode, err)
				}
				r := e.aiActor.resident
				r.intent = residentIntent{Goal: "fixture-parent-goal", Until: clock.Add(2 * time.Minute)}
				root := checkpointScript(w)
				frame := &activities.Script{ID: "fixture-2703-followup", Title: "原空位检查", Code: [][]string{
					{"delay", "1"}, {"waititem", "空位", "1", "1"}, {"delay", "1000"},
				}}
				w.aiActors.scripts[frame.ID] = frame
				const to, from = data.EquipSlots, data.ItemSlots - 1
				e.inv = &inventory{}
				for i := to + 1; i < from; i++ {
					e.inv[i] = &Item{ID: 2418, QuestReward: true}
				}
				e.inv[to+1] = &Item{ID: 13062, Uses: 1}
				e.inv[to], e.inv[from] = &Item{ID: material, Pile: 2}, &Item{ID: material, QuestReward: tc.name == "zero_no_pair"}
				if w.freeBagSlots(e) != 0 || w.inventoryPileLimit(e) < 3 {
					t.Fatal("expected full bag and two stacks that fit")
				}
				e.char.Items = e.inv.String()
				w.startResidentScript(e, root)
				run := r.script
				run.pc = 2
				if !run.call(frame, 1) {
					t.Fatal("expected a nested original frame")
				}
				deadline := clock.Add(2 * time.Minute)
				run.expires = deadline
				proof := residentBagProof{known: true, paid: true, until: deadline, revision: 1}
				if tc.late != "" {
					// Each case isolates one deadline; the other two stay live.
					run.expires, r.intent.Until, proof.until = deadline.Add(time.Minute), deadline.Add(time.Minute), deadline.Add(time.Minute)
					switch tc.late {
					case "parent":
						run.expires = deadline
					case "proof":
						proof.until = deadline
					case "intent":
						r.intent.Until = deadline
					}
				}
				stack, expiry := slices.Clone(run.stack), run.expires
				gate := armResidentBagTestRecovery2703(w, e, &proof, e.inv[to+1], from, to)
				if gate == nil || len(gate.parent.Resident.Frames) != 2 {
					t.Fatal("expected a bound two-frame checkpoint")
				}
				for want := 1; want <= residentScriptRetries; want++ {
					for ticks := 0; ticks < 10 && r.script == run && run.retries < want; ticks++ {
						w.stepResidentScript(e)
						*clock = clock.Add(time.Second)
					}
					if run.retries != want || run.pc != 1 || run.retryReason != residentBagWaitTimeout || w.freeBagSlots(e) != 0 ||
						gate.parked != (want == residentScriptRetries) || r.script != run || gate.used {
						t.Fatalf("native timeout %d did not leave the expected run", want)
					}
				}
				for i := 0; i < tc.natural; i++ {
					e.inv[to+2+i] = nil // an independent, already-observed inventory change
				}
				e.char.Items = e.inv.String()
				if tc.changedProof {
					proof.revision++
				}
				// Read either the live clock or the exact late deadline according
				// to the actual state of the source slot. No guessed call count.
				if tc.late != "" {
					w.now = func() time.Time {
						if e.inv[from] == nil {
							return deadline
						}
						return *clock
					}
				}
				before, src, dst := e.inv.String(), *e.inv[from], *e.inv[to]
				gold, ticket, payment := e.char.Gold, *e.inv[to+1], proof
				cross := tc.result == "crossed_original_step"
				ok := w.stepResidentScript(e)
				// First failure for post-write expiry should be stale publication,
				// not a later history assertion that masks it.
				if e.char.Items != e.inv.String() {
					t.Fatal("real bag changed without synchronizing character items")
				}
				if ok != cross || gate.result != tc.result || gate.parked || !gate.used || (r.script == run) != cross ||
					!slices.Equal(run.stack, stack) || run.script != frame || !run.expires.Equal(expiry) || r.scriptCheckpoint != nil ||
					e.char.Gold != gold || *e.inv[to+1] != ticket || proof != payment {
					t.Fatalf("wrong result or changed parent/assets: got=%q pc=%d, want=%q", gate.result, run.pc, tc.result)
				}
				if cross && (run.pc != 2 || run.waitPC != -1 || w.freeBagSlots(e) != 1) || !cross && run.pc != 1 {
					t.Fatalf("original PC must cross exactly once or not at all: %d", run.pc)
				}
				if tc.merged {
					if e.inv[from] != nil || *e.inv[to] != (Item{ID: material, Pile: 3}) || w.freeBagSlots(e) != 1 {
						t.Fatal("one complete merge must conserve both stacks")
					}
				} else if e.inv.String() != before || *e.inv[from] != src || *e.inv[to] != dst {
					t.Fatal("no merge was allowed on this path")
				}
				for i := to + 2; i < from; i++ {
					it := e.inv[i]
					if i < to+2+tc.natural && it != nil || i >= to+2+tc.natural && (it == nil || *it != (Item{ID: 2418, QuestReward: true})) {
						t.Fatal("untargeted inventory changed")
					}
				}
				if !cross {
					stops := historyKinds(e, "脚本暂停")
					if len(stops) == 0 || !strings.Contains(stops[len(stops)-1].Text, "未能接回") ||
						strings.Contains(stops[len(stops)-1].Text, "已合堆") != tc.merged {
						t.Fatal("stop history must distinguish a completed merge from a resumed original step")
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("World recovered a panic during the fixture")
			}
		})
	}
}

// Keep the same assertions runnable both before and after the opt-in proof
// takes a ticket witness. The old implementation does not use that witness.
func armResidentBagTestRecovery2703(w *World, e *entity, proof *residentBagProof, _ *Item, from, to int) *residentBagRecovery {
	return w.armResidentBagRecovery(e, proof, from, to)
}

func TestResidentBagRecoveryTicket2703(t *testing.T) {
	for _, tc := range []struct {
		name          string
		cross, merged bool
	}{
		{name: "paid_original_stays", cross: true, merged: true},
		{name: "paid_original_moved", cross: true},
		{name: "missing_ticket_frees_one"},
		{name: "same_value_replacement"},
		{name: "duplicate_same_id"},
		{name: "same_pointer_in_two_slots"},
		{name: "ticket_outside_bag"},
		{name: "original_uses_changed"},
		{name: "absent_at_arm_then_inserted"},
		{name: "paid_without_ticket_witness"},
		{name: "explicit_free", cross: true, merged: true},
		{name: "free_conflicts_with_ticket"},
		{name: "unknown_with_ticket"},
		{name: "late_replacement_after_publication", merged: true},
		{name: "repeat_handoff", cross: true, merged: true},
		{name: "rearm_claimed_proof", cross: true, merged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := *testWorldGame(t)
			g.Items = maps.Clone(g.Items)
			const material = 2703000
			g.Items[material] = &data.ItemDef{ID: material, Name: "fixture-2703-plain-stack", Type: data.ItemOther, CanPile: true}
			w, _, _ := setupWithGame(t, &g)
			w.Do(func() {
				e, clock, _ := decisionResident(t, w, "")
				r := e.aiActor.resident
				r.intent = residentIntent{Goal: "fixture-parent-goal", Until: clock.Add(2 * time.Minute)}
				root := checkpointScript(w)
				frame := &activities.Script{ID: "fixture-2703-ticket-frame", Title: "原空位检查", Code: [][]string{
					{"delay", "1"}, {"waititem", "空位", "1", "1"}, {"delay", "1000"},
				}}
				w.aiActors.scripts[frame.ID] = frame
				const to, from = data.EquipSlots, data.ItemSlots - 1
				e.inv = &inventory{}
				for i := to + 1; i < from; i++ {
					e.inv[i] = &Item{ID: 2418, QuestReward: true}
				}
				a := &Item{ID: 13062, Uses: 1}
				b := *a // same value, deliberately not the original instance
				e.inv[to+1] = a
				e.inv[to], e.inv[from] = &Item{ID: material, Pile: 2}, &Item{ID: material}
				newRun := func() *residentScriptRun {
					w.startResidentScript(e, root)
					run := r.script
					run.pc = 2
					if !run.call(frame, 1) {
						t.Fatal("expected a nested original frame")
					}
					run.expires = clock.Add(2 * time.Minute)
					return run
				}
				run := newRun()
				proof := residentBagProof{known: tc.name != "unknown_with_ticket", paid: tc.name != "explicit_free" && tc.name != "free_conflicts_with_ticket", until: run.expires, revision: 1}
				witness := a
				switch tc.name {
				case "absent_at_arm_then_inserted":
					e.inv[to+1] = &b
				case "explicit_free", "paid_without_ticket_witness":
					witness = nil
				}
				e.char.Items = e.inv.String()
				gate := armResidentBagTestRecovery2703(w, e, &proof, witness, from, to)
				if gate == nil || len(gate.parent.Resident.Frames) != 2 || w.freeBagSlots(e) != 0 || w.inventoryPileLimit(e) < 3 {
					t.Fatal("fixture needs a full bag, one legal pair and the original two frames")
				}
				gold, bag, initial := e.char.Gold, e.inv.String(), *e.inv
				stack, expiry, payment := slices.Clone(run.stack), run.expires, proof
				starts, stops := len(historyKinds(e, "脚本开始")), len(historyKinds(e, "脚本暂停"))
				for want := 1; want <= residentScriptRetries; want++ {
					for ticks := 0; ticks < 10 && r.script == run && run.retries < want; ticks++ {
						w.stepResidentScript(e)
						*clock = clock.Add(time.Second)
					}
					if run.retries != want || run.pc != 1 || run.retryReason != residentBagWaitTimeout ||
						gate.parked != (want == residentScriptRetries) || gate.used || r.script != run ||
						e.char.Gold != gold || e.inv.String() != bag || *e.inv != initial || proof != payment ||
						len(historyKinds(e, "脚本开始")) != starts || len(historyKinds(e, "脚本暂停")) != stops {
						t.Fatalf("native timeout %d changed the original step, inventory, evidence or history", want)
					}
				}
				switch tc.name {
				case "paid_original_moved":
					e.inv[to+1], e.inv[to+2] = nil, a // move A; unrelated filler went away
				case "missing_ticket_frees_one":
					e.inv[to+1] = nil
				case "same_value_replacement":
					e.inv[to+1] = &b
				case "duplicate_same_id":
					e.inv[to+2] = &b
				case "same_pointer_in_two_slots":
					e.inv[to+2] = a
				case "ticket_outside_bag":
					e.inv[to+1], e.inv[0] = nil, a
				case "original_uses_changed":
					a.Uses++
				case "absent_at_arm_then_inserted":
					e.inv[to+1] = a
				}
				e.char.Items = e.inv.String()
				bag, initial = e.char.Items, *e.inv
				original := *a
				lateChanged := false
				if tc.name == "late_replacement_after_publication" {
					w.now = func() time.Time {
						if !lateChanged && e.inv[from] == nil && e.char.Items == e.inv.String() {
							e.inv[to+1], lateChanged = &b, true
						}
						return *clock
					}
				}
				ok := w.stepResidentScript(e)
				if e.char.Items != e.inv.String() || e.char.Gold != gold || proof != payment || *a != original ||
					!slices.Equal(run.stack, stack) || run.script != frame || !run.expires.Equal(expiry) || r.scriptCheckpoint != nil {
					t.Fatal("recovery changed parent/assets/evidence or failed to publish the actual bag")
				}
				wantPC, wantResult := 1, "unresolved_payment"
				if tc.cross {
					wantPC, wantResult = 2, "crossed_original_step"
				}
				t.Logf("result=%s pc=%d merged=%t coin_delta=%d", gate.result, run.pc, gate.merged, e.char.Gold-gold)
				if ok != tc.cross || run.pc != wantPC || gate.result != wantResult || !gate.used || gate.parked ||
					(r.script == run) != tc.cross || gate.merged != tc.merged {
					t.Fatalf("want %s pc=%d merged=%t; got %s pc=%d merged=%t", wantResult, wantPC, tc.merged, gate.result, run.pc, gate.merged)
				}
				if tc.merged {
					if e.inv[from] != nil || e.inv[to] != initial[to] || *e.inv[to] != (Item{ID: material, Pile: 3}) || w.freeBagSlots(e) != 1 {
						t.Fatal("native write did not conserve both stacks")
					}
					initial[from] = nil
				} else if e.inv.String() != bag {
					t.Fatal("no inventory write was allowed")
				}
				if tc.name == "late_replacement_after_publication" {
					if !lateChanged {
						t.Fatal("did not drive the ticket replacement between the two checks")
					}
					initial[to+1] = &b
				}
				if *e.inv != initial || len(historyKinds(e, "脚本开始")) != starts {
					t.Fatal("recovery bought, used, or substituted an item, or started a fresh script")
				}
				history := historyKinds(e, "脚本暂停")
				if tc.cross {
					if len(history) != stops {
						t.Fatal("successful handoff wrote a false stop")
					}
				} else if len(history) != stops+1 || !strings.Contains(history[stops].Text, "未能接回原步 · unresolved_payment") ||
					strings.Contains(history[stops].Text, "已合堆") != tc.merged {
					t.Fatal("a stopped handoff must report the reason and whether a native write already happened")
				}
				switch tc.name {
				case "repeat_handoff":
					bag = e.inv.String()
					if w.stepResidentBagRecovery(e, run) || r.script != run || run.pc != 2 || gate.result != wantResult ||
						e.inv.String() != bag || *e.inv != initial || e.char.Gold != gold || len(historyKinds(e, "脚本暂停")) != stops {
						t.Fatal("repeated handoff changed progress, assets or history")
					}
				case "rearm_claimed_proof":
					w.finishResidentScript(e, "fixture ends original run", false)
					second := newRun()
					if armResidentBagTestRecovery2703(w, e, &proof, a, from, to) != nil || second.bagRecovery != nil || second.pc != 1 ||
						e.char.Gold != gold || *e.inv != initial {
						t.Fatal("a later eligible run accepted the same handoff proof")
					}
					fresh := residentBagProof{known: true, paid: true, until: second.expires, revision: 2}
					if armResidentBagTestRecovery2703(w, e, &fresh, a, from, to) == nil {
						t.Fatal("negative control did not reach an otherwise eligible arm")
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("World recovered a panic during the fixture")
			}
		})
	}
}
