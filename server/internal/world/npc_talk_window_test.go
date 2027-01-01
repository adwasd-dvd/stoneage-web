package world

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

type talkLedger2799 struct {
	gold, fame int
	bag, pets  string
	position   assistRoutePoint
}

func takeTalkLedger2799(p *entity) talkLedger2799 {
	return talkLedger2799{p.char.Gold, p.char.Fame, p.inv.String(), p.pets.String(), assistRoutePoint{p.floor, p.x, p.y}}
}

// The actual fishing overlay, runtime NPC lookup, and player entry point are
// part of this fixture. Menu Back + Exit is the explicit close control; it
// does not stand in for web Esc, which currently supplies no input to World.
func TestTargetedFishingCounterWindow2799(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set original and fishing area data directories; cannot verify the real counter")
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	const floor, x, y = fishingVillage, 69, 63
	f := g.Floors[floor]
	if f == nil || !g.Tiles.Walkable(f, x, y) {
		t.Fatal("player's counter tile (69,63) is not walkable")
	}
	if g.Tiles.Walkable(f, 70, 63) {
		t.Fatal("expected a counter between the player and the shopkeeper")
	}

	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "counter.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	now := time.Unix(100, 0)
	w.now = func() time.Time { return now }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	c := newChar(t, db, "counter-2799", floor, x, y)
	c.Gold = 437
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	cl.take()

	var npcID int
	var ledger talkLedger2799
	w.Do(func() {
		p := w.players[id]
		if p == nil || p.floor != floor || p.x != x || p.y != y {
			t.Error("player did not enter at (69,63)")
			return
		}
		ledger = takeTalkLedger2799(p)
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.name != fishingDepartmentStore || n.npc.Function != "ItemShop" {
				continue
			}
			if npcID != 0 || n.x != 71 || n.y != 63 || !p.visible[n.id] {
				t.Error("expected exactly one visible department store NPC at (71,63)")
				return
			}
			npcID = n.id
		}
	})
	if t.Failed() || npcID == 0 || ledger.gold != c.Gold {
		t.Fatal("could not bind the loaded counter, player and starting purse")
	}

	assertState := func(step string, expectOpen bool, seq int) {
		t.Helper()
		w.Do(func() {
			p := w.players[id]
			if p == nil || takeTalkLedger2799(p) != ledger {
				t.Errorf("%s changed the player's ledger or tile", step)
				return
			}
			if expectOpen {
				if p.window == nil || p.window.npc != npcID || p.window.clientSeq() != seq {
					t.Errorf("%s did not retain exactly the expected shop window", step)
				}
			} else if p.window != nil {
				t.Errorf("%s retained an NPC window", step)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	shopWindow := func(mode string) *proto.ShopWindow {
		t.Helper()
		msgs := npcTalkPackets2799(cl.take())
		if len(msgs) != 1 {
			t.Fatalf("want exactly one %s window, got %d response events", mode, len(msgs))
		}
		win, ok := msgs[0].(*proto.ShopWindow)
		if !ok || win.ID != npcID || win.Mode != mode || mode == "buy" && len(win.Items) == 0 {
			t.Fatalf("wanted the loaded shop's %s window, got %T", mode, msgs[0])
		}
		assertState(mode, true, win.Seq)
		return win
	}
	noWindow := func(step string, expectOpen bool, seq int) {
		t.Helper()
		if msgs := npcTalkPackets2799(cl.take()); len(msgs) != 0 {
			t.Fatalf("%s emitted %d unexpected response events", step, len(msgs))
		}
		assertState(step, expectOpen, seq)
	}
	stepClock := func(d time.Duration) { w.Do(func() { now = now.Add(d) }) }
	backAndExit := func(buy *proto.ShopWindow) {
		t.Helper()
		w.NpcWindowReply(id, npcID, buy.Seq, 0, "0")
		menu := shopWindow("menu")
		w.NpcWindowReply(id, npcID, menu.Seq, 0, "3")
		noWindow("explicit menu exit", false, 0)
	}

	w.TalkFromClient(id, npcID, "")
	menu := shopWindow("menu")
	w.NpcWindowReply(id, npcID, menu.Seq, 0, "1")
	legacy := shopWindow("buy")
	backAndExit(legacy)
	stepClock(501 * time.Millisecond)
	w.TalkFromClient(id, npcID, "hi")
	first := shopWindow("buy")
	if !slices.Equal(first.Items, legacy.Items) {
		t.Fatal("directed Talk and legacy Buy use different catalogs")
	}
	stepClock(501 * time.Millisecond)
	w.TalkFromClient(id, npcID, "hi")
	noWindow("window still open after 501ms", true, first.Seq)
	backAndExit(first)
	w.TalkFromClient(id, npcID, "hi")
	second := shopWindow("buy")
	if !slices.Equal(first.Items, second.Items) {
		t.Fatal("catalog changed after an explicit exit and reopen")
	}
	w.TalkFromClient(id, npcID, "")
	noWindow("same-time legacy Talk after directed reopen", true, second.Seq)
	if w.Panics() != 0 {
		t.Fatal("window sequence panicked on the world goroutine")
	}
}

// Real Dengon handler and a fresh SQLite board, with a fixture NPC. The two
// refusal and acceptance paths differ by an existing explicit Cancel reply,
// not by overwriting p.window in the test or by waiting longer.
func TestTargetedDengonKnownClose2799(t *testing.T) {
	w, p, n, _, cl, _, now := npcTalkFixture2799()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "board.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w.db, w.log = db, slog.New(slog.NewTextHandler(io.Discard, nil))
	n.npc = &data.NPC{Function: "Dengon", Floor: n.floor, X1: n.x, Y1: n.y}
	ledger := takeTalkLedger2799(p)
	open := func() *proto.NpcWindow {
		t.Helper()
		w.talkFromClient(p, n.id, "hi")
		msgs := npcTalkPackets2799(cl.take())
		if len(msgs) != 1 {
			t.Fatalf("want exactly one board window, got %d response events", len(msgs))
		}
		m, ok := msgs[0].(*proto.NpcWindow)
		if !ok || m.ID != n.id || m.Kind != "wideinput" || m.Buttons&BtnCancel == 0 || p.window == nil || takeTalkLedger2799(p) != ledger {
			t.Fatal("wrong board window or changed player ledger")
		}
		return m
	}
	first := open()
	win := p.window
	*now = now.Add(501 * time.Millisecond)
	w.talkFromClient(p, n.id, "hi")
	if len(npcTalkPackets2799(cl.take())) != 0 || p.window != win || takeTalkLedger2799(p) != ledger {
		t.Fatal("the still-open board was changed or resent")
	}
	w.answerNpcWindow(p.id, first.ID, win.seq, BtnCancel, "")
	if p.window != nil || len(npcTalkPackets2799(cl.take())) != 0 || takeTalkLedger2799(p) != ledger {
		t.Fatal("a real Cancel must discard the board with no reply or ledger changes")
	}
	*now = now.Add(dbGap)
	open()
	if n, err := db.DengonMaxID(t.Context(), dengonBoard(n)); err != nil || n != 0 {
		t.Fatalf("open/cancel/reopen wrote to the board: last ID %d, err %v", n, err)
	}
}
