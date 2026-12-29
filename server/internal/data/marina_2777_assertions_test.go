package data

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const marina2777AssertSource = "genout/2000npc_m.create"

type marina2777Mark struct {
	count int
	row   [32]byte
}

type marina2777DoorKey [3]int // floor, x, y

type marina2777DoorValue struct {
	To                   [3]int
	Period, Source, Free [32]byte
}

type marina2777Mass struct {
	Count int
	SHA   [32]byte
}

type marina2777Snapshot struct {
	marks      [4]marina2777Mark // normal, roof, neighbor, merchant
	all, minus marina2777Mass
	removed    bool
	doors      map[marina2777DoorKey]marina2777DoorValue
}

// #2777: compare in this test, not through a second runner or log consumer.
func TestMarinaShopRoofOnlyDelta2777(t *testing.T) {
	base, overlay := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || overlay == "" {
		t.Fatal("both identified data mounts are required")
	}
	var raw [2][4]marina2777Mark
	var doors [2]map[marina2777DoorKey]marina2777DoorValue
	if !t.Run("input_pins_and_effective_doors", func(t *testing.T) {
		marina2777CheckPins(t, base, overlay)
		baseSizes := marina2777MapSizes(t, base)
		overlaySizes := marina2777MapSizes(t, overlay)
		raw[0], doors[0] = marina2777Raw(t, base, baseSizes, nil)
		raw[1], doors[1] = marina2777Raw(t, overlay, baseSizes, overlaySizes)
	}) {
		return
	}

	frozen := marina2777Capture(t, "frozen", base, overlay, (*Game).applyFishingAreaFrozen2777, &raw[1][1].row)
	// The frozen Game and all its loader-owned data are out of scope. Only
	// fixed-size NPC summaries/marks and a door table of scalar values survive.
	runtime.GC()
	actual := marina2777Capture(t, "actual", base, overlay, (*Game).ApplyFishingArea, nil)

	for i, stage := range [...]string{"base", "overlay", "overlay_reload"} {
		t.Run(stage, func(t *testing.T) {
			ref, got := frozen[i], actual[i]
			input := 0
			want := ref.all
			if i != 0 {
				input = 1
				if ref.marks[1] != raw[1][1] || !ref.removed || ref.all.Count != ref.minus.Count+1 {
					t.Fatal("frozen overlay must retain exactly the one original roof row")
				}
				if got.marks[1].count != 0 {
					t.Fatalf("roof board at 2000(73,69) still present: %d, want 0", got.marks[1].count)
				}
				want = ref.minus
			}
			wantMarks := raw[input]
			if i != 0 {
				wantMarks[1] = marina2777Mark{}
			}
			if ref.marks != raw[input] || got.marks != wantMarks {
				t.Fatal("normal/roof/neighbor/merchant row or multiplicity differs from source")
			}
			if got.all != want {
				t.Fatalf("all-floor NPC multiset: got %d/%x, want %d/%x", got.all.Count, got.all.SHA, want.Count, want.SHA)
			}
			marina2777EqualDoors(t, "frozen versus raw", ref.doors, doors[input])
			marina2777EqualDoors(t, "actual versus raw", got.doors, doors[input])
			if i == 2 {
				if ref.all != frozen[1].all || got.all != actual[1].all {
					t.Fatal("repeat overlay changed an all-floor NPC multiset")
				}
				marina2777EqualDoors(t, "frozen reload versus first", ref.doors, frozen[1].doors)
				marina2777EqualDoors(t, "actual reload versus first", got.doors, actual[1].doors)
			}
			t.Logf("NPC %d/%x -> %d/%x; shop door keys %d", ref.all.Count, ref.all.SHA, got.all.Count, got.all.SHA, len(got.doors))
		})
	}
}

