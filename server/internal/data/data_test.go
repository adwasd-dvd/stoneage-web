package data

import (
	"os"
	"testing"
)

// 用仓库里的原版数据做集成测试；数据不存在时跳过。
const realData = "../../../gamedata"

func TestEnemyExpUsesFullNativeLevelTable(t *testing.T) {
	enemy := Enemy{Exp: -1}
	// A rank-five template with no bonus produces the table value directly.
	template := EnemyTemp{}
	for level, want := range map[int]int{
		0: 0, 100: 1800, 101: 1836, 120: 2578, 130: 3000, 140: 3444, 200: 6460, 201: 0,
	} {
		if got := EnemyExp(&enemy, &template, level); got != want {
			t.Errorf("level %d base experience = %d, want %d", level, got, want)
		}
	}
	enemy.Exp = 42
	if got := EnemyExp(&enemy, &template, 140); got != 42 {
		t.Errorf("configured experience = %d, want 42", got)
	}
}

func TestRestoreHighLevelLootFromReferencePack(t *testing.T) {
	dir, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if dir == "" || pack == "" {
		t.Skip("native server and reference data paths are required")
	}
	game, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, err := game.RestoreHighLevelLoot(pack)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]map[int]int{
		1953: {1238: 200},
		1954: {1238: 200, 1583: 13},
		1957: {1238: 200},
		1960: {1238: 200},
	}
	for id, drops := range want {
		enemy := game.Battle.Enemies[id]
		got := map[int]int{}
		for i, item := range enemy.Items {
			if item > 0 && enemy.ItemProbs[i] > 0 {
				got[item] = enemy.ItemProbs[i]
			}
		}
		if len(got) != len(drops) {
			t.Errorf("enemy %d has drops %v, want %v", id, got, drops)
		}
		for item, prob := range drops {
			if got[item] != prob {
				t.Errorf("enemy %d item %d probability = %d, want %d", id, item, got[item], prob)
			}
		}
	}
	if count != 4 {
		t.Errorf("restored %d drops, want 4", count)
	}
	if count, err = game.RestoreHighLevelLoot(pack); count != 0 || err != nil {
		t.Errorf("reapply restored %d drops, error %v", count, err)
	}
}

func TestTrainingEconomyTargetsOrdinaryLoot(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("native server data path is required")
	}
	game, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[int][2]int{
		275: {1236, 180}, 1448: {1238, 250}, 1449: {1238, 250},
		1954: {1238, 320}, 1957: {1238, 320}, 1960: {1238, 320},
	}
	before := make(map[int]Enemy, len(game.Battle.Enemies))
	for id, enemy := range game.Battle.Enemies {
		before[id] = *enemy
	}
	if n := game.ApplyTrainingEconomy(); n != len(expected) {
		t.Errorf("changed %d enemies, want %d", n, len(expected))
	}
	for id, enemy := range game.Battle.Enemies {
		want := before[id]
		drop, changed := expected[id]
		if changed {
			found := false
			for i, item := range enemy.Items {
				if item == drop[0] && enemy.ItemProbs[i] == drop[1] {
					found = true
					want.Items[i], want.ItemProbs[i] = item, drop[1]
					break
				}
			}
			if !found {
				t.Errorf("enemy %d missing the adjusted drop %v", id, drop)
			}
		}
		if *enemy != want {
			t.Errorf("enemy %d has unexpected data changes", id)
		}
	}
	if n := game.ApplyTrainingEconomy(); n != 0 {
		t.Errorf("applying the same balance again changed %d enemies", n)
	}
}

