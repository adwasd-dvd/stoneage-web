package world

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Real goods and the real script library for #131 (131-1065). The synthetic
// stone in qa_disposal_scope_test.go cannot sign these. want* come from reading
// c4ce04cb, so green means "behaves as read", not "this is the desired rule".

// The library pinned by server/tools/script2import/pause_catalog.py.
const qaDiscardMeatLibrarySHA = "86197d2af4f1ce882ba5d875878f0fa8c27d8a847f1c7ca68c9e72e27f3717d4"

// The item table this head ships, which LoadItems reads from STONEAGE_TEST_DATA.
const (
	qaDiscardMeatTableSize = 4814965
	qaDiscardMeatTableSHA  = "d4db5853f5c67537ae836c7c146dda9c6a3ad179e98f54e28676112fe69f1d73"
)

type qaDiscardMeat struct {
	id      int
	name    string
	program string // the only library program expected to name it
}

// The last three heal HP. The client must leave them alone; the server has no
// such rule, so here they only record that fact.
var qaDiscardMeats = []qaDiscardMeat{
	{1240, "小块气力肉", ""}, {1241, "普通的气力肉", ""}, {1242, "带骨的气力肉", ""}, {1243, "大片的气力肉", ""},
	{1244, "大块气力肉", "assa-e0c9285db374"}, {1245, "最棒的气力肉", "assa-434f0a6c7505"},
	{1811, "宠物忠诚肉片", ""},
	{12888, "小点心肉", ""}, {12896, "非常好吃的肉", ""}, {12897, "超级好吃的肉", ""},
}

func qaDiscardMeatTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" ,|=:：，", r) })
}

// qaDiscardMeatTable pins the whole item table. It must run before setup, which
// skips without data and falls back to another directory without the variable.
func qaDiscardMeatTable(t *testing.T) {
	t.Helper()
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Fatal("STONEAGE_TEST_DATA is required: no item table, no verdict")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "item", "itemset6.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); len(raw) != qaDiscardMeatTableSize || got != qaDiscardMeatTableSHA {
		t.Fatalf("item table is %d bytes %s, want the pinned %d bytes %s", len(raw), got, qaDiscardMeatTableSize, qaDiscardMeatTableSHA)
	}
	t.Logf("QATABLE bytes=%d sha256=%s", len(raw), qaDiscardMeatTableSHA)
}

type qaDiscardMeatWorld struct {
	w  *World
	id int
	cl *fakeClient

	theirs *entity      // another player's item of the same kind, put down by put
	before map[int]bool // what already lay on the floor when the sample began
}

func newQADiscardWorld(t *testing.T) *qaDiscardMeatWorld {
	t.Helper()
	qaDiscardMeatTable(t)
	w, db, g := setup(t) // the repository's own item table, unmodified
	for _, m := range qaDiscardMeats {
		d := g.Items[m.id]
		if d == nil || d.Name != m.name || d.UseFunc != "ITEM_useRecovery" || !d.CanPetMail {
			t.Fatalf("item %d is not the expected real meat: %+v", m.id, d)
		}
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
		}
	})
	c, cl := petOwner(t, w, db, "qa-meat", 80, 60)
	return &qaDiscardMeatWorld{w: w, id: int(c.ID), cl: cl}
}

