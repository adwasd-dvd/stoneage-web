package data

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// questChainNPCs are reference-pack NPCs that hand out an item a live NPC asks
// for. The running pack places the asking NPC but not the giver (#542).
var questChainNPCs = []struct {
	source      string
	floor, x, y int
	name        string
}{
	// 伊甸环岛 EOT：E-5 给 1489，E-6..E-8、E-10 换下一颗通过证明石，E-9、E-11 和终点要前一颗。
	{"sa50/eot/oev2.create", 7300, 49, 111, "检查员(E-6)"},
	{"sa50/eot/oev2.create", 7301, 79, 65, "检查人员(E-7)"},
	{"sa50/eot/oev2.create", 7350, 37, 34, "检查人员(E-8)"},
	{"sa50/eot/oev2.create", 7400, 30, 124, "检查人员(E-10)"},
	// 四座庄园商店警卫收的家族商店通行证 19330..19333。
	{"family/npc/familyshop1.create", 1040, 32, 38, "通行证贩卖员"},
	{"family/npc/familyshop2.create", 2030, 63, 58, "通行证贩卖员"},
	{"family/npc/familyshop3.create", 3030, 20, 37, "通行证贩卖员"},
	{"family/npc/familyshop4.create", 4030, 49, 28, "通行证贩卖员"},
	// 焰红、岚黄等级一装备；等级二的莫非的弟子要它们。
	{"sa70/neweq/neweq.create", 3200, 55, 46, "莫非的弟子"},
	{"sa70/neweq/neweq.create", 31901, 18, 9, "莫非的弟子"},
	// 龙骨 → 龙骨粉末；药粉、药丸、药汤、药丹提炼师都要龙骨粉末。
	{"sa50/bone.create", 3000, 82, 57, "猎人"},
	{"sa50/bone.create", 3000, 107, 114, "法师"},
	// 酸坏的水果酒：哥达和他门口的警卫要它，布鲁斯把它酿回高级烧酒。
	{"sa70/beers/beers.create", 1000, 117, 101, "阿喇吉"},
	{"sa70/beers/beers.create", 3100, 55, 89, "布鲁斯"},
	// 打工少年的推荐函：霍特雷敦和他的助手要它。
	{"eden1/init/eden81.create", 5543, 37, 31, "打工名人克拉克"},
}

// questChainGroups are reference groups that appear only while the player
// carries 绿珀石 3900. Their crystal-ore enemies drop the crystals that 火的使者
// asks for; the running pack keeps the enemies and the areas but not the groups.
var questChainGroups = []int{1339, 1340, 1341, 1342}

// questChainDrops are single reference drops for a live NPC's ingredient.
var questChainDrops = []struct{ enemy, item int }{
	{540, 1571}, // 麻黄藻：药丸提炼师的等级二药丸
}

// RestoreQuestChainSources installs the listed givers from the reference pack.
// Every entry must match the reference and fit the running world; entries that
// are already present are left alone, so repeated calls add nothing.
func (g *Game) RestoreQuestChainSources(dir string) (int, error) {
	npcs, err := LoadNPCs(filepath.Join(dir, "npc"))
	if err != nil {
		return 0, err
	}
	var added []NPC
	for _, want := range questChainNPCs {
		i := slices.IndexFunc(npcs, func(n NPC) bool {
			return n.Source == want.source && n.Floor == want.floor && n.X == want.x && n.Y == want.y && n.Name == want.name
		})
		if i < 0 {
			return 0, fmt.Errorf("参考包缺少 %s %d (%d,%d)", want.name, want.floor, want.x, want.y)
		}
		n := npcs[i]
		if slices.ContainsFunc(g.NPCs[n.Floor], func(o NPC) bool { return o.Name == n.Name && o.X == n.X && o.Y == n.Y }) {
			continue
		}
		f := g.Floors[n.Floor]
		if f == nil || !f.In(n.X, n.Y) || n.Sprite <= 0 || !Implemented[n.Function] || n.Arg == "" {
			return 0, fmt.Errorf("%s %d (%d,%d) 无法放进本服", n.Name, n.Floor, n.X, n.Y)
		}
		if slices.ContainsFunc(g.NPCs[n.Floor], func(o NPC) bool { return o.X == n.X && o.Y == n.Y && showMapNPC(o) }) {
			return 0, fmt.Errorf("%s %d (%d,%d) 的位置已有别的 NPC", n.Name, n.Floor, n.X, n.Y)
		}
		added = append(added, n)
	}

	enemies, err := loadReferenceEnemies(dir)
	if err != nil {
		return 0, err
	}
	groups, err := g.questChainGroups(dir, enemies)
	if err != nil {
		return 0, err
	}
	drops, err := g.questChainDrops(dir, enemies)
	if err != nil {
		return 0, err
	}
	for _, n := range added {
		g.NPCs[n.Floor] = append(g.NPCs[n.Floor], n)
	}
	for _, gr := range groups {
		g.Battle.Groups[gr.ID] = gr
	}
	for _, d := range drops {
		e := g.Battle.Enemies[d.enemy]
		slot := slices.IndexFunc(e.Items[:], func(item int) bool { return item <= 0 })
		e.Items[slot], e.ItemProbs[slot] = d.item, d.prob
	}
	return len(added) + len(groups) + len(drops), nil
}

