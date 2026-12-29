package data

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// #2493 8175157938 identified distinct inputs. The former #2780 full
// 279b9272bc71a37d copied A/B into the overlay fixture, not C/D.
// This test is also usable unchanged against the unpatched integration base.
func TestMarinaShopRoofRumorBoard(t *testing.T) {
	base, overlay := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || overlay == "" {
		t.Skip("needs both identified packs; a base-data copy is not overlay evidence")
	}
	const source = "genout/2000npc_m.create"
	const name = "玛丽娜丝的传言板"
	for _, input := range []struct{ root, label, path, sha string }{
		{base, "A/base map", "map/sainasu/marinasu/2000", "2612ce91943e122c29380b3d7d4803d2a592aab3f81df7107d7a4ce0133e5999"},
		{base, "B/base NPCs", "npc/" + source, "cee4824d16df3556b44c88667d777a3beee0e4e0124f178fad5a0846c614229d"},
		{overlay, "C/overlay map", "map/sainasu/marinasu/marinasu", "347d3d4fa9abc7007bf0a07cfff400cc958af78600f7a07e2a597c9078517d66"},
		{overlay, "D/overlay NPCs", "npc/" + source, "1127925117c83fdf0b1983878dad7ec41575cfa303627b083d065c877e0c94f4"},
	} {
		b, err := os.ReadFile(filepath.Join(input.root, input.path))
		if err != nil {
			t.Fatalf("cannot read %s: %v", input.label, err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != input.sha {
			t.Fatalf("%s SHA256 = %s, want %s (wrong or changed input)", input.label, got, input.sha)
		}
	}
	boardAt := func(n NPC, x, y int) bool {
		return n.Floor == 2000 && n.X == x && n.Y == y && n.Name == name && n.Function == "Dengon"
	}
	readPack := func(label, root string, x, y, absentX, absentY int) (primary, neighbor, merchant NPC) {
		t.Helper()
		raw, err := LoadNPCs(filepath.Join(root, "npc"))
		if err != nil {
			t.Fatalf("%s NPC input: %v", label, err)
		}
		var primaryCount, neighborCount, merchantCount, absentCount int
		for _, n := range raw {
			var bx, by int
			switch {
			case boardAt(n, x, y):
				primary, primaryCount, bx, by = n, primaryCount+1, x, y
			case boardAt(n, 87, 92):
				neighbor, neighborCount, bx, by = n, neighborCount+1, 87, 92
			case boardAt(n, absentX, absentY):
				absentCount++
				continue
			case n.Floor == 2002 && n.Function == "ItemShop" && n.Name == "玛丽娜丝的道具店":
				merchant, merchantCount = n, merchantCount+1
				continue
			default:
				continue
			}
			if n.Source != source || n.Type != "npcgen_dengon" || n.Sprite != 10062 ||
				n.X1 != bx || n.Y1 != by || n.X2 != bx || n.Y2 != by {
				t.Fatalf("%s board at (%d,%d) does not have the expected raw signature", label, bx, by)
			}
		}
		if primaryCount != 1 || neighborCount != 1 || merchantCount != 1 || absentCount != 0 {
			t.Fatalf("%s raw target/neighbor/merchant/opposite counts = %d/%d/%d/%d, want 1/1/1/0",
				label, primaryCount, neighborCount, merchantCount, absentCount)
		}
		return primary, neighbor, merchant
	}
	normal, baseNeighbor, baseMerchant := readPack("base", base, 70, 60, 73, 69)
	_, overlayNeighbor, overlayMerchant := readPack("overlay", overlay, 73, 69, 70, 60)
	g, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	countNPC := func(want NPC) int {
		count := 0
		for _, n := range g.NPCs[want.Floor] {
			if reflect.DeepEqual(n, want) {
				count++
			}
		}
		return count
	}
	shopDoors := func() []Warp {
		var doors []Warp
		for _, pair := range [][2]int{{2000, 2002}, {2002, 2000}} {
			for _, w := range g.Warps[pair[0]] {
				if w.ToFloor == pair[1] {
					doors = append(doors, w)
				}
			}
		}
		return doors
	}
	t.Run("base", func(t *testing.T) {
		if countNPC(normal) != 1 || countNPC(baseNeighbor) != 1 || countNPC(baseMerchant) != 1 {
			t.Error("base board, neighbor or shop merchant changed")
		}
		for _, pair := range [][2]int{{73, 15}, {74, 16}} {
			x, innerX := pair[0], pair[1]
			in, inOK := g.WarpAt(2000, x, 73)
			out, outOK := g.WarpAt(2002, innerX, 21)
			if !inOK || in.ToFloor != 2002 || in.ToX != innerX || in.ToY != 21 ||
				!outOK || out.ToFloor != 2000 || out.ToX != x || out.ToY != 73 {
				t.Errorf("base item-shop door pair at outdoor x=%d changed: in=%+v out=%+v", x, in, out)
			}
		}
	})
	var firstNPCs, firstShop []NPC
	var firstDoors []Warp
	for i, stage := range []string{"overlay", "overlay_reload"} {
		t.Run(stage, func(t *testing.T) {
			if err := g.ApplyFishingArea(overlay); err != nil {
				t.Fatal(err) // Do not reset the real base warp map to make this pass.
			}
			for _, n := range g.NPCs[2000] {
				if boardAt(n, 73, 69) || boardAt(n, 70, 60) {
					t.Errorf("overlay exposes a board at (%d,%d)", n.X, n.Y)
				}
			}
			if countNPC(overlayNeighbor) != 1 || countNPC(overlayMerchant) != 1 {
				t.Error("overlay neighbor or shop merchant changed")
			}
			doors := shopDoors()
			if !slices.ContainsFunc(doors, func(w Warp) bool { return w.Floor == 2000 }) ||
				!slices.ContainsFunc(doors, func(w Warp) bool { return w.Floor == 2002 }) {
				t.Error("overlay must keep both directions of the shop entrance")
			}
			if i == 0 {
				firstNPCs, firstShop = slices.Clone(g.NPCs[2000]), slices.Clone(g.NPCs[2002])
				firstDoors = doors
				return
			}
			if !reflect.DeepEqual(firstNPCs, g.NPCs[2000]) || !reflect.DeepEqual(firstShop, g.NPCs[2002]) || len(firstDoors) != len(doors) {
				t.Error("reapplying the overlay changed the selected NPCs or number of doors")
			}
			for _, w := range firstDoors {
				if !slices.Contains(doors, w) {
					t.Errorf("overlay reload changed shop door at floor %d (%d,%d)", w.Floor, w.X, w.Y)
				}
			}
		})
	}
}
