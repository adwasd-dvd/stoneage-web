package data

import (
	"os"
	"path/filepath"
	"testing"
)

func TestItemResistanceAcrossNativeTableFormats(t *testing.T) {
	base := os.Getenv("STONEAGE_TEST_DATA")
	ref := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || ref == "" {
		t.Skip("set the game and reference data directories")
	}
	for _, tc := range []struct {
		name string
		path string
	}{
		{"shipped mixed layout", filepath.Join(base, "item", "itemset6.txt")},
		{"reference compact layout", filepath.Join(ref, "itemset6.txt")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items, err := loadItemTable(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			for id, want := range map[int][6][2]int{
				0:    {},
				1:    {{10, 10}, {0, 0}, {-10, -10}, {-10, -10}, {-10, -10}, {-10, -10}},
				2:    {{-10, -10}, {0, 0}, {-10, -10}, {10, 10}, {-10, -10}, {-10, -10}},
				2971: {}, // A compact row in both packs, with non-zero flags after resistance.
			} {
				if def := items[id]; def == nil || def.Resist != want {
					t.Errorf("item %d must have resistance %v, got %+v", id, want, def)
				}
			}
		})
	}
}
