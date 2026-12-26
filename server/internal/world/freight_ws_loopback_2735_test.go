package world_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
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

var (
	freightMorning2735 = [3]int{2000, 103, 80}
	freightLate2735    = [3]int{2000, 102, 80}
	freightRoom2735    = [3]int{2011, 15, 21}
)

const (
	freightNoticeM2735 = "入口仅在游戏内早晨开放，请在开放时重新走入。"
	freightNoticeA2735 = "入口仅在游戏内正午和傍晚开放，请在开放时重新走入。"
	freightNoticeN2735 = "入口仅在游戏内夜间开放，请在开放时重新走入。"
	freightFixturePW   = "00000000000000000000000000000000" // synthetic DB/wire fixture only
)

func TestFreightWSControlledLoopback2735(t *testing.T) {
	dir, explicit := os.LookupEnv("STONEAGE_TEST_DATA")
	if !explicit || dir == "" {
		dir = "../../../gamedata"
	}
	if _, err := os.Stat(dir); err != nil {
		if !explicit && os.IsNotExist(err) {
			t.Skip("NO_EVIDENCE: default game data absent; set STONEAGE_TEST_DATA for required runs")
		}
		t.Fatalf("NO_EVIDENCE: game data unavailable: %v", err)
	}
	for _, tc := range []struct {
		name  string
		start [3]int
		viaA  bool
		wait  bool
	}{
		{"sa800_direct", [3]int{2000, 103, 81}, false, false},
		{"sa800_via_afternoon", [3]int{2000, 98, 80}, true, false},
		{"sa700_to_701_standing", [3]int{2000, 103, 81}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, err := data.Load(dir)
			if err != nil {
				t.Fatalf("NO_EVIDENCE: data load: %v", err)
			}
			for _, door := range []struct {
				from, to [3]int
				period   string
			}{
				{freightMorning2735, freightRoom2735, "M"},
				{freightLate2735, [3]int{2014, 16, 21}, "A"},
				{freightRoom2735, freightMorning2735, ""},
			} {
				w, ok := game.WarpAt(door.from[0], door.from[1], door.from[2])
				if !ok || w.Period != door.period || w.Free != "" || [3]int{w.ToFloor, w.ToX, w.ToY} != door.to {
					t.Fatalf("NO_EVIDENCE: loaded fixture warp differs at %v", door.from)
				}
			}
			const era, day = 912766409 + 5400, 5400
			base := era + (time.Now().Unix()-era)/day*day
			at := time.Unix(base+4219, 0) // known SA 800; verified independently through World
			sa := 800
			if tc.wait {
				at, sa = time.Unix(base+3696, 0), 700
			}
			fixture := newFreightLoop2735(t, game, at, tc.start)
			p := fixture.enter(t, "initial_enter", tc.start, sa)
			if !tc.wait {
				// Close the actual transport without game Logout. Do not start a
				// new Dial before the handler and World leave have both finished.
				p.abort(t)
				if online, _, _, _ := fixture.snapshot(fixture.id); online {
					t.Fatal("old session handler ended but player not removed; refuse to test a takeover")
				}
				p = fixture.enter(t, "reconnect_enter", tc.start, sa)
			}
			step := func(label string, dir int, want string, retry bool) bool {
				t.Helper()
				// Session packet budget still uses wall time (Move + two Pings).
				// Pace traffic without ever waiting for a wall-clock SA period.
				pace := time.NewTimer(100 * time.Millisecond)
				defer pace.Stop()
				select {
				case <-pace.C:
				case <-t.Context().Done():
					t.Fatal("cancelled while pacing loopback traffic")
				}
				// 210 ms refills a native 200 ms token. Even the 25-step
				// via-A branch with a diagnostic retry stays at SA 800.
				at = at.Add(210 * time.Millisecond)
				fixture.set(at, false)
				return p.step(t, label, dir, sa, want, retry)
			}
			if tc.wait {
				step("closed_M_at_700", 3, "notice_M", false)
				at, sa = time.Unix(base+3697, 0), 701
				fixture.set(at, true)
				frames := p.exchange(t, "standing_at_701", nil)
				p.assertSignals(t, "standing_at_701", frames)
				fixture.position(t, "standing_at_701", freightMorning2735, p.epoch, sa)
				p.assertSignals(t, "standing_at_701/stable", p.exchange(t, "standing_at_701/stable", nil))
				fixture.position(t, "standing_at_701/stable", freightMorning2735, p.epoch, sa)
				step("leave_M_after_open", 7, "", false)
				step("restep_M_at_701", 3, "enter", false)
				p.toCounter(t, "after_wait", sa, step)
				return
			}
			for _, visit := range []string{"first_after_reconnect", "same_ws_reentry"} {
				if tc.viaA {
					for n := 1; n <= 4; n++ {
						want := ""
						if n == 4 {
							want = "notice_A"
						}
						step(fmt.Sprintf("%s/east_%d", visit, n), 5, want, false)
					}
				}
				dir := 3
				if tc.viaA {
					dir = 5
				}
				if step(visit+"/M", dir, "enter", visit == "first_after_reconnect") {
					step("first_reject_leave_south", 7, "", false)
					step("first_reject_restep_M", 3, "enter", false)
					t.Log("retry entered; first-open rejection remains a failure")
				}
				p.toCounter(t, visit, sa, step)
				if visit == "first_after_reconnect" {
					step("return/west", 1, "", false)
					step("return/south_to_exit", 7, "return", false)
					step("return/leave_outdoor_M", 7, "", false)
					if tc.viaA {
						for n := 1; n <= 5; n++ {
							step(fmt.Sprintf("reset/west_%d", n), 1, "", false)
						}
						step("reset/north", 3, "", false)
					}
					fixture.position(t, "reset", tc.start, p.epoch, sa)
				}
			}
		})
	}
}

