package world_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/server"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

// #2708 / #2803: the automatic drop is Ping(-), ItemDrop, Ping(-) written without
// waiting. A real Server, Session, World and WebSocket answer it here. The client
// rule itself is NOT run: want is the wire order that replay.mjs feeds to it.
const (
	qaLiveItem = 20240
	qaLiveSlot = data.EquipSlots
	qaBefore   = -101
	qaAfter    = -102
)

type qaLiveWS struct {
	t    *testing.T
	c    *websocket.Conn
	id   int
	seq  int
	pile int // last reported, to log an Inventory only when our cell changed
	rec  int
	item proto.InvItem
}

func (p *qaLiveWS) send(m proto.Message) {
	p.t.Helper()
	b, err := proto.Encode(m)
	if err == nil {
		ctx, cancel := context.WithTimeout(p.t.Context(), 5*time.Second)
		defer cancel()
		err = p.c.Write(ctx, websocket.MessageText, b)
	}
	if err != nil {
		p.t.Fatalf("write %s: %v", m.MsgType(), err)
	}
}

// until reads up to the Pong with this number and names what concerns the request.
func (p *qaLiveWS) until(seq int) (out []string) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 8*time.Second)
	defer cancel()
	for range 2048 {
		_, b, err := p.c.Read(ctx)
		if err != nil {
			p.t.Fatalf("read until Pong %d: %v (so far %v)", seq, err, out)
		}
		var f struct {
			T string `json:"t"`
		}
		if json.Unmarshal(b, &f) != nil {
			p.t.Fatal("malformed frame")
		}
		switch f.T {
		case "Pong":
			m := qaLiveDecode[proto.Pong](p.t, b)
			out = append(out, fmt.Sprintf("pong%d", m.Seq))
			if m.Seq == seq {
				return
			}
		case "ObjMark":
			if m := qaLiveDecode[proto.ObjMark](p.t, b); m.ID == p.id {
				out = append(out, map[bool]string{true: "mark+", false: "mark-"}[m.Trade || m.Vendor != ""])
			}
		case "Inventory":
			m := qaLiveDecode[proto.Inventory](p.t, b)
			pile, rec := 0, 0
			for _, it := range m.Items {
				if it.Slot == qaLiveSlot {
					pile, p.item = max(1, it.Pile), it
				}
			}
			if len(m.DropCounts) > qaLiveSlot {
				rec = m.DropCounts[qaLiveSlot]
			}
			if pile != p.pile || rec != p.rec {
				p.pile, p.rec = pile, rec
				out = append(out, fmt.Sprintf("inv%d/%d", pile, rec))
			}
		case "ChatMsg":
			if m := qaLiveDecode[proto.ChatMsg](p.t, b); m.From == "" && m.Text == "周围的地面已经满了。" {
				out = append(out, "full")
			}
		case "BattleStart":
			out = append(out, "battle")
		case "Error":
			out = append(out, "error:"+qaLiveDecode[proto.Error](p.t, b).Code)
		case "Kick":
			p.t.Fatal("kicked")
		}
	}
	p.t.Fatal("frame limit")
	return
}

func qaLiveDecode[T any](t *testing.T, b []byte) (v T) {
	t.Helper()
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return
}

func (p *qaLiveWS) fence() []string {
	p.t.Helper()
	p.seq++
	p.send(&proto.Ping{Seq: p.seq})
	return p.until(p.seq)
}

func qaLiveStart(t *testing.T, g *data.Game) (w *world.World, a, b *qaLiveWS) {
	t.Helper()
	x, y, dir, ok := world.QALiveSpot2708(g)
	if !ok {
		t.Fatal("NO_EVIDENCE: no wild pair of tiles")
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "qa2708.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w = world.New(g, db, log, 2708)
	w.Rules.EncounterRate = 0
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); w.Run(ctx) }()
	srv := &server.Server{Lines: []*server.Line{{ID: 1, Name: "qa", Group: "qa", World: w}}, Store: db, Log: log}
	var open sync.WaitGroup
	hs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		open.Add(1)
		defer open.Done()
		srv.ServeHTTP(rw, r)
	}))
	t.Cleanup(func() { // sockets, then handlers, World, save queues and store
		for _, p := range []*qaLiveWS{a, b} {
			if p != nil {
				_ = p.c.CloseNow()
			}
		}
		hs.Close()
		open.Wait()
		cancel()
		<-ended
		world.FreightWSCloseWriters2735(w)
		if err := db.Close(); err != nil {
			t.Error(err)
		}
		if n := w.Panics(); n != 0 {
			t.Errorf("World caught %d panics", n)
		}
	})
	enter := func(name string, x, y, dir int) *qaLiveWS {
		const pw = "00000000000000000000000000000000" // fixture only
		acc, err := db.CreateAccount(t.Context(), name, pw, "")
		if err != nil {
			t.Fatal(err)
		}
		ch, err := db.CreateCharacter(t.Context(), store.Character{AccountID: acc.ID, Name: name, Sprite: 100000, Level: 80,
			Floor: 100, X: x, Y: y, Vital: 200, Str: 400, Tgh: 100, Dex: 200, Earth: 10, Charm: 60})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http"), &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{}}})
		if err != nil {
			t.Fatal(err)
		}
		c.SetReadLimit(4 << 20)
		p := &qaLiveWS{t: t, c: c, id: int(ch.ID)}
		p.send(&proto.Login{Account: name, Password: pw})
		p.fence()
		p.send(&proto.SelectLine{ID: 1})
		p.fence()
		p.send(&proto.CharEnter{ID: p.id})
		p.fence()
		p.send(&proto.SetFlags{Flags: 1<<1 | 1<<4}) // duel and trade, as the buttons do
		p.send(&proto.Turn{Dir: dir})
		p.fence()
		return p
	}
	a = enter("qalivea", x, y, dir)
	b = enter("qaliveb", x+world.MOVE[dir][0], y+world.MOVE[dir][1], (dir+4)%8)
	return
}

