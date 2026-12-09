package data

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #531: pet boxes used by the resident behaviour-point exchange yield the
// pet their name promises, and a random box only mixes pets of one grade.
func TestPetBoxContentsMatchTheirNames(t *testing.T) {
	if _, err := os.Stat(filepath.Join(realData, "item", "itemset6.txt")); err != nil {
		t.Skip("repository gamedata/item is not checked out")
	}
	// LoadBattle also reads map/battlemap.txt; fall back to the reference pack
	// when a sparse checkout has only part of gamedata.
	battleDir := realData
	for _, f := range []string{"battle/enemybase1.txt", "battle/enemy1.txt", "map/battlemap.txt"} {
		if _, err := os.Stat(filepath.Join(realData, f)); err != nil {
			battleDir = os.Getenv("STONEAGE_TEST_DATA")
		}
	}
	if battleDir == "" {
		t.Skip("no battle data: check out gamedata/battle and gamedata/map or set STONEAGE_TEST_DATA")
	}
	items, err := LoadItems(realData)
	if err != nil {
		t.Fatal(err)
	}
	battle, err := LoadBattle(battleDir)
	if err != nil {
		t.Fatal(err)
	}
	// boxTemps reads the box like the server does: "N|enemy|…", only the first N count.
	boxTemps := func(id int) []int {
		d := items[id]
		if d == nil || d.UseFunc != "ITEM_MysteriousGift" {
			t.Fatalf("item %d is not a pet box: %+v", id, d)
		}
		parts := strings.Split(d.Argument, "|")
		n := min(20, Atoi(parts[0]), len(parts)-1)
		var temps []int
		for _, p := range parts[1 : n+1] {
			e := battle.Enemies[Atoi(p)]
			if e == nil || battle.Temps[e.TempNo] == nil || e.LvMin > 1 {
				t.Fatalf("box %d enemy %s missing or not level 1", id, p)
			}
			temps = append(temps, e.TempNo)
		}
		return temps
	}
	for _, tc := range []struct {
		id    int
		name  string
		temps []int
	}{
		// The A-grade 洛奇斯德 #1047 left the random set; the box gives the three B+ beasts.
		{25820, "魔兽宠物盒子", []int{985, 986, 1048}},
		// Same 40-initial-growth 利则诺顿 as 加强绿人龙的盒子 #28122, not the wild-grade #3001.
		{28005, "强化绿人龙的盒子", []int{3015}},
		{28122, "加强绿人龙的盒子", []int{3015}},
		// No 强化加格 template exists; the box keeps its pet and takes the name of what it gives.
		{28006, "2D灰人龙的盒子", []int{3002}},
		{28052, "2D灰人龙的盒子", []int{3002}},
	} {
		if got := strings.TrimSpace(items[tc.id].Name); got != tc.name {
			t.Errorf("box %d name = %q, want %q", tc.id, got, tc.name)
		}
		if got := boxTemps(tc.id); !slices.Equal(got, tc.temps) {
			t.Errorf("box %d yields templates %v, want %v", tc.id, got, tc.temps)
		}
	}
	if m := items[28006].Memo; !strings.Contains(m, "2D灰人龙") || strings.Contains(m, "加格") {
		t.Errorf("box 28006 memo = %q", m)
	}
	if n := battle.Temps[3002].Name; strings.TrimSpace(n) != "2D邦浦洛斯" {
		t.Errorf("template 3002 = %q", n)
	}
}
