package world

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Four independent Worlds use the same seed and parked parent. Only the paid
// witness and initial stock are seeded; every custody change uses World commands.
func TestResidentBagTicketCustody2703(t *testing.T) {
	const ticketID, materialID = 13062, 2703000
	const to, from, slot = data.EquipSlots, data.ItemSlots - 1, data.EquipSlots + 1
	const peerSpare, peerOriginal = data.EquipSlots, data.EquipSlots + 1
	const x, y = 65, 58
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("ticket custody fixture requires game data: %v", err)
	}
	g := *testWorldGame(t)
	g.Items = maps.Clone(g.Items)
	def := g.Items[ticketID]
	if def == nil || !def.CanPile || def.VanishDrop {
		t.Fatalf("need a stackable, ground-droppable ticket %d", ticketID)
	}
	g.Items[materialID] = &data.ItemDef{ID: materialID, Name: "fixture-2703-custody-material", Type: data.ItemOther, CanPile: true}

	for i, name := range []string{"self_round_trip", "peer_merge_split_round_trip", "in_bag_move", "checked_drop_rejected"} {
		t.Run(name, func(t *testing.T) {
			w, db, _ := setupWithGame(t, &g)
			c := newChar(t, db, "fixture-custody-peer", fishingVillage, x, y)
			w.Enter(c, &fakeClient{})
			peerID := int(c.ID)
			var e, peer *entity
			var run *residentScriptRun
			var gate *residentBagRecovery
			var a, spare *Item
			var aValue Item
			var proof residentBagProof
			var id, gold, peerGold, face, gx, gy, seq int
			var guard string
			var action int
			atOrigin := func(p *entity) bool { return p.floor == fishingVillage && p.x == x && p.y == y }
			stillParked := func() bool {
				return w.players[id] == e && w.players[peerID] == peer && atOrigin(e) && atOrigin(peer) && e.act == action && e.char.Gold == gold && peer.char.Gold == peerGold &&
					e.char.Items == e.inv.String() && peer.char.Items == peer.inv.String() && e.aiActor.resident.script == run &&
					run.pc == 1 && gate.parked && !gate.used
			}
			tickets := func(p *entity) int {
				n := 0
				for _, it := range p.inv {
					if it != nil && it.ID == ticketID {
						n += it.count()
					}
				}
				return n
			}
			wantSlot := slot
			if !t.Run("custody_preconditions", func(pre *testing.T) {
				check := func(stage string, f func() bool) {
					pre.Helper()
					ok := false
					w.Do(func() { ok = f() })
					if !ok {
						pre.Fatalf("fixture precondition at %s (World panics=%d)", stage, w.Panics())
					}
				}
				check("parked two-frame original wait", func() bool {
					var clock *time.Time
					e, clock, _ = decisionResident(t, w, "")
					w.placeOnFloor(e, fishingVillage, x, y, e.dir)
					peer = w.players[peerID]
					dx, dy, ok := w.dropTile(e, false, "item", "gold")
					if !ok || peer == nil || peer == e || !atOrigin(peer) || peer.busy() || e.busy() {
						return false
					}
					face = slices.Index(MOVE[:], [2]int{dx - x, dy - y})
					if face < 0 || len(w.groundAt(fishingVillage, dx, dy)) != 0 {
						return false
					}
					gx, gy, seq = dx, dy, w.groundSeq
					a, spare = w.newItem(def), w.newItem(def)
					if a == spare || *a != *spare || a.count() != 1 || w.addItem(peer.inv, spare) != peerSpare {
						return false
					}
					aValue, guard = *a, a.dropGuard()
					peer.char.Items = peer.inv.String()
					r := e.aiActor.resident
					deadline := clock.Add(2 * time.Minute)
					r.intent = residentIntent{Goal: "fixture-parent-goal", Until: deadline}
					root := checkpointScript(w)
					child := &activities.Script{ID: "fixture-2703-custody-frame", Title: "原空位检查", Code: [][]string{
						{"delay", "1"}, {"waititem", "空位", "1", "1"}, {"delay", "1000"},
					}}
					w.aiActors.scripts[child.ID] = child
					e.inv = &inventory{}
					for j := to; j < data.ItemSlots; j++ {
						e.inv[j] = &Item{ID: 2418, QuestReward: true}
					}
					e.inv[slot] = a
					e.inv[to], e.inv[from] = &Item{ID: materialID, Pile: 2}, &Item{ID: materialID}
					e.char.Items = e.inv.String()
					w.startResidentScript(e, root)
					run = r.script
					run.pc = 2
					if !run.call(child, 1) {
						return false
					}
					run.expires = deadline
					proof = residentBagProof{known: true, paid: true, until: deadline, revision: 1, ticket: a}
					gate = w.armResidentBagRecovery(e, &proof, from, to)
					if gate == nil || len(gate.parent.Resident.Frames) != 2 || !gate.paymentKnown(e.inv) ||
						w.freeBagSlots(e) != 0 || w.inventoryPileLimit(e) < 3 || w.inventoryPileLimit(peer) < 3 {
						return false
					}
					for j := 0; j < 10*residentScriptRetries && r.script == run && !gate.parked; j++ {
						w.stepResidentScript(e)
						*clock = clock.Add(time.Second)
					}
					id, gold, peerGold, action = e.id, e.char.Gold, peer.char.Gold, e.act
					return r.script == run && run.pc == 1 && run.retries == residentScriptRetries && gate.parked && !gate.used
				})
				w.ItemMove(id, from, to)
				check("unrelated merge frees one slot", func() bool {
					return stillParked() && w.groundSeq == seq && e.inv[slot] == a && *a == aValue && e.inv[from] == nil &&
						e.inv[to] != nil && e.inv[to].ID == materialID && e.inv[to].count() == 3 && w.freeBagSlots(e) == 1
				})
				// Record actual objects, not a reply/epoch. Commands run outside Do.
				ground := func(stage string, owner *entity, it *Item) *Item {
					pre.Helper()
					var got *Item
					seq++
					check(stage, func() bool {
						objects := w.groundAt(fishingVillage, gx, gy)
						o := w.floors[fishingVillage][groundIDBase+seq]
						if !stillParked() || w.groundSeq != seq || len(objects) != 1 || o == nil || objects[0] != o ||
							o.ground == nil || o.kind != "item" || o.ground.owner != owner.char.ID {
							return false
						}
						got = o.ground.item
						return got != nil && got.ID == ticketID && got.count() == 1 && (it == nil || got == it)
					})
					return got
				}
				picked := func() bool {
					return stillParked() && w.groundSeq == seq && w.floors[fishingVillage][groundIDBase+seq] == nil &&
						len(w.groundAt(fishingVillage, gx, gy)) == 0
				}
				switch i {
				case 0, 1:
					w.ItemDrop(id, slot)
					ground("resident drops the whole original", e, a)
					check("original is out of both bags", func() bool {
						return stillParked() && e.inv[slot] == nil && tickets(e) == 0 && tickets(peer) == 1
					})
					if i == 1 {
						w.PickUp(peerID, face)
						check("peer picks up original beside spare", func() bool {
							return picked() && peer.inv[peerOriginal] == a && *a == aValue && peer.inv[peerSpare] == spare &&
								tickets(peer) == 2 && tickets(e) == 0
						})
						w.ItemMove(peerID, peerSpare, peerOriginal)
						check("peer merges spare into original", func() bool {
							return picked() && peer.inv[peerSpare] == nil && peer.inv[peerOriginal] == a && a.count() == 2 &&
								tickets(peer) == 2 && tickets(e) == 0
						})
						w.ItemDrop(peerID, peerOriginal)
						one := ground("peer splits one unit to ground", peer, nil)
						check("split unit differs from the retained original", func() bool {
							return one != a && one != spare && peer.inv[peerOriginal] == a && *a == aValue &&
								tickets(peer) == 1 && tickets(e) == 0
						})
						w.PickUp(peerID, face) // Clear the split from the tile, not from the economy.
						check("peer keeps the split unit separately", func() bool {
							return picked() && peer.inv[peerSpare] == one && peer.inv[peerOriginal] == a && tickets(peer) == 2
						})
						w.ItemDrop(peerID, peerOriginal)
						ground("peer sets down the whole original for return", peer, a)
						check("neither bag holds the returning original", func() bool {
							return stillParked() && peer.inv[peerOriginal] == nil && peer.inv[peerSpare] == one &&
								tickets(e) == 0 && tickets(peer) == 1
						})
					}
					w.PickUp(id, face)
					check("original returns unchanged to its initial slot", func() bool {
						return picked() && e.inv[slot] == a && *a == aValue && w.freeBagSlots(e) == 1
					})
				case 2:
					w.ItemMove(id, slot, from)
					wantSlot = from
				case 3:
					var before []int
					check("legal drop tile before stale request", func() bool {
						before = slices.Clone(e.dropCounts)
						return w.tileFree(fishingVillage, gx, gy, "item", "gold") && guard != "" && a.count() == 1
					})
					w.CheckedItemDrop(id, slot, guard, 2) // correct fingerprint, wrong count
					check("rejected command never removes original", func() bool {
						return stillParked() && w.groundSeq == seq && e.inv[slot] == a && *a == aValue && slices.Equal(e.dropCounts, before)
					})
				}
				check("identical payment inputs and one free slot at handoff", func() bool {
					return stillParked() && w.groundSeq == seq && len(w.groundAt(fishingVillage, gx, gy)) == 0 &&
						w.freeBagSlots(e) == 1 && e.inv[wantSlot] == a && *a == aValue && tickets(e) == 1 && tickets(peer) == 1
				})
			}) {
				return
			}
			// Record immutable values in the same World turn. Pointers below
			// are identity tokens only; diagnostics do not dereference them.
			type sample struct {
				bags                           [2]inventory
				liveItems, savedItems          [2]string
				gold, ticketCounts             [2]int
				ground                         []*entity
				groundSeq                      int
				positions                      [2][3]int
				action                         int
				owner                          *residentScriptRun
				frame                          residentScriptFrame
				stack                          []residentScriptFrame
				expires, waitUntil             time.Time
				waitPC, retries, starts, stops int
				checkpoint                     *scriptCheckpoint
				result                         string
				used, parked, merged           bool
			}
			const attempts = 5
			var before, first sample
			var firstOK, collected bool
			var replay [attempts]struct {
				ok    bool
				state sample
			}
			w.Do(func() {
				r := e.aiActor.resident
				read := func() sample {
					return sample{
						bags: [2]inventory{*e.inv, *peer.inv}, liveItems: [2]string{e.inv.String(), peer.inv.String()},
						savedItems: [2]string{e.char.Items, peer.char.Items}, gold: [2]int{e.char.Gold, peer.char.Gold},
						ticketCounts: [2]int{tickets(e), tickets(peer)}, ground: slices.Clone(w.groundAt(fishingVillage, gx, gy)), groundSeq: w.groundSeq,
						positions: [2][3]int{{e.floor, e.x, e.y}, {peer.floor, peer.x, peer.y}}, action: e.act,
						owner: r.script, frame: run.residentScriptFrame, stack: slices.Clone(run.stack), expires: run.expires,
						waitPC: run.waitPC, waitUntil: run.waitUntil, retries: run.retries,
						starts: len(historyKinds(e, "脚本开始")), stops: len(historyKinds(e, "脚本暂停")), checkpoint: r.scriptCheckpoint,
						result: gate.result, used: gate.used, parked: gate.parked, merged: gate.merged,
					}
				}
				before = read()
				firstOK = w.stepResidentScript(e)
				first = read()
				for j := range replay {
					replay[j].ok = w.stepResidentBagRecovery(e, run)
					replay[j].state = read()
				}
				collected = true
			})
			if w.Panics() != 0 || !collected {
				t.Fatalf("custody observations incomplete (World panics=%d)", w.Panics())
			}

			// Each comparison is evaluated even if a prior one fails.
			record := func(diff *[]string, same bool, field string) {
				if !same {
					*diff = append(*diff, field)
				}
			}
			// Path bits encode failed assertions only, never sampled values.
			bit := func(failed bool) byte {
				if failed {
					return '1'
				}
				return '0'
			}
			assetDiff := func(got, want sample) (diff []string, bits []byte) {
				check := func(same bool, field string) {
					bits = append(bits, bit(!same))
					record(&diff, same, field)
				}
				check(got.bags[0] == want.bags[0], "resident_bag_instances")
				check(got.bags[1] == want.bags[1], "peer_bag_instances")
				check(got.liveItems[0] == want.liveItems[0], "resident_bag_values")
				check(got.liveItems[1] == want.liveItems[1], "peer_bag_values")
				check(got.savedItems[0] == want.savedItems[0], "resident_saved_items")
				check(got.savedItems[1] == want.savedItems[1], "peer_saved_items")
				check(got.gold[0] == want.gold[0], "resident_gold")
				check(got.gold[1] == want.gold[1], "peer_gold")
				check(got.ticketCounts == want.ticketCounts, "ticket_counts")
				check(got.groundSeq == want.groundSeq, "ground_sequence")
				check(slices.Equal(got.ground, want.ground), "drop_tile_objects")
				check(got.merged == want.merged, "bag_remedy_write")
				return diff, bits
			}
			parentDiff := func(got, want sample) (diff []string) {
				record(&diff, got.positions[0] == want.positions[0], "resident_position")
				record(&diff, got.positions[1] == want.positions[1], "peer_position")
				record(&diff, got.action == want.action, "resident_action")
				record(&diff, got.frame.script == want.frame.script, "script")
				record(&diff, slices.Equal(got.stack, want.stack), "stack")
				record(&diff, got.expires.Equal(want.expires), "expires")
				record(&diff, got.starts == want.starts, "script_start_count")
				record(&diff, got.checkpoint == want.checkpoint, "checkpoint")
				return diff
			}
			replayDiff := func(got, want sample) []string {
				diff := parentDiff(got, want)
				record(&diff, got.owner == want.owner, "active_owner")
				record(&diff, got.frame == want.frame, "original_frame")
				record(&diff, got.waitPC == want.waitPC, "wait_pc")
				record(&diff, got.waitUntil.Equal(want.waitUntil), "wait_until")
				record(&diff, got.retries == want.retries, "retries")
				record(&diff, got.result == want.result, "result")
				record(&diff, got.used == want.used, "used")
				record(&diff, got.parked == want.parked, "parked")
				record(&diff, got.stops == want.stops, "script_pause_count")
				return diff
			}

			// The old conservation oracle uses pre-handoff assets and parent,
			// not whether the first handoff was correct. Preserve it separately.
			original := before
			original.liveItems = before.savedItems
			original.gold = [2]int{gold, peerGold}
			original.ground, original.groundSeq = nil, seq
			original.positions = [2][3]int{{fishingVillage, x, y}, {fishingVillage, x, y}}
			original.action, original.checkpoint, original.merged = action, nil, false
			// Fixed handoff bit order: parent, return, frame/PC, reason,
			// active owner, wait PC, used, parked. Owner and wait PC are
			// success-only assertions; their bits are zero in rejection arms.
			handoff := parentDiff(first, original)
			handoffBits := []byte{bit(len(handoff) != 0)}
			firstCheck := func(same bool, field string) {
				handoffBits = append(handoffBits, bit(!same))
				record(&handoff, same, field)
			}
			if i < 2 {
				firstCheck(!firstOK, "return_must_be_false")
				firstCheck(first.frame == before.frame, "must_not_advance_pc1")
				firstCheck(first.result == "unresolved_payment", "unresolved_payment_required")
				handoffBits = append(handoffBits, '0', '0')
			} else {
				firstCheck(firstOK, "return_must_be_true")
				firstCheck(first.frame.pc == 2, "must_advance_exactly_one_step")
				firstCheck(first.result == "crossed_original_step", "crossed_original_step_required")
				firstCheck(first.owner == run, "must_keep_active_owner")
				firstCheck(first.waitPC == -1, "must_clear_wait_pc")
			}
			firstCheck(first.used, "must_mark_used")
			firstCheck(!first.parked, "must_leave_parked_phase")
			firstAssets, firstAssetBits := assetDiff(first, original)
			// Pack the first listed failure as the most significant bit in each
			// group. The path contains 8 + 12 + 5*7 booleans, not observations.
			pack := func(bits []byte) uint16 {
				var mask uint16
				for _, b := range bits {
					mask = mask<<1 | uint16(b-'0')
				}
				return mask
			}
			diagnosticName := fmt.Sprintf("d_%02x_%03x", pack(handoffBits), pack(firstAssetBits))
			var details [attempts]struct {
				progress, assets [3][]string // original, first, previous
			}
			previous := first
			for j, trial := range replay {
				legacy := parentDiff(trial.state, original)
				sinceFirst := replayDiff(trial.state, first)
				newDiff := replayDiff(trial.state, previous)
				legacyAssets, _ := assetDiff(trial.state, original)
				sinceFirstAssets, _ := assetDiff(trial.state, first)
				newAssets, _ := assetDiff(trial.state, previous)
				// Progress (original, first, previous), assets (same three
				// baselines), then return. Capture state bits before adding
				// the old return diagnostic to both progress detail lists.
				bits := []byte{bit(len(legacy) != 0), bit(len(sinceFirst) != 0), bit(len(newDiff) != 0),
					bit(len(legacyAssets) != 0), bit(len(sinceFirstAssets) != 0), bit(len(newAssets) != 0), bit(trial.ok)}
				record(&sinceFirst, !trial.ok, "replay_must_return_false")
				record(&newDiff, !trial.ok, "replay_must_return_false")
				diagnosticName += fmt.Sprintf("_%02x", pack(bits))
				details[j].progress = [3][]string{legacy, sinceFirst, newDiff}
				details[j].assets = [3][]string{legacyAssets, sinceFirstAssets, newAssets}
				previous = trial.state
			}
			// Keep the original errors but emit only one diagnostic terminal
			// path for this arm. A failure must not short-circuit later reports.
			t.Run(diagnosticName, func(t *testing.T) {
				t.Logf("first handoff: pc=%d->%d ok=%v result=%q waitPC=%d ownerRetained=%v used=%v parked=%v",
					before.frame.pc, first.frame.pc, firstOK, first.result, first.waitPC, first.owner == run, first.used, first.parked)
				if len(handoff) != 0 {
					t.Errorf("first handoff mismatches=%v: pc=%d->%d ok=%v result=%q", handoff, before.frame.pc, first.frame.pc, firstOK, first.result)
				}
				t.Logf("first assets: original slot=%d tickets=%v->%v gold=%v->%v merged=%v", wantSlot,
					before.ticketCounts, first.ticketCounts, before.gold, first.gold, first.merged)
				if len(firstAssets) != 0 {
					t.Errorf("first handoff changed assets or ground: %v", firstAssets)
				}
				for j, detail := range details {
					legacy, sinceFirst, newDiff := detail.progress[0], detail.progress[1], detail.progress[2]
					legacyAssets, sinceFirstAssets, newAssets := detail.assets[0], detail.assets[1], detail.assets[2]
					if len(legacy) != 0 || len(sinceFirst) != 0 || len(newDiff) != 0 {
						t.Errorf("replay %d: parent/original=%v progress/since-first=%v progress/this-call=%v", j+1, legacy, sinceFirst, newDiff)
					} else {
						t.Logf("replay %d: progress unchanged against both baselines", j+1)
					}
					if len(legacyAssets) != 0 || len(sinceFirstAssets) != 0 || len(newAssets) != 0 {
						t.Errorf("replay %d: assets/original=%v assets/since-first=%v assets/this-call=%v", j+1, legacyAssets, sinceFirstAssets, newAssets)
					} else {
						t.Logf("replay %d: assets unchanged against both baselines", j+1)
					}
				}
			})
		})
	}
}