type referenceEnemy struct {
	name  string
	temp  int
	lv    [2]int
	items [10]int
	probs [10]int
}

func loadReferenceEnemies(dir string) (map[int]referenceEnemy, error) {
	lines, err := readLines(filepath.Join(dir, "enemy1.txt"))
	if err != nil {
		return nil, err
	}
	out := make(map[int]referenceEnemy)
	for _, line := range lines {
		c := cols(line)
		if len(c) < 3+11 {
			continue
		}
		e := referenceEnemy{name: c[0], temp: num(c[4], 0), lv: [2]int{num(c[5], 0), num(c[6], 0)}}
		e.items, e.probs = enemyDrops(c)
		out[num(c[3], 0)] = e
	}
	return out, nil
}

func (g *Game) sameReferenceEnemy(id int, ref referenceEnemy) bool {
	e := g.Battle.Enemies[id]
	return e != nil && e.Name == ref.name && e.TempNo == ref.temp && e.LvMin == min(ref.lv[0], ref.lv[1]) && e.LvMax == max(ref.lv[0], ref.lv[1])
}

func (g *Game) questChainGroups(dir string, enemies map[int]referenceEnemy) ([]*Group, error) {
	lines, err := readLines(filepath.Join(dir, "group1.txt"))
	if err != nil {
		return nil, err
	}
	var out []*Group
	for _, id := range questChainGroups {
		if g.Battle.Groups[id] != nil {
			continue
		}
		var group *Group
		for _, line := range lines {
			if c := cols(line); len(c) > 1 && num(c[1], 0) == id {
				group, _ = parseGroup(c, g.Battle.Enemies)
				break
			}
		}
		if group == nil || group.AppearItem <= 0 || g.Items[group.AppearItem] == nil {
			return nil, fmt.Errorf("参考包缺少遇敌组 %d", id)
		}
		for i, enemy := range group.Enemies {
			if enemy < 0 && group.Probs[i] > 0 {
				return nil, fmt.Errorf("遇敌组 %d 的敌人本服没有", id)
			}
			if enemy >= 0 && !g.sameReferenceEnemy(enemy, enemies[enemy]) {
				return nil, fmt.Errorf("遇敌组 %d 的敌人 %d 与参考包不同", id, enemy)
			}
		}
		if !slices.ContainsFunc(g.Battle.Areas, func(a EncountArea) bool {
			i := slices.Index(a.Groups, id)
			return i >= 0 && a.GroupProbs[i] > 0 && g.Floors[a.Floor] != nil
		}) {
			return nil, fmt.Errorf("遇敌组 %d 没有生效的遇敌区", id)
		}
		out = append(out, group)
	}
	return out, nil
}

type questChainDrop struct{ enemy, item, prob int }

func (g *Game) questChainDrops(dir string, enemies map[int]referenceEnemy) ([]questChainDrop, error) {
	refItems, err := loadItemTable(filepath.Join(dir, "itemset6.txt"))
	if err != nil {
		return nil, err
	}
	var out []questChainDrop
	for _, want := range questChainDrops {
		ref, ok := enemies[want.enemy]
		e := g.Battle.Enemies[want.enemy]
		if !ok || !g.sameReferenceEnemy(want.enemy, ref) || !sameCatalogItem(refItems[want.item], g.Items[want.item]) {
			return nil, fmt.Errorf("敌人 %d 的掉落 %d 与参考包对不上", want.enemy, want.item)
		}
		if slices.Contains(e.Items[:], want.item) {
			continue
		}
		i := slices.Index(ref.items[:], want.item)
		if i < 0 || ref.probs[i] <= 0 || ref.probs[i] > 1000 {
			return nil, fmt.Errorf("参考包敌人 %d 不掉 %d", want.enemy, want.item)
		}
		if !slices.ContainsFunc(e.Items[:], func(item int) bool { return item <= 0 }) {
			return nil, fmt.Errorf("敌人 %d 没有空的掉落栏", want.enemy)
		}
		out = append(out, questChainDrop{want.enemy, want.item, ref.probs[i]})
	}
	return out, nil
}

// keepMarinaCookingRequests: in the reference pack the Marina request seller
// lists only the item requests, but the request manager on the same floor
// still accepts cooking requests 20051..20056. The running pack's own seller
// lists both, so its item list is kept.
func keepMarinaCookingRequests(n *NPC, current []NPC) {
	if n.Floor != 2009 || n.X != 20 || n.Y != 12 || n.Name != "委托书贩售员" || n.Function != "ItemShop" {
		return
	}
	for _, old := range current {
		if old.X != n.X || old.Y != n.Y || old.Name != n.Name || old.Function != n.Function {
			continue
		}
		refList, _ := ArgField(n.Arg, "ItemList")
		oldList, _ := ArgField(old.Arg, "ItemList")
		if strings.HasPrefix(oldList, refList+",") {
			n.Arg = strings.Replace(n.Arg, "ItemList:"+refList, "ItemList:"+oldList, 1)
		}
	}
}
