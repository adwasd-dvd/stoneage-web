package data

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func loadQuestChainGame(t *testing.T) (*Game, string) {
	t.Helper()
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set live and reference game data")
	}
	g, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	return g, pack
}

func TestRestoreQuestChainSources(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	gives := func(floor int, name, field, item string) bool {
		for _, n := range g.NPCs[floor] {
			if n.Name == name && Implemented[n.Function] && strings.Contains(n.Arg, field+":"+item) {
				return true
			}
		}
		return false
	}
	if gives(7300, "检查员(E-6)", "GetItem", "1490") || g.Battle.Groups[1339] != nil ||
		slices.Contains(g.Battle.Enemies[540].Items[:], 1571) {
		t.Fatal("the running pack already has the quest-chain sources")
	}

	added, err := g.RestoreQuestChainSources(pack)
	if err != nil {
		t.Fatal(err)
	}
	if want := len(questChainNPCs) + len(questChainGroups) + len(questChainDrops); added != want {
		t.Fatalf("restored %d entries, want %d", added, want)
	}
	again, err := g.RestoreQuestChainSources(pack)
	if err != nil || again != 0 {
		t.Fatalf("a second restore must add nothing: %d %v", again, err)
	}

	for _, c := range []struct {
		floor       int
		name, field string
		item        string
	}{
		{7300, "检查员(E-6)", "GetItem", "1490"},
		{7301, "检查人员(E-7)", "GetItem", "1491"},
		{7350, "检查人员(E-8)", "GetItem", "1492"},
		{7400, "检查人员(E-10)", "GetItem", "1494"},
		{1040, "通行证贩卖员", "ItemList", "19330"},
		{2030, "通行证贩卖员", "ItemList", "19331"},
		{3030, "通行证贩卖员", "ItemList", "19332"},
		{4030, "通行证贩卖员", "ItemList", "19333"},
		{3200, "莫非的弟子", "AddItem", "1893"},
		{31901, "莫非的弟子", "AddItem", "1898"},
		{3000, "猎人", "GetItem", "1622"},
		{3000, "法师", "GetItem", "1586"},
		{1000, "阿喇吉", "GetItem", "2020"},
		{3100, "布鲁斯", "GetItem", "2023"},
		{5543, "打工名人克拉克", "GetItem", "19696"},
	} {
		if !gives(c.floor, c.name, c.field, c.item) {
			t.Errorf("%s on %d does not hand out %s", c.name, c.floor, c.item)
		}
	}
	for _, want := range questChainNPCs {
		f, walkable := g.Floors[want.floor], 0
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				if (dx != 0 || dy != 0) && g.Tiles.Walkable(f, want.x+dx, want.y+dy) {
					walkable++
				}
			}
		}
		if walkable == 0 {
			t.Errorf("%s on %d (%d,%d) cannot be approached", want.name, want.floor, want.x, want.y)
		}
	}
	for i, id := range questChainGroups {
		group := g.Battle.Groups[id]
		if group == nil || group.AppearItem != 3900 || group.Enemies[0] != 2548+i {
			t.Errorf("crystal group %d not restored: %+v", id, group)
		}
	}
	if e := g.Battle.Enemies[540]; e.ItemProbs[slices.Index(e.Items[:], 1571)] != 20 {
		t.Errorf("enemy 540 must drop 麻黄藻 at 20 per mille: %v %v", e.Items, e.ItemProbs)
	}
}

func TestMarinaRequestSellerKeepsCookingRequests(t *testing.T) {
	g, _ := loadQuestChainGame(t)
	for _, n := range g.NPCs[2009] {
		if n.Name == "委托书贩售员" {
			if list, _ := ArgField(n.Arg, "ItemList"); list != "20031-20036,20051-20056" {
				t.Fatalf("Marina request seller lists %q", list)
			}
			return
		}
	}
	t.Fatal("Marina request seller missing")
}
