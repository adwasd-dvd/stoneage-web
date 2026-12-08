package data

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfessionEquipmentHitNativeColumn(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("reference data path is required")
	}
	items, err := loadItemTable(filepath.Join(pack, "itemset6.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]int{0: 0, 2060: 5000, 3757: 40, 3759: 40} {
		if item := items[id]; item == nil || item.HitBonus != want {
			t.Errorf("item %d: want hit bonus %d, got %+v", id, want, item)
		}
	}
}

func TestProfessionEquipmentParryNativeColumn(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("reference data path is required")
	}
	items, err := loadItemTable(filepath.Join(pack, "itemset6.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]int{0: 0, 2070: 50, 3760: 999, 19567: 150, 30104: 450} {
		if item := items[id]; item == nil || item.Parry != want {
			t.Errorf("item %d: want parry %d, got %+v", id, want, item)
		}
	}
}
