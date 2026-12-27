package data

import (
	"os"
	"path/filepath"
	"testing"
)

// #2769: the original data stands a small-talk villager on the quest NPC 马祖
// at (70,51). The owner moved the villager and kept 马祖 where he is.
func TestHotelYouthLeavesMarjuCell(t *testing.T) {
	if _, err := os.Stat(filepath.Join(realData, "npc")); err != nil {
		t.Skip("repository gamedata/npc is not checked out")
	}
	npcs, err := LoadNPCs(filepath.Join(realData, "npc"))
	if err != nil {
		t.Fatal(err)
	}
	cells := map[[2]int][]NPC{}
	for _, n := range npcs {
		if n.Floor == 1300 {
			cells[[2]int{n.X, n.Y}] = append(cells[[2]int{n.X, n.Y}], n)
		}
	}
	quest, youth := cells[[2]int{70, 51}], cells[[2]int{68, 54}]
	if len(quest) != 1 || quest[0].Name != "马祖" || quest[0].Type != "changeevent" {
		t.Fatalf("(70,51) = %+v, want only 马祖", quest)
	}
	if len(youth) != 1 || youth[0].Name != "村庄青年" || youth[0].Function != "TownPeople" ||
		youth[0].Text != "前往卡坦村时，可千万要小心呼拔拔。,隔壁的那一户人家是刚搬来的，大家还不太熟..." {
		t.Fatalf("(68,54) = %+v, want only 村庄青年 with his own lines", youth)
	}
	if y := youth[0]; y.X1 != 68 || y.X2 != 68 || y.Y1 != 54 || y.Y2 != 54 {
		t.Fatalf("birth area = %d,%d-%d,%d, want 68,54", y.X1, y.Y1, y.X2, y.Y2)
	}
	others := 0
	for _, n := range npcs {
		if n.Floor == 1300 && n.Name == "村庄青年" && (n.X == 25 && n.Y == 50 || n.X == 67 && n.Y == 28) {
			others++
		}
	}
	if others != 2 {
		t.Fatalf("other 村庄青年 in place = %d, want 2", others)
	}
	floors, _, err := LoadFloors(filepath.Join(realData, "map"))
	if err != nil {
		t.Fatal(err)
	}
	tiles, err := LoadMapSet(filepath.Join(realData, "map", "mapset.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if f := floors[1300]; f == nil || !tiles.Walkable(f, 68, 54) {
		t.Fatal("(68,54) is not open ground")
	}
}