type freightLoop2735 struct {
	url      string
	id       int
	accept   <-chan chan struct{}
	set      func(time.Time, bool)
	snapshot func(int) (bool, [3]int, int, int)
}

func newFreightLoop2735(t *testing.T, g *data.Game, at time.Time, start [3]int) *freightLoop2735 {
	t.Helper()
	dbDir, err := os.MkdirTemp("", "freight-loopback-2735-")
	if err != nil {
		t.Fatal(err)
	}
	// Each subtest has its own blank store, account, line, World and HTTP server.
	// On a stuck shutdown, don't close or unlink a DB underneath a writer.
	stopped := true
	t.Cleanup(func() {
		if stopped {
			if err := os.RemoveAll(dbDir); err != nil {
				t.Error("remove isolated store directory failed")
			}
		}
	})
	db, err := store.OpenSQLite(filepath.Join(dbDir, "freight.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopped {
			if err := db.Close(); err != nil {
				stopped = false
				t.Error("close isolated store failed")
			}
		}
	})
	a, err := db.CreateAccount(t.Context(), "freightfixture", freightFixturePW, "")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := db.CreateCharacter(t.Context(), store.Character{AccountID: a.ID, Name: "取证角色", Sprite: 100000, Level: 1, Vital: 10, Str: 10, Floor: start[0], X: start[1], Y: start[2]})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := world.New(g, db, log, 2735)
	w.Rules.EncounterRate = 0 // test instance only; keep native movement and gate checks
	ctx, cancelWorld := context.WithCancel(context.Background())
	worldDone := make(chan struct{})
	stopped = false
	go func() { defer close(worldDone); w.Run(ctx) }()
	httpCtx, cancelHTTP := context.WithCancel(context.Background())
	handlers := sync.WaitGroup{}
	accepted := make(chan chan struct{}, 4) // driver opens at most two sockets per case
	srv := &server.Server{Lines: []*server.Line{{ID: 1, Name: "证据线", Group: "隔离", World: w}}, Store: db, Log: log}
	httpServer := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/ws" {
			http.NotFound(rw, req)
			return
		}
		handlers.Add(1)
		defer handlers.Done()
		done := make(chan struct{})
		defer close(done)
		accepted <- done
		srv.ServeHTTP(rw, req)
	}))
	httpServer.Config.BaseContext = func(net.Listener) context.Context { return httpCtx }
	t.Cleanup(func() {
		cancelHTTP()
		httpServer.Close()
		httpDone := make(chan struct{})
		go func() { handlers.Wait(); close(httpDone) }()
		select {
		case <-httpDone:
		case <-time.After(12 * time.Second):
			t.Error("HTTP handlers did not retire; World/store left intact")
			return
		}
		cancelWorld()
		select {
		case <-worldDone:
		case <-time.After(12 * time.Second):
			t.Error("World did not retire; store left intact")
			return
		}
		writersDone := make(chan struct{})
		go func() { world.FreightWSCloseWriters2735(w); close(writersDone) }()
		select {
		case <-writersDone:
			stopped = true
		case <-time.After(12 * time.Second):
			t.Error("isolated save queues did not drain; store left intact")
		}
		if n := w.Panics(); n != 0 {
			t.Errorf("isolated World caught %d panics", n)
		}
	})
	set, snapshot := world.FreightWSClock2735(w, at) // before HTTP listener starts
	httpServer.Start()
	return &freightLoop2735{url: "ws" + strings.TrimPrefix(httpServer.URL, "http") + "/ws", id: int(ch.ID), accept: accepted, set: set, snapshot: snapshot}
}