func marina2777CheckPins(t *testing.T, base, overlay string) {
	t.Helper()
	for i, x := range [...]struct{ root, path, sha string }{
		{base, "map/sainasu/marinasu/2000", "2612ce91943e122c29380b3d7d4803d2a592aab3f81df7107d7a4ce0133e5999"},
		{base, "npc/" + marina2777AssertSource, "cee4824d16df3556b44c88667d777a3beee0e4e0124f178fad5a0846c614229d"},
		{overlay, "map/sainasu/marinasu/marinasu", "347d3d4fa9abc7007bf0a07cfff400cc958af78600f7a07e2a597c9078517d66"},
		{overlay, "npc/" + marina2777AssertSource, "1127925117c83fdf0b1983878dad7ec41575cfa303627b083d065c877e0c94f4"},
	} {
		f, err := os.Open(filepath.Join(x.root, x.path))
		if err != nil {
			t.Fatalf("pin %c unreadable (%T)", 'A'+i, err)
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("pin %c could not be read completely", 'A'+i)
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != x.sha {
			t.Fatalf("pin %c does not match the frozen input", 'A'+i)
		}
	}
}

// Keep dimensions only. Read sorted LS2MAP headers, not tile/object planes.
// As with LoadFloors, incomplete LS2MAP records do not override valid floors.
func marina2777MapSizes(t *testing.T, root string) map[int][2]int {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(filepath.Join(root, "map"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk raw map headers (%T)", err)
	}
	slices.Sort(paths)
	out := make(map[int][2]int)
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			t.Fatalf("open raw map input (%T)", err)
		}
		var header [44]byte
		n, err := io.ReadFull(f, header[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			_ = f.Close()
			t.Fatalf("read raw map header (%T)", err)
		}
		if n < 6 || string(header[:6]) != "LS2MAP" {
			_ = f.Close()
			continue
		}
		st, statErr := f.Stat()
		closeErr := f.Close()
		id := int(binary.BigEndian.Uint16(header[6:]))
		w, h := int(binary.BigEndian.Uint16(header[40:])), int(binary.BigEndian.Uint16(header[42:]))
		if statErr != nil || closeErr != nil {
			t.Fatalf("could not verify raw floor %d", id)
		}
		if n != len(header) || st.Size() < 44+4*int64(w)*int64(h) {
			continue
		}
		out[id] = [2]int{w, h}
	}
	return out
}

func marina2777DoorPair(from, to int) bool {
	return from == 2000 && to == 2002 || from == 2002 && to == 2000
}

func marina2777Door(w Warp) marina2777DoorValue {
	return marina2777DoorValue{[3]int{w.ToFloor, w.ToX, w.ToY},
		sha256.Sum256([]byte(w.Period)), sha256.Sum256([]byte(w.Source)), sha256.Sum256([]byte(w.Free))}
}

// Decode records in input order and resolve all eligible origin competitors
// before filtering to 2000 <-> 2002. Never read actual/frozen Game.Warps here.
func marina2777Raw(t *testing.T, root string, baseSizes, overlaySizes map[int][2]int) ([4]marina2777Mark, map[marina2777DoorKey]marina2777DoorValue) {
	t.Helper()
	npcs, err := LoadNPCs(filepath.Join(root, "npc"))
	if err != nil {
		t.Fatalf("read raw NPC records (%T)", err)
	}
	var marks [4]marina2777Mark
	for _, n := range npcs {
		k := marina2777MarkIndex(n)
		if k < 0 {
			continue
		}
		if k < 3 && (n.Source != marina2777AssertSource || n.Type != "npcgen_dengon" || n.Sprite != 10062 ||
			n.X1 != n.X || n.X2 != n.X || n.Y1 != n.Y || n.Y2 != n.Y) {
			t.Fatalf("raw board %d has the wrong identity", k)
		}
		marks[k].count++
		marks[k].row = marina2777NPCDigest(t, n)
	}
	want := [4]int{1, 0, 1, 1}
	if overlaySizes != nil {
		want = [4]int{0, 1, 1, 1}
	}
	if got := [4]int{marks[0].count, marks[1].count, marks[2].count, marks[3].count}; got != want {
		t.Fatalf("raw normal/roof/neighbor/merchant counts = %v, want %v", got, want)
	}

	mapwarp, err := os.ReadFile(filepath.Join(root, "map", "mapwarp.txt"))
	if err != nil {
		t.Fatalf("read raw mapwarp rows (%T)", err)
	}
	lookup := func(id int) ([2]int, bool) {
		if overlaySizes != nil && IsFishingArea(id) {
			s, ok := overlaySizes[id]
			return s, ok
		}
		s, ok := baseSizes[id]
		return s, ok
	}
	in := func(sz [2]int, x, y int) bool { return x >= 0 && x < sz[0] && y >= 0 && y < sz[1] }
	effective := make(map[marina2777DoorKey]marina2777DoorValue)
	visit := func(w Warp) {
		if w.Floor != 2000 && w.Floor != 2002 {
			return
		}
		a, okA := lookup(w.Floor)
		b, okB := lookup(w.ToFloor)
		if !okA || !okB || overlaySizes != nil && (!in(a, w.X, w.Y) || !in(b, w.ToX, w.ToY)) {
			return
		}
		key := marina2777DoorKey{w.Floor, w.X, w.Y}
		if marina2777DoorPair(w.Floor, w.ToFloor) {
			effective[key] = marina2777Door(w)
		} else {
			delete(effective, key) // A valid non-shop winner shadows even a shop row.
		}
	}
	for line := range strings.SplitSeq(GBK(mapwarp), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		p := strings.Split(line, ":")
		if len(p) < 4 {
			continue
		}
		a, okA := marina2777XYZ(p[2])
		b, okB := marina2777XYZ(p[3])
		if okA && okB {
			visit(Warp{Floor: a[0], X: a[1], Y: a[2], ToFloor: b[0], ToX: b[1], ToY: b[2],
				Period: p[1], Source: "mapwarp.txt"})
		}
	}
	for _, n := range npcs {
		if n.Type != "npcgen_warp" || (n.Floor != 2000 && n.Floor != 2002) {
			continue
		}
		w := Warp{Floor: n.Floor, X: n.X, Y: n.Y, Source: n.Source}
		if strings.Contains(n.Arg, "FREEMORE") {
			w.ToFloor, w.ToX, w.ToY, w.Free = n.Floor, n.X, n.Y, n.Arg
		} else {
			if len(n.Args) < 3 {
				continue
			}
			id, a := strconv.Atoi(n.Args[0])
			x, b := strconv.Atoi(n.Args[1])
			y, c := strconv.Atoi(n.Args[2])
			if a != nil || b != nil || c != nil {
				continue
			}
			w.ToFloor, w.ToX, w.ToY = id, x, y
			if len(n.Args) > 3 {
				w.Period = n.Args[3]
			}
		}
		visit(w)
	}
	var inbound, outbound int
	for k := range effective {
		if k[0] == 2000 {
			inbound++
		} else {
			outbound++
		}
	}
	if inbound == 0 || outbound == 0 {
		t.Fatal("raw inputs must identify shop door keys in both directions")
	}
	return marks, effective
}

func marina2777XYZ(s string) ([3]int, bool) {
	var out [3]int
	p := strings.SplitN(s, ",", 4)
	if len(p) < 3 {
		return out, false
	}
	for i := range out {
		v, err := strconv.Atoi(strings.TrimSpace(p[i]))
		if err != nil {
			return out, false
		}
		out[i] = v
	}
	return out, true
}

func marina2777MarkIndex(n NPC) int {
	if n.Floor == 2000 && n.Function == "Dengon" && n.Name == "玛丽娜丝的传言板" {
		switch [2]int{n.X, n.Y} {
		case [2]int{70, 60}:
			return 0
		case [2]int{73, 69}:
			return 1
		case [2]int{87, 92}:
			return 2
		}
	}
	if n.Floor == 2002 && n.Function == "ItemShop" && n.Name == "玛丽娜丝的道具店" {
		return 3
	}
	return -1
}

func marina2777NPCDigest(t *testing.T, n NPC) [32]byte {
	t.Helper()
	b, err := json.Marshal(n)
	var decoded NPC
	if err != nil || json.Unmarshal(b, &decoded) != nil || !reflect.DeepEqual(n, decoded) {
		t.Fatal("full NPC row cannot be represented losslessly")
	}
	return sha256.Sum256(b)
}

func marina2777Capture(t *testing.T, arm, base, overlay string, apply func(*Game, string) error, remove *[32]byte) [3]marina2777Snapshot {
	t.Helper()
	g, err := Load(base)
	if err != nil {
		t.Fatalf("%s/base: Load failed (%T)", arm, err)
	}
	var out [3]marina2777Snapshot
	out[0] = marina2777Summarize(t, g, nil)
	for i, stage := range [...]string{"overlay", "overlay_reload"} {
		if err := apply(g, overlay); err != nil {
			t.Fatalf("%s/%s: ApplyFishingArea failed (%T)", arm, stage, err)
		}
		out[i+1] = marina2777Summarize(t, g, remove)
	}
	return out
}

func marina2777Summarize(t *testing.T, g *Game, remove *[32]byte) marina2777Snapshot {
	t.Helper()
	var snap marina2777Snapshot
	ids := make([]int, 0, len(g.Floors))
	for floor := range g.Floors {
		ids = append(ids, floor)
	}
	for floor := range g.NPCs {
		if g.Floors[floor] == nil {
			t.Fatalf("NPC placement on absent floor %d", floor)
		}
	}
	slices.Sort(ids)
	all, minus := sha256.New(), sha256.New()
	for _, floor := range ids {
		rows := make([][32]byte, 0, len(g.NPCs[floor]))
		for _, n := range g.NPCs[floor] {
			if n.Floor != floor {
				t.Fatalf("NPC placement floor/key mismatch on %d", floor)
			}
			d := marina2777NPCDigest(t, n)
			if k := marina2777MarkIndex(n); k >= 0 {
				snap.marks[k].count++
				snap.marks[k].row = d
			}
			rows = append(rows, d)
		}
		slices.SortFunc(rows, func(a, b [32]byte) int { return slices.Compare(a[:], b[:]) })
		var header [16]byte
		binary.BigEndian.PutUint64(header[:8], uint64(floor))
		binary.BigEndian.PutUint64(header[8:], uint64(len(rows)))
		_, _ = all.Write(header[:])
		snap.all.Count += len(rows)
		cut := -1
		if remove != nil && floor == 2000 {
			for i, row := range rows {
				if row == *remove {
					cut, snap.removed = i, true
					break
				}
			}
		}
		count := len(rows)
		if cut >= 0 {
			count--
		}
		binary.BigEndian.PutUint64(header[8:], uint64(count))
		_, _ = minus.Write(header[:])
		snap.minus.Count += count
		for i, row := range rows {
			_, _ = all.Write(row[:])
			if i != cut {
				_, _ = minus.Write(row[:])
			}
		}
	}
	copy(snap.all.SHA[:], all.Sum(nil))
	copy(snap.minus.SHA[:], minus.Sum(nil))
	snap.doors = make(map[marina2777DoorKey]marina2777DoorValue)
	for _, floor := range [...]int{2000, 2002} {
		for xy, w := range g.Warps[floor] {
			if !marina2777DoorPair(floor, w.ToFloor) {
				continue
			}
			if w.Floor != floor || w.X != xy[0] || w.Y != xy[1] {
				t.Fatalf("shop door key/payload mismatch at %d(%d,%d)", floor, xy[0], xy[1])
			}
			snap.doors[marina2777DoorKey{floor, xy[0], xy[1]}] = marina2777Door(w)
		}
	}
	return snap
}

func marina2777EqualDoors(t *testing.T, label string, got, want map[marina2777DoorKey]marina2777DoorValue) {
	t.Helper()
	keys := make([]marina2777DoorKey, 0, len(got)+len(want))
	for k := range want {
		keys = append(keys, k)
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b marina2777DoorKey) int { return slices.Compare(a[:], b[:]) })
	for _, k := range keys {
		g, okG := got[k]
		w, okW := want[k]
		if okG != okW || g != w {
			t.Fatalf("%s: door key %v/landing or period/source/free differs (keys %d, want %d)", label, k, len(got), len(want))
		}
	}
}