// The four parked arms above keep their original end-to-end assertions. Probe
// the commit point separately, including the interval before park and controls
// that must not poison a different witness or introduce one for ordinary play.
func TestResidentBagTicketDropScope2703(t *testing.T) {
	const slot, other = data.EquipSlots, data.EquipSlots + 1
	const x, y = 65, 58
	const ticketID, otherID = 2703001, 2703002
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("ticket drop scope fixture requires game data: %v", err)
	}
	g := *testWorldGame(t)
	g.Items = maps.Clone(g.Items)
	for _, id := range []int{ticketID, otherID} {
		g.Items[id] = &data.ItemDef{ID: id, Name: "fixture-2703-drop-scope", Type: data.ItemOther}
	}
	for _, tc := range []struct {
		name                string
		bind, paid          bool
		blocked, sameIDCopy bool
		dropSlot            int
	}{
		{name: "bound_before_park", bind: true, paid: true, dropSlot: slot},
		{name: "no_drop_tile", bind: true, paid: true, blocked: true, dropSlot: slot},
		{name: "unrelated_item", bind: true, paid: true, dropSlot: other},
		{name: "same_id_other_instance", bind: true, paid: true, sameIDCopy: true, dropSlot: other},
		{name: "unbound_run", dropSlot: slot},
		{name: "explicit_free", bind: true, dropSlot: slot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setupWithGame(t, &g)
			var e *entity
			var run *residentScriptRun
			var gate *residentBagRecovery
			var ticket, dropped *Item
			var original Item
			var proof, proofBefore residentBagProof
			var id, seq, gold, face int
			var guard string
			check := func(stage string, f func() bool) {
				t.Helper()
				ok := false
				w.Do(func() { ok = f() })
				if !ok || w.Panics() != 0 {
					t.Fatalf("drop scope: %s (World panics=%d)", stage, w.Panics())
				}
			}
			unchangedParent := func() bool {
				return e.aiActor.resident.script == run && run.pc == 1 && run.bagRecovery == gate &&
					(gate == nil || !gate.parked && !gate.used) && proof == proofBefore &&
					e.char.Gold == gold && e.char.Items == e.inv.String() && *ticket == original
			}
			check("arm an active original or leave the run unbound", func() bool {
				var clock *time.Time
				e, clock, _ = decisionResident(t, w, "")
				w.placeOnFloor(e, fishingVillage, x, y, e.dir)
				if e.busy() || e.floor != fishingVillage || e.x != x || e.y != y {
					return false
				}
				e.inv = &inventory{}
				ticket = w.newItem(g.Items[ticketID])
				original = *ticket
				e.inv[slot], e.inv[other] = ticket, w.newItem(g.Items[otherID])
				deadline := clock.Add(2 * time.Minute)
				r := e.aiActor.resident
				r.intent = residentIntent{Goal: "fixture-parent-goal", Until: deadline}
				p := checkpointScript(w)
				p.Code[1] = []string{"waititem", "空位", "1", "1"}
				w.startResidentScript(e, p)
				run = r.script
				run.pc, run.expires = 1, deadline
				if tc.bind {
					proof = residentBagProof{known: true, paid: tc.paid, until: deadline, revision: 1}
					if tc.paid {
						proof.ticket = ticket
					}
					gate = w.armResidentBagRecovery(e, &proof, slot, other)
					if gate == nil || !gate.paymentKnown(e.inv) {
						return false
					}
				}
				if tc.sameIDCopy {
					// Distinct object enters after arm; final uniqueness is
					// restored by dropping that object, not the original.
					e.inv[other] = w.newItem(g.Items[ticketID])
					if e.inv[other] == ticket || *e.inv[other] != original || gate.paymentKnown(e.inv) {
						return false
					}
				}
				dx, dy, ok := w.dropTile(e, false, "item", "gold")
				if !ok || len(w.groundAt(e.floor, dx, dy)) != 0 {
					return false
				}
				face = slices.Index(MOVE[:], [2]int{dx - x, dy - y})
				if tc.blocked {
					for _, m := range MOVE {
						if w.tileFree(e.floor, x+m[0], y+m[1], "item", "gold") {
							w.putGround(e.floor, x+m[0], y+m[1], "gold", "fixture blocker", goldSmall, &ground{gold: 1})
						}
					}
					if _, _, ok := w.dropTile(e, false, "item", "gold"); ok {
						return false
					}
				}
				dropped = e.inv[tc.dropSlot]
				guard = dropped.dropGuard()
				proofBefore = proof
				e.char.Items = e.inv.String()
				id, seq, gold = e.id, w.groundSeq, e.char.Gold
				return face >= 0 && guard != "" && dropped.count() == 1 && len(e.dropCounts) == 0 && unchangedParent()
			})
			w.CheckedItemDrop(id, tc.dropSlot, guard, 1)
			check("check real removal, receipt and witness", func() bool {
				if !unchangedParent() {
					return false
				}
				if tc.blocked {
					return w.groundSeq == seq && len(e.dropCounts) == 0 && e.inv[slot] == ticket && gate.paymentKnown(e.inv)
				}
				o := w.floors[e.floor][groundIDBase+seq+1]
				if w.groundSeq != seq+1 || o == nil || o.ground == nil || o.ground.item != dropped ||
					o.ground.owner != e.char.ID || o.kind != "item" || e.inv[tc.dropSlot] != nil ||
					len(e.dropCounts) != data.ItemSlots || e.dropCounts[tc.dropSlot] != 1 {
					return false
				}
				return gate == nil || gate.paymentKnown(e.inv) == (!tc.paid || dropped != ticket)
			})
			if tc.name == "bound_before_park" {
				w.PickUp(id, face)
				check("return the same pointer and value before park, without restoring the witness", func() bool {
					return unchangedParent() && w.groundSeq == seq+1 && w.floors[e.floor][groundIDBase+seq+1] == nil &&
						e.inv[slot] == ticket && residentBagHasOriginalTicket(e.inv, ticket) && !gate.paymentKnown(e.inv)
				})
			}
		})
	}
}
