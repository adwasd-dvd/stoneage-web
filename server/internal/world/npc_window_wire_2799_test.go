package world

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Check both the unchanged business identity and the client's presentation
// identity. When a transcript already consumed the packet, read its unique
// counterpart from World instead of sending the old static business number.
func windowWire2799(t *testing.T, w *World, id, npc, business, observed int) int {
	t.Helper()
	seq := 0
	w.Do(func() {
		if p := w.players[id]; p != nil && p.window != nil && p.window.npc == npc &&
			p.window.seq == business && p.window.closeOnly {
			seq = p.window.wireSeq
		}
	})
	if seq == 0 || seq == business || observed != -1 && observed != seq {
		t.Fatalf("NPC %d: business page %d not bound to its wire seq (got %d, observed %d)", npc, business, seq, observed)
	}
	return seq
}

func TestTargetedShopExplicitDiscard2799(t *testing.T) {
	w, p, n, other, cl, _, now := npcTalkFixture2799()
	p.pets = &petBag{Battle: -1, Ride: -1}
	w.fam = &Families{}
	w.saves = make(chan func(), 8) // record, don't perform persistence for this synthetic in-memory character
	reply := func(id, seq, button int, data string) { w.answerClientNpcWindow(p.id, id, seq, button, data) }
	open := func() *proto.ShopWindow {
		t.Helper()
		w.talkFromClient(p, n.id, "hi")
		m, ok := find[*proto.ShopWindow](cl.take())
		if !ok || m.Mode != "buy" || !m.CancelOnClose || m.Seq == seqShopBuy || m.Seq == 0 ||
			p.window == nil || p.window.seq != seqShopBuy || p.window.clientSeq() != m.Seq || len(m.Items) == 0 || m.Items[0].Price != 49 {
			t.Fatalf("expected a new bound purchase page with the fixture price, got %+v", m)
		}
		return m
	}
	first := open()
	before := takeTalkLedger2799(p)
	reply(other.id, first.Seq, 0, "")
	reply(n.id, seqShopBuy, 0, "")
	w.answerClientNpcWindow(2, n.id, first.Seq, 0, "")
	if p.window == nil || p.window.wireSeq != first.Seq || len(cl.take()) != 0 || takeTalkLedger2799(p) != before {
		t.Fatal("wrong NPC, wrong character, or internal sequence closed the first window")
	}
	// Measure from the last admitted Talk; closing neither grants nor
	// consumes a Talk once the original 500ms gate expires.
	*now = now.Add(500 * time.Millisecond)
	reply(n.id, first.Seq, 0, "")
	reply(n.id, first.Seq, 0, "")
	w.talkFromClient(p, n.id, "hi")
	if p.window != nil || len(cl.take()) != 0 || takeTalkLedger2799(p) != before {
		t.Fatal("discard is silent, idempotent, and does not bypass the 500ms gate or change the ledger")
	}
	*now = now.Add(time.Millisecond)
	second := open()
	if second.Seq == first.Seq {
		t.Fatal("reopening a buy list reused the first presentation")
	}
	*now = now.Add(501 * time.Millisecond)
	w.talkFromClient(p, n.id, "hi")
	if len(cl.take()) != 0 || p.window == nil || p.window.wireSeq != second.Seq {
		t.Fatal("elapsed 501ms with a real open window must not reopen it")
	}
	reply(n.id, first.Seq, 0, "")
	reply(n.id, first.Seq, 0, "1|1")
	if p.window == nil || p.window.wireSeq != second.Seq || len(cl.take()) != 0 || takeTalkLedger2799(p) != before {
		t.Fatal("stale close or valid purchase payload landed in the reopened page")
	}
	reply(n.id, second.Seq, 0, "1|1")
	next, ok := find[*proto.ShopWindow](cl.take())
	if !ok || next.Mode != "buy" || !next.CancelOnClose || next.Seq == second.Seq || p.char.Gold != before.gold-49 || w.countItem(p, 123) != 1 {
		t.Fatalf("current purchase must debit and credit exactly once and issue a fresh list: %+v", next)
	}
	paid := takeTalkLedger2799(p)
	reply(n.id, second.Seq, 0, "1|1")
	if p.window == nil || p.window.wireSeq != next.Seq || len(cl.take()) != 0 || takeTalkLedger2799(p) != paid {
		t.Fatal("duplicate purchase changed the successor or the settled ledger")
	}
}

