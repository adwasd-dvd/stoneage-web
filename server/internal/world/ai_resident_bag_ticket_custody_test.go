package world

import (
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
			check := func(stage string, f func() bool) {
				t.Helper()
				ok := false
				w.Do(func() { ok = f() })
				if !ok {
					t.Fatalf("fixture precondition at %s (World panics=%d)", stage, w.Panics())
				}
			}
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
			w.ItemMove(id, from, to)
			check("unrelated merge frees one slot", func() bool {
				return stillParked() && w.groundSeq == seq && e.inv[slot] == a && *a == aValue && e.inv[from] == nil &&
					e.inv[to] != nil && e.inv[to].ID == materialID && e.inv[to].count() == 3 && w.freeBagSlots(e) == 1
			})
			// Record actual objects, not a reply/epoch. Commands run outside Do.
			ground := func(stage string, owner *entity, it *Item) *Item {
				t.Helper()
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
			wantSlot := slot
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
			w.Do(func() {
				r := e.aiActor.resident
				bags, saved := [2]inventory{*e.inv, *peer.inv}, [2]string{e.char.Items, peer.char.Items}
				frame, stack, expires := run.residentScriptFrame, slices.Clone(run.stack), run.expires
				starts := len(historyKinds(e, "脚本开始"))
				conserved := func() bool {
					return *e.inv == bags[0] && *peer.inv == bags[1] && e.inv.String() == saved[0] && peer.inv.String() == saved[1] &&
						e.char.Items == saved[0] && peer.char.Items == saved[1] && e.char.Gold == gold && peer.char.Gold == peerGold &&
						w.groundSeq == seq && len(w.groundAt(fishingVillage, gx, gy)) == 0 && atOrigin(e) && atOrigin(peer) && e.act == action &&
						run.script == frame.script && slices.Equal(run.stack, stack) && run.expires.Equal(expires) &&
						len(historyKinds(e, "脚本开始")) == starts && r.scriptCheckpoint == nil && !gate.merged
				}
				ok := w.stepResidentScript(e)
				t.Logf("first handoff: pc=%d ok=%v result=%q; original slot=%d, tickets=%d/%d, gold=%d/%d",
					run.pc, ok, gate.result, wantSlot, tickets(e), tickets(peer), e.char.Gold, peer.char.Gold)
				// Keep red failures non-fatal so the same run checks replay below.
				if i < 2 {
					if ok || run.residentScriptFrame != frame || gate.result != "unresolved_payment" || !gate.used || gate.parked {
						t.Errorf("a successful exit from the bag must not advance PC 1: pc=%d ok=%v result=%q", run.pc, ok, gate.result)
					}
				} else if !ok || r.script != run || run.pc != 2 || run.waitPC != -1 || gate.result != "crossed_original_step" || !gate.used || gate.parked {
					t.Errorf("an in-bag move or rejected drop must still advance exactly one step: pc=%d ok=%v result=%q", run.pc, ok, gate.result)
				}
				if !conserved() {
					t.Error("first handoff changed assets, ground or parent state")
				}
				owner, after, waitPC, until, retries := r.script, run.residentScriptFrame, run.waitPC, run.waitUntil, run.retries
				result, used, parked := gate.result, gate.used, gate.parked
				stops := len(historyKinds(e, "脚本暂停"))
				for j := 1; j <= 5; j++ {
					if w.stepResidentBagRecovery(e, run) || !conserved() || r.script != owner || run.residentScriptFrame != after ||
						run.waitPC != waitPC || !run.waitUntil.Equal(until) || run.retries != retries || gate.result != result ||
						gate.used != used || gate.parked != parked || len(historyKinds(e, "脚本暂停")) != stops {
						t.Errorf("handoff replay %d changed progress, history or assets", j)
					}
				}
				t.Log("handoff replay checked 5 attempts")
			})
			if w.Panics() != 0 {
				t.Fatal("World recovered a panic during ticket custody fixture")
			}
		})
	}
}
