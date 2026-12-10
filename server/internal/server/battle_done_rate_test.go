package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

// #607: the patched client's finish callback sends one ItemDrop per meat slot
// and then BattleDone. A near-full bag drains the 40-message bucket; through the
// real WebSocket read loop, the admitted cleanup must land first and the
// matching receipt must still release the battle screen, while a stale one
// cannot. The limiter's clock is held still during the burst, so no refill
// can hide the problem.
func TestBattleDoneSurvivesTheCleanupBurst(t *testing.T) {
	dir := "../../../gamedata"
	if _, err := os.Stat(dir); err != nil {
		t.Skip("no game data")
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	meat := 0
	for id, d := range game.Items {
		if d != nil && d.Image >= 24000 && d.Image <= 24044 && !strings.HasPrefix(d.Name, "*") {
			meat = id
			break
		}
	}
	if meat == 0 {
		t.Skip("no meat item in the game data")
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "rate.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := world.New(game, db, log, 1)
	w.GMs = map[string]bool{"burst607": true}
	go w.Run(ctx)
	srv := httptest.NewServer(&Server{Lines: []*Line{{ID: 1, Group: "test", Name: "one", World: w}}, Store: db, Log: log, Origins: []string{"*"}})
	t.Cleanup(func() { srv.Close(); cancel(); db.Close() })

	var mu sync.Mutex
	var frozen time.Time
	sessionClock = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		if !frozen.IsZero() {
			return frozen
		}
		return time.Now()
	}
	var decodes atomic.Int64
	decodeClient = func(b []byte) (proto.Message, error) {
		decodes.Add(1)
		return proto.DecodeClient(b)
	}
	t.Cleanup(func() { sessionClock, decodeClient = time.Now, proto.DecodeClient })

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	in := make(chan map[string]any, 4096)
	go func() {
		for {
			_, b, err := conn.Read(context.Background())
			if err != nil {
				close(in)
				return
			}
			var m map[string]any
			json.Unmarshal(b, &m)
			in <- m
		}
	}()
	send := func(m proto.Message) {
		b, _ := proto.Encode(m)
		if err := conn.Write(context.Background(), websocket.MessageText, b); err != nil {
			t.Fatal(err)
		}
	}
	num := func(m map[string]any, k string) int { v, _ := m[k].(float64); return int(v) }
	var inv map[string]any
	var groundFull, rate int
	note := func(m map[string]any) {
		switch m["t"] {
		case "Inventory":
			inv = m
		case "Error":
			if m["code"] == "rate" {
				rate++
			}
		default:
			if s, _ := m["text"].(string); strings.Contains(s, "地面已经满了") {
				groundFull++
			}
		}
	}
	expect := func(typ string) map[string]any {
		t.Helper()
		timeout := time.After(60 * time.Second)
		for {
			select {
			case m, ok := <-in:
				if !ok {
					t.Fatalf("closed waiting for %s", typ)
				}
				note(m)
				if m["t"] == typ {
					return m
				}
			case <-timeout:
				t.Fatalf("timed out waiting for %s", typ)
			}
		}
	}
	drain := func(d time.Duration) {
		for quiet := time.After(d); ; {
			select {
			case m := <-in:
				note(m)
				continue
			case <-quiet:
			}
			return
		}
	}

	expect("Hello")
	pw := "5f4dcc3b5aa765d61d8327deb882cf99"
	send(&proto.Register{Account: "burst607", Password: pw, Secret: pw})
	expect("ServerList")
	send(&proto.SelectLine{ID: 1})
	expect("LineSelected")
	send(&proto.CharCreate{Name: "燃烧", Sprite: 100000, Face: data.FaceNumber(0, 0, 1, 2), Vital: 10, Str: 10, Earth: 10})
	list := expect("CharListResult")
	chars, _ := list["chars"].([]any)
	if len(chars) == 0 {
		t.Fatalf("no character: %v", list)
	}
	id := num(chars[0].(map[string]any), "id")
	send(&proto.CharEnter{ID: id})
	expect("EnterFloor")
	send(&proto.BattleDoneSupport{}) // what the patched client sends after CharEnter
	for _, cmd := range []string{"/lv 140", "/noenc", fmt.Sprintf("/item %d 20", meat), fmt.Sprintf("/item %d 20", meat), fmt.Sprintf("/item %d 20", meat)} {
		send(&proto.GmCommand{Text: cmd})
	}
	drain(time.Second)
	if inv == nil {
		t.Fatal("no inventory")
	}
	var slots []int
	for _, raw := range inv["items"].([]any) {
		it := raw.(map[string]any)
		if num(it, "slot") >= 9 && num(it, "image") >= 24000 && num(it, "image") <= 24044 {
			slots = append(slots, num(it, "slot"))
		}
	}
	if len(slots) <= msgsPerSecond {
		t.Fatalf("%d meat slots; the burst must exceed the %d-message bucket", len(slots), msgsPerSecond)
	}

	send(&proto.GmCommand{Text: "/encount 1 1"})
	start := expect("BattleStart")
	foes := map[int]bool{}
	for _, raw := range start["fighters"].([]any) {
		if f := raw.(map[string]any); num(f, "slot") >= 10 && num(f, "hp") > 0 {
			foes[num(f, "slot")] = true
		}
	}
	attack := func() {
		for slot := 10; slot < 20; slot++ {
			if foes[slot] {
				send(&proto.BattleCommand{Kind: "attack", Target: slot})
				return
			}
		}
	}
	attack()
	var end map[string]any
	deadline := time.After(60 * time.Second)
	for end == nil {
		select {
		case m := <-in:
			note(m)
			switch m["t"] {
			case "BattleTurn":
				events, _ := m["events"].([]any)
				for _, raw := range events {
					if ev := raw.(map[string]any); ev["dead"] == true {
						delete(foes, num(ev, "target"))
					}
				}
				attack()
			case "BattleEnd":
				end = m
			}
		case <-deadline:
			t.Fatal("battle did not end")
		}
	}
	seq := num(end, "seq")
	drain(1500 * time.Millisecond) // both buckets full again, as in play
	if seq <= 0 || !w.BattleScreenOpen(id) {
		t.Fatalf("BattleEnd seq %d, screen open %v", seq, w.BattleScreenOpen(id))
	}
	before := inv

	// The finish callback, with the limiter's clock held still.
	mu.Lock()
	frozen = time.Now()
	mu.Unlock()
	groundFull, rate = 0, 0
	for _, slot := range slots {
		send(&proto.ItemDrop{Slot: slot})
	}
	send(&proto.BattleDone{Seq: seq - 1}) // an old receipt
	drain(500 * time.Millisecond)
	if !w.BattleScreenOpen(id) {
		t.Fatal("an old receipt released the battle screen")
	}
	send(&proto.BattleDone{Seq: seq})
	drain(500 * time.Millisecond)
	if w.BattleScreenOpen(id) {
		t.Fatal("the matching BattleDone was lost after the cleanup burst")
	}
	if rate != len(slots)-msgsPerSecond {
		t.Fatalf("%d of %d drops refused; the bucket should admit %d", rate, len(slots), msgsPerSecond)
	}
	// Every admitted drop was handled: removed from the bag or refused for a
	// full ground, all before the receipt that released the screen.
	removed := 0
	have := map[int]bool{}
	for _, raw := range inv["items"].([]any) {
		have[num(raw.(map[string]any), "slot")] = true
	}
	for _, raw := range before["items"].([]any) {
		if it := raw.(map[string]any); num(it, "image") >= 24000 && num(it, "image") <= 24044 && !have[num(it, "slot")] {
			removed++
		}
	}
	if removed == 0 || removed+groundFull != msgsPerSecond {
		t.Fatalf("admitted cleanup: %d dropped + %d ground full, want %d", removed, groundFull, msgsPerSecond)
	}

	// With the shared bucket still empty (the clock is held), an ordinary
	// message is refused before any decoding, even a large malformed one.
	before = nil
	rate = 0
	n := decodes.Load()
	junk := []byte(`{"t":"Walk","dir":` + strings.Repeat("9", 8000))
	if err := conn.Write(context.Background(), websocket.MessageText, junk); err != nil {
		t.Fatal(err)
	}
	drain(300 * time.Millisecond)
	if rate != 1 || decodes.Load() != n {
		t.Fatalf("over-quota message: %d rate errors, %d decodes", rate, decodes.Load()-n)
	}
}
