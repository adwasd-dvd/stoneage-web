package data

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMarinaShopRoofRumorBoard(t *testing.T) {
	const name = "玛丽娜丝的传言板"
	base, err := filepath.Abs(realData)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the regional loader using the checked-in maps and NPCs, with
	// its flat item-table layout. No external package or live data is needed.
	pack := t.TempDir()
	for _, dir := range []string{"map", "npc"} {
		if err := os.CopyFS(filepath.Join(pack, dir), os.DirFS(filepath.Join(base, dir))); err != nil {
			t.Fatal(err)
		}
	}
	items, err := os.ReadFile(filepath.Join(base, "item", "itemset6.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pack, "itemset6.txt"), items, 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := LoadNPCs(filepath.Join(base, "npc"))
	if err != nil {
		t.Fatal(err)
	}
	var roof, outside []NPC
	for _, n := range raw {
		if n.Floor != 2000 || n.Function != "Dengon" || n.Name != name {
			continue
		}
		switch {
		case n.X == 70 && n.Y == 60:
			roof = append(roof, n)
		case n.X == 87 && n.Y == 92:
			outside = append(outside, n)
		default:
			t.Fatalf("unexpected same-name board at (%d,%d)", n.X, n.Y)
		}
	}
	if len(roof) != 1 || len(outside) != 1 {
		t.Fatalf("source roof/outside board counts = %d/%d, want 1/1", len(roof), len(outside))
	}
	g, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T) {
		t.Helper()
		var roofCount, outsideCount int
		for _, n := range g.NPCs[2000] {
			if n.Function == "Dengon" && n.Name == name && n.X == 70 && n.Y == 60 {
				roofCount++
			}
			if reflect.DeepEqual(n, outside[0]) {
				outsideCount++
			}
		}
		if roofCount != 0 || outsideCount != 1 {
			t.Errorf("loaded roof/outside board counts = %d/%d, want 0/1", roofCount, outsideCount)
		}
		for _, pair := range [][2]int{{73, 15}, {74, 16}} {
			x, innerX := pair[0], pair[1]
			in, inOK := g.WarpAt(2000, x, 73)
			out, outOK := g.WarpAt(2002, innerX, 21)
			if !inOK || in.ToFloor != 2002 || in.ToX != innerX || in.ToY != 21 ||
				!outOK || out.ToFloor != 2000 || out.ToX != x || out.ToY != 73 {
				t.Errorf("item-shop door pair at outdoor x=%d changed: in=%+v out=%+v", x, in, out)
			}
		}
		for _, n := range g.NPCs[2002] {
			if n.Function == "ItemShop" && n.Name == "玛丽娜丝的道具店" && n.X == 15 && n.Y == 13 {
				return
			}
		}
		t.Error("item-shop merchant missing")
	}
	t.Run("base", check)
	// The checked-in pack puts overlapping entries at a non-regional key.
	// Isolate the regional loader from base warp collision policy.
	g.Warps = make(map[int]map[[2]int]Warp)
	for _, stage := range []string{"overlay", "overlay_reload"} {
		if err := g.ApplyFishingArea(pack); err != nil {
			t.Fatal(err)
		}
		t.Run(stage, check)
	}
}
