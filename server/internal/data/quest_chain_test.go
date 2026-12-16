package data

import (
	"os"
	"reflect"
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
	checkQuestChainRestore(t, g, pack, false)
}

func TestRestoreQuestChainSourcesFullDropsWithIngredient(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	checkQuestChainRestore(t, g, pack, true)
}

func checkQuestChainRestore(t *testing.T, g *Game, pack string, fullWithIngredient bool) {
	t.Helper()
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

	// Some releases already include the bone-powder givers.
	wantAdded := len(questChainGroups) + len(questChainDrops)
	enemy := g.Battle.Enemies[540]
	if fullWithIngredient {
		slot := slices.IndexFunc(enemy.Items[:], func(item int) bool { return item <= 0 })
		if slot < 0 {
			t.Fatal("expected room to seed 麻黄藻")
		}
		enemy.Items[slot], enemy.ItemProbs[slot] = 1571, 20
		fillQuestChainDrops(enemy)
		wantAdded--
	}
	items, probs := enemy.Items, enemy.ItemProbs
	checkSlot := func(kind string, ids, weights []int, id, weight int) {
		t.Helper()
		pos := slices.Index(ids, id)
		if pos < 0 || pos >= len(weights) || weights[pos] != weight || slices.Contains(ids[pos+1:], id) {
			t.Errorf("want one %s %d with weight %d, got %v / %v", kind, id, weight, ids, weights)
		}
	}
	checkRestoredSlots := func() {
		t.Helper()
		group := g.Battle.Groups[1342]
		if group == nil || len(group.Enemies) < 2 || group.Enemies[1] != 2555 {
			t.Fatalf("expected enemy 2555 in group 1342 slot two, got %+v", group)
		}
		checkSlot("group 1342 enemy", group.Enemies, group.Probs, 2555, 10)
		current := g.Battle.Enemies[540]
		if fullWithIngredient && (current.Items != items || current.ItemProbs != probs) {
			t.Fatalf("existing drops changed: %v / %v", current.Items, current.ItemProbs)
		}
	}
	targets := slices.Concat(questChainNPCs, questChainBig5NPCs)
	for _, want := range targets {
		if !slices.ContainsFunc(g.NPCs[want.floor], func(n NPC) bool { return n.Name == want.name && n.X == want.x && n.Y == want.y }) {
			wantAdded++
		}
	}
	added, err := g.RestoreQuestChainSources(pack)
	if err != nil {
		t.Fatal(err)
	}
	if added != wantAdded {
		t.Fatalf("restored %d entries, want %d", added, wantAdded)
	}
	checkRestoredSlots()
	// A zero added count alone cannot detect duplicate or rewritten NPCs.
	lookup := func(want questChainNPC) NPC {
		t.Helper()
		var found NPC
		count := 0
		for _, n := range g.NPCs[want.floor] {
			if n.Name == want.name && n.X == want.x && n.Y == want.y {
				found = n
				count++
			}
		}
		if count != 1 {
			t.Fatalf("%s on %d (%d,%d): got %d NPCs, want one", want.name, want.floor, want.x, want.y, count)
		}
		found.Args = slices.Clone(found.Args)
		return found
	}
	first := make(map[questChainNPC]NPC, len(targets))
	for _, want := range targets {
		first[want] = lookup(want)
	}
	again, err := g.RestoreQuestChainSources(pack)
	if err != nil || again != 0 {
		t.Fatalf("a second restore must add nothing: %d %v", again, err)
	}

	checkRestoredSlots()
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
		{3300, "皮洛", "GetItem", "1837"},
		{3000, "哈尔利", "GetItem", "1982"},
	} {
		if !gives(c.floor, c.name, c.field, c.item) {
			t.Errorf("%s on %d does not hand out %s", c.name, c.floor, c.item)
		}
	}
	for _, want := range targets {
		before, after := first[want], lookup(want)
		if before.Function != after.Function || before.Arg != after.Arg || !slices.Equal(before.Args, after.Args) {
			t.Errorf("%s on %d (%d,%d): second restore changed NPC function or arguments", want.name, want.floor, want.x, want.y)
		}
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
	// Check the effective slots after both restores, independently of the
	// added count. Duplicate slots would change encounter or drop rates.
	checkDrop := func(enemy, item, prob int) {
		t.Helper()
		e := g.Battle.Enemies[enemy]
		if e == nil {
			t.Fatalf("missing enemy %d", enemy)
		}
		checkSlot("drop", e.Items[:], e.ItemProbs[:], item, prob)
	}
	for i := range 4 {
		id := 1339 + i
		area := g.Battle.AreaAt(30022+i, 10, 10)
		if area == nil || area.Index != 1086+i {
			t.Fatalf("missing crystal area %d", 1086+i)
		}
		checkSlot("group", area.Groups, area.GroupProbs, id, 20)
		group := g.Battle.Groups[id]
		if group == nil || group.AppearItem != 3900 || len(group.Enemies) == 0 || group.Enemies[0] != 2548+i {
			t.Fatalf("crystal group %d not restored: %+v", id, group)
		}
		checkSlot("ore enemy", group.Enemies, group.Probs, 2548+i, 30)
		checkDrop(2548+i, 19305+i, 50)
	}
	checkDrop(540, 1571, 20)
}