// Frozen byte-for-byte from #2784 73dfe4b1, except the method name.
func (g *Game) applyFishingAreaFrozen2777(dir string) error {
	floors, _, err := LoadFloors(filepath.Join(dir, "map"))
	if err != nil {
		return err
	}
	tiles, err := LoadMapSet(filepath.Join(dir, "map", "mapset.txt"))
	if err != nil {
		return err
	}
	warps, err := LoadMapWarps(filepath.Join(dir, "map", "mapwarp.txt"))
	if err != nil {
		return err
	}
	npcs, err := LoadNPCs(filepath.Join(dir, "npc"))
	if err != nil {
		return err
	}
	items, err := loadItemTable(filepath.Join(dir, "itemset6.txt"))
	if err != nil {
		return err
	}
	market := &FishingMarket{Prices: make(map[int]int)}
	if g.Battle != nil {
		market.Training, err = loadRegionalPetTraining(dir, g.Battle.Skills)
		if err != nil {
			return fmt.Errorf("读取渔村宠物特殊训练：%w", err)
		}
	}
	if tr := market.Training; tr != nil {
		tr.Codes, err = g.matchTrainingSpecies(dir, tr.Codes)
		if err != nil {
			return fmt.Errorf("核对渔村特训物种：%w", err)
		}
		ref, err := LoadSkills(filepath.Join(dir, "petskill2.txt"))
		if err != nil {
			return err
		}
		// Keep the live 614 variant on existing pets. Only expose the exact
		// reference move at this counter when its distinct ID is installed.
		if a, b := ref[614], g.Battle.Skills[830]; a != nil && b != nil && b.ID == 830 && b.TrainingCode == "Pa" && !b.Unlisted && b.Price > 0 {
			want := *a
			want.ID = b.ID
			if want == *b {
				tr.Skills[b.ID] = b
			}
		}
	}
	for id, def := range items {
		if sameCatalogItem(g.Items[id], def) {
			market.Prices[id] = def.Cost
		}
	}
	for _, id := range fishingAreaFloors {
		f := floors[id]
		if f == nil {
			return fmt.Errorf("渔村楼层 %d 缺失", id)
		}
		for _, plane := range [][]uint16{f.Tiles, f.Objs} {
			for _, tile := range plane {
				if g.Tiles[int(tile)] != tiles[int(tile)] {
					return fmt.Errorf("渔村楼层 %d 图块 %d 通行属性冲突", id, tile)
				}
			}
		}
	}
	lookup := func(id int) *Floor {
		if IsFishingArea(id) {
			return floors[id]
		}
		return g.Floors[id]
	}
	bound := func(w Warp) bool { return IsFishingArea(w.Floor) || IsFishingArea(w.ToFloor) }
	selected := make(map[int]map[[2]int]Warp)
	walling := make(map[int][]NPC)
	var warnings []string
	for _, n := range npcs {
		if !IsFishingArea(n.Floor) || !showMapNPC(n) {
			continue
		}
		if !floors[n.Floor].In(n.X, n.Y) {
			warnings = append(warnings, fmt.Sprintf("忽略渔村楼层 %d 的越界 NPC %s", n.Floor, n.Name))
			continue
		}
		if n.Floor == 2000 && n.X == 71 && n.Y == 64 && n.Name == "羽毛店商人" &&
			n.Source == "scipt_plus/test2nd/test2nd.create" {
			n.Name, n.Sprite, n.Function = "练级传送员", 16067, "TrainingTransport"
			n.Type, n.Args, n.Arg, n.Text = "training_transport", nil, "", ""
		}
		if n.IsVillageTrainer() && market.Training != nil && market.Training.Skills[830] != nil {
			list, _ := ArgField(n.Arg, "pet_skill")
			offers := strings.Split(list, ",")
			if i := slices.Index(offers, "614"); i >= 0 {
				offers[i] = "830"
				n.Arg = strings.Replace(n.Arg, "pet_skill:"+list, "pet_skill:"+strings.Join(offers, ","), 1)
			}
		}
		keepMarinaCookingRequests(&n, g.NPCs[n.Floor])
		walling[n.Floor] = append(walling[n.Floor], n)
	}
	for _, w := range append(warps, NPCWarps(npcs)...) {
		if !bound(w) {
			continue
		}
		at, dest := lookup(w.Floor), lookup(w.ToFloor)
		if at == nil || dest == nil || !at.In(w.X, w.Y) || !dest.In(w.ToX, w.ToY) {
			warnings = append(warnings, fmt.Sprintf("忽略渔村越界传送 %d (%d,%d) → %d (%d,%d)", w.Floor, w.X, w.Y, w.ToFloor, w.ToX, w.ToY))
			continue
		}
		pos := [2]int{w.X, w.Y}
		if old, ok := g.Warps[w.Floor][pos]; ok && !bound(old) {
			return fmt.Errorf("渔村边界传送与 %d (%d,%d) 的现役入口冲突", w.Floor, w.X, w.Y)
		}
		if selected[w.Floor] == nil {
			selected[w.Floor] = make(map[[2]int]Warp)
		}
		selected[w.Floor][pos] = w
	}
	for _, pair := range [][2]int{{2000, 2005}, {2005, 2000}, {100, 2000}, {2000, 100}, {2006, 2000}, {2000, 2006}} {
		found := false
		for _, w := range selected[pair[0]] {
			if w.ToFloor == pair[1] && g.Tiles.Walkable(lookup(w.ToFloor), w.ToX, w.ToY) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("渔村缺少可用传送 %d → %d", pair[0], pair[1])
		}
	}
	elders := loadElders(npcs)
	for _, id := range fishingAreaFloors {
		g.Floors[id], g.NPCs[id] = floors[id], walling[id]
	}
	for floor, entries := range g.Warps {
		for pos, w := range entries {
			if bound(w) {
				delete(g.Warps[floor], pos)
			}
		}
	}
	for floor, entries := range selected {
		if g.Warps[floor] == nil {
			g.Warps[floor] = make(map[[2]int]Warp)
		}
		for pos, w := range entries {
			g.Warps[floor][pos] = w
		}
	}
	for id, old := range g.Elders {
		if IsFishingArea(old.Floor) {
			delete(g.Elders, id)
		}
	}
	for id, elder := range elders {
		if IsFishingArea(elder.Floor) {
			g.Elders[id] = elder
		}
	}
	g.FishingMarket = market
	g.Warnings = append(g.Warnings, warnings...)
	return nil
}
