package world

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

const (
	marina2777Outside      = 2000
	marina2777Inside       = 2002
	marina2777BoardName    = "玛丽娜丝的传言板"
	marina2777ShopName     = "玛丽娜丝的道具店"
	marina2777RoofKey      = "2000_73_69"
	marina2777NeighborKey  = "2000_87_92"
	marina2777RoofPost     = "marina2777-roof-seed"
	marina2777NeighborPost = "marina2777-neighbor-seed"
	marina2777WrittenPost  = "marina2777-neighbor-write"
	marina2777Gold         = 20000
)

type marina2777XY = [2]int

type marina2777Actor struct {
	id int
	cl *fakeClient
}

type marina2777World struct {
	w   *World
	g   *data.Game
	db  store.Store
	now time.Time // read and advanced only on the World goroutine after startup
}

// TestMarinaShopOverlayInteractions2777 is intentionally a hard-fixture test.
// It is not an implicit full-suite substitute on installations without the
// separately mounted fishing-area pack.
func TestMarinaShopOverlayInteractions2777(t *testing.T) {
	var g *data.Game
	var rawShop data.NPC
	var in, out []data.Warp
	if !t.Run("input_pins_and_effective_doors", func(t *testing.T) {
		g, rawShop, in, out = marina2777InteractionInput(t)
	}) {
		return
	}
	m := marina2777NewWorld(t, g)
	if !t.Run("roof_absent_both_posts_retained", func(t *testing.T) {
		m.checkRoofAndPosts(t, false)
	}) {
		return
	}
	t.Run("neighbor_reads_and_writes_its_own_key", func(t *testing.T) {
		m.checkNeighbor(t)
	})
	t.Run("walk_all_shop_doors_both_ways", func(t *testing.T) {
		m.checkDoors(t, in, out)
	})
	t.Run("walk_in_reacquire_shop_buy_and_sell_once", func(t *testing.T) {
		m.checkTrade(t, in[0], rawShop)
	})
	if got := m.w.Panics(); got != 0 {
		t.Fatalf("World recovered %d panics", got)
	}
}