func TestTargetedWindowDiscardOnMoveAndBattle2799(t *testing.T) {
	for _, how := range []string{"left_opening_spot", "joined_battle"} {
		t.Run(how, func(t *testing.T) {
			w, p, n, _, cl, _, now := npcTalkFixture2799()
			p.pets = &petBag{Battle: -1, Ride: -1}
			open := func() *proto.ShopWindow {
				t.Helper()
				w.talkFromClient(p, n.id, "hi")
				m, ok := find[*proto.ShopWindow](cl.take())
				if !ok || !m.CancelOnClose || p.window == nil || p.window.wireSeq != m.Seq {
					t.Fatal("need an actual marked list before this control")
				}
				return m
			}
			old := open()
			before := takeTalkLedger2799(p)
			switch how {
			case "left_opening_spot":
				win := p.window
				p.x--
				leaveWindowBehind(p, win)
				if p.window != win {
					t.Fatal("one tile closed the window too early")
				}
				p.x--
				leaveWindowBehind(p, win)
				p.x += 2 // return to the same shop; leaveWindowBehind covers the real move hook
			case "joined_battle":
				w.joinRoom(&battleRoom{b: battle.New(w.rnd)}, p, 0)
				if p.fight == nil {
					t.Fatal("did not enter the battle room")
				}
				p.fight = nil // simulate return to the field without running an unrelated fight
			}
			if p.window != nil || takeTalkLedger2799(p) != before {
				t.Fatal("NPC window stayed behind, or leaving it mutated the ledger")
			}
			cl.take()
			*now = now.Add(501 * time.Millisecond)
			fresh := open()
			w.answerClientNpcWindow(p.id, n.id, old.Seq, 0, "")
			w.answerClientNpcWindow(p.id, n.id, old.Seq, 0, "1|1")
			if fresh.Seq == old.Seq || p.window == nil || p.window.wireSeq != fresh.Seq || len(cl.take()) != 0 || takeTalkLedger2799(p) != before {
				t.Fatal("old reply landed after walking away or joining a battle")
			}
		})
	}
}

func TestTargetedDengonDiscardAndPost2799(t *testing.T) {
	w, p, n, _, cl, _, now := npcTalkFixture2799()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "discard-board.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	w.db, w.log = db, slog.New(slog.NewTextHandler(io.Discard, nil))
	n.npc = &data.NPC{Function: "Dengon", Floor: n.floor, X1: n.x, Y1: n.y}
	open := func() *proto.NpcWindow {
		t.Helper()
		w.talkFromClient(p, n.id, "hi")
		m, ok := find[*proto.NpcWindow](cl.take())
		if !ok || m.Kind != "wideinput" || !m.CancelOnClose || p.window == nil || p.window.seq != seqDengon || m.Seq != p.window.wireSeq {
			t.Fatalf("invalid board presentation: %+v", m)
		}
		return m
	}
	count := func(want int) {
		t.Helper()
		got, err := db.DengonMaxID(t.Context(), dengonBoard(n))
		if got != want || err != nil {
			t.Fatalf("want last message %d: got %d (%v)", want, got, err)
		}
	}
	ledger := takeTalkLedger2799(p)
	first := open()
	w.answerClientNpcWindow(p.id, n.id, first.Seq, 0, "")
	if p.window != nil || len(cl.take()) != 0 {
		t.Fatal("discard must close without a successor")
	}
	count(0)
	*now = now.Add(max(dbGap, 501*time.Millisecond))
	second := open()
	if second.Seq == first.Seq {
		t.Fatal("reopening reused the initial board seq")
	}
	*now = now.Add(dbGap)
	w.answerClientNpcWindow(p.id, n.id, first.Seq, 0, "")
	w.answerClientNpcWindow(p.id, n.id, first.Seq, BtnOK, "late post")
	if p.window == nil || p.window.wireSeq != second.Seq || len(cl.take()) != 0 {
		t.Fatal("stale close or post consumed the new page")
	}
	count(0)
	w.answerClientNpcWindow(p.id, n.id, second.Seq, BtnOK, "current post")
	posted, ok := find[*proto.NpcWindow](cl.take())
	if !ok || !posted.CancelOnClose || posted.Seq == second.Seq {
		t.Fatal("posting must present the successor with its own identity")
	}
	count(1)
	*now = now.Add(dbGap)
	w.answerClientNpcWindow(p.id, n.id, second.Seq, BtnOK, "current post")
	if p.window == nil || p.window.wireSeq != posted.Seq || len(cl.take()) != 0 || takeTalkLedger2799(p) != ledger {
		t.Fatal("duplicate post consumed the current board or changed the player's ledger")
	}
	count(1)
}