// put hands over a fresh real item and returns the one frame this publish sent.
func (q *qaDiscardMeatWorld) put(t *testing.T, slot int, m qaDiscardMeat, mark func(*Item)) (wire proto.InvItem, count int) {
	t.Helper()
	sent, room, lost := 0, 0, false
	q.w.Do(func() {
		e := q.w.players[q.id]
		def := q.w.game.Items[m.id]
		free := func() (tiles [][2]int) {
			for _, d := range MOVE {
				if x, y := e.x+d[0], e.y+d[1]; !e.busy() && q.w.tileFree(e.floor, x, y, "item", "gold") {
					tiles = append(tiles, [2]int{x, y})
				}
			}
			return tiles
		}
		// Theirs is fresh for every sample, as the floor clears itself after 20
		// seconds and loading the library takes time.
		if o := q.theirs; o != nil && q.w.floors[e.floor][o.id] == o {
			q.w.removeGround(o)
		}
		q.theirs = nil
		if tiles := free(); len(tiles) != 0 {
			one := q.w.newItem(def)
			one.Pile = 1
			q.theirs = q.w.putGround(e.floor, tiles[0][0], tiles[0][1], "item", def.Name, def.Image, &ground{item: one, owner: e.char.ID + 1})
		}
		// One tile holds one item and only eight are tried, so clear every item
		// this player left, of any kind. Otherwise the ninth kind finds no tile
		// and a full ground reads like a refusal. Theirs must stay.
		for _, o := range q.w.floors[e.floor] {
			if o.ground != nil && o.ground.item != nil && o.ground.owner == e.char.ID {
				q.w.removeGround(o)
			}
		}
		lost = q.theirs == nil || q.w.floors[e.floor][q.theirs.id] != q.theirs
		room = len(free())
		q.before = map[int]bool{}
		for id, o := range q.w.floors[e.floor] {
			if o.ground != nil {
				q.before[id] = true
			}
		}
		it := q.w.newItem(def)
		it.Pile = 1
		if def.CanPile {
			it.Pile = 4
		}
		if mark != nil {
			mark(it)
		}
		e.inv, e.dropCounts = &inventory{}, nil
		e.inv[slot], count = it, it.count()
		q.cl.take()
		q.w.itemsChanged(e)
		for _, msg := range q.cl.take() {
			if v, ok := msg.(*proto.Inventory); ok {
				for _, x := range v.Items {
					if x.Slot == slot {
						wire = x
						sent++
					}
				}
			}
		}
	})
	t.Logf("QAROOM %d slot=%d free=%d", m.id, slot, room)
	if lost {
		t.Fatalf("%d slot %d: another player's item is not there, no verdict", m.id, slot)
	}
	if room == 0 {
		t.Fatalf("%d slot %d: no free tile to start from, no verdict", m.id, slot)
	}
	if sent != 1 || wire.ID != m.id || wire.Guard == "" || wire.Instance == "" {
		t.Fatalf("%d slot %d: bad frame (%d): %+v", m.id, slot, sent, wire)
	}
	return wire, count
}

// landed counts what reached the floor since put: mine is this meat under this
// player, other is anything else, or something gone that lay there before.
func (q *qaDiscardMeatWorld) landed(m qaDiscardMeat) (mine, other int, last *entity) {
	e, kept := q.w.players[q.id], 0
	for id, o := range q.w.floors[e.floor] {
		switch {
		case o.ground == nil:
		case q.before[id]:
			kept++
		case o.ground.item != nil && o.ground.item.ID == m.id && o.ground.owner == e.char.ID:
			mine, last = mine+o.ground.item.count(), o
		default:
			other++
		}
	}
	return mine, other + len(q.before) - kept, last
}

// expect checks bag, ground, server receipt and the receipt the client was sent.
func (q *qaDiscardMeatWorld) expect(t *testing.T, label string, slot int, m qaDiscardMeat, left, dropped int) {
	t.Helper()
	pile, receipt, ground, other, blind := 0, 0, 0, 0, false
	q.w.Do(func() {
		e := q.w.players[q.id]
		for i, it := range e.inv {
			if it != nil && i == slot && it.ID == m.id {
				pile = it.count()
			} else if it != nil {
				other++
			}
		}
		for i, n := range e.dropCounts {
			if i == slot {
				receipt = n
			} else {
				other += n
			}
		}
		n, strange, o := q.landed(m)
		ground, other = n, other+strange
		if o != nil { // control: the same item under another owner must not pass
			o.ground.owner++
			n, strange, _ = q.landed(m)
			o.ground.owner--
			blind = n != 0 || strange != 1
		}
		if v := q.theirs; v.ground.owner != e.char.ID+1 || v.ground.item.ID != m.id || v.ground.item.count() != 1 {
			other++
		}
	})
	if blind {
		t.Errorf("%d slot %d %s: a wrong owner went unnoticed", m.id, slot, label)
	}
	told := -1
	for _, msg := range q.cl.take() {
		if v, ok := msg.(*proto.Inventory); ok && len(v.DropCounts) > slot {
			told = v.DropCounts[slot]
		}
	}
	t.Logf("QAMEAT %d slot=%d %s: pile=%d receipt=%d ground=%d told=%d", m.id, slot, label, pile, receipt, ground, told)
	if pile != left || receipt != dropped || ground != dropped || other != 0 {
		t.Errorf("%d slot %d %s: pile=%d receipt=%d ground=%d other=%d, want %d/%d/%d/0", m.id, slot, label, pile, receipt, ground, other, left, dropped, dropped)
	}
	if told != -1 && told != dropped {
		t.Errorf("%d slot %d %s: client was told %d, want %d", m.id, slot, label, told, dropped)
	}
	if label == "auto" && dropped == 1 && told != 1 {
		t.Errorf("%d slot %d: no receipt reached the client", m.id, slot)
	}
}