// The Big5 givers are read as simplified Chinese, not as mis-decoded GBK.
func TestQuestChainBig5GiversReadAsSimplified(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	if _, err := g.RestoreQuestChainSources(pack); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		floor      int
		name, text string
	}{
		{4000, "赛尔", "最近森林里面有很多熊出没"},
		{200, "卡莉", "我是在保护我的小孩子"},
		{3300, "皮洛", "我把家里钱箱的钥匙给弄断了"},
		{3300, "皮洛", "因为钱箱和钥匙都很小"},
		{3000, "哈尔利", "听说萨姆吉尔村的医生有特效药"},
	} {
		i := slices.IndexFunc(g.NPCs[c.floor], func(n NPC) bool { return n.Name == c.name })
		if i < 0 {
			t.Fatalf("no %s on %d", c.name, c.floor)
		}
		if n := g.NPCs[c.floor][i]; n.Function != "ExChangeMan" || !strings.Contains(n.Arg, c.text) {
			t.Errorf("%s reads as %s %q", c.name, n.Function, n.Arg)
		}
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

func TestRestoreQuestChainSourcesOccupied(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	// Block the last Big5 giver after the regular NPCs have been staged.
	blocker := NPC{Floor: 3000, X: 112, Y: 65, Name: "占位", Sprite: 100000}
	g.NPCs[3000] = append(g.NPCs[3000], blocker)
	checkQuestChainRejection(t, g, pack, "哈尔利 3000 (112,65) 的位置已有别的 NPC")
	if !slices.ContainsFunc(g.NPCs[3000], func(n NPC) bool {
		return n.X == blocker.X && n.Y == blocker.Y && n.Name == blocker.Name && showMapNPC(n)
	}) {
		t.Error("visible occupant lost after rejection")
	}
}

func TestRestoreQuestChainSourcesInactiveArea(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	// Leave the last group referenced but unselectable in every active area.
	disabled := false
	for _, area := range g.Battle.Areas {
		if g.Floors[area.Floor] == nil {
			continue
		}
		for i, group := range area.Groups {
			if group == 1342 && area.GroupProbs[i] > 0 {
				area.GroupProbs[i] = 0
				disabled = true
			}
		}
	}
	if !disabled {
		t.Fatal("expected an active encounter area for group 1342")
	}
	checkQuestChainRejection(t, g, pack, "遇敌组 1342 没有生效的遇敌区")
}

func TestRestoreQuestChainSourcesMissingFloor(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	// Reference area 1089 still gives group 1342 positive weight.
	const floor = 30025
	if g.Floors[floor] == nil || !slices.ContainsFunc(g.Battle.Areas, func(a EncountArea) bool {
		i := slices.Index(a.Groups, 1342)
		return a.Floor == floor && i >= 0 && a.GroupProbs[i] > 0
	}) {
		t.Fatal("expected an active encounter for group 1342 on floor 30025")
	}
	delete(g.Floors, floor)
	checkQuestChainRejection(t, g, pack, "遇敌组 1342 没有生效的遇敌区")
}

func TestRestoreQuestChainSourcesMissingAppearItem(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	// All four groups require 绿珀石. Validation stops at the first one.
	if g.Items[3900] == nil {
		t.Fatal("expected the encounter item 3900 before removal")
	}
	delete(g.Items, 3900)
	checkQuestChainRejection(t, g, pack, "参考包缺少遇敌组 1339")
}

func TestRestoreQuestChainSourcesMismatchedDrop(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	item := g.Items[1571]
	if item == nil || item.Name != "麻黄藻" {
		t.Fatal("expected 麻黄藻 before changing its image")
	}
	// Keep the ingredient ID, name and type intact to isolate the image check.
	changed := *item
	changed.Image++
	g.Items[1571] = &changed
	checkQuestChainRejection(t, g, pack, "敌人 540 的掉落 1571 与参考包对不上")
}

func TestRestoreQuestChainSourcesMissingLastGroupEnemy(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	// Group 1342 still has enemy 2555, but its first weighted slot is missing.
	if g.Battle.Enemies[2551] == nil || g.Battle.Enemies[2555] == nil {
		t.Fatal("expected both enemies in the last group before removal")
	}
	missing := g.Battle.Enemies[2551]
	delete(g.Battle.Enemies, 2551)
	checkQuestChainRejection(t, g, pack, "遇敌组 1342 的敌人本服没有")
	if g.Battle.Enemies[2551] != nil {
		t.Fatal("missing enemy 2551 installed despite rejection")
	}

	// Repair only the missing slot. Retry on the rejected instance so a
	// partial installation or a stale failure cannot hide behind a reload.
	g.Battle.Enemies[2551] = missing
	checkQuestChainRestore(t, g, pack, false)
}

func TestRestoreQuestChainSourcesMissingSecondaryEnemy(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	// A valid first slot (2551, weight 30) cannot substitute for 2555 (weight 10).
	first := g.Battle.Enemies[2551]
	if first == nil || g.Battle.Enemies[2555] == nil {
		t.Fatal("expected both enemies in group 1342 before removal")
	}
	delete(g.Battle.Enemies, 2555)
	checkQuestChainRejection(t, g, pack, "遇敌组 1342 的敌人本服没有")
	if g.Battle.Enemies[2551] != first || g.Battle.Enemies[2555] != nil {
		t.Fatal("group 1342 enemies changed despite rejection")
	}
}

func TestRestoreQuestChainSourcesMismatchedGroupEnemyLevel(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	enemy := g.Battle.Enemies[2548]
	if enemy == nil || enemy.LvMin != 30 || enemy.LvMax != 30 {
		t.Fatal("expected level 30 enemy 2548")
	}
	changed := *enemy
	changed.LvMax++
	g.Battle.Enemies[2548] = &changed
	checkQuestChainRejection(t, g, pack, "遇敌组 1339 的敌人 2548 与参考包不同")
	if got := g.Battle.Enemies[2548]; got == nil || got.Items != enemy.Items || got.ItemProbs != enemy.ItemProbs {
		t.Error("enemy 2548 drops changed despite conflict")
	}
}

func TestRestoreQuestChainSourcesMismatchedEnemyTemplate(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	enemy := g.Battle.Enemies[540]
	if enemy == nil || enemy.TempNo != 331 {
		t.Fatal("expected enemy 540 with reference template 331")
	}
	// Keep the enemy ID, name, level range and drop slots intact.
	changed := *enemy
	changed.TempNo++
	g.Battle.Enemies[540] = &changed
	checkQuestChainRejection(t, g, pack, "敌人 540 的掉落 1571 与参考包对不上")
}

func TestRestoreQuestChainSourcesFullDrops(t *testing.T) {
	g, pack := loadQuestChainGame(t)
	enemy := g.Battle.Enemies[540]
	if slices.Contains(enemy.Items[:], 1571) {
		t.Fatal("expected enemy 540 without 麻黄藻")
	}
	fillQuestChainDrops(enemy)
	checkQuestChainRejection(t, g, pack, "敌人 540 没有空的掉落栏")
}

func fillQuestChainDrops(enemy *Enemy) {
	for i, item := range enemy.Items {
		if item <= 0 {
			enemy.Items[i], enemy.ItemProbs[i] = 2322, i+1
		}
	}
}

func checkQuestChainRejection(t *testing.T, g *Game, pack, reason string) {
	t.Helper()
	before := make(map[int][]NPC)
	for _, want := range slices.Concat(questChainNPCs, questChainBig5NPCs) {
		if _, ok := before[want.floor]; ok {
			continue
		}
		npcs := slices.Clone(g.NPCs[want.floor])
		for i := range npcs {
			npcs[i].Args = slices.Clone(npcs[i].Args)
		}
		before[want.floor] = npcs
	}
	enemy := g.Battle.Enemies[540]
	items, probs := enemy.Items, enemy.ItemProbs
	added, err := g.RestoreQuestChainSources(pack)
	if added != 0 || err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("expected rejection %q, added=%d err=%v", reason, added, err)
	}
	for floor, npcs := range before {
		if !reflect.DeepEqual(g.NPCs[floor], npcs) {
			t.Errorf("floor %d NPCs changed despite rejection", floor)
		}
	}
	for _, id := range questChainGroups {
		if g.Battle.Groups[id] != nil {
			t.Errorf("group %d installed despite conflict", id)
		}
	}
	if got := g.Battle.Enemies[540]; got == nil || got.Items != items || got.ItemProbs != probs {
		t.Error("enemy 540 drops changed despite conflict")
	}
}
