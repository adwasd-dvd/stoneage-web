package data

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestItemTailLayouts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "itemset6.txt")
	var lines []string
	for i, layout := range []string{"compact", "extended", "padded compact"} {
		size, offset := 94, -10
		if layout == "extended" {
			size, offset = 105, 0
		} else if layout == "padded compact" {
			size = 105
		}
		cols := make([]string, size)
		cols[0], cols[16], cols[19] = layout, strconv.Itoa(i+1), "1"
		for k, v := range map[int]string{
			74: "-9", 75: "1", 86: "3", 87: "8", 88: "-1",
			89: "On", 90: "TRUE", 91: "off", 92: "1", 93: "oN", 94: "true",
			95: "stone", 96: "12", 103: "wood", 104: "34",
		} {
			cols[k+offset-1] = v
		}
		if layout == "padded compact" {
			cols[104] = "0"
		}
		lines = append(lines, strings.Join(cols, ","))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := loadItemTable(path)
	if err != nil {
		t.Fatal(err)
	}
	for id := 1; id <= 3; id++ {
		d := items[id]
		if d == nil || !d.DropAtLogout || !d.VanishDrop || !d.CanPetMail || !d.CanMergeFrom || !d.CanMergeTo ||
			!d.BlocksWalk || d.UseAction != nil || d.Resist[0] != [2]int{-9, 1} || d.Mods[ModCritical] != [2]int{3, 8} ||
			!slices.Equal(d.Ings, []Ingredient{{"stone", 12}, {"wood", 34}}) {
			t.Errorf("incorrect tail decoded for item %d: %+v", id, d)
		}
	}
}

func TestPaddedCompactItemsInShippedData(t *testing.T) {
	base := os.Getenv("STONEAGE_TEST_DATA")
	if base == "" {
		t.Skip("set the shipped data directory")
	}
	items, err := LoadItems(base)
	if err != nil {
		t.Fatal(err)
	}
	d := items[18899]
	if d == nil || !d.CanPetMail || d.CanMergeFrom || d.CanMergeTo || d.VanishDrop || d.DropAtLogout ||
		d.Resist != [6][2]int{} ||
		!slices.Equal(d.Ings, []Ingredient{{"黏土", 305}, {"线", 305}, {"木", 305}}) {
		t.Fatalf("padded compact ingredients or flags were decoded incorrectly: %+v", d)
	}
}

func TestFieldActionOnReferenceDish(t *testing.T) {
	path := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if path == "" {
		t.Skip("set the original data directory")
	}
	items, err := loadItemTable(filepath.Join(path, "itemset6.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if def := items[1230]; def == nil || def.UseAction == nil || *def.UseAction != 7 {
		t.Fatalf("the reference dish must play its original action 7: %+v", def)
	}
	if def := items[1]; def == nil || def.UseAction != nil || def.BlocksWalk {
		t.Fatalf("ordinary items must remain passable, with no use action: %+v", def)
	}
}