// check: one item per bag page, automatic request, replay, then manual control.
func (q *qaDiscardMeatWorld) check(t *testing.T, m qaDiscardMeat, open bool, mark func(*Item)) {
	t.Helper()
	for _, slot := range []int{9, 24, 39} {
		wire, n := q.put(t, slot, m, mark)
		if (wire.Flags&256 != 0) != open {
			t.Errorf("%d slot %d: flag 256 = %v, want %v", m.id, slot, wire.Flags&256 != 0, open)
		}
		auto := wire.Guard + ":stw:" + wire.Instance
		q.w.CheckedItemDrop(q.id, slot, auto+"0", n) // somebody else's instance
		q.expect(t, "wrong instance", slot, m, n, 0)
		q.w.CheckedItemDrop(q.id, slot, auto, n+1)
		q.expect(t, "wrong count", slot, m, n, 0)
		gone := 0
		if open {
			gone = 1
		}
		// Ask even without the flag: the server must refuse by itself.
		q.w.CheckedItemDrop(q.id, slot, auto, n)
		q.expect(t, "auto", slot, m, n-gone, gone)
		q.w.CheckedItemDrop(q.id, slot, auto, n)
		if open {
			q.expect(t, "replay", slot, m, n-1, 1)
			continue
		}
		q.expect(t, "replay", slot, m, n, 0)
		// A manual drop of the same item succeeds, so protection and not the
		// ground or the place refused the automatic one.
		q.w.CheckedItemDrop(q.id, slot, wire.Guard, n)
		q.expect(t, "manual", slot, m, n-1, 1)
	}
	if n := q.w.Panics(); n != 0 {
		t.Fatalf("world panicked %d times", n)
	}
}

// Without a loaded library all ten are open, except under real item marks.
func TestQADiscardMeatNoLibrary(t *testing.T) {
	q := newQADiscardWorld(t)
	for _, m := range qaDiscardMeats {
		t.Run(fmt.Sprint(m.id), func(t *testing.T) { q.check(t, m, true, nil) })
	}
	for _, m := range qaDiscardMeats[4:7] {
		t.Run(fmt.Sprintf("%d_reward", m.id), func(t *testing.T) {
			q.check(t, m, false, func(it *Item) { it.QuestReward = true })
		})
		t.Run(fmt.Sprintf("%d_mission", m.id), func(t *testing.T) {
			q.check(t, m, false, func(it *Item) { it.AngelMissionID = 7 })
		})
	}
}

// qaDiscardMeatRaw lists every step of the raw file naming one of the meats, and
// writes a copy in which those of drop are renamed. Only the temp copy changes.
func qaDiscardMeatRaw(t *testing.T, raw []byte, drop qaDiscardMeat) (hits map[string][]string, path string) {
	t.Helper()
	var file map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&file); err != nil {
		t.Fatal(err)
	}
	programs, _ := file["programs"].([]any)
	t.Logf("QALIB version=%v programs=%d", file["version"], len(programs))
	hits = map[string][]string{}
	edits := 0
	for _, entry := range programs {
		p, _ := entry.(map[string]any)
		for _, key := range []string{"steps", "code"} {
			lines, _ := p[key].([]any)
			for i, l := range lines {
				line, _ := l.([]any)
				for j, f := range line {
					s, _ := f.(string)
					for _, m := range qaDiscardMeats {
						if !slices.Contains(qaDiscardMeatTokens(s), m.name) {
							continue
						}
						id := fmt.Sprint(p["id"])
						hits[m.name] = append(hits[m.name], id)
						if drop.id == 0 {
							t.Logf("QALIB %s %s[%d] op=%v names %s, unavailable=%t", id, key, i+1, line[0], m.name, p["unavailable"] != nil && p["unavailable"] != "")
						}
						if m.id == drop.id {
							line[j] = strings.ReplaceAll(s, m.name, "无此测试肉")
							edits++
						}
					}
				}
			}
		}
	}
	if drop.id == 0 {
		return hits, ""
	}
	if edits == 0 {
		t.Fatalf("no step names %s", drop.name)
	}
	out, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "scripts.json")
	if err := os.WriteFile(path, out, 0600); err != nil {
		t.Fatal(err)
	}
	return hits, path
}