func (f *freightLoop2735) position(t *testing.T, stage string, want [3]int, epoch, sa int) {
	t.Helper()
	on, pos, gen, h := f.snapshot(f.id)
	if !on || pos != want || gen != epoch || h != sa {
		t.Fatalf("%s: World online=%t pos=%v epoch=%d SA=%d; want online %v epoch=%d SA=%d", stage, on, pos, gen, h, want, epoch, sa)
	}
}

type freightFrame2735 struct {
	Type string `json:"t"`
	raw  []byte
}

type freightLanding2735 struct {
	x, y int
	ver  string
}

type freightSocket2735 struct {
	*freightLoop2735
	conn                *websocket.Conn
	done                <-chan struct{}
	seq, epoch, counter int
	pos                 [3]int
	landing             map[int]freightLanding2735
}

func (f *freightLoop2735) enter(t *testing.T, stage string, pos [3]int, sa int) *freightSocket2735 {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, f.url, &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{}}}) // no proxy
	if err != nil {
		t.Fatalf("%s: dial loopback: %v", stage, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	c.SetReadLimit(4 << 20)
	p := &freightSocket2735{freightLoop2735: f, conn: c, landing: map[int]freightLanding2735{}}
	select {
	case p.done = <-f.accept:
	case <-ctx.Done():
		t.Fatalf("%s: no matching HTTP handler", stage)
	}
	login := p.exchange(t, stage+"/auth", &proto.Login{Account: "freightfixture", Password: freightFixturePW})
	a, n := freightFind2735[proto.AuthResult](t, login, "AuthResult")
	if n != 1 || !a.OK || freightCount2735(login, "Hello") != 1 || freightCount2735(login, "ServerList") != 1 {
		t.Fatalf("%s: login handshake incomplete", stage)
	}
	p.assertSignals(t, stage+"/auth", login)
	line := p.exchange(t, stage+"/line", &proto.SelectLine{ID: 1})
	l, n := freightFind2735[proto.LineSelected](t, line, "LineSelected")
	if n != 1 || l.ID != 1 {
		t.Fatalf("%s: line not selected once", stage)
	}
	p.assertSignals(t, stage+"/line", line)
	entered := p.exchange(t, stage, &proto.CharEnter{ID: f.id})
	p.assertSignals(t, stage, entered, "EnterFloor")
	s, n := freightFind2735[proto.Self](t, entered, "Self")
	if n != 1 || s.ID != f.id {
		t.Fatalf("%s: wrong Self", stage)
	}
	// Initial Enter on a freshly created entity is not a cross-floor landing.
	p.arrival(t, stage, entered, pos, 1, true)
	f.position(t, stage, pos, p.epoch, sa)
	return p
}

func (p *freightSocket2735) abort(t *testing.T) {
	t.Helper()
	if err := p.conn.CloseNow(); err != nil {
		t.Fatalf("abort transport without Logout: %v", err)
	}
	select {
	case <-p.done:
	case <-time.After(8 * time.Second):
		t.Fatal("old WS did not retire before redial")
	}
}

func (p *freightSocket2735) exchange(t *testing.T, stage string, m proto.Message) []freightFrame2735 {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	write := func(v proto.Message) {
		b, err := proto.Encode(v)
		if err == nil {
			err = p.conn.Write(ctx, websocket.MessageText, b)
		}
		if err != nil {
			t.Fatalf("%s: write %s: %v", stage, v.MsgType(), err)
		}
	}
	if m != nil {
		write(m)
	}
	p.seq++
	write(&proto.Ping{Seq: p.seq})
	var out []freightFrame2735
	for len(out) < 1024 {
		kind, b, err := p.conn.Read(ctx)
		if err != nil {
			t.Fatalf("%s: read until fence: %v (signals %v)", stage, err, freightSignals2735(t, out))
		}
		var frame freightFrame2735
		if kind != websocket.MessageText || json.Unmarshal(b, &frame) != nil || frame.Type == "" {
			t.Fatalf("%s: malformed wire frame", stage)
		}
		if frame.Type == "Pong" {
			var pong proto.Pong
			if json.Unmarshal(b, &pong) != nil || pong.Seq != p.seq {
				t.Fatalf("%s: wrong fence", stage)
			}
			// Pong is FIFO for prior synchronous session output, not World time.
			return out
		}
		frame.raw = b
		out = append(out, frame)
	}
	t.Fatalf("%s: frame limit before fence", stage)
	return nil
}

func freightDecode2735[T any](t *testing.T, f freightFrame2735) (v T) {
	t.Helper()
	if json.Unmarshal(f.raw, &v) != nil {
		t.Fatalf("invalid %s payload", f.Type)
	}
	return
}

func freightFind2735[T any](t *testing.T, frames []freightFrame2735, kind string) (v T, count int) {
	t.Helper()
	for _, f := range frames {
		if f.Type == kind {
			count++
			v = freightDecode2735[T](t, f)
		}
	}
	return
}

func freightCount2735(frames []freightFrame2735, kind string) (count int) {
	for _, f := range frames {
		if f.Type == kind {
			count++
		}
	}
	return
}

func freightSignals2735(t *testing.T, frames []freightFrame2735) (out []string) {
	t.Helper()
	for _, f := range frames {
		switch f.Type {
		case "ChatMsg":
			m := freightDecode2735[proto.ChatMsg](t, f)
			label := "other_chat"
			if m.Channel == "near" && m.From == "" && m.FromID == 0 {
				switch m.Text {
				case freightNoticeM2735:
					label = "notice_M"
				case freightNoticeA2735:
					label = "notice_A"
				case freightNoticeN2735:
					label = "notice_N"
				default:
					label = "unknown_anonymous_near"
				}
			}
			out = append(out, label) // never log chat body
		case "NpcTalk":
			label := "npc_speech"
			if freightDecode2735[proto.NpcTalk](t, f).Window {
				label = "npc_speech_window"
			}
			out = append(out, label)
		case "Error", "Kick", "BattleStart", "EnterFloor", "PosCorrect", "NpcWindow", "ShopWindow", "GmMenu":
			out = append(out, f.Type)
		}
	}
	return
}

func (p *freightSocket2735) assertSignals(t *testing.T, stage string, frames []freightFrame2735, want ...string) {
	t.Helper()
	if got := freightSignals2735(t, frames); !slices.Equal(got, want) {
		t.Fatalf("%s: wire sequence %v; want %v", stage, got, want)
	}
}

func (p *freightSocket2735) arrival(t *testing.T, stage string, frames []freightFrame2735, pos [3]int, epoch int, initial bool) {
	t.Helper()
	m, n := freightFind2735[proto.EnterFloor](t, frames, "EnterFloor")
	if n != 1 || [3]int{m.Floor, m.X, m.Y} != pos || m.MoveEpoch != epoch || m.MapVer == "" {
		t.Fatalf("%s: entry count=%d pos=%v epoch=%d; want one %v epoch=%d with map version", stage, n, [3]int{m.Floor, m.X, m.Y}, m.MoveEpoch, pos, epoch)
	}
	key := freightLanding2735{pos[1], pos[2], m.MapVer}
	if v := m.Landing; v != nil {
		area := (v.X2 - v.X1) * (v.Y2 - v.Y1)
		if v.X1 < 0 || v.Y1 < 0 || v.X1 > pos[1] || v.Y1 > pos[2] || v.X2 <= pos[1] || v.Y2 <= pos[2] || v.X2-v.X1 > 31 || v.Y2-v.Y1 > 31 || len(v.Walk) != area || len(v.Tiles) != area || len(v.Objs) != area {
			t.Fatalf("%s: malformed inline landing", stage)
		}
		p.landing[pos[0]] = key
	} else if !initial && p.landing[pos[0]] != key {
		t.Fatalf("%s: missing inline landing without same-socket latest matching point/version", stage)
	}
	p.pos, p.epoch, p.counter = pos, epoch, 0
	for i, f := range frames {
		if f.Type == "EnterFloor" {
			p.trackCounter(t, stage, frames[i+1:]) // not an object from the departed floor
			break
		}
	}
}

func (p *freightSocket2735) trackCounter(t *testing.T, stage string, frames []freightFrame2735) {
	t.Helper()
	if p.pos[0] != freightRoom2735[0] {
		return
	}
	for _, f := range frames {
		switch f.Type {
		case "ObjDisappear":
			if slices.Contains(freightDecode2735[proto.ObjDisappear](t, f).IDs, p.counter) {
				p.counter = 0
			}
		case "ObjAppear":
			for _, o := range freightDecode2735[proto.ObjAppear](t, f).Objs {
				if o.Kind == "npc" && o.Name == "长毛象快递" && o.X == 18 && o.Y == 18 {
					if o.ID <= 0 || (p.counter != 0 && p.counter != o.ID) {
						t.Fatalf("%s: ambiguous current counter", stage)
					}
					p.counter = o.ID
				}
			}
		}
	}
}

func (p *freightSocket2735) step(t *testing.T, stage string, dir, sa int, want string, retry bool) bool {
	t.Helper()
	p.position(t, stage+"/before", p.pos, p.epoch, sa)
	d := world.MOVE[dir]
	next := [3]int{p.pos[0], p.pos[1] + d[0], p.pos[2] + d[1]}
	frames := p.exchange(t, stage, &proto.Move{X: p.pos[1], Y: p.pos[2], Dir: dir, MoveEpoch: p.epoch})
	got := freightSignals2735(t, frames)
	t.Logf("%s: World clock pinned SA=%d; %v -> touched %v; wire=%v", stage, sa, p.pos, next, got)
	firstReject := retry && want == "enter" && slices.Equal(got, []string{"PosCorrect", "notice_M"})
	if firstReject {
		t.Errorf("%s: first M got closed sequence at SA=%d; leave/restep is diagnostic, not success", stage, sa)
		want = "notice_M"
	}
	switch want {
	case "enter", "return":
		p.assertSignals(t, stage, frames, "EnterFloor")
		to := freightRoom2735
		if want == "return" {
			to = freightMorning2735
		}
		p.arrival(t, stage, frames, to, p.epoch+1, false)
	default:
		if want == "" {
			p.assertSignals(t, stage, frames)
		} else {
			p.assertSignals(t, stage, frames, "PosCorrect", want)
			m, _ := freightFind2735[proto.PosCorrect](t, frames, "PosCorrect")
			if m.X != next[1] || m.Y != next[2] || m.Dir != dir {
				t.Fatalf("%s: no same-grid acknowledgment at %v", stage, next)
			}
		}
		p.pos = next
		p.trackCounter(t, stage, frames)
	}
	p.position(t, stage+"/after", p.pos, p.epoch, sa)
	tail := p.exchange(t, stage+"/stable", nil)
	p.assertSignals(t, stage+"/stable", tail)
	p.trackCounter(t, stage+"/stable", tail)
	p.position(t, stage+"/stable", p.pos, p.epoch, sa)
	return firstReject
}

func (p *freightSocket2735) toCounter(t *testing.T, visit string, sa int, step func(string, int, string, bool) bool) {
	t.Helper()
	step(visit+"/inside_north", 3, "", false)
	step(visit+"/inside_east", 5, "", false)
	if p.counter <= 0 {
		t.Fatalf("%s: no counter ID in this arrival's ObjAppear", visit)
	}
	stage := visit + "/explicit_Talk"
	frames := p.exchange(t, stage, &proto.Talk{ID: p.counter})
	p.assertSignals(t, stage, frames, "NpcWindow")
	menu, n := freightFind2735[proto.NpcWindow](t, frames, "NpcWindow")
	if n != 1 || menu.ID != p.counter || menu.Kind != "select" || menu.Seq != 246 || !strings.Contains(menu.Text, "打工") || !strings.Contains(menu.Text, "交付行李") {
		t.Fatalf("%s: wrong freight menu (no transaction attempted)", stage)
	}
	p.position(t, stage, p.pos, p.epoch, sa)
	p.assertSignals(t, stage+"/stable", p.exchange(t, stage+"/stable", nil))
}