func marina2777InteractionInput(t *testing.T) (*data.Game, data.NPC, []data.Warp, []data.Warp) {
	t.Helper()
	base, overlay := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || overlay == "" {
		t.Fatal("need both mounted base and fishing-area input directories")
	}
	const npcPath = "npc/genout/2000npc_m.create"
	for _, p := range []struct{ label, root, path, sha string }{
		{"A", base, "map/sainasu/marinasu/2000", "2612ce91943e122c29380b3d7d4803d2a592aab3f81df7107d7a4ce0133e5999"},
		{"B", base, npcPath, "cee4824d16df3556b44c88667d777a3beee0e4e0124f178fad5a0846c614229d"},
		{"C", overlay, "map/sainasu/marinasu/marinasu", "347d3d4fa9abc7007bf0a07cfff400cc958af78600f7a07e2a597c9078517d66"},
		{"D", overlay, npcPath, "1127925117c83fdf0b1983878dad7ec41575cfa303627b083d065c877e0c94f4"},
	} {
		b, err := os.ReadFile(filepath.Join(p.root, p.path))
		if err != nil {
			t.Fatalf("cannot read pin %s (%T)", p.label, err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != p.sha {
			t.Fatalf("input pin %s mismatch", p.label)
		}
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatalf("base load failed (%T)", err)
	}
	if err := g.ApplyFishingArea(overlay); err != nil {
		t.Fatalf("real overlay apply failed (%T)", err)
	}
	if g.FishingMarket == nil || g.Floors[marina2777Outside] == nil || g.Floors[marina2777Inside] == nil {
		t.Fatal("missing applied fishing market or shop floors")
	}
	raw, err := data.LoadNPCs(filepath.Join(overlay, "npc"))
	if err != nil {
		t.Fatalf("overlay NPC load failed (%T)", err)
	}
	var shop data.NPC
	var roof, neighbor, shops int
	for _, n := range raw {
		if n.Floor == marina2777Outside && n.Name == marina2777BoardName && n.Function == "Dengon" {
			xy := marina2777XY{n.X, n.Y}
			if xy == (marina2777XY{73, 69}) || xy == (marina2777XY{87, 92}) {
				if n.Source != "genout/2000npc_m.create" || n.Type != "npcgen_dengon" || n.Sprite != 10062 ||
					(marina2777XY{n.X1, n.Y1}) != xy || (marina2777XY{n.X2, n.Y2}) != xy {
					t.Fatal("overlay raw board identity mismatch")
				}
				if n.X == 73 {
					roof++
				} else {
					neighbor++
				}
			}
		}
		if n.Floor == marina2777Inside && n.Name == marina2777ShopName && n.Function == "ItemShop" {
			shop, shops = n, shops+1
		}
	}
	if roof != 1 || neighbor != 1 || shops != 1 {
		t.Fatalf("overlay raw roof/neighbor/shop counts = %d/%d/%d, want 1/1/1", roof, neighbor, shops)
	}
	mapWarps, err := data.LoadMapWarps(filepath.Join(overlay, "map", "mapwarp.txt"))
	if err != nil {
		t.Fatalf("overlay warp load failed (%T)", err)
	}
	// Compare to input records after origin collisions (mapwarp then NPC).
	// In particular, a later warp from the same cell to a different floor
	// voids the earlier shop edge; filtering must happen after this step.
	effective := map[int]map[marina2777XY]data.Warp{
		marina2777Outside: {}, marina2777Inside: {},
	}
	for _, v := range append(mapWarps, data.NPCWarps(raw)...) {
		from, to := g.Floors[v.Floor], g.Floors[v.ToFloor]
		if dst := effective[v.Floor]; dst != nil && from != nil && to != nil &&
			from.In(v.X, v.Y) && to.In(v.ToX, v.ToY) {
			dst[marina2777XY{v.X, v.Y}] = v
		}
	}
	doors := func(from, to int) []data.Warp {
		want, actual := map[marina2777XY]data.Warp{}, map[marina2777XY]data.Warp{}
		for xy, v := range effective[from] {
			if v.ToFloor == to {
				want[xy] = v
			}
		}
		for xy, v := range g.Warps[from] {
			if v.ToFloor == to {
				actual[xy] = v
			}
		}
		if len(want) == 0 || !reflect.DeepEqual(actual, want) {
			t.Fatalf("shop keys or effective warp fields differ from source %d -> %d (%d/%d)", from, to, len(actual), len(want))
		}
		result := make([]data.Warp, 0, len(actual))
		for _, v := range actual {
			if v.Free != "" || !g.Tiles.Walkable(g.Floors[from], v.X, v.Y) ||
				!g.Tiles.Walkable(g.Floors[to], v.ToX, v.ToY) {
				t.Fatalf("cannot certify fixed walkable shop edge %d (%d,%d)", from, v.X, v.Y)
			}
			switch v.Period {
			case "", "NULL", "A", "M", "N":
			default:
				t.Fatal("unrecognized shop period: no frozen open time")
			}
			result = append(result, v)
		}
		sort.Slice(result, func(i, j int) bool {
			a, b := result[i], result[j]
			return a.X < b.X || a.X == b.X && a.Y < b.Y
		})
		return result
	}
	return g, shop, doors(marina2777Outside, marina2777Inside), doors(marina2777Inside, marina2777Outside)
}

func marina2777NewWorld(t *testing.T, g *data.Game) *marina2777World {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "world.db"))
	if err != nil {
		t.Fatal("cannot open isolated database")
	}
	for _, s := range [][2]string{{marina2777RoofKey, marina2777RoofPost}, {marina2777NeighborKey, marina2777NeighborPost}} {
		if id, err := db.AddDengon(context.Background(), s[0], s[1]); err != nil || id != 1 {
			db.Close()
			t.Fatal("cannot seed exactly one synthetic post at each key")
		}
	}
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	m := &marina2777World{w: w, g: g, db: db, now: time.Unix(saEra+1200, 0).UTC()}
	w.now = func() time.Time { return m.now }
	w.Rules.EncounterRate = 0 // no unrelated encounter RNG in this manual movement probe
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done // wait for the World save barrier before closing the temp DB
		close(w.saves)
		if err := db.Close(); err != nil {
			t.Error("isolated database close failed")
		}
	})
	return m
}

func marina2777Messages[T proto.Message](msgs []proto.Message) []T {
	var out []T
	for _, v := range msgs {
		if got, ok := v.(T); ok {
			out = append(out, got)
		}
	}
	return out
}

func (m *marina2777World) position(t *testing.T, a marina2777Actor) (floor int, xy marina2777XY, epoch int) {
	t.Helper()
	m.w.Do(func() {
		if p := m.w.players[a.id]; p != nil {
			floor, xy, epoch = p.floor, marina2777XY{p.x, p.y}, p.moveEpoch
		}
	})
	if epoch <= 0 {
		t.Fatal("test character has no current movement epoch")
	}
	return
}

