package data

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSkillsPreservesShopRestriction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "petskill2.txt")
	contents := "EEnemy,description,PETSKILL_NONE,,,,301,1,3,0,99,0\n" +
		"TSpecial,description,PETSKILL_NONE,,,,12,1,3,0,99,0\n" +
		"Restricted,description,PETSKILL_NONE,,,,311,1,3,0,99,1\n" +
		"Normal,description,PETSKILL_NONE,,,,4,1,3,0,99,0\n"
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	skills, err := loadSkills(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id       int
		unlisted bool
	}{{301, true}, {12, false}, {311, true}, {4, false}} {
		got := skills[tc.id]
		if got == nil || got.Unlisted != tc.unlisted || got.Price != 99 {
			t.Errorf("skill %d: %+v, want unlisted=%t and price=99", tc.id, got, tc.unlisted)
		}
	}
}