func (q *qaDiscardMeatWorld) load(t *testing.T, path string) {
	t.Helper()
	q.w.Do(func() {
		n, err := q.w.LoadAIResidentScripts(path)
		if err != nil || n == 0 {
			t.Errorf("load: n=%d err=%v", n, err)
		}
	})
	if t.Failed() {
		t.FailNow()
	}
}

// sources names every loaded program that protects m, by this test's own scan.
func (q *qaDiscardMeatWorld) sources(m qaDiscardMeat) (ids []string, kept bool) {
	q.w.Do(func() {
		seen := map[string]bool{}
		a := q.w.aiActors
		for _, set := range []map[string]*activities.Script{a.scripts, a.activityScripts} {
			for _, s := range set {
				items := slices.Clone(s.Requirements().Items)
				if s.Contract != nil {
					items = append(append(items, s.Contract.Consumes.Items...), s.Contract.Produces.Items...)
				}
				for _, it := range items {
					seen[s.ID] = seen[s.ID] || it.ID == m.id || it.Name == m.name
				}
				for _, line := range s.Code {
					for _, f := range line {
						seen[s.ID] = seen[s.ID] || slices.Contains(qaDiscardMeatTokens(f), m.name)
					}
				}
			}
		}
		maps.DeleteFunc(seen, func(_ string, hit bool) bool { return !hit })
		ids = slices.Sorted(maps.Keys(seen))
		kept = q.w.residentProtectedItem(q.w.game.Items[m.id])
	})
	return ids, kept
}

// The real library protects 1244 and 1245 through one "丢弃中为" line each, in
// programs marked unavailable. Missing or different data must fail, not skip.
func TestQADiscardMeatRealLibrary(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Fatal("STONEAGE_SCRIPT_TEST_DATA is required: no library, no verdict")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != qaDiscardMeatLibrarySHA {
		t.Fatalf("library is %s, want the pinned %s", got, qaDiscardMeatLibrarySHA)
	}
	hits, _ := qaDiscardMeatRaw(t, raw, qaDiscardMeat{})
	q := newQADiscardWorld(t)
	// Each arm reloads the same world; freed is the meat whose word was removed.
	arm := func(name, lib string, freed int) {
		t.Run(name, func(t *testing.T) {
			q.load(t, lib)
			for _, m := range qaDiscardMeats {
				t.Run(fmt.Sprint(m.id), func(t *testing.T) {
					var want []string
					if m.program != "" && m.id != freed {
						want = []string{m.program}
					}
					ids, kept := q.sources(m)
					t.Logf("QAKEEP %d sources=%v kept=%v", m.id, ids, kept)
					if !slices.Equal(ids, want) || kept != (want != nil) {
						t.Errorf("sources=%v kept=%v, want %v", ids, kept, want)
					}
					q.check(t, m, want == nil, nil)
				})
			}
		})
	}
	arm("real", path, 0)
	for _, m := range qaDiscardMeats {
		if m.program == "" {
			if len(hits[m.name]) != 0 {
				t.Errorf("%s is named by %v", m.name, hits[m.name])
			}
			continue
		}
		t.Run(fmt.Sprintf("registered_%d", m.id), func(t *testing.T) {
			if !slices.Equal(hits[m.name], []string{m.program}) {
				t.Errorf("raw steps naming it: %v, want one in %s", hits[m.name], m.program)
			}
			q.load(t, path)
			q.w.Do(func() {
				s := q.w.aiActors.scripts[m.program]
				if s == nil {
					t.Error("program is not registered")
					return
				}
				word := slices.ContainsFunc(s.Code, func(line []string) bool {
					return len(line) > 2 && line[0] == "set" && line[1] == "丢弃中为" &&
						slices.ContainsFunc(line[2:], func(f string) bool { return slices.Contains(qaDiscardMeatTokens(f), m.name) })
				})
				trial := false
				for _, starts := range q.w.aiActors.scriptStarts {
					for _, x := range starts {
						trial = trial || x.program == s && x.trial
					}
				}
				t.Logf("QAREG %s title=%q unavailable=%q word=%v trial=%v", s.ID, s.Title, s.Unavailable, word, trial)
				if s.Unavailable == "" || !word || trial {
					t.Error("want registered, unavailable, naming the meat in 丢弃中为, and never offered as a trial")
				}
			})
		})
		// Control in a temp copy only: without that word, this meat alone opens.
		_, lib := qaDiscardMeatRaw(t, raw, m)
		arm(fmt.Sprintf("without_word_%d", m.id), lib, m.id)
	}
	arm("real_again", path, 0)
}