func (m *marina2777World) actor(t *testing.T, name string, floor int, at marina2777XY) marina2777Actor {
	t.Helper()
	if !m.plain(floor, at) {
		t.Fatal("login start must be walkable non-warp ground")
	}
	c := newChar(t, m.db, name, floor, at[0], at[1])
	c.Gold = marina2777Gold
	a := marina2777Actor{int(c.ID), &fakeClient{}}
	m.w.Enter(c, a.cl)
	f, xy, epoch := m.position(t, a)
	entries := marina2777Messages[*proto.EnterFloor](a.cl.take())
	if f != floor || xy != at || len(entries) != 1 || entries[0].Floor != floor ||
		(marina2777XY{entries[0].X, entries[0].Y}) != at || entries[0].MoveEpoch != epoch {
		t.Fatal("login did not start at the checked non-warp tile")
	}
	return a
}

func (m *marina2777World) plain(floor int, xy marina2777XY) bool {
	_, warp := m.g.WarpAt(floor, xy[0], xy[1])
	return !warp && m.g.Tiles.Walkable(m.g.Floors[floor], xy[0], xy[1])
}

func (m *marina2777World) nextTime(period string) {
	m.w.Do(func() {
		m.now = m.now.Add(time.Second) // also past both step rate and board DB gates
		seconds, timed := map[string]int64{"A": 1200, "N": 2100, "M": 4000}[period]
		if timed {
			n := m.now.Unix()
			next := n - (n-saEra)%saDay + seconds
			if next < n {
				next += saDay
			}
			m.now = time.Unix(next, 0).UTC()
		}
	})
}

func (m *marina2777World) step(t *testing.T, a marina2777Actor, to marina2777XY, warp *data.Warp) {
	t.Helper()
	floor, from, epoch := m.position(t, a)
	dir := -1
	for d, off := range MOVE {
		if from[0]+off[0] == to[0] && from[1]+off[1] == to[1] {
			dir = d
			break
		}
	}
	if dir < 0 {
		t.Fatalf("not a single step: %d %v -> %v", floor, from, to)
	}
	wantFloor, wantAt, wantEpoch, period := floor, to, epoch, ""
	if warp != nil {
		wantFloor, wantAt, wantEpoch, period = warp.ToFloor, marina2777XY{warp.ToX, warp.ToY}, epoch+1, warp.Period
		if warp.Floor != floor || (marina2777XY{warp.X, warp.Y}) != to || !m.plain(floor, from) {
			t.Fatal("portal command must be a new step from ordinary ground into the exact source key")
		}
	}
	m.nextTime(period)
	a.cl.take()
	m.w.MoveFromEntry(a.id, from[0], from[1], dir, epoch)
	msgs := a.cl.take()
	entries := marina2777Messages[*proto.EnterFloor](msgs)
	gotFloor, gotAt, gotEpoch := m.position(t, a)
	if gotFloor != wantFloor || gotAt != wantAt || gotEpoch != wantEpoch || len(marina2777Messages[*proto.PosCorrect](msgs)) != 0 {
		t.Fatalf("step %d %v -> %v: authority %d %v epoch %d; want %d %v epoch %d and no correction",
			floor, from, to, gotFloor, gotAt, gotEpoch, wantFloor, wantAt, wantEpoch)
	}
	if warp == nil {
		if len(entries) != 0 {
			t.Fatal("ordinary/leave-gate step unexpectedly sent EnterFloor")
		}
		return
	}
	if len(entries) != 1 || entries[0].Floor != wantFloor || (marina2777XY{entries[0].X, entries[0].Y}) != wantAt ||
		entries[0].MoveEpoch != wantEpoch {
		t.Fatal("portal did not send exactly one matching EnterFloor")
	}
}

// Return a terrain path of ordinary tiles, starting after start. If start
// is the landing (including a return gate), the first step is explicitly
// off all gates; no intermediate portal can teleport the test character.
func (m *marina2777World) route(floor int, start marina2777XY, accept func(marina2777XY) bool) ([]marina2777XY, bool) {
	queue := []marina2777XY{start}
	prev := map[marina2777XY]marina2777XY{start: start}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		if m.plain(floor, at) && accept(at) {
			var path []marina2777XY
			for p := at; p != start; p = prev[p] {
				path = append(path, p)
			}
			for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
				path[l], path[r] = path[r], path[l]
			}
			return path, true
		}
		for _, d := range MOVE {
			n := marina2777XY{at[0] + d[0], at[1] + d[1]}
			if _, seen := prev[n]; !seen && m.plain(floor, n) && m.g.Tiles.CanStep(m.g.Floors[floor], at[0], at[1], n[0], n[1]) {
				prev[n], queue = at, append(queue, n)
			}
		}
	}
	return nil, false
}