func loadReal(t *testing.T) *Game {
	t.Helper()
	if _, err := os.Stat(realData); err != nil {
		t.Skip("没有原版数据")
	}
	g, err := Load(realData)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestLoadRealData(t *testing.T) {
	g := loadReal(t)
	warps, npcs := 0, 0
	for _, m := range g.Warps {
		warps += len(m)
	}
	for _, l := range g.NPCs {
		npcs += len(l)
	}
	t.Logf("楼层 %d，图号属性 %d，传送点 %d，可显示 NPC %d，警告 %d", len(g.Floors), len(g.Tiles), warps, npcs, len(g.Warnings))
	if len(g.Floors) < 100 || len(g.Tiles) < 1000 || warps < 1000 {
		t.Fatalf("数据量异常")
	}
	for i, h := range Hometowns {
		f := g.Floors[h.Floor]
		if f == nil {
			t.Fatalf("出生村庄 %d 的楼层 %d 不存在", i, h.Floor)
		}
		if !g.Tiles.Walkable(f, h.X, h.Y) {
			t.Errorf("出生点 %d (%d,%d,%d) 不可走", i, h.Floor, h.X, h.Y)
		}
		t.Logf("出生村庄 %d：%d %s %dx%d", i, f.ID, f.Name, f.W, f.H)
	}
	// 传送点的目标位置应该可以站人（抽查，统计不可站的比例）
	bad, total := 0, 0
	for _, m := range g.Warps {
		for _, w := range m {
			total++
			if !g.Tiles.Walkable(g.Floors[w.ToFloor], w.ToX, w.ToY) {
				bad++
			}
		}
	}
	t.Logf("传送目标不可走：%d / %d", bad, total)
}

func TestParseFloorHeader(t *testing.T) {
	b := []byte("LS2MAP\x42\x6a")
	name := []byte("\xb5\xd8\xcf\xc2|3")
	b = append(b, append(name, make([]byte, 32-len(name))...)...)
	b = append(b, 0, 2, 0, 1)         // 2x1
	b = append(b, 0x13, 0x88, 0, 100) // 地块 5000, 100
	b = append(b, 0, 0, 0x2e, 0xe0)   // 物件 0, 12000
	f, err := ParseFloor(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != 17002 || f.Name != "地下" || f.Palette != 3 || f.W != 2 || f.H != 1 || f.Tiles[0] != 5000 || f.Objs[1] != 12000 {
		t.Fatalf("解析错误：%+v", f)
	}
}

func TestWalkableRule(t *testing.T) {
	f := &Floor{W: 3, H: 1, Tiles: []uint16{1, 1, 2}, Objs: []uint16{0, 9, 8}}
	set := TileSet{0: {Walkable: 1}, 1: {Walkable: 1}, 2: {Walkable: 0}, 8: {Walkable: 2}, 9: {Walkable: 0}}
	if !set.Walkable(f, 0, 0) || set.Walkable(f, 1, 0) || !set.Walkable(f, 2, 0) || set.Walkable(f, 3, 0) {
		t.Fatal("通行规则与 MAP_walkAbleFromPoint 不一致")
	}
}

func TestLoadItems(t *testing.T) {
	if _, err := os.Stat(realData); err != nil {
		t.Skip("没有原版数据")
	}
	items, err := LoadItems(realData)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) < 10000 {
		t.Fatalf("道具太少：%d", len(items))
	}
	axe := items[0]
	if axe == nil || axe.Name != "小斧头" || axe.Type != ItemAxe || axe.Mods[ModAtk] != [2]int{9, 9} || axe.Mods[ModDef] != [2]int{-3, -3} || EquipSlot(axe.Type) != SlotArm {
		t.Fatalf("小斧头不对：%+v", axe)
	}
	meat := items[1234]
	if meat == nil || meat.Name != "小块肉" || meat.UseFunc != "ITEM_useRecovery" || meat.Argument != "体20" || meat.Target != 1 {
		t.Fatalf("小块肉不对：%+v", meat)
	}
	// 贝诺美斯（猛毒的精灵）的毒抗性 +10
	if items[1].Resist[0] != [2]int{10, 10} {
		t.Fatalf("抗性栏位不对：%+v", items[1].Resist)
	}
}

func TestNpcArgAndWindows(t *testing.T) {
	if v, ok := ArgField("NEWWARPMAN|FREE:LV>0|FreeMsg:a:b|WARP:1,2,3", "FREE"); !ok || v != "LV>0" {
		t.Fatalf("FREE 不应命中 FreeMsg：%q", v)
	}
	if v, _ := ArgField("FreeMsg:a:b", "FreeMsg"); v != "a" {
		t.Fatalf("取第一个 : 与下一个 : 之间：%q", v)
	}
	if v, _ := ArgField("NEWWARPMAN|WARP:1,2,3", "WARP"); v != "1,2,3" {
		t.Fatalf("没有 : 的段要略过：%q", v)
	}
	g := loadReal(t)
	counts := map[string]int{}
	for _, ns := range g.NPCs {
		for _, n := range ns {
			counts[n.Function]++
			if n.Function == "Windowman" && n.Windows[1] == nil {
				t.Errorf("万事通 %s 没有 1 号窗口", n.Source)
			}
		}
	}
	for _, fn := range []string{"WarpMan", "Windowman", "SavePoint", "TimeMan"} {
		if counts[fn] == 0 {
			t.Errorf("没有读到 %s", fn)
		}
	}
	if h := g.Elders[4]; h != (Hometown{1000, 92, 99}) {
		t.Fatalf("记录点 4 应在 1000(92,99)：%+v", h)
	}
	if h := g.Elders[0]; h != Hometowns[0] {
		t.Fatalf("长老 0 是第一个村庄：%+v", h)
	}
	t.Logf("NPC 功能：%v", counts)
}

func TestRestoreVerifiedCaptureSitesFromReference(t *testing.T) {
	dir, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if dir == "" || pack == "" {
		t.Skip("native and reference data required")
	}
	game, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	needsRepair := 0
	for _, site := range verifiedCaptureSites {
		if !captureGroupContains(game.Battle.AreaAt(site.floor, site.x, site.y), site.group) {
			needsRepair++
		}
	}
	count, err := game.RestoreVerifiedCaptureAreas(pack)
	if err != nil || count != needsRepair {
		t.Fatalf("restored %d, want %d: %v", count, needsRepair, err)
	}
	for _, site := range verifiedCaptureSites {
		area := game.Battle.AreaAt(site.floor, site.x, site.y)
		if area == nil || area.Index != site.area || !captureGroupContains(area, site.group) {
			t.Errorf("missing native capture at floor %d (%d,%d): %+v", site.floor, site.x, site.y, area)
		}
		if gate := game.Battle.Groups[site.group].AppearItem; (site.group == 1097 && gate != 20259) ||
			((site.group == 1263 || site.group == 1264) && gate != 13062) {
			t.Errorf("native item requirement lost in group %d: %d", site.group, gate)
		}
	}
	if count, err := game.RestoreVerifiedCaptureAreas(pack); count != 0 || err != nil {
		t.Errorf("repeat changed %d capture areas: %v", count, err)
	}
}

// enemybase1.txt 第 56 栏是融合种族码（E_T_FUSIONCODE）；没有这一栏或空着的是 -1。
func TestEnemyTempFusionCode(t *testing.T) {
	if _, err := os.Stat(realData); err != nil {
		t.Skip("no game data")
	}
	b, err := LoadBattle(realData)
	if err != nil {
		t.Fatal(err)
	}
	for tempNo, want := range map[int]int{1: 0, 1001: -1, 1045: -1} {
		if tp := b.Temps[tempNo]; tp == nil || tp.FusionCode != want {
			t.Errorf("template %d fusion code = %+v, want %d", tempNo, tp, want)
		}
	}
	fusable := 0
	for _, tp := range b.Temps {
		if tp.FusionCode >= 0 && tp.FusionCode < 29 {
			fusable++
		}
	}
	if fusable < 600 {
		t.Errorf("only %d templates carry a fusion code 0..28", fusable)
	}
}

func TestStepSides(t *testing.T) {
	// The bridge object opens its underlying tile, even as a diagonal side.
	f := &Floor{W: 2, H: 2, Tiles: []uint16{1, 2, 1, 1}, Objs: []uint16{0, 8, 0, 0}}
	s := TileSet{0: {Walkable: 1}, 1: {Walkable: 1}, 2: {Walkable: 0}, 8: {Walkable: 2}, 9: {Walkable: 0}}
	if !s.CanStep(f, 0, 0, 1, 0) || !s.CanStep(f, 0, 0, 1, 1) {
		t.Fatal("bridge blocked")
	}
	f.Objs[1] = 0
	if s.CanStep(f, 0, 0, 1, 1) || s.CanStep(f, 1, 1, 0, 0) {
		t.Fatal("crossed blocked tile")
	}
	f.Objs[1], f.Objs[2] = 8, 9
	if s.CanStep(f, 0, 0, 1, 1) || !s.CanStep(f, 0, 0, 1, 0) {
		t.Fatal("blocked object must affect only its own edge")
	}
	f.Objs[2], f.Objs[3] = 0, 9
	if s.CanStep(f, 0, 0, 1, 1) {
		t.Fatal("blocked destination")
	}
}