func TestQALiveAutoDropBurst2708(t *testing.T) {
	dir, explicit := os.LookupEnv("STONEAGE_TEST_DATA")
	if !explicit || dir == "" {
		dir = "../../../gamedata"
	}
	g, err := data.Load(dir)
	if err != nil {
		t.Fatalf("NO_EVIDENCE: data: %v", err) // never a skip
	}
	const open, closed = "pong-101", "pong-102"
	for _, tc := range []struct {
		name    string
		setup   string // what both players do before the request
		between string // what reaches the World after the first Pong and before the drop
		then    string // what the World does right after the drop, before the last Ping is read
		want    []string
		pile    int
	}{
		{"trade_already_open", "trade", "", "stay", []string{open, "mark-", "battle", "mark-", closed}, 4},
		{"trade_opens_between", "", "trade", "stay", []string{open, "mark+", "mark-", "battle", "mark-", closed}, 4},
		{"looking_at_stall", "look", "", "stay", []string{open, "battle", "mark+", closed}, 4},
		{"own_stall", "stall", "", "duel", []string{open, "battle", "mark+", closed}, 4},
		{"control_fight_first", "", "stay", "", []string{open, "battle", "mark-", closed}, 4},
		{"control_dropped_then_fight", "", "", "stay", []string{open, "inv3/1", "battle", "mark-", closed}, 3},
		{"control_ground_full", "full", "", "", []string{open, "full", closed}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, a, b := qaLiveStart(t, g)
			for _, p := range []*qaLiveWS{a, b} {
				if err := world.QALiveGive2708(w, p.id, qaLiveItem, 4); err != nil {
					t.Fatal(err)
				}
				p.fence()
			}
			stall := &proto.Vendor{Cmd: "set", Title: "qa", Kinds: []int{0}, Slots: []int{qaLiveSlot + 1}, Prices: []int{1}}
			switch tc.setup {
			case "trade":
				b.send(&proto.Trade{Cmd: "request"})
				b.fence()
			case "look":
				b.send(stall)
				b.fence()
				a.send(&proto.Vendor{Cmd: "open"})
			case "stall":
				a.send(stall)
			case "full":
				world.QALiveFill2708(w, a.id)
			}
			a.fence()
			was := world.QALiveView2708(w, a.id, qaLiveItem)
			if was.Trade != (tc.setup == "trade") || was.Look != (tc.setup == "look") || was.Stall != (tc.setup == "stall") ||
				was.Fight || was.Pile != 4 || was.Other != 4 || was.Receipt != 0 || was.Ground != 0 || a.item.Guard == "" || a.item.Instance != was.Instance {
				t.Fatalf("NO_EVIDENCE: fixture before the request: %+v", was)
			}

			queued, release := world.QALiveHold2708(w)
			released := false
			defer func() {
				if !released {
					release()
				}
			}()
			wait := func(n int) {
				t.Helper()
				for end := time.Now().Add(5 * time.Second); queued() < n; time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("NO_EVIDENCE: %d commands queued, want %d", queued(), n)
					}
				}
			}
			n := 0
			switch tc.between {
			case "trade":
				b.send(&proto.Trade{Cmd: "request"})
				n++
			case "stay":
				world.QALiveFight2708(w, a.id, b.id, false, false)
				n++
			}
			wait(n)
			// The client writes all three without reading anything.
			a.send(&proto.Ping{Seq: qaBefore})
			a.send(&proto.ItemDrop{Slot: qaLiveSlot, Guard: a.item.Guard + ":stw:" + a.item.Instance, Expected: a.item.Pile})
			a.send(&proto.Ping{Seq: qaAfter})
			got := a.until(qaBefore)
			wait(n + 1) // our drop is queued behind whatever came between
			if tc.then != "" {
				world.QALiveFight2708(w, a.id, b.id, tc.then == "duel", true)
			}
			released = true
			release()
			got = append(got, a.until(qaAfter)...)
			now := world.QALiveView2708(w, a.id, qaLiveItem)
			t.Logf("wire=%v state=%+v", got, now)
			for _, s := range got {
				if strings.HasPrefix(s, "error:") {
					t.Fatalf("NO_EVIDENCE: %s, the three frames did not all reach the World", s)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("wire %v; want %v", got, tc.want)
			}
			gone := 4 - tc.pile
			if now.Pile != tc.pile || now.Receipt != gone || now.Ground != gone || now.Other != 4 || now.Instance != was.Instance {
				t.Errorf("account %+v; want pile %d, receipt and ground %d, same instance, other stack 4", now, tc.pile, gone)
			}
			if now.Fight != (tc.setup != "full") || now.Trade || now.Look != (tc.setup == "look") || now.Stall != (tc.setup == "stall") {
				t.Errorf("modes after %+v", now)
			}
			for _, s := range a.fence() { // nothing late may change the answer
				if strings.HasPrefix(s, "inv") || s == "full" || strings.HasPrefix(s, "error:") {
					t.Errorf("late %s", s)
				}
			}
		})
	}
}