func (m *marina2777World) approach(v data.Warp, p marina2777XY) bool {
	return max(abs(p[0]-v.X), abs(p[1]-v.Y)) == 1 && m.plain(v.Floor, p) &&
		m.g.Tiles.CanStep(m.g.Floors[v.Floor], p[0], p[1], v.X, v.Y)
}

func (m *marina2777World) walkIn(t *testing.T, name string, v data.Warp) marina2777Actor {
	t.Helper()
	for _, off := range MOVE {
		start := marina2777XY{v.X + off[0], v.Y + off[1]}
		if m.approach(v, start) {
			a := m.actor(t, name, v.Floor, start)
			m.step(t, a, marina2777XY{v.X, v.Y}, &v)
			return a
		}
	}
	t.Fatalf("no ordinary approach for inbound shop gate (%d,%d)", v.X, v.Y)
	return marina2777Actor{}
}

func (m *marina2777World) leaveLanding(t *testing.T, a marina2777Actor) {
	t.Helper()
	floor, at, _ := m.position(t, a)
	for _, off := range MOVE {
		to := marina2777XY{at[0] + off[0], at[1] + off[1]}
		if m.plain(floor, to) && m.g.Tiles.CanStep(m.g.Floors[floor], at[0], at[1], to[0], to[1]) {
			m.step(t, a, to, nil)
			return
		}
	}
	t.Fatal("cannot step off the actual gate landing onto ordinary ground")
}

func (m *marina2777World) checkDoors(t *testing.T, in, out []data.Warp) {
	t.Helper()
	// Every inbound is exercised. Every outbound is exercised from a real
	// inbound landing, not by placing the player on its source/destination.
	walkers := make([]marina2777Actor, len(in))
	for i, v := range in {
		walkers[i] = m.walkIn(t, fmt.Sprintf("m27in%d", i), v)
	}
	for i, v := range out {
		found := false
		for j, a := range walkers {
			floor, pos, _ := m.position(t, a)
			if floor != v.Floor {
				continue
			}
			path, ok := m.route(floor, pos, func(p marina2777XY) bool { return m.approach(v, p) })
			if !ok {
				continue
			}
			for _, p := range path {
				m.step(t, a, p, nil)
			}
			m.step(t, a, marina2777XY{v.X, v.Y}, &v)
			m.leaveLanding(t, a)
			// Re-use the same inbound source for any remaining outbound keys,
			// but with a fresh ordinary login; never overwrite live positions.
			if i+1 < len(out) {
				walkers[j] = m.walkIn(t, fmt.Sprintf("m27re%d", i), in[j])
			}
			found = true
			break
		}
		if !found {
			t.Fatalf("no walked return approach to shop gate (%d,%d)", v.X, v.Y)
		}
	}
	for _, a := range walkers {
		if floor, _, _ := m.position(t, a); floor == marina2777Inside {
			m.leaveLanding(t, a)
		}
	}
}

func (m *marina2777World) checkRoofAndPosts(t *testing.T, afterWrite bool) {
	t.Helper()
	var atRoof int
	m.w.Do(func() {
		for _, e := range m.w.floors[marina2777Outside] {
			if e.npc == nil || e.npc.Function != "Dengon" {
				continue
			}
			// Check both the instance tile and configuration bounds; invisible
			// instances count, and no stale ID is used as a negative probe.
			if (e.x == 73 && e.y == 69) || (e.npc.X1 == 73 && e.npc.Y1 == 69) {
				atRoof++
			}
		}
	})
	if atRoof != 0 {
		t.Fatalf("overlay roof Dengon instances = %d, want 0", atRoof)
	}
	ctx := context.Background()
	for _, s := range []struct {
		key, seed string
		max       int
	}{
		{marina2777RoofKey, marina2777RoofPost, 1},
		{marina2777NeighborKey, marina2777NeighborPost, 1},
	} {
		if afterWrite && s.key == marina2777NeighborKey {
			s.max = 2
		}
		maxID, err := m.db.DengonMaxID(ctx, s.key)
		rows, readErr := m.db.DengonPosts(ctx, s.key, 1, s.max)
		if err != nil || readErr != nil || maxID != s.max || len(rows) != s.max || rows[1] != s.seed ||
			(s.max == 2 && !strings.HasPrefix(rows[2], marina2777WrittenPost+"\n")) {
			t.Fatalf("synthetic post key %s: expected exact original and exactly %d row(s)", s.key, s.max)
		}
	}
}

func (m *marina2777World) checkNeighbor(t *testing.T) {
	t.Helper()
	board := marina2777XY{87, 92}
	var id, seen int
	m.w.Do(func() {
		for _, e := range m.w.floors[marina2777Outside] {
			if e.npc != nil && e.name == marina2777BoardName && e.npc.Function == "Dengon" &&
				e.x == board[0] && e.y == board[1] && e.npc.X1 == board[0] && e.npc.Y1 == board[1] &&
				!e.hidden() {
				id, seen = e.id, seen+1
			}
		}
	})
	if seen != 1 || id == 0 {
		t.Fatal("unique visible neighbor board not found on current World")
	}
	// Board access is isolated from door geometry. Choose an ordinary tile in
	// talk range; old-side 3/4-tile roof clicks belong to the separate QA arm.
	var near marina2777XY
	found := false
	for radius := 1; radius <= 3 && !found; radius++ {
		for x := board[0] - radius; x <= board[0]+radius && !found; x++ {
			for y := board[1] - radius; y <= board[1]+radius; y++ {
				if max(abs(x-board[0]), abs(y-board[1])) == radius && m.plain(marina2777Outside, marina2777XY{x, y}) {
					near, found = marina2777XY{x, y}, true
					break
				}
			}
		}
	}
	if !found {
		t.Fatal("no ordinary neighbor-board tile in talk range")
	}
	a := m.actor(t, "m27board", marina2777Outside, near)
	assertPage := func(written bool) *proto.NpcWindow {
		windows := marina2777Messages[*proto.NpcWindow](a.cl.take())
		if len(windows) != 1 || windows[0].ID != id || windows[0].Kind != "wideinput" ||
			windows[0].Seq != seqDengon || windows[0].Buttons&BtnOK == 0 {
			t.Fatal("neighbor did not return its own writable Dengon window")
		}
		text := windows[0].Text
		writes := 0
		if written {
			writes = 1
		}
		if strings.Count(text, marina2777NeighborPost) != 1 || strings.Contains(text, marina2777RoofPost) ||
			strings.Count(text, marina2777WrittenPost) != writes {
			t.Fatal("neighbor displayed missing, duplicate, or wrong-key synthetic post")
		}
		return windows[0]
	}
	m.nextTime("")
	m.w.Talk(a.id, id)
	open := assertPage(false)
	m.nextTime("") // > 500 ms since the successful read
	m.w.NpcWindowReply(a.id, id, open.Seq, BtnOK, marina2777WrittenPost)
	assertPage(true)
	m.nextTime("")
	m.w.Talk(a.id, id)
	assertPage(true)
	m.checkRoofAndPosts(t, true)
}

func (m *marina2777World) checkTrade(t *testing.T, in data.Warp, raw data.NPC) {
	t.Helper()
	a := m.walkIn(t, "m27trade", in)
	var merchantID, seen int
	var merchantAt marina2777XY
	m.w.Do(func() {
		for _, e := range m.w.floors[marina2777Inside] {
			if e.npc != nil && e.name == marina2777ShopName && e.npc.Function == "ItemShop" &&
				reflect.DeepEqual(*e.npc, raw) && e.x >= raw.X1 && e.x <= raw.X2 && e.y >= raw.Y1 && e.y <= raw.Y2 && !e.hidden() {
				merchantID, merchantAt, seen = e.id, marina2777XY{e.x, e.y}, seen+1
			}
		}
	})
	if seen != 1 || merchantID == 0 {
		t.Fatal("did not reacquire unique visible merchant with current raw identity and spawn bounds")
	}
	floor, at, _ := m.position(t, a)
	path, ok := m.route(floor, at, func(p marina2777XY) bool {
		dx, dy := abs(p[0]-merchantAt[0]), abs(p[1]-merchantAt[1])
		dist := max(dx, dy)
		// Talk faces the player toward the merchant before shopTalk. At
		// two tiles this only lines up for a cardinal or exact diagonal ray.
		return dist == 1 || (dist == 2 && (dx == 0 || dy == 0 || dx == dy))
	})
	if !ok {
		t.Fatal("walked shop landing has no ordinary path to talk range")
	}
	for _, p := range path {
		m.step(t, a, p, nil)
	}
	oneShop := func(msgs []proto.Message, mode string, seq int) *proto.ShopWindow {
		t.Helper()
		wins := marina2777Messages[*proto.ShopWindow](msgs)
		if len(wins) != 1 || wins[0].ID != merchantID || wins[0].Title != marina2777ShopName || wins[0].Mode != mode || wins[0].Seq != seq {
			t.Fatalf("merchant did not send exactly one %s window", mode)
		}
		return wins[0]
	}
	assertFunds := func(msgs []proto.Message, gold, itemID, units int) int {
		t.Helper()
		var actualGold, count, wrong, slot int
		m.w.Do(func() {
			p := m.w.players[a.id]
			actualGold = p.char.Gold
			for i, it := range p.inv {
				if it == nil {
					continue
				}
				if it.ID != itemID || i < data.EquipSlots {
					wrong++
					continue
				}
				count, slot = count+it.count(), i
			}
		})
		if actualGold != gold || count != units || wrong != 0 {
			t.Fatalf("authority gold / selected units / other slots = %d/%d/%d, want %d/%d/0", actualGold, count, wrong, gold, units)
		}
		if msgs != nil {
			inv := marina2777Messages[*proto.Inventory](msgs)
			if len(inv) != 1 || inv[0].Gold != gold || len(inv[0].Items) != units ||
				(units == 1 && (inv[0].Items[0].ID != itemID || inv[0].Items[0].Slot != slot || max(1, inv[0].Items[0].Pile) != 1)) {
				t.Fatal("transaction must send exactly one matching Inventory update")
			}
		}
		return slot
	}
	a.cl.take()
	m.w.Talk(a.id, merchantID)
	menu := oneShop(a.cl.take(), "menu", seqShopStart)
	m.w.NpcWindowReply(a.id, merchantID, menu.Seq, 0, "1")
	buy := oneShop(a.cl.take(), "buy", seqShopBuy)
	// Prices are the player's quoted amounts, not calls to either settlement
	// or pricing helper. Identify one ordinary resellable accessory unit by
	// the independently loaded catalog's public item signature.
	idx, itemID, price := -1, -1, 0
	for i, q := range buy.Items {
		if q.Sealed || q.Fame != -1 || q.Price <= 0 || q.Price > marina2777Gold {
			continue
		}
		var item *data.ItemDef
		matches := 0
		for _, d := range m.g.Items {
			if d != nil && d.Name == q.Name && d.Level == q.Level && d.Image == q.Image && d.Memo == q.Info {
				item, matches = d, matches+1
			}
		}
		if matches == 1 && item.Type >= 8 && item.Type <= 15 && (!item.CanPile || item.InitialPile <= 1) {
			idx, itemID, price = i, item.ID, q.Price
			break
		}
	}
	if idx < 0 {
		t.Fatal("fixture has no uniquely identifiable positive-price single accessory quote")
	}
	assertFunds(nil, marina2777Gold, itemID, 0)
	m.w.NpcWindowReply(a.id, merchantID, buy.Seq, 0, fmt.Sprintf("%d|1", idx+1))
	bought := a.cl.take()
	afterBuy := marina2777Gold - price
	slot := assertFunds(bought, afterBuy, itemID, 1)
	oneShop(bought, "buy", seqShopBuy)

	m.w.Talk(a.id, merchantID)
	menu = oneShop(a.cl.take(), "menu", seqShopStart)
	m.w.NpcWindowReply(a.id, merchantID, menu.Seq, 0, "2")
	sell := oneShop(a.cl.take(), "sell", seqShopSell)
	if len(sell.Items) != 1 || sell.Items[0].Slot != slot || sell.Items[0].Sealed ||
		sell.Items[0].Price <= 0 || sell.Items[0].Name != buy.Items[idx].Name || max(1, sell.Items[0].Pile) != 1 {
		t.Fatal("fixture did not quote a positive sale for the actual bought unit")
	}
	m.w.NpcWindowReply(a.id, merchantID, sell.Seq, 0, fmt.Sprintf("%d|1", slot))
	sold := a.cl.take()
	assertFunds(sold, afterBuy+sell.Items[0].Price, itemID, 0)
	if refreshed := oneShop(sold, "sell", seqShopSell); len(refreshed.Items) != 0 {
		t.Fatal("sold unit remains in sell window")
	}
}
